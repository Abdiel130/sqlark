// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package session

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/Abdiel130/sqlark/internal/driver"
)

// Options configura cómo se abren las conexiones.
type Options struct {
	// Timeout para conectar; cero usa driver.DefaultTimeout.
	Timeout time.Duration
	// Stdin es la entrada de los password_cmd (nil: sin entrada, como en la TUI).
	Stdin io.Reader
	// Prompt pide la contraseña cuando el servidor rechaza la conexión sin
	// ella. nil = no se pide (la TUI la pide con su propia ventana).
	Prompt func(ctx context.Context, t *Target) (string, error)
}

// Open abre la conexión de t: resuelve la contraseña, conecta y, si el
// servidor la rechaza sin contraseña y hay Prompt, la pide y reintenta una
// vez. Los errores vienen como *Error con su categoría y el adaptador.
func Open(ctx context.Context, t *Target, o Options) (driver.Conn, error) {
	pw, err := t.resolvePassword(ctx, o.Stdin)
	if err != nil {
		return nil, &Error{Target: t, Err: err}
	}
	c, err := open(ctx, t, pw, o)
	if err != nil && o.Prompt != nil && NeedsPassword(err) && !t.hasPassword {
		pw, perr := o.Prompt(ctx, t)
		if perr != nil {
			return nil, &Error{Target: t, Err: perr}
		}
		t.SetPassword(pw)
		c, err = open(ctx, t, pw, o)
	}
	return c, err
}

func open(ctx context.Context, t *Target, pw string, o Options) (driver.Conn, error) {
	cfg := t.Config.Clone()
	cfg.Password = pw
	if o.Timeout > 0 {
		cfg.Timeout = o.Timeout
	}
	slog.Debug("conectando", "destino", t.Label, "cfg", cfg)
	c, err := driver.Open(ctx, t.Driver, cfg)
	if err != nil {
		return nil, &Error{Target: t, Err: err, emptyPassword: pw == "", typedPassword: t.hasPassword}
	}
	return c, nil
}

// Session es una conexión abierta con lo que ya se sabe de ella. Guarda en
// memoria las listas de bases y tablas para no consultarlas a cada paso.
type Session struct {
	Target   *Target
	Conn     driver.Conn
	Server   driver.ServerInfo
	Latency  time.Duration // lo que tardó en conectar
	OpenedAt time.Time

	mu     sync.Mutex
	dbs    []string
	tables map[string][]driver.TableInfo
}

// Info describe el adaptador de la sesión.
func (s *Session) Info() driver.Info { return s.Target.Info() }

// Has indica si el adaptador declara la capacidad.
func (s *Session) Has(c driver.Capability) bool { return s.Info().Has(c) }

// DefaultDatabase es la base con la que se abrió la conexión ("" si ninguna).
func (s *Session) DefaultDatabase() string {
	if s.Server.Database != "" && s.Target.Config.Path == "" {
		return s.Server.Database
	}
	return s.Target.Config.Database
}

// Databases lista las bases (una vez; Refresh vuelve a consultar).
func (s *Session) Databases(ctx context.Context) ([]string, error) {
	s.mu.Lock()
	if s.dbs != nil {
		out := slices.Clone(s.dbs)
		s.mu.Unlock()
		return out, nil
	}
	s.mu.Unlock()
	dbs, err := driver.ListDatabases(ctx, s.Conn, s.Info().Name)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.dbs = dbs
	s.mu.Unlock()
	return slices.Clone(dbs), nil
}

// Tables lista las tablas de database (una vez por base; Refresh vuelve a consultar).
func (s *Session) Tables(ctx context.Context, database string) ([]driver.TableInfo, error) {
	s.mu.Lock()
	if t, ok := s.tables[database]; ok {
		s.mu.Unlock()
		return slices.Clone(t), nil
	}
	s.mu.Unlock()
	t, err := driver.ListTables(ctx, s.Conn, s.Info().Name, database)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	if s.tables == nil {
		s.tables = map[string][]driver.TableInfo{}
	}
	s.tables[database] = t
	s.mu.Unlock()
	return slices.Clone(t), nil
}

// Refresh olvida las listas guardadas.
func (s *Session) Refresh() {
	s.mu.Lock()
	s.dbs, s.tables = nil, nil
	s.mu.Unlock()
}

// Manager mantiene las sesiones abiertas, una por Target.Key. Es seguro
// usarlo desde varias goroutines: dos pedidos de la misma conexión a la vez
// comparten un solo intento.
type Manager struct {
	opts Options

	mu       sync.Mutex
	sessions map[string]*Session
	pending  map[string]*call
	// secrets guarda en memoria, mientras sqlark está abierto, las
	// contraseñas que escribió el usuario. Nunca se escriben en disco.
	secrets map[string]string
}

type call struct {
	done chan struct{}
	s    *Session
	err  error
}

// NewManager crea un administrador de sesiones.
func NewManager(o Options) *Manager {
	return &Manager{opts: o, sessions: map[string]*Session{}, pending: map[string]*call{}, secrets: map[string]string{}}
}

// Open devuelve la sesión de t: la que ya está abierta (si sigue viva) o una
// nueva. Si la conexión se había caído, la vuelve a abrir.
func (m *Manager) Open(ctx context.Context, t *Target) (*Session, error) {
	m.mu.Lock()
	if s, ok := m.sessions[t.Key]; ok {
		m.mu.Unlock()
		if err := s.Conn.Ping(ctx); err == nil {
			return s, nil
		} else if errors.Is(err, driver.ErrCanceled) {
			return nil, &Error{Target: t, Err: err}
		}
		slog.Debug("la sesión se cayó; se vuelve a abrir", "destino", t.Label)
		_ = m.Close(t.Key)
		m.mu.Lock()
	}
	if c, ok := m.pending[t.Key]; ok {
		m.mu.Unlock()
		select {
		case <-c.done:
			return c.s, c.err
		case <-ctx.Done():
			return nil, &Error{Target: t, Err: driver.Wrap(driver.ErrCanceled, ctx.Err())}
		}
	}
	if pw, ok := m.secrets[t.Key]; ok && !t.hasPassword {
		t.SetPassword(pw)
	}
	c := &call{done: make(chan struct{})}
	m.pending[t.Key] = c
	m.mu.Unlock()

	c.s, c.err = m.open(ctx, t)

	m.mu.Lock()
	delete(m.pending, t.Key)
	if c.err == nil {
		m.sessions[t.Key] = c.s
		if t.hasPassword {
			m.secrets[t.Key] = t.password
		}
	} else if WrongPassword(c.err) {
		delete(m.secrets, t.Key)
	}
	m.mu.Unlock()
	close(c.done)
	return c.s, c.err
}

func (m *Manager) open(ctx context.Context, t *Target) (*Session, error) {
	start := time.Now()
	conn, err := Open(ctx, t, m.opts)
	if err != nil {
		return nil, err
	}
	latency := time.Since(start)
	srv, err := conn.Server(ctx)
	if err != nil {
		_ = conn.Close()
		return nil, &Error{Target: t, Err: driver.Classify(err, nil, driver.ErrUnreachable)}
	}
	return &Session{Target: t, Conn: conn, Server: srv, Latency: latency, OpenedAt: start}, nil
}

// Get devuelve la sesión abierta de key, si existe.
func (m *Manager) Get(key string) (*Session, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[key]
	return s, ok
}

// Len indica cuántas sesiones hay abiertas.
func (m *Manager) Len() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.sessions)
}

// Close cierra la sesión de key (no es error si no estaba abierta).
func (m *Manager) Close(key string) error {
	m.mu.Lock()
	s, ok := m.sessions[key]
	delete(m.sessions, key)
	m.mu.Unlock()
	if !ok {
		return nil
	}
	return s.Conn.Close()
}

// ShouldPrompt indica si, antes de abrir t, hay que pedir la contraseña al
// usuario: la conexión la pide (AsksPassword), no hay una sesión abierta y
// no se recuerda una escrita antes.
func (m *Manager) ShouldPrompt(t *Target) bool {
	if !t.AsksPassword() {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	_, open := m.sessions[t.Key]
	_, known := m.secrets[t.Key]
	return !open && !known
}

// Forget cierra la sesión y olvida la contraseña escrita para key (al
// quitar o renombrar una conexión).
func (m *Manager) Forget(key string) error {
	m.mu.Lock()
	delete(m.secrets, key)
	m.mu.Unlock()
	return m.Close(key)
}

// CloseAll cierra todas las sesiones y olvida las contraseñas escritas.
func (m *Manager) CloseAll() error {
	m.mu.Lock()
	all := maps.Clone(m.sessions)
	m.sessions = map[string]*Session{}
	m.secrets = map[string]string{}
	m.mu.Unlock()
	var errs []error
	for _, s := range all {
		errs = append(errs, s.Conn.Close())
	}
	return errors.Join(errs...)
}
