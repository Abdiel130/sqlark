// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package tunnel

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"

	"github.com/Abdiel130/sqlark/internal/driver"
	"github.com/Abdiel130/sqlark/internal/tunnel/tunneltest"
)

func ctx(t *testing.T) context.Context {
	t.Helper()
	c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	return c
}

// roundTrip manda msg por el túnel y espera el eco.
func roundTrip(t *testing.T, tun *Tunnel, msg string) {
	t.Helper()
	c, err := net.DialTimeout("tcp", tun.LocalAddr().String(), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.WriteString(c, msg+"\n"); err != nil {
		t.Fatal(err)
	}
	got, err := bufio.NewReader(c).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	if got != msg+"\n" {
		t.Fatalf("eco = %q, se esperaba %q", got, msg)
	}
}

func pwConfig(s *tunneltest.Server, pw string) Config {
	return Config{Host: "127.0.0.1", Port: s.Port(), User: "deploy", Secret: pw, HasSecret: true}
}

func TestTunel_ReenviaHastaLaBase(t *testing.T) {
	home := tunneltest.Isolate(t)
	s := tunneltest.Start(t, func(s *tunneltest.Server) { s.Password = "secreta" })
	s.Trust(t, home)
	echo := tunneltest.Echo(t, "tcp", "127.0.0.1:0")
	network, addr := Remote(splitHost(t, echo))
	tun, err := Open(ctx(t), pwConfig(s, "secreta"), network, addr)
	if err != nil {
		t.Fatal(err)
	}
	defer tun.Close()
	if !tun.LocalAddr().IP.IsLoopback() {
		t.Fatalf("el puerto local debe escuchar solo en 127.0.0.1: %v", tun.LocalAddr())
	}
	if tun.Server() != "deploy@"+s.Addr() || tun.Remote() != echo {
		t.Fatalf("Server/Remote = %q %q", tun.Server(), tun.Remote())
	}
	// Varias conexiones a la vez (el pool de la base abre varias).
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() { roundTrip(t, tun, fmt.Sprintf("hola %d", i)) })
	}
	wg.Wait()
	// Un mensaje grande pasa completo.
	big := strings.Repeat("x", 1<<20)
	roundTrip(t, tun, big)
	if !tun.Alive() || tun.Err() != nil {
		t.Fatal("el túnel debe seguir vivo")
	}
}

func splitHost(t *testing.T, addr string) (string, int) {
	t.Helper()
	h, p, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}
	var port int
	_, _ = fmt.Sscan(p, &port)
	return h, port
}

func TestTunel_SocketUnix(t *testing.T) {
	home := tunneltest.Isolate(t)
	s := tunneltest.Start(t, func(s *tunneltest.Server) { s.Password = "x" })
	s.Trust(t, home)
	sock := filepath.Join(t.TempDir(), "db.sock")
	tunneltest.Echo(t, "unix", sock)
	network, addr := Remote(sock, 0)
	if network != "unix" {
		t.Fatalf("una ruta debe ir como socket unix, no %q", network)
	}
	tun, err := Open(ctx(t), pwConfig(s, "x"), network, addr)
	if err != nil {
		t.Fatal(err)
	}
	defer tun.Close()
	roundTrip(t, tun, "por socket")
}

func TestTunel_ServidorDesconocidoSePuedeConfiar(t *testing.T) {
	home := tunneltest.Isolate(t)
	s := tunneltest.Start(t, func(s *tunneltest.Server) { s.Password = "x" })
	echo := tunneltest.Echo(t, "tcp", "127.0.0.1:0")
	_, err := Open(ctx(t), pwConfig(s, "x"), "tcp", echo)
	hk, ok := HostKey(err)
	if !ok {
		t.Fatalf("se esperaba HostKeyError, llegó %v", err)
	}
	if hk.Changed {
		t.Fatalf("servidor nuevo: Changed=%v err=%v", hk.Changed, err)
	}
	if hk.Fingerprint() != ssh.FingerprintSHA256(s.Signers[0].PublicKey()) || hk.KeyType() != ssh.KeyAlgoED25519 {
		t.Fatalf("huella %s %s", hk.KeyType(), hk.Fingerprint())
	}
	if !strings.Contains(err.Error(), "no es conocido") || !strings.Contains(err.Error(), "SHA256:") {
		t.Fatalf("mensaje: %v", err)
	}
	if s.AuthCount() != 0 {
		t.Fatal("no se debe autenticar (ni mandar la contraseña) a un servidor desconocido")
	}
	if err := hk.Trust(); err != nil {
		t.Fatal(err)
	}
	kh := filepath.Join(home, ".ssh", "known_hosts")
	st, err := os.Stat(kh)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("known_hosts con permisos %v", st.Mode().Perm())
	}
	tun, err := Open(ctx(t), pwConfig(s, "x"), "tcp", echo)
	if err != nil {
		t.Fatalf("tras confiar debe conectar: %v", err)
	}
	tun.Close()
}

func TestTunel_LlaveCambiadaNoConecta(t *testing.T) {
	home := tunneltest.Isolate(t)
	s := tunneltest.Start(t, func(s *tunneltest.Server) { s.Password = "x" })
	// known_hosts tiene otra llave del mismo tipo para ese servidor.
	other := tunneltest.NewHostSigner(t)
	if err := AddKnownHost(filepath.Join(home, ".ssh", "known_hosts"), s.Addr(), other.PublicKey()); err != nil {
		t.Fatal(err)
	}
	_, err := Open(ctx(t), pwConfig(s, "x"), "tcp", "127.0.0.1:1")
	hk, ok := HostKey(err)
	if !ok || !hk.Changed {
		t.Fatalf("se esperaba llave cambiada, llegó %v", err)
	}
	if !strings.Contains(err.Error(), "cambió") {
		t.Fatalf("mensaje: %v", err)
	}
	if hk.Trust() == nil {
		t.Fatal("no se debe poder confiar en una llave cambiada desde sqlark")
	}
	if s.AuthCount() != 0 {
		t.Fatal("no se debe autenticar en un servidor con llave cambiada")
	}
}

func TestTunel_VariasLlavesDelServidor(t *testing.T) {
	// El servidor tiene llave RSA y ed25519; known_hosts solo conoce la RSA.
	// Debe pedir la RSA y no creer que la llave cambió.
	home := tunneltest.Isolate(t)
	rsaKey := tunneltest.RSASigner(t)
	s := tunneltest.Start(t, func(s *tunneltest.Server) {
		s.Password = "x"
		s.Signers = append(s.Signers, rsaKey)
	})
	if err := AddKnownHost(filepath.Join(home, ".ssh", "known_hosts"), s.Addr(), rsaKey.PublicKey()); err != nil {
		t.Fatal(err)
	}
	echo := tunneltest.Echo(t, "tcp", "127.0.0.1:0")
	tun, err := Open(ctx(t), pwConfig(s, "x"), "tcp", echo)
	if err != nil {
		t.Fatal(err)
	}
	tun.Close()
}

func TestTunel_Contrasena(t *testing.T) {
	home := tunneltest.Isolate(t)
	s := tunneltest.Start(t, func(s *tunneltest.Server) { s.Password = "correcta" })
	s.Trust(t, home)
	echo := tunneltest.Echo(t, "tcp", "127.0.0.1:0")

	cfg := pwConfig(s, "")
	cfg.HasSecret = false
	_, err := Open(ctx(t), cfg, "tcp", echo)
	te, ok := errors.AsType[*Error](err)
	if !ok || !te.NeedsSecret || te.WrongSecret || !errors.Is(err, driver.ErrAuth) {
		t.Fatalf("sin contraseña debe pedirla: %#v %v", te, err)
	}

	_, err = Open(ctx(t), pwConfig(s, "mala"), "tcp", echo)
	te, ok = errors.AsType[*Error](err)
	if !ok || te.NeedsSecret || !te.WrongSecret || !errors.Is(err, driver.ErrAuth) {
		t.Fatalf("contraseña mala: %#v %v", te, err)
	}
	if strings.Contains(err.Error(), "mala") {
		t.Fatal("el error no debe mostrar la contraseña")
	}

	tun, err := Open(ctx(t), pwConfig(s, "correcta"), "tcp", echo)
	if err != nil {
		t.Fatal(err)
	}
	roundTrip(t, tun, "ok")
	tun.Close()
}

func TestTunel_LlavePrivada(t *testing.T) {
	home := tunneltest.Isolate(t)
	key := filepath.Join(home, "llaves", "prod")
	pub := tunneltest.UserKey(t, key, "")
	s := tunneltest.Start(t, func(s *tunneltest.Server) { s.Keys = []ssh.PublicKey{pub} })
	s.Trust(t, home)
	echo := tunneltest.Echo(t, "tcp", "127.0.0.1:0")
	tun, err := Open(ctx(t), Config{Host: "127.0.0.1", Port: s.Port(), User: "deploy", KeyFile: "~/llaves/prod"}, "tcp", echo)
	if err != nil {
		t.Fatal(err)
	}
	roundTrip(t, tun, "con llave")
	tun.Close()

	// Sin indicarla, se usa ~/.ssh/id_ed25519.
	def := filepath.Join(home, ".ssh", "id_ed25519")
	s.AddKey(tunneltest.UserKey(t, def, ""))
	tun, err = Open(ctx(t), Config{Host: "127.0.0.1", Port: s.Port(), User: "deploy"}, "tcp", echo)
	if err != nil {
		t.Fatalf("llave por omisión: %v", err)
	}
	tun.Close()

	// Una llave indicada que no existe es error de configuración.
	_, err = Open(ctx(t), Config{Host: "127.0.0.1", Port: s.Port(), User: "deploy", KeyFile: "~/no-existe"}, "tcp", echo)
	if !errors.Is(err, driver.ErrConfig) || !strings.Contains(err.Error(), "no-existe") {
		t.Fatalf("llave faltante: %v", err)
	}
}

func TestTunel_LlaveCifrada(t *testing.T) {
	home := tunneltest.Isolate(t)
	key := filepath.Join(home, ".ssh", "prod_cifrada")
	pub := tunneltest.UserKey(t, key, "frase larga")
	s := tunneltest.Start(t, func(s *tunneltest.Server) { s.Keys = []ssh.PublicKey{pub} })
	s.Trust(t, home)
	echo := tunneltest.Echo(t, "tcp", "127.0.0.1:0")
	cfg := Config{Host: "127.0.0.1", Port: s.Port(), User: "deploy", KeyFile: key}

	_, err := Open(ctx(t), cfg, "tcp", echo)
	te, ok := errors.AsType[*Error](err)
	if !ok || !te.NeedsSecret || !strings.Contains(err.Error(), "cifrada") {
		t.Fatalf("sin frase debe pedirla: %v", err)
	}

	cfg.Secret, cfg.HasSecret = "otra", true
	_, err = Open(ctx(t), cfg, "tcp", echo)
	te, ok = errors.AsType[*Error](err)
	if !ok || !te.WrongSecret || !errors.Is(err, driver.ErrAuth) {
		t.Fatalf("frase mala: %v", err)
	}

	cfg.Secret = "frase larga"
	tun, err := Open(ctx(t), cfg, "tcp", echo)
	if err != nil {
		t.Fatal(err)
	}
	tun.Close()
}

func TestTunel_SinCredenciales(t *testing.T) {
	home := tunneltest.Isolate(t)
	s := tunneltest.Start(t, func(s *tunneltest.Server) {
		s.Keys = []ssh.PublicKey{tunneltest.UserKey(t, filepath.Join(t.TempDir(), "k"), "")}
	})
	s.Trust(t, home)
	_, err := Open(ctx(t), Config{Host: "127.0.0.1", Port: s.Port(), User: "deploy"}, "tcp", "127.0.0.1:1")
	te, ok := errors.AsType[*Error](err)
	if !ok || te.NeedsSecret || !errors.Is(err, driver.ErrAuth) || !strings.Contains(err.Error(), "llave") {
		t.Fatalf("sin llaves ni contraseña: %v", err)
	}
}

func TestTunel_Agente(t *testing.T) {
	home := tunneltest.Isolate(t)
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	keyring := agent.NewKeyring()
	if err := keyring.Add(agent.AddedKey{PrivateKey: priv}); err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(t.TempDir(), "agent.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { _ = agent.ServeAgent(keyring, c) }()
		}
	}()
	t.Setenv("SSH_AUTH_SOCK", sock)
	signers, _ := keyring.Signers()
	s := tunneltest.Start(t, func(s *tunneltest.Server) { s.Keys = []ssh.PublicKey{signers[0].PublicKey()} })
	s.Trust(t, home)
	echo := tunneltest.Echo(t, "tcp", "127.0.0.1:0")
	cfg := Config{Host: "127.0.0.1", Port: s.Port(), User: "deploy"}
	tun, err := Open(ctx(t), cfg, "tcp", echo)
	if err != nil {
		t.Fatal(err)
	}
	roundTrip(t, tun, "agente")
	tun.Close()

	cfg.NoAgent = true
	if _, err := Open(ctx(t), cfg, "tcp", echo); !errors.Is(err, driver.ErrAuth) {
		t.Fatalf("sin agente no debe entrar: %v", err)
	}
}

func TestTunel_AliasDelArchivoSSH(t *testing.T) {
	home := tunneltest.Isolate(t)
	key := filepath.Join(home, ".ssh", "prod_key")
	pub := tunneltest.UserKey(t, key, "")
	s := tunneltest.Start(t, func(s *tunneltest.Server) { s.Keys = []ssh.PublicKey{pub} })
	s.Trust(t, home)
	conf := fmt.Sprintf(`# servidores
Host prod
    HostName 127.0.0.1
    Port %d
    User deploy
    IdentityFile ~/.ssh/prod_key

Host *
    User otro
    IdentityFile ~/.ssh/no-existe
`, s.Port())
	if err := os.WriteFile(filepath.Join(home, ".ssh", "config"), []byte(conf), 0o600); err != nil {
		t.Fatal(err)
	}
	echo := tunneltest.Echo(t, "tcp", "127.0.0.1:0")
	tun, err := Open(ctx(t), Config{Host: "prod"}, "tcp", echo)
	if err != nil {
		t.Fatal(err)
	}
	if tun.Server() != "deploy@"+s.Addr() {
		t.Fatalf("el alias debe resolverse: %s", tun.Server())
	}
	tun.Close()
}

func TestTunel_ServidorNoLlegaALaBase(t *testing.T) {
	home := tunneltest.Isolate(t)
	s := tunneltest.Start(t, func(s *tunneltest.Server) { s.Password = "x" })
	s.Trust(t, home)
	// Un puerto cerrado.
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	closed := l.Addr().String()
	_ = l.Close()
	_, err := Open(ctx(t), pwConfig(s, "x"), "tcp", closed)
	te, ok := errors.AsType[*Error](err)
	if !ok || !te.Remote || !errors.Is(err, driver.ErrUnreachable) || !strings.Contains(err.Error(), closed) {
		t.Fatalf("base inalcanzable: %v", err)
	}
}

func TestTunel_ReenvioProhibido(t *testing.T) {
	home := tunneltest.Isolate(t)
	s := tunneltest.Start(t, func(s *tunneltest.Server) { s.Password = "x"; s.NoForward = true })
	s.Trust(t, home)
	_, err := Open(ctx(t), pwConfig(s, "x"), "tcp", tunneltest.Echo(t, "tcp", "127.0.0.1:0"))
	if !errors.Is(err, driver.ErrUnreachable) || !strings.Contains(err.Error(), "AllowTcpForwarding") {
		t.Fatalf("reenvío prohibido: %v", err)
	}
}

func TestTunel_ServidorSSHInalcanzable(t *testing.T) {
	tunneltest.Isolate(t)
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	port := l.Addr().(*net.TCPAddr).Port
	_ = l.Close()
	_, err := Open(ctx(t), Config{Host: "127.0.0.1", Port: port, User: "x"}, "tcp", "127.0.0.1:1")
	if !errors.Is(err, driver.ErrUnreachable) {
		t.Fatalf("servidor SSH apagado: %v", err)
	}
	if te, ok := errors.AsType[*Error](err); !ok || te.Remote {
		t.Fatalf("debe ser un error del servidor SSH, no de la base: %#v", te)
	}
}

func TestTunel_ServidorMudoVenceElTiempo(t *testing.T) {
	tunneltest.Isolate(t)
	// Acepta TCP pero nunca habla SSH.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			defer c.Close()
		}
	}()
	start := time.Now()
	_, err = Open(ctx(t), Config{Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port, User: "x", Timeout: 300 * time.Millisecond}, "tcp", "127.0.0.1:1")
	if !errors.Is(err, driver.ErrTimeout) {
		t.Fatalf("servidor mudo: %v", err)
	}
	if time.Since(start) > 3*time.Second {
		t.Fatal("tardó demasiado en rendirse")
	}

	// Cancelar corta también la espera.
	c, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(100 * time.Millisecond); cancel() }()
	_, err = Open(c, Config{Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port, User: "x"}, "tcp", "127.0.0.1:1")
	if !errors.Is(err, driver.ErrCanceled) {
		t.Fatalf("cancelado: %v", err)
	}
}

// waitFor espera hasta que cond se cumpla.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("no pasó: " + what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestTunel_SeReconectaTrasUnCorte(t *testing.T) {
	home := tunneltest.Isolate(t)
	s := tunneltest.Start(t, func(s *tunneltest.Server) { s.Password = "x" })
	s.Trust(t, home)
	tun, err := Open(ctx(t), pwConfig(s, "x"), "tcp", tunneltest.Echo(t, "tcp", "127.0.0.1:0"))
	if err != nil {
		t.Fatal(err)
	}
	defer tun.Close()
	port := tun.LocalAddr().Port
	// Una conexión ya establecida (como las del pool de la base).
	c, err := net.Dial("tcp", tun.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	rd := bufio.NewReader(c)
	_, _ = io.WriteString(c, "hola\n")
	if l, err := rd.ReadString('\n'); err != nil || l != "hola\n" {
		t.Fatalf("eco antes del corte: %q %v", l, err)
	}

	s.Drop() // corte de red
	waitFor(t, "notar el corte", func() bool { return !tun.Connected() })
	if !tun.Alive() || !errors.Is(tun.Err(), driver.ErrUnreachable) {
		t.Fatalf("sigue abierto, sin conexión: Alive=%v Err=%v", tun.Alive(), tun.Err())
	}
	// La conexión que pasaba se corta…
	_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := rd.ReadByte(); err == nil {
		t.Fatal("la conexión local debía cerrarse")
	}
	// …y la siguiente vuelve a conectar por el mismo puerto local.
	roundTrip(t, tun, "de vuelta")
	if tun.LocalAddr().Port != port || tun.Reconnects() != 1 || !tun.Connected() || tun.Err() != nil {
		t.Fatalf("reconexión: puerto %d→%d, %d reconexiones, err %v", port, tun.LocalAddr().Port, tun.Reconnects(), tun.Err())
	}
	if s.AuthCount() != 2 {
		t.Fatalf("debe autenticarse de nuevo: %d", s.AuthCount())
	}
	if err := tun.Check(); err != nil {
		t.Fatal(err)
	}
}

func TestTunel_VariasConexionesTrasElCorteReconectanUnaVez(t *testing.T) {
	home := tunneltest.Isolate(t)
	s := tunneltest.Start(t, func(s *tunneltest.Server) { s.Password = "x" })
	s.Trust(t, home)
	tun, err := Open(ctx(t), pwConfig(s, "x"), "tcp", tunneltest.Echo(t, "tcp", "127.0.0.1:0"))
	if err != nil {
		t.Fatal(err)
	}
	defer tun.Close()
	s.Drop()
	waitFor(t, "notar el corte", func() bool { return !tun.Connected() })
	var wg sync.WaitGroup
	for i := range 10 {
		wg.Go(func() { roundTrip(t, tun, fmt.Sprintf("n%d", i)) })
	}
	wg.Wait()
	if tun.Reconnects() != 1 || s.AuthCount() != 2 {
		t.Fatalf("una sola reconexión: %d (auths %d)", tun.Reconnects(), s.AuthCount())
	}
}

func TestTunel_ReconexionVerificaLaLlave(t *testing.T) {
	home := tunneltest.Isolate(t)
	s := tunneltest.Start(t, func(s *tunneltest.Server) { s.Password = "x" })
	s.Trust(t, home)
	tun, err := Open(ctx(t), pwConfig(s, "x"), "tcp", tunneltest.Echo(t, "tcp", "127.0.0.1:0"))
	if err != nil {
		t.Fatal(err)
	}
	defer tun.Close()
	s.SetHostKey(tunneltest.NewHostSigner(t)) // otro servidor en la misma dirección
	s.Drop()
	waitFor(t, "notar el corte", func() bool { return !tun.Connected() })
	c, err := net.Dial("tcp", tun.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, err := c.Read(make([]byte, 1)); err == nil {
		t.Fatal("no debe pasar nada por un servidor con otra llave")
	}
	hk, ok := HostKey(tun.Check())
	if !ok || !hk.Changed {
		t.Fatalf("debe detectar la llave cambiada: %v", tun.Err())
	}
	if s.AuthCount() != 1 {
		t.Fatal("no se autentica en el servidor con otra llave")
	}
}

func TestTunel_SeCaeElServidor(t *testing.T) {
	home := tunneltest.Isolate(t)
	s := tunneltest.Start(t, func(s *tunneltest.Server) { s.Password = "x" })
	s.Trust(t, home)
	cfg := pwConfig(s, "x")
	cfg.Timeout = time.Second
	tun, err := Open(ctx(t), cfg, "tcp", tunneltest.Echo(t, "tcp", "127.0.0.1:0"))
	if err != nil {
		t.Fatal(err)
	}
	defer tun.Close()
	s.Stop()
	waitFor(t, "notar la caída", func() bool { return !tun.Connected() })
	// Sin servidor, cada conexión local se cierra enseguida y Check lo explica.
	c, err := net.Dial("tcp", tun.LocalAddr().String())
	if err == nil {
		_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
		if _, err := c.Read(make([]byte, 1)); err == nil {
			t.Fatal("la conexión local debía cerrarse")
		}
		c.Close()
	}
	if err := tun.Check(); !errors.Is(err, driver.ErrUnreachable) {
		t.Fatalf("Check sin servidor: %v", err)
	}
	if !errors.Is(tun.Err(), driver.ErrUnreachable) {
		t.Fatalf("Err: %v", tun.Err())
	}
}

func TestTunel_KeepaliveDetectaServidorColgado(t *testing.T) {
	home := tunneltest.Isolate(t)
	s := tunneltest.Start(t, func(s *tunneltest.Server) { s.Password = "x"; s.Silent = true })
	s.Trust(t, home)
	cfg := pwConfig(s, "x")
	cfg.Keepalive = 100 * time.Millisecond
	tun, err := Open(ctx(t), cfg, "tcp", tunneltest.Echo(t, "tcp", "127.0.0.1:0"))
	if err != nil {
		t.Fatal(err)
	}
	defer tun.Close()
	waitFor(t, "detectar el servidor colgado", func() bool { return !tun.Connected() })
	if err := tun.Err(); err == nil || !strings.Contains(err.Error(), "dejó de responder") {
		t.Fatalf("causa: %v", err)
	}
}

func TestTunel_CerrarCortaTodo(t *testing.T) {
	home := tunneltest.Isolate(t)
	s := tunneltest.Start(t, func(s *tunneltest.Server) { s.Password = "x" })
	s.Trust(t, home)
	tun, err := Open(ctx(t), pwConfig(s, "x"), "tcp", tunneltest.Echo(t, "tcp", "127.0.0.1:0"))
	if err != nil {
		t.Fatal(err)
	}
	c, err := net.Dial("tcp", tun.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	roundTrip(t, tun, "antes")
	done := make(chan struct{})
	go func() { _ = tun.Close(); _ = tun.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Close se quedó esperando con una conexión abierta")
	}
	if tun.Alive() || tun.Connected() || tun.Err() != nil {
		t.Fatalf("cerrado a propósito: Alive=%v Err=%v", tun.Alive(), tun.Err())
	}
	if err := tun.Check(); !errors.Is(err, driver.ErrClosed) {
		t.Fatalf("Check tras cerrar: %v", err)
	}
	if c2, err := net.DialTimeout("tcp", tun.LocalAddr().String(), time.Second); err == nil {
		c2.Close()
		t.Fatal("el puerto local debía cerrarse")
	}
	_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := c.Read(make([]byte, 1)); err == nil {
		t.Fatal("la conexión local debía cerrarse")
	}
}

func TestConfig_NoMuestraElSecreto(t *testing.T) {
	c := Config{Host: "bastion", Port: 2222, User: "deploy", Secret: "s3cr3t0", HasSecret: true}
	var b strings.Builder
	slog.New(slog.NewTextHandler(&b, nil)).Info("x", "cfg", c)
	for _, s := range []string{c.String(), fmt.Sprintf("%v %+v %#v", c, c, c), b.String()} {
		if strings.Contains(s, "s3cr3t0") {
			t.Fatalf("se ve el secreto: %s", s)
		}
	}
	if c.String() != "deploy@bastion:2222" {
		t.Fatalf("String = %q", c.String())
	}
}

func TestResolve_ValoresPorOmision(t *testing.T) {
	home := tunneltest.Isolate(t)
	r, err := resolve(Config{Host: "bastion"})
	if err != nil {
		t.Fatal(err)
	}
	if r.Port != 22 || r.User != "probador" || r.KnownHosts != filepath.Join(home, ".ssh", "known_hosts") {
		t.Fatalf("por omisión: %+v", r)
	}
	if len(r.keys) != 3 || r.keys[0].path != filepath.Join(home, ".ssh", "id_ed25519") || r.keys[0].required {
		t.Fatalf("llaves por omisión: %+v", r.keys)
	}
	if _, err := resolve(Config{}); !errors.Is(err, driver.ErrConfig) {
		t.Fatal("sin servidor debe ser error de configuración")
	}
	if _, err := resolve(Config{Host: "x", Port: 70000}); !errors.Is(err, driver.ErrConfig) {
		t.Fatal("puerto fuera de rango")
	}
	t.Setenv("USER", "")
	t.Setenv("LOGNAME", "")
	t.Setenv("USERNAME", "")
	if _, err := resolve(Config{Host: "x", ConfigFile: "-"}); !errors.Is(err, driver.ErrConfig) {
		t.Fatal("sin usuario debe ser error")
	}
}
