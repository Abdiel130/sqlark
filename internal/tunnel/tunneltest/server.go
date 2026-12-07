// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

// Package tunneltest arranca un servidor SSH de prueba en el mismo proceso:
// autentica con contraseña o llaves y reenvía puertos y sockets unix. Sirve
// para probar el túnel SSH de punta a punta sin un servidor real.
package tunneltest

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"encoding/pem"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// Server es un servidor SSH de prueba, en el mismo proceso: autentica con
// contraseña o llaves y reenvía canales direct-tcpip y de socket unix.
type Server struct {
	t  testing.TB
	ln net.Listener
	// Signers son las llaves del servidor (Start pone una ed25519).
	Signers []ssh.Signer
	// Password, si no es vacía, es la contraseña que acepta.
	Password string
	// Keys son las llaves de usuario que acepta.
	Keys []ssh.PublicKey
	// NoForward rechaza el reenvío de puertos.
	NoForward bool
	// Silent no responde los keepalive (simula un servidor colgado).
	Silent bool

	mu    sync.Mutex
	conns []net.Conn
	auths int // autenticaciones exitosas
}

// NewHostSigner crea una llave de servidor ed25519.
func NewHostSigner(t testing.TB) ssh.Signer {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	s, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// Start arranca el servidor; se apaga al terminar la prueba.
func Start(t testing.TB, opts ...func(*Server)) *Server {
	t.Helper()
	s := &Server{t: t, Signers: []ssh.Signer{NewHostSigner(t)}}
	for _, o := range opts {
		o(s)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s.ln = ln
	go s.serve()
	t.Cleanup(s.Stop)
	return s
}

// AddKey autoriza otra llave de usuario.
func (s *Server) AddKey(k ssh.PublicKey) {
	s.mu.Lock()
	s.Keys = append(s.Keys, k)
	s.mu.Unlock()
}

// AuthCount es cuántas veces alguien se autenticó.
func (s *Server) AuthCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.auths
}

// Port es el puerto donde escucha.
func (s *Server) Port() int { return s.ln.Addr().(*net.TCPAddr).Port }

// Addr es 127.0.0.1:puerto.
func (s *Server) Addr() string { return "127.0.0.1:" + strconv.Itoa(s.Port()) }

func (s *Server) config() *ssh.ServerConfig {
	cfg := &ssh.ServerConfig{}
	if s.Password != "" {
		cfg.PasswordCallback = func(_ ssh.ConnMetadata, pw []byte) (*ssh.Permissions, error) {
			if string(pw) == s.Password {
				return nil, nil
			}
			return nil, io.EOF
		}
	}
	s.mu.Lock()
	keys := slices.Clone(s.Keys)
	s.mu.Unlock()
	if len(keys) > 0 {
		cfg.PublicKeyCallback = func(_ ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
			for _, want := range keys {
				if string(want.Marshal()) == string(k.Marshal()) {
					return nil, nil
				}
			}
			return nil, io.EOF
		}
	}
	s.mu.Lock()
	for _, h := range s.Signers {
		cfg.AddHostKey(h)
	}
	s.mu.Unlock()
	return cfg
}

func (s *Server) serve() {
	for {
		c, err := s.ln.Accept()
		if err != nil {
			return
		}
		s.mu.Lock()
		s.conns = append(s.conns, c)
		s.mu.Unlock()
		go s.handle(c)
	}
}

// Stop apaga el servidor y corta todas sus conexiones.
func (s *Server) Stop() {
	_ = s.ln.Close()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.conns {
		_ = c.Close()
	}
	s.conns = nil
}

// SetHostKey cambia la llave del servidor (como al reinstalarlo, o alguien
// que se hace pasar por él).
func (s *Server) SetHostKey(k ssh.Signer) {
	s.mu.Lock()
	s.Signers = []ssh.Signer{k}
	s.mu.Unlock()
}

// Drop corta las conexiones abiertas pero sigue aceptando nuevas (como un
// corte de red pasajero).
func (s *Server) Drop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.conns {
		_ = c.Close()
	}
	s.conns = nil
}

func (s *Server) handle(c net.Conn) {
	sc, chans, reqs, err := ssh.NewServerConn(c, s.config())
	if err != nil {
		_ = c.Close()
		return
	}
	s.mu.Lock()
	s.auths++
	s.mu.Unlock()
	defer sc.Close()
	go func() {
		for r := range reqs {
			if s.Silent {
				continue // nunca contesta
			}
			if r.WantReply {
				_ = r.Reply(r.Type == "keepalive@openssh.com", nil)
			}
		}
	}()
	for nc := range chans {
		go s.channel(nc)
	}
}

func (s *Server) channel(nc ssh.NewChannel) {
	var network, addr string
	switch nc.ChannelType() {
	case "direct-tcpip":
		var p struct {
			Host       string
			Port       uint32
			OriginHost string
			OriginPort uint32
		}
		if err := ssh.Unmarshal(nc.ExtraData(), &p); err != nil {
			_ = nc.Reject(ssh.ConnectionFailed, "datos inválidos")
			return
		}
		network, addr = "tcp", net.JoinHostPort(p.Host, strconv.Itoa(int(p.Port)))
	case "direct-streamlocal@openssh.com":
		var p struct {
			Path      string
			Reserved0 string
			Reserved1 uint32
		}
		if err := ssh.Unmarshal(nc.ExtraData(), &p); err != nil {
			_ = nc.Reject(ssh.ConnectionFailed, "datos inválidos")
			return
		}
		network, addr = "unix", p.Path
	default:
		_ = nc.Reject(ssh.UnknownChannelType, "tipo desconocido")
		return
	}
	if s.NoForward {
		_ = nc.Reject(ssh.Prohibited, "administratively prohibited")
		return
	}
	dst, err := net.Dial(network, addr)
	if err != nil {
		_ = nc.Reject(ssh.ConnectionFailed, "connect failed: "+err.Error())
		return
	}
	ch, reqs, err := nc.Accept()
	if err != nil {
		_ = dst.Close()
		return
	}
	go ssh.DiscardRequests(reqs)
	go func() { _, _ = io.Copy(ch, dst); _ = ch.Close() }()
	_, _ = io.Copy(dst, ch)
	_ = dst.Close()
}

// Echo responde lo que recibe; devuelve su dirección.
func Echo(t testing.TB, network, addr string) string {
	t.Helper()
	ln, err := net.Listen(network, addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { _, _ = io.Copy(c, c); _ = c.Close() }()
		}
	}()
	return ln.Addr().String()
}

// Isolate deja la prueba sin la configuración SSH real del usuario: HOME
// temporal y sin agente.
func Isolate(t testing.TB) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SSH_AUTH_SOCK", "")
	t.Setenv("USER", "probador")
	return home
}

// Trust agrega las llaves del servidor al known_hosts de home.
func (s *Server) Trust(t testing.TB, home string) {
	t.Helper()
	file := filepath.Join(home, ".ssh", "known_hosts")
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, h := range s.Signers {
		line := knownhosts.Line([]string{knownhosts.Normalize(s.Addr())}, h.PublicKey())
		if _, err := f.WriteString(line + "\n"); err != nil {
			t.Fatal(err)
		}
	}
}

// UserKey crea una llave de usuario ed25519 y la guarda en file (cifrada
// con passphrase si no es vacía).
func UserKey(t testing.TB, file, passphrase string) ssh.PublicKey {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	var block *pem.Block
	if passphrase == "" {
		block, err = ssh.MarshalPrivateKey(priv, "")
	} else {
		block, err = ssh.MarshalPrivateKeyWithPassphrase(priv, "", []byte(passphrase))
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, pem.EncodeToMemory(block), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// RSASigner crea una llave RSA (para servidores con varias llaves).
func RSASigner(t testing.TB) ssh.Signer {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	s, err := ssh.NewSignerFromKey(k)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
