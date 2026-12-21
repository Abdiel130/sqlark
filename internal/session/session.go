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
	"github.com/Abdiel130/sqlark/internal/tunnel"
)

// SecretStore lee y guarda contraseñas cifradas por nombre de conexión
// (lo implementa internal/vault).
type SecretStore interface {
	GetDB(conn string) (string, bool)
	SetDB(conn, password string) error
	DeleteDB(conn string) error
	GetSSH(conn string) (string, bool)
	SetSSH(conn, password string) error
	DeleteSSH(conn string) error
}

// Options configura cómo se abren las conexiones.
type Options struct {
	// Timeout para conectar; cero usa driver.DefaultTimeout.
	Timeout time.Duration
	// Keepalive es cada cuánto se verifica el servidor de un túnel SSH;
	// cero usa el del túnel y negativo no verifica.
	Keepalive time.Duration
	// Stdin es la entrada de los password_cmd (nil: sin entrada, como en la TUI).
	Stdin io.Reader
	// Secrets es la bóveda local opcional para leer y guardar contraseñas.
	Secrets SecretStore
	// Prompt pide la contraseña cuando el servidor rechaza la conexión sin
	// ella. nil = no se pide (la TUI la pide con su propia ventana).
	Prompt func(ctx context.Context, t *Target) (string, error)
	// SSHPrompt pide la contraseña SSH (o la frase de la llave) cuando el
	// servidor SSH la pide. nil = no se pide.
	SSHPrompt func(ctx context.Context, t *Target) (string, error)
	// TrustHost pregunta si se confía en un servidor SSH nuevo (true: se
	// agrega a known_hosts y se reintenta). nil = no se pregunta y Open
	// devuelve el error; nunca se confía en silencio.
	TrustHost func(ctx context.Context, t *Target, hk *tunnel.HostKeyError) (bool, error)
}

// Open abre la conexión de t: resuelve la contraseña, conecta y, si el
// servidor la rechaza sin contraseña y hay Prompt, la pide y reintenta una
// vez. Los errores vienen como *Error con su categoría y el adaptador.
//
// Si la conexión va por un túnel SSH, primero se abre el túnel (verificando
// la llave del servidor) y la base se abre a través de él; el túnel se
// cierra con la conexión.
func Open(ctx context.Context, t *Target, o Options) (driver.Conn, error) {
	fromVaultDB := false
	if o.Secrets != nil && t.Saved != nil {
		if !t.hasPassword && t.PasswordSource() == "" && !t.Info().FileBased() {
			if pw, ok := o.Secrets.GetDB(t.Key); ok {
				t.SetPassword(pw)
				fromVaultDB = true
			}
		}
		if t.SSH != nil && !t.hasSSHPassword && t.SSHPasswordSource() == "" {
			if pw, ok := o.Secrets.GetSSH(t.Key); ok {
				t.SetSSHPassword(pw)
			}
		}
	}
	pw, err := t.resolvePassword(ctx, o.Stdin)
	if err != nil {
		return nil, &Error{Target: t, Err: err}
	}
	var tun *tunnel.Tunnel
	if t.SSH != nil {
		if tun, err = openTunnel(ctx, t, o); err != nil {
			if o.Secrets != nil && t.Saved != nil && t.SSHPasswordSource() == "" && NeedsSSHPassword(err) {
				_ = o.Secrets.DeleteSSH(t.Key)
			}
			return nil, err
		}
	}
	c, err := open(ctx, t, pw, o, tun)
	if err != nil && NeedsPassword(err) {
		if o.Secrets != nil && t.Saved != nil && t.PasswordSource() == "" && fromVaultDB {
			_ = o.Secrets.DeleteDB(t.Key)
		}
		if o.Prompt != nil && (!t.hasPassword || fromVaultDB) {
			pw, perr := o.Prompt(ctx, t)
			if perr != nil {
				closeTunnel(tun)
				return nil, &Error{Target: t, Err: perr}
			}
			t.SetPassword(pw)
			c, err = open(ctx, t, pw, o, tun)
		}
	}
	if err != nil {
		closeTunnel(tun)
		return nil, err
	}
	if o.Secrets != nil && t.Saved != nil {
		if t.hasPassword && t.PasswordSource() == "" && !t.Info().FileBased() {
			_ = o.Secrets.SetDB(t.Key, t.password)
		}
		if t.SSH != nil && t.hasSSHPassword && t.SSHPasswordSource() == "" {
			_ = o.Secrets.SetSSH(t.Key, t.sshPassword)
		}
	}
	if tun != nil {
		return &tunneledConn{Conn: c, tun: tun}, nil
	}
	return c, nil
}

func closeTunnel(tun *tunnel.Tunnel) {
	if tun != nil {
		_ = tun.Close()
	}
}

func open(ctx context.Context, t *Target, pw string, o Options, tun *tunnel.Tunnel) (driver.Conn, error) {
	cfg := t.Config.Clone()
	cfg.Password = pw
	if o.Timeout > 0 {
		cfg.Timeout = o.Timeout
	}
	if tun != nil {
		throughTunnel(&cfg, tun)
	}
	slog.Debug("conectando", "destino", t.Label, "cfg", cfg, "ssh", t.SSH)
	c, err := driver.Open(ctx, t.Driver, cfg)
	if err != nil {
		return nil, &Error{Target: t, Err: err, emptyPassword: pw == "", typedPassword: t.hasPassword}
	}
	return c, nil
}

// Session es una conexión abierta con lo que ya se sabe de ella. Guarda en
// memoria las listas de bases y tablas para no consultarlas a cada paso.
type Session struct {
	Target *Target
	Conn   driver.Conn
	// Tunnel es el túnel SSH por el que pasa (nil: conexión directa).
	Tunnel   *tunnel.Tunnel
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

// SetKeepalive cambia cada cuánto se verifica el túnel SSH de las sesiones
// que se abran desde ahora (cero: el del túnel; negativo: no se verifica).
func (m *Manager) SetKeepalive(d time.Duration) {
	m.mu.Lock()
	m.opts.Keepalive = d
	m.mu.Unlock()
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
	} else if m.opts.Secrets != nil && t.Saved != nil && !t.hasPassword && t.PasswordSource() == "" && !t.Info().FileBased() {
		if pw, ok := m.opts.Secrets.GetDB(t.Key); ok {
			t.SetPassword(pw)
		}
	}
	if pw, ok := m.secrets[sshKey(t.Key)]; ok && !t.hasSSHPassword {
		t.SetSSHPassword(pw)
	} else if m.opts.Secrets != nil && t.Saved != nil && t.SSH != nil && !t.hasSSHPassword && t.SSHPasswordSource() == "" {
		if pw, ok := m.opts.Secrets.GetSSH(t.Key); ok {
			t.SetSSHPassword(pw)
		}
	}
	c := &call{done: make(chan struct{})}
	m.pending[t.Key] = c
	m.mu.Unlock()

	c.s, c.err = m.open(ctx, t)

	m.mu.Lock()
	delete(m.pending, t.Key)
	switch {
	case c.err == nil:
		m.sessions[t.Key] = c.s
		if t.hasPassword {
			m.secrets[t.Key] = t.password
		}
		if t.hasSSHPassword {
			m.secrets[sshKey(t.Key)] = t.sshPassword
		}
	case NeedsPassword(c.err):
		delete(m.secrets, t.Key)
		if m.opts.Secrets != nil && t.Saved != nil && t.PasswordSource() == "" {
			_ = m.opts.Secrets.DeleteDB(t.Key)
		}
	case NeedsSSHPassword(c.err):
		delete(m.secrets, sshKey(t.Key))
		if m.opts.Secrets != nil && t.Saved != nil && t.SSHPasswordSource() == "" {
			_ = m.opts.Secrets.DeleteSSH(t.Key)
		}
	}
	m.mu.Unlock()
	close(c.done)
	return c.s, c.err
}

func (m *Manager) open(ctx context.Context, t *Target) (*Session, error) {
	m.mu.Lock()
	o := m.opts
	m.mu.Unlock()
	start := time.Now()
	conn, err := Open(ctx, t, o)
	if err != nil {
		return nil, err
	}
	latency := time.Since(start)
	srv, err := conn.Server(ctx)
	if err != nil {
		_ = conn.Close()
		return nil, &Error{Target: t, Err: driver.Classify(err, nil, driver.ErrUnreachable)}
	}
	s := &Session{Target: t, Conn: conn, Server: srv, Latency: latency, OpenedAt: start}
	s.Tunnel, _ = TunnelOf(conn)
	return s, nil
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
// usuario: la conexión la pide (AsksPassword), no hay una sesión abierta,
// no se recuerda una escrita antes y no está guardada en la bóveda.
func (m *Manager) ShouldPrompt(t *Target) bool {
	if !t.AsksPassword() {
		return false
	}
	m.mu.Lock()
	_, open := m.sessions[t.Key]
	_, known := m.secrets[t.Key]
	m.mu.Unlock()
	if open || known {
		return false
	}
	if m.opts.Secrets != nil && t.Saved != nil {
		if _, ok := m.opts.Secrets.GetDB(t.Key); ok {
			return false
		}
	}
	return true
}

// ClearSecrets olvida las contraseñas guardadas solo en memoria (por ejemplo,
// al bloquear manualmente la bóveda).
func (m *Manager) ClearSecrets() {
	m.mu.Lock()
	m.secrets = map[string]string{}
	m.mu.Unlock()
}

// Forget cierra la sesión y olvida la contraseña escrita para key (al
// quitar o renombrar una conexión).
func (m *Manager) Forget(key string) error {
	m.mu.Lock()
	delete(m.secrets, key)
	delete(m.secrets, sshKey(key))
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

// sshKey es la llave con que se recuerda la contraseña SSH de una conexión.
func sshKey(key string) string { return key + "\x00ssh" }
