// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package session_test

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Abdiel130/sqlark/internal/config"
	"github.com/Abdiel130/sqlark/internal/driver"
	"github.com/Abdiel130/sqlark/internal/session"
	"github.com/Abdiel130/sqlark/internal/tunnel"
	"github.com/Abdiel130/sqlark/internal/tunnel/tunneltest"
)

// red es un motor de prueba que de verdad conecta por TCP: abre cfg.Address()
// y verifica con un eco. Recuerda la última configuración con que se abrió.
type red struct {
	mu   sync.Mutex
	last driver.ConnConfig
}

func (*red) Info() driver.Info {
	return driver.Info{Name: "redfalsa", Version: "9.9.9", DisplayName: "Red falsa", Schemes: []string{"redfalsa"},
		DefaultPort: 3306, Status: driver.StatusStable, Capabilities: []driver.Capability{driver.CapDatabases}}
}

func (r *red) Open(ctx context.Context, cfg driver.ConnConfig) (driver.Conn, error) {
	r.mu.Lock()
	r.last = cfg.Clone()
	r.mu.Unlock()
	var d net.Dialer
	c, err := d.DialContext(ctx, "tcp", cfg.Address())
	if err != nil {
		return nil, driver.Wrap(driver.ErrUnreachable, err)
	}
	rc := &redConn{c: c, rd: bufio.NewReader(c)}
	if err := rc.Ping(ctx); err != nil {
		_ = c.Close()
		return nil, err
	}
	if cfg.Password != "buena" {
		_ = c.Close()
		return nil, driver.Errorf(driver.ErrAuth, "acceso denegado")
	}
	return rc, nil
}

func (r *red) lastConfig() driver.ConnConfig {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.last
}

type redConn struct {
	mu sync.Mutex
	c  net.Conn
	rd *bufio.Reader
}

func (c *redConn) Ping(context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	_ = c.c.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err := io.WriteString(c.c, "ping\n"); err != nil {
		return driver.Wrap(driver.ErrUnreachable, err)
	}
	if l, err := c.rd.ReadString('\n'); err != nil || l != "ping\n" {
		return driver.Errorf(driver.ErrUnreachable, "sin eco: %v", err)
	}
	return nil
}
func (c *redConn) Server(context.Context) (driver.ServerInfo, error) {
	return driver.ServerInfo{Flavor: "redfalsa", Version: "1"}, nil
}
func (c *redConn) Dialect() driver.Dialect { return nil }
func (c *redConn) Close() error            { return c.c.Close() }
func (c *redConn) Databases(context.Context) ([]string, error) {
	return []string{"ventas"}, nil
}

var motorRed = &red{}

func init() { driver.Register(motorRed) }

func tctx(t *testing.T) context.Context {
	t.Helper()
	c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	return c
}

// prodSSH arma un servidor SSH de confianza, una base (eco) detrás y la
// conexión guardada que llega a ella por el túnel.
func prodSSH(t *testing.T, opts ...func(*tunneltest.Server)) (*tunneltest.Server, config.Connection, string) {
	t.Helper()
	home := tunneltest.Isolate(t)
	s := tunneltest.Start(t, opts...)
	s.Trust(t, home)
	echo := tunneltest.Echo(t, "tcp", "127.0.0.1:0")
	host, port, _ := net.SplitHostPort(echo)
	var p int
	for _, ch := range port {
		p = p*10 + int(ch-'0')
	}
	t.Setenv("PROD_DB_PW", "buena")
	t.Setenv("PROD_SSH_PW", "ssh-secreta")
	c := config.Connection{
		Name: "prod", Driver: "redfalsa", Host: host, Port: p, User: "app", PasswordEnv: "PROD_DB_PW",
		SSH: &config.SSHTunnel{Host: "127.0.0.1", Port: s.Port(), User: "deploy", PasswordEnv: "PROD_SSH_PW"},
	}
	return s, c, echo
}

func withPassword(pw string) func(*tunneltest.Server) {
	return func(s *tunneltest.Server) { s.Password = pw }
}

func TestSSH_AbreLaBasePorElTunel(t *testing.T) {
	_, c, echo := prodSSH(t, withPassword("ssh-secreta"))
	tg, err := session.FromSaved(c)
	if err != nil {
		t.Fatal(err)
	}
	if tg.SSH == nil || tg.SSH.Host != "127.0.0.1" {
		t.Fatalf("el destino debe traer el túnel: %+v", tg.SSH)
	}
	conn, err := session.Open(tctx(t), tg, session.Options{})
	if err != nil {
		t.Fatal(err)
	}
	tun, ok := session.TunnelOf(conn)
	if !ok {
		t.Fatal("la conexión debe ir por un túnel")
	}
	last := motorRed.lastConfig()
	if last.Host != "127.0.0.1" || last.Port != tun.LocalAddr().Port {
		t.Fatalf("el adaptador debe conectar al puerto local: %s:%d", last.Host, last.Port)
	}
	if tun.Remote() != echo {
		t.Fatalf("el túnel debe llevar a la base %s, lleva a %s", echo, tun.Remote())
	}
	if tg.Config.Port == last.Port {
		t.Fatal("no se debe cambiar la configuración guardada del destino")
	}
	// Las capacidades del adaptador se ven a través del túnel.
	dbs, err := driver.ListDatabases(tctx(t), conn, "redfalsa")
	if err != nil || len(dbs) != 1 {
		t.Fatalf("ListDatabases por el túnel: %v %v", dbs, err)
	}
	if err := conn.Ping(tctx(t)); err != nil {
		t.Fatal(err)
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	if tun.Alive() {
		t.Fatal("cerrar la conexión debe cerrar el túnel")
	}
}

func TestSSH_ConLlaveSinContrasena(t *testing.T) {
	s, c, _ := prodSSH(t)
	home, _ := os.UserHomeDir()
	s.AddKey(tunneltest.UserKey(t, home+"/.ssh/id_ed25519", ""))
	c.SSH.PasswordEnv = ""
	tg, _ := session.FromSaved(c)
	conn, err := session.Open(tctx(t), tg, session.Options{})
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()
}

func TestSSH_ErrorDeLaBaseNoEsDelTunel(t *testing.T) {
	_, c, _ := prodSSH(t, withPassword("ssh-secreta"))
	t.Setenv("PROD_DB_PW", "mala")
	tg, _ := session.FromSaved(c)
	_, err := session.Open(tctx(t), tg, session.Options{})
	if !errors.Is(err, driver.ErrAuth) || session.IsTunnelError(err) {
		t.Fatalf("debe ser error de la base: %v", err)
	}
	if session.NeedsSSHPassword(err) {
		t.Fatal("no debe pedir la contraseña SSH por un error de la base")
	}
	if h := tg.Hint(err); h != "revisa el usuario y la contraseña" {
		t.Fatalf("pista = %q", h)
	}
}

func TestSSH_PideLaContrasenaSSH(t *testing.T) {
	_, c, _ := prodSSH(t, withPassword("ssh-secreta"))
	c.SSH.PasswordEnv = "" // se pide al conectar
	tg, _ := session.FromSaved(c)

	// Sin forma de preguntar: el error dice que la pide.
	_, err := session.Open(tctx(t), tg, session.Options{})
	if !session.NeedsSSHPassword(err) || session.NeedsPassword(err) {
		t.Fatalf("debe pedir la contraseña SSH (no la de la base): %v", err)
	}
	if !strings.Contains(tg.Hint(err), "SSH") {
		t.Fatalf("pista: %q", tg.Hint(err))
	}

	// Con SSHPrompt: la pide una vez y conecta.
	asked := 0
	conn, err := session.Open(tctx(t), tg, session.Options{SSHPrompt: func(context.Context, *session.Target) (string, error) {
		asked++
		return "ssh-secreta", nil
	}})
	if err != nil || asked != 1 {
		t.Fatalf("debe preguntar una vez y conectar: %v (%d)", err, asked)
	}
	_ = conn.Close()

	// Una contraseña escrita y mala se vuelve a pedir; la de una variable no.
	tg2, _ := session.FromSaved(c)
	tg2.SetSSHPassword("mala")
	_, err = session.Open(tctx(t), tg2, session.Options{})
	if !session.WrongSSHPassword(err) || !session.NeedsSSHPassword(err) {
		t.Fatalf("contraseña escrita mala: %v", err)
	}
	c.SSH.PasswordEnv = "PROD_SSH_PW"
	t.Setenv("PROD_SSH_PW", "mala")
	tg3, _ := session.FromSaved(c)
	_, err = session.Open(tctx(t), tg3, session.Options{})
	if !errors.Is(err, driver.ErrAuth) || session.NeedsSSHPassword(err) || session.WrongSSHPassword(err) {
		t.Fatalf("contraseña de variable mala no se pide: %v", err)
	}
}

func TestSSH_ManagerRecuerdaLaContrasenaSSH(t *testing.T) {
	_, c, _ := prodSSH(t, withPassword("ssh-secreta"))
	c.SSH.PasswordEnv = ""
	m := session.NewManager(session.Options{})
	defer func() { _ = m.CloseAll() }()
	tg, _ := session.FromSaved(c)
	tg.SetSSHPassword("ssh-secreta")
	if _, err := m.Open(tctx(t), tg); err != nil {
		t.Fatal(err)
	}
	_ = m.Close("prod")
	// Otra vez, sin escribirla: la recuerda en memoria.
	tg, _ = session.FromSaved(c)
	s, err := m.Open(tctx(t), tg)
	if err != nil {
		t.Fatalf("debe recordar la contraseña SSH: %v", err)
	}
	if s.Tunnel == nil || !s.Tunnel.Alive() {
		t.Fatal("la sesión debe exponer su túnel vivo")
	}
	// Forget la olvida.
	_ = m.Forget("prod")
	tg, _ = session.FromSaved(c)
	if _, err := m.Open(tctx(t), tg); !session.NeedsSSHPassword(err) {
		t.Fatalf("tras Forget debe pedirla: %v", err)
	}
}

func TestSSH_SeRecuperaDeUnCorte(t *testing.T) {
	s, c, _ := prodSSH(t, withPassword("ssh-secreta"))
	m := session.NewManager(session.Options{})
	defer func() { _ = m.CloseAll() }()
	tg, _ := session.FromSaved(c)
	first, err := m.Open(tctx(t), tg)
	if err != nil {
		t.Fatal(err)
	}
	s.Drop() // corte de red
	deadline := time.Now().Add(5 * time.Second)
	for first.Tunnel.Connected() {
		if time.Now().After(deadline) {
			t.Fatal("el túnel no notó el corte")
		}
		time.Sleep(10 * time.Millisecond)
	}
	// La conexión de la base que pasaba por el túnel murió; la sesión se
	// vuelve a abrir y el túnel reconecta.
	again, err := m.Open(tctx(t), tg)
	if err != nil {
		t.Fatalf("debe recuperarse: %v", err)
	}
	if err := again.Conn.Ping(tctx(t)); err != nil {
		t.Fatal(err)
	}
	if again.Tunnel == nil || !again.Tunnel.Connected() {
		t.Fatal("con túnel conectado")
	}
}

func TestSSH_PingExplicaQueFallaElSSH(t *testing.T) {
	s, c, _ := prodSSH(t, withPassword("ssh-secreta"))
	tg, _ := session.FromSaved(c)
	conn, err := session.Open(tctx(t), tg, session.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	s.Stop() // el servidor SSH ya no vuelve
	if err := conn.Ping(tctx(t)); !session.IsTunnelError(err) || !errors.Is(err, driver.ErrUnreachable) {
		t.Fatalf("Ping debe decir que falla el SSH: %v", err)
	}
	_ = conn.Close()
	if err := conn.Ping(tctx(t)); !session.IsTunnelError(err) || !errors.Is(err, driver.ErrClosed) {
		t.Fatalf("Ping tras cerrar: %v", err)
	}
}

func TestSSH_ServidorDesconocido(t *testing.T) {
	home := tunneltest.Isolate(t)
	s := tunneltest.Start(t, withPassword("ssh-secreta"))
	_, c, _ := prodSSH(t, withPassword("x"))
	t.Setenv("HOME", home) // known_hosts vacío
	c.SSH.Port = s.Port()

	tg, _ := session.FromSaved(c)
	_, err := session.Open(tctx(t), tg, session.Options{})
	hk, ok := session.HostKey(err)
	if !ok || hk.Changed {
		t.Fatalf("debe avisar del servidor nuevo: %v", err)
	}
	if !strings.Contains(tg.Hint(err), "huella") {
		t.Fatalf("pista: %q", tg.Hint(err))
	}

	// Si el usuario no confía, no conecta.
	asked := 0
	_, err = session.Open(tctx(t), tg, session.Options{TrustHost: func(_ context.Context, _ *session.Target, h *tunnel.HostKeyError) (bool, error) {
		asked++
		if h.Fingerprint() == "" {
			t.Error("debe mostrar la huella")
		}
		return false, nil
	}})
	if _, ok := session.HostKey(err); !ok || asked != 1 {
		t.Fatalf("sin confianza no conecta: %v (%d)", err, asked)
	}
	if s.AuthCount() != 0 {
		t.Fatal("no debe autenticar en un servidor no confiable")
	}

	// Si confía, se guarda y conecta; la siguiente vez ya no pregunta.
	trust := func(context.Context, *session.Target, *tunnel.HostKeyError) (bool, error) { asked++; return true, nil }
	conn, err := session.Open(tctx(t), tg, session.Options{TrustHost: trust})
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()
	asked = 0
	conn, err = session.Open(tctx(t), tg, session.Options{TrustHost: trust})
	if err != nil || asked != 0 {
		t.Fatalf("ya es conocido: %v (%d)", err, asked)
	}
	_ = conn.Close()
}

func TestSSH_LaBaseNoEstaDetrasDelServidor(t *testing.T) {
	_, c, _ := prodSSH(t, withPassword("ssh-secreta"))
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	c.Port = l.Addr().(*net.TCPAddr).Port
	_ = l.Close()
	tg, _ := session.FromSaved(c)
	_, err := session.Open(tctx(t), tg, session.Options{})
	if !errors.Is(err, driver.ErrUnreachable) || !session.IsTunnelError(err) {
		t.Fatalf("base inalcanzable desde el SSH: %v", err)
	}
	if !strings.Contains(tg.Hint(err), "desde el servidor SSH") {
		t.Fatalf("pista: %q", tg.Hint(err))
	}
}

func TestSSH_SocketDeLaBase(t *testing.T) {
	_, c, _ := prodSSH(t, withPassword("ssh-secreta"))
	sock := t.TempDir() + "/db.sock"
	tunneltest.Echo(t, "unix", sock)
	c.Host, c.Port = "", 0
	c.Params = map[string]string{"socket": sock, "charset": "utf8mb4"}
	tg, _ := session.FromSaved(c)
	conn, err := session.Open(tctx(t), tg, session.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	last := motorRed.lastConfig()
	if last.Param("socket") != "" || last.Param("charset") != "utf8mb4" {
		t.Fatalf("el socket va por el túnel y el resto de parámetros se conserva: %v", last.Params)
	}
	if tun, _ := session.TunnelOf(conn); tun.Remote() != sock {
		t.Fatalf("debe llevar al socket: %s", tun.Remote())
	}
}

func TestSSH_ContrasenaSSHDeVariableFaltante(t *testing.T) {
	_, c, _ := prodSSH(t, withPassword("ssh-secreta"))
	c.SSH.PasswordEnv = "NO_EXISTE_SSH_PW"
	tg, _ := session.FromSaved(c)
	_, err := session.Open(tctx(t), tg, session.Options{})
	if !errors.Is(err, driver.ErrConfig) || !strings.Contains(err.Error(), "NO_EXISTE_SSH_PW") {
		t.Fatalf("variable faltante: %v", err)
	}
}

func TestParseSSH(t *testing.T) {
	cases := map[string]string{
		"bastion":                  "bastion",
		"deploy@bastion":           "deploy@bastion",
		"deploy@bastion:2222":      "deploy@bastion:2222",
		"ssh://deploy@10.0.0.1:22": "deploy@10.0.0.1:22",
		"deploy@[::1]:2222":        "deploy@[::1]:2222",
	}
	for in, want := range cases {
		c, err := session.ParseSSH(in)
		if err != nil || c.String() != want {
			t.Errorf("ParseSSH(%q) = %v, %v", in, c, err)
		}
	}
	for _, bad := range []string{"", "deploy@", "x:0", "x:99999"} {
		if _, err := session.ParseSSH(bad); !errors.Is(err, driver.ErrConfig) {
			t.Errorf("ParseSSH(%q) debe fallar: %v", bad, err)
		}
	}
}

func TestSSH_NoSirveParaArchivos(t *testing.T) {
	tg, err := session.FromArg(nil, "sqlite::memory:")
	if err != nil {
		t.Fatal(err)
	}
	if err := tg.UseSSH(&tunnel.Config{Host: "x"}); !errors.Is(err, driver.ErrConfig) {
		t.Fatalf("un archivo no va por túnel: %v", err)
	}
}
