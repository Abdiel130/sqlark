// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

// Package tunnel abre túneles SSH: conecta a un servidor SSH y reenvía un
// puerto local (solo en 127.0.0.1) al servidor de base de datos que ese
// servidor alcanza. Así cualquier adaptador llega a una base que no está
// expuesta a la red, sin saber que hay un túnel.
//
// Seguridad: la llave del servidor SSH siempre se verifica contra
// known_hosts; un servidor nuevo o con la llave cambiada da un HostKeyError
// y nunca se conecta en silencio. Las contraseñas y frases de llaves solo
// viven en memoria.
package tunnel

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/Abdiel130/sqlark/internal/driver"
)

// DefaultPort es el puerto SSH por omisión.
const DefaultPort = 22

// DefaultKeepalive es cada cuánto se verifica que el servidor SSH sigue ahí.
const DefaultKeepalive = 15 * time.Second

// Config describe el servidor SSH por el que pasa la conexión.
type Config struct {
	// Host es el servidor SSH: un nombre, una IP o un alias del archivo de
	// configuración SSH del usuario.
	Host string
	// Port del servidor SSH; cero usa el del archivo SSH o 22.
	Port int
	// User SSH; vacío usa el del archivo SSH o el del sistema.
	User string
	// KeyFile es la llave privada a usar; vacío prueba las del archivo SSH,
	// las del agente y las de siempre (~/.ssh/id_ed25519…).
	KeyFile string
	// Secret es la contraseña SSH o la frase de la llave (HasSecret indica
	// que se dio una, aunque sea vacía).
	Secret    string
	HasSecret bool
	// KnownHosts es el archivo de servidores conocidos; vacío usa
	// ~/.ssh/known_hosts.
	KnownHosts string
	// ConfigFile es el archivo de configuración SSH; vacío usa ~/.ssh/config
	// y "-" no lee ninguno.
	ConfigFile string
	// NoAgent no usa el agente SSH aunque esté disponible.
	NoAgent bool
	// Timeout para conectar y autenticar; cero usa driver.DefaultTimeout.
	Timeout time.Duration
	// Keepalive es cada cuánto se verifica el servidor; cero usa
	// DefaultKeepalive y negativo no verifica.
	Keepalive time.Duration
}

// String describe el servidor sin secretos: usuario@host:puerto.
func (c Config) String() string {
	s := c.Host
	if c.Port != 0 {
		s = net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
	}
	if c.User != "" {
		s = c.User + "@" + s
	}
	return s
}

// GoString evita que %#v muestre el secreto.
func (c Config) GoString() string { return "tunnel.Config{" + c.String() + "}" }

// LogValue evita que slog registre el secreto.
func (c Config) LogValue() slog.Value {
	return slog.GroupValue(slog.String("ssh", c.String()), slog.String("key", c.KeyFile), slog.Bool("secret", c.HasSecret))
}

// Error es un error del túnel: no se llegó al servidor SSH, no aceptó las
// credenciales, su llave no es de confianza o no llegó a la base.
type Error struct {
	// Server es el servidor SSH (usuario@host:puerto).
	Server string
	// Err trae la categoría (driver.ErrAuth, driver.ErrUnreachable…).
	Err error
	// NeedsSecret: el servidor pidió contraseña (o la llave está cifrada) y
	// no se dio ninguna: conviene pedirla.
	NeedsSecret bool
	// WrongSecret: se dio una contraseña o frase y no sirvió.
	WrongSecret bool
	// Remote: el fallo fue del servidor SSH hacia la base (el túnel sí abrió).
	Remote bool
}

func (e *Error) Error() string { return "túnel SSH " + e.Server + ": " + e.Err.Error() }

// Unwrap conserva la categoría y la causa.
func (e *Error) Unwrap() error { return e.Err }

// HostKey devuelve el problema con la llave del servidor, si lo hubo.
func HostKey(err error) (*HostKeyError, bool) { return errors.AsType[*HostKeyError](err) }

// Tunnel es un túnel abierto: un puerto local que lleva a la base a través
// del servidor SSH. Si se pierde la conexión con el servidor SSH (un corte
// de red, el servidor se reinicia), el puerto local sigue abierto y la
// siguiente conexión que llega vuelve a conectar, verificando otra vez la
// llave del servidor: así una base abierta se recupera sola.
type Tunnel struct {
	r       resolved
	server  string
	ln      net.Listener
	network string
	remote  string

	// dialMu deja un solo intento de reconexión a la vez.
	dialMu sync.Mutex

	mu     sync.Mutex
	client *ssh.Client // nil: se perdió; se vuelve a conectar al necesitarlo
	conns  map[net.Conn]struct{}
	closed bool
	err    error // último problema con el servidor SSH (nil si está bien)
	redial int   // veces que se volvió a conectar

	done chan struct{}
	wg   sync.WaitGroup
}

// Open conecta al servidor SSH, verifica que llega a remote (host:puerto, o
// la ruta de un socket unix si network es "unix") y abre el puerto local.
func Open(ctx context.Context, cfg Config, network, remote string) (*Tunnel, error) {
	r, err := resolve(cfg)
	if err != nil {
		return nil, &Error{Server: cfg.String(), Err: err}
	}
	server := r.String()
	timeout := r.Timeout
	if timeout <= 0 {
		timeout = driver.DefaultTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	client, err := dialSSH(ctx, r)
	if err != nil {
		return nil, err
	}
	// Se prueba una vez el camino a la base: así un servidor que no la
	// alcanza da un error claro y no una base que «no responde».
	probe, err := client.DialContext(ctx, network, remote)
	if err != nil {
		_ = client.Close()
		if ctx.Err() != nil {
			return nil, &Error{Server: server, Err: dialError(ctx, ctx.Err())}
		}
		return nil, &Error{Server: server, Remote: true,
			Err: driver.Errorf(driver.ErrUnreachable, "el servidor SSH no pudo llegar a %s: %v", remote, remoteCause(err))}
	}
	_ = probe.Close()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		_ = client.Close()
		return nil, &Error{Server: server, Err: driver.Errorf(driver.ErrUnreachable, "no se pudo abrir el puerto local: %w", err)}
	}
	t := &Tunnel{r: r, server: server, ln: ln, network: network, remote: remote,
		conns: map[net.Conn]struct{}{}, done: make(chan struct{})}
	t.attach(client)
	t.wg.Add(1)
	go t.accept()
	slog.Debug("túnel SSH abierto", "ssh", server, "local", ln.Addr().String(), "destino", remote)
	return t, nil
}

// dialSSH conecta y autentica en el servidor SSH, verificando su llave.
func dialSSH(ctx context.Context, r resolved) (*ssh.Client, error) {
	server := r.String()
	fail := func(err error) (*ssh.Client, error) { return nil, &Error{Server: server, Err: err} }
	addr := net.JoinHostPort(r.Host, strconv.Itoa(r.Port))
	hostKey, algos, err := hostKeys(r.KnownHosts, addr)
	if err != nil {
		return fail(driver.Wrap(driver.ErrConfig, err))
	}
	a, err := buildAuth(r.Config, r.keys)
	if err != nil {
		if wp, ok := errors.AsType[*wrongPassphraseError](err); ok {
			return nil, &Error{Server: server, Err: driver.Wrap(driver.ErrAuth, wp), WrongSecret: true}
		}
		return fail(driver.Wrap(driver.ErrConfig, err))
	}
	defer a.close()

	var d net.Dialer
	raw, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return fail(dialError(ctx, err))
	}
	// El saludo SSH respeta el contexto: se corta al vencer o al cancelar.
	if dl, ok := ctx.Deadline(); ok {
		_ = raw.SetDeadline(dl)
	}
	stop := context.AfterFunc(ctx, func() { _ = raw.Close() })
	conn, chans, reqs, err := ssh.NewClientConn(raw, addr, &ssh.ClientConfig{
		User:              r.User,
		Auth:              a.methods,
		HostKeyCallback:   hostKey,
		HostKeyAlgorithms: algos,
	})
	stopped := stop()
	if err != nil {
		_ = raw.Close()
		if !stopped || ctx.Err() != nil {
			return fail(dialError(ctx, ctx.Err()))
		}
		return nil, handshakeError(server, err, a, r.HasSecret)
	}
	_ = raw.SetDeadline(time.Time{})
	return ssh.NewClient(conn, chans, reqs), nil
}

// attach deja c como la conexión SSH del túnel y la vigila: cuando se cae,
// el túnel la suelta y la próxima conexión local vuelve a conectar.
func (t *Tunnel) attach(c *ssh.Client) {
	t.mu.Lock()
	t.client = c
	t.mu.Unlock()
	stop := make(chan struct{})
	t.wg.Add(1)
	go func() {
		defer t.wg.Done()
		err := c.Wait()
		close(stop)
		t.lost(c, driver.Errorf(driver.ErrUnreachable, "se perdió la conexión con el servidor SSH: %v", orEOF(err)))
	}()
	if ka := t.r.Keepalive; ka >= 0 {
		if ka == 0 {
			ka = DefaultKeepalive
		}
		t.wg.Add(1)
		go t.keepalive(c, ka, stop)
	}
}

// lost suelta la conexión SSH c (si sigue siendo la del túnel) y guarda por
// qué se perdió.
func (t *Tunnel) lost(c *ssh.Client, cause error) {
	_ = c.Close()
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.client != c {
		return
	}
	t.client = nil
	if !t.closed {
		t.err = cause
		slog.Debug("túnel SSH sin conexión", "ssh", t.server, "causa", cause)
	}
}

// conn devuelve la conexión SSH; si se perdió, vuelve a conectar (una sola
// vez aunque lleguen varias conexiones locales a la vez).
func (t *Tunnel) conn() (*ssh.Client, error) {
	t.mu.Lock()
	c, closed := t.client, t.closed
	t.mu.Unlock()
	if closed {
		return nil, driver.Wrap(driver.ErrClosed, errors.New("el túnel SSH se cerró"))
	}
	if c != nil {
		return c, nil
	}
	t.dialMu.Lock()
	defer t.dialMu.Unlock()
	t.mu.Lock()
	c, closed = t.client, t.closed
	t.mu.Unlock()
	if closed {
		return nil, driver.Wrap(driver.ErrClosed, errors.New("el túnel SSH se cerró"))
	}
	if c != nil {
		return c, nil
	}
	timeout := t.r.Timeout
	if timeout <= 0 {
		timeout = driver.DefaultTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	go func() {
		select {
		case <-t.done:
			cancel()
		case <-ctx.Done():
		}
	}()
	c, err := dialSSH(ctx, t.r)
	t.mu.Lock()
	if err != nil {
		t.err = err
		t.mu.Unlock()
		slog.Debug("no se pudo reconectar el túnel SSH", "ssh", t.server, "err", err)
		return nil, err
	}
	if t.closed {
		t.mu.Unlock()
		_ = c.Close()
		return nil, driver.Wrap(driver.ErrClosed, errors.New("el túnel SSH se cerró"))
	}
	t.err = nil
	t.redial++
	t.mu.Unlock()
	t.attach(c)
	slog.Debug("túnel SSH reconectado", "ssh", t.server)
	return c, nil
}

// remoteCause simplifica el error del servidor SSH al abrir el canal.
func remoteCause(err error) error {
	if oc, ok := errors.AsType[*ssh.OpenChannelError](err); ok {
		if oc.Reason == ssh.Prohibited {
			return errors.New("el servidor SSH no permite reenviar puertos (AllowTcpForwarding)")
		}
		if oc.Message != "" {
			return errors.New(oc.Message)
		}
	}
	return err
}

func orEOF(err error) error {
	if err == nil {
		return io.EOF
	}
	return err
}

// dialError clasifica un fallo al llegar al servidor SSH.
func dialError(ctx context.Context, err error) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return driver.Errorf(driver.ErrTimeout, "el servidor SSH no respondió a tiempo")
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		return driver.Wrap(driver.ErrCanceled, ctx.Err())
	}
	if k := driver.ClassifyCommon(err); k != nil {
		return driver.Wrap(k, err)
	}
	return driver.Wrap(driver.ErrUnreachable, err)
}

// handshakeError explica por qué falló el saludo o la autenticación SSH.
func handshakeError(server string, err error, a *auth, hasSecret bool) error {
	if hk, ok := HostKey(err); ok {
		return &Error{Server: server, Err: hk}
	}
	if errors.Is(err, errNoSecret) || (isAuthFailure(err) && !hasSecret && (a.asked || len(a.encrypted) > 0)) {
		msg := "el servidor SSH pide contraseña"
		if len(a.encrypted) > 0 && !a.asked {
			msg = "la llave " + a.encrypted[0] + " está cifrada: falta su frase"
		}
		return &Error{Server: server, Err: driver.Errorf(driver.ErrAuth, "%s", msg), NeedsSecret: true}
	}
	if isAuthFailure(err) {
		msg := "el servidor SSH no aceptó las credenciales"
		switch {
		case hasSecret:
			msg = "el servidor SSH rechazó la contraseña"
		case len(a.methods) <= 2:
			msg = "no hay llave SSH con qué entrar: indica una o carga una en el agente"
		}
		return &Error{Server: server, Err: driver.Errorf(driver.ErrAuth, "%s", msg), WrongSecret: hasSecret}
	}
	if k := driver.ClassifyCommon(err); k != nil {
		return &Error{Server: server, Err: driver.Wrap(k, err)}
	}
	return &Error{Server: server, Err: driver.Errorf(driver.ErrUnreachable, "falló el saludo SSH: %v", err)}
}

func isAuthFailure(err error) bool {
	if err == nil {
		return false
	}
	if _, ok := errors.AsType[*ssh.ServerAuthError](err); ok {
		return true
	}
	s := err.Error()
	return strings.Contains(s, "unable to authenticate") || strings.Contains(s, "no supported methods remain")
}

// resolved es la configuración completa, con lo que dice el archivo SSH.
type resolved struct {
	Config
	keys []keyFile
}

// resolve completa la configuración con el archivo SSH del usuario y los
// valores por omisión.
func resolve(cfg Config) (resolved, error) {
	r := resolved{Config: cfg}
	if cfg.Host == "" {
		return r, driver.Errorf(driver.ErrConfig, "falta el servidor SSH")
	}
	home, _ := os.UserHomeDir()
	var entry hostEntry
	switch cfg.ConfigFile {
	case "-":
	case "":
		if home != "" {
			entry = lookupHost(filepath.Join(home, ".ssh", "config"), cfg.Host)
		}
	default:
		entry = lookupHost(expandPath(cfg.ConfigFile, home, cfg.Host, cfg.User), cfg.Host)
	}
	if entry.HostName != "" {
		r.Host = expandPath(entry.HostName, home, cfg.Host, "")
	}
	if r.Port == 0 {
		r.Port = entry.Port
	}
	if r.Port == 0 {
		r.Port = DefaultPort
	}
	if r.Port < 1 || r.Port > 65535 {
		return r, driver.Errorf(driver.ErrConfig, "puerto SSH fuera de rango: %d", r.Port)
	}
	if r.User == "" {
		r.User = entry.User
	}
	if r.User == "" {
		r.User = localUser()
	}
	if r.User == "" {
		return r, driver.Errorf(driver.ErrConfig, "falta el usuario SSH")
	}
	if r.KnownHosts == "" {
		r.KnownHosts = filepath.Join(home, ".ssh", "known_hosts")
	} else {
		r.KnownHosts = expandPath(r.KnownHosts, home, r.Host, r.User)
	}
	r.keys = keyFiles(cfg, entry, home, r.Host, r.User)
	return r, nil
}

// LocalAddr es la dirección local del túnel (127.0.0.1:puerto).
func (t *Tunnel) LocalAddr() *net.TCPAddr { return t.ln.Addr().(*net.TCPAddr) }

// Server es el servidor SSH (usuario@host:puerto).
func (t *Tunnel) Server() string { return t.server }

// Remote es a dónde lleva el túnel, visto desde el servidor SSH.
func (t *Tunnel) Remote() string { return t.remote }

// Alive indica si el túnel sigue abierto (no se cerró con Close). Puede
// estar sin conexión con el servidor SSH: se reconecta al usarlo.
func (t *Tunnel) Alive() bool {
	select {
	case <-t.done:
		return false
	default:
		return true
	}
}

// Connected indica si ahora mismo hay conexión con el servidor SSH.
func (t *Tunnel) Connected() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.client != nil
}

// Reconnects cuenta las veces que el túnel volvió a conectar.
func (t *Tunnel) Reconnects() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.redial
}

// Done se cierra cuando el túnel se cierra con Close.
func (t *Tunnel) Done() <-chan struct{} { return t.done }

// Err es el último problema con el servidor SSH: por qué se perdió la
// conexión o por qué no se pudo volver a conectar (nil si está bien).
func (t *Tunnel) Err() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.err
}

// Check dice si el túnel funciona: pregunta al servidor SSH si sigue ahí y,
// si no contesta, vuelve a conectar.
func (t *Tunnel) Check() error {
	c, err := t.conn()
	if err != nil {
		return err
	}
	if err := t.ping(c); err != nil {
		t.lost(c, driver.Errorf(driver.ErrUnreachable, "el servidor SSH dejó de responder: %v", err))
		_, err = t.conn()
		return err
	}
	return nil
}

// ping manda un keepalive y espera la respuesta (a lo más el tiempo de
// conexión).
func (t *Tunnel) ping(c *ssh.Client) error {
	wait := t.r.Timeout
	if wait <= 0 {
		wait = driver.DefaultTimeout
	}
	res := make(chan error, 1)
	go func() {
		_, _, err := c.SendRequest("keepalive@openssh.com", true, nil)
		res <- err
	}()
	select {
	case err := <-res:
		return err
	case <-time.After(wait):
		return errors.New("sin respuesta")
	case <-t.done:
		return driver.ErrClosed
	}
}

// Close cierra el puerto local, las conexiones que pasan por él y la
// conexión SSH. Llamarlo más de una vez no es error.
func (t *Tunnel) Close() error {
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		t.wg.Wait()
		return nil
	}
	t.closed = true
	conns, c := t.conns, t.client
	t.conns, t.client = nil, nil
	t.mu.Unlock()
	close(t.done)
	_ = t.ln.Close()
	for x := range conns {
		_ = x.Close()
	}
	if c != nil {
		_ = c.Close()
	}
	t.wg.Wait()
	return nil
}

// track registra una conexión para cerrarla con el túnel; false si el túnel
// ya se cerró.
func (t *Tunnel) track(c net.Conn) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return false
	}
	t.conns[c] = struct{}{}
	return true
}

func (t *Tunnel) untrack(c net.Conn) {
	t.mu.Lock()
	if t.conns != nil {
		delete(t.conns, c)
	}
	t.mu.Unlock()
	_ = c.Close()
}

// accept atiende el puerto local: cada conexión abre un canal hacia la base
// a través del servidor SSH.
func (t *Tunnel) accept() {
	defer t.wg.Done()
	for {
		local, err := t.ln.Accept()
		if err != nil {
			if t.Alive() {
				slog.Debug("se cerró el puerto local del túnel", "err", err)
				go func() { _ = t.Close() }()
			}
			return
		}
		t.wg.Add(1)
		go t.forward(local)
	}
}

func (t *Tunnel) forward(local net.Conn) {
	defer t.wg.Done()
	if !t.track(local) {
		_ = local.Close()
		return
	}
	defer t.untrack(local)
	remote, err := t.openRemote()
	if err != nil {
		slog.Debug("el túnel no pudo llegar a la base", "destino", t.remote, "err", err)
		return
	}
	if !t.track(remote) {
		_ = remote.Close()
		return
	}
	defer t.untrack(remote)
	var wg sync.WaitGroup
	wg.Add(2)
	pipe := func(dst, src net.Conn) {
		defer wg.Done()
		_, _ = io.Copy(dst, src)
		// Al terminar un sentido se cierran los dos: así el otro no queda
		// esperando para siempre.
		_ = dst.Close()
		_ = src.Close()
	}
	go pipe(remote, local)
	go pipe(local, remote)
	wg.Wait()
}

// openRemote abre un canal hacia la base. Si la conexión SSH resulta estar
// muerta (aún no se había notado), la suelta y prueba una vez más con una
// nueva.
func (t *Tunnel) openRemote() (net.Conn, error) {
	for attempt := 0; ; attempt++ {
		c, err := t.conn()
		if err != nil {
			return nil, err
		}
		remote, err := c.Dial(t.network, t.remote)
		if err == nil {
			return remote, nil
		}
		if _, refused := errors.AsType[*ssh.OpenChannelError](err); refused || attempt > 0 {
			return nil, err // el servidor respondió: la base no está
		}
		t.lost(c, driver.Errorf(driver.ErrUnreachable, "se perdió la conexión con el servidor SSH: %v", err))
	}
}

// keepalive pregunta al servidor cada tanto si sigue ahí; si no contesta a
// tiempo, suelta la conexión (la siguiente conexión local vuelve a conectar).
func (t *Tunnel) keepalive(c *ssh.Client, every time.Duration, stop <-chan struct{}) {
	defer t.wg.Done()
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-stop:
			return
		case <-tick.C:
		}
		res := make(chan error, 1)
		go func() {
			_, _, err := c.SendRequest("keepalive@openssh.com", true, nil)
			res <- err
		}()
		select {
		case <-stop:
			return
		case err := <-res:
			if err != nil {
				t.lost(c, driver.Errorf(driver.ErrUnreachable, "el servidor SSH dejó de responder: %v", err))
				return
			}
		case <-time.After(every):
			t.lost(c, driver.Errorf(driver.ErrUnreachable, "el servidor SSH dejó de responder"))
			return
		}
	}
}

// Remote describe a dónde lleva una configuración de base a través del
// túnel: la red ("tcp" o "unix") y la dirección.
func Remote(host string, port int) (network, addr string) {
	if strings.HasPrefix(host, "/") {
		return "unix", host
	}
	if host == "" {
		host = "127.0.0.1"
	}
	return "tcp", net.JoinHostPort(host, strconv.Itoa(port))
}
