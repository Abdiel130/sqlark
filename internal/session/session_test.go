// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package session_test

import (
	"context"
	"errors"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Abdiel130/sqlark/internal/config"
	"github.com/Abdiel130/sqlark/internal/driver"
	_ "github.com/Abdiel130/sqlark/internal/drivers/all"
	"github.com/Abdiel130/sqlark/internal/session"
	"github.com/Abdiel130/sqlark/internal/vault"
)

// fake es un motor de prueba: acepta solo la contraseña «buena» y cuenta
// cuántas veces se abrió.
type fake struct{ opens atomic.Int32 }

func (*fake) Info() driver.Info {
	return driver.Info{Name: "falso", Version: "9.9.9", DisplayName: "Falso", Schemes: []string{"falso"},
		DefaultPort: 1, Status: driver.StatusStable, Capabilities: []driver.Capability{driver.CapDatabases, driver.CapTables}}
}

func (f *fake) Open(_ context.Context, cfg driver.ConnConfig) (driver.Conn, error) {
	f.opens.Add(1)
	if cfg.Password != "buena" {
		return nil, driver.Errorf(driver.ErrAuth, "acceso denegado")
	}
	return &fakeConn{}, nil
}

type fakeConn struct{ closed atomic.Bool }

func (c *fakeConn) Ping(context.Context) error {
	if c.closed.Load() {
		return driver.ErrClosed
	}
	return nil
}
func (c *fakeConn) Server(context.Context) (driver.ServerInfo, error) {
	return driver.ServerInfo{Flavor: "falso", Version: "1"}, nil
}
func (c *fakeConn) Dialect() driver.Dialect { return nil }
func (c *fakeConn) Close() error            { c.closed.Store(true); return nil }
func (c *fakeConn) Databases(context.Context) ([]string, error) {
	return []string{"a", "b"}, nil
}
func (c *fakeConn) Tables(context.Context, string) ([]driver.TableInfo, error) {
	return []driver.TableInfo{{Name: "t", Kind: driver.KindTable}}, nil
}

var motor = &fake{}

func init() { driver.Register(motor) }

func TestPideLaContrasenaUnaVez(t *testing.T) {
	tg, err := session.FromArg(nil, "falso://u@h/db")
	if err != nil {
		t.Fatal(err)
	}
	asked := 0
	c, err := session.Open(context.Background(), tg, session.Options{Prompt: func(context.Context, *session.Target) (string, error) {
		asked++
		return "buena", nil
	}})
	if err != nil || asked != 1 {
		t.Fatalf("debe pedirla una vez y conectar: %v (pedida %d)", err, asked)
	}
	_ = c.Close()
}

func TestErrorDeContrasena(t *testing.T) {
	tg, _ := session.FromArg(nil, "falso://u@h/db")
	_, err := session.Open(context.Background(), tg, session.Options{})
	if !session.NeedsPassword(err) || session.WrongPassword(err) {
		t.Fatalf("sin contraseña: %v", err)
	}
	if !strings.Contains(err.Error(), "falso://u@h/db") || !strings.Contains(err.Error(), "[adaptador falso 9.9.9]") {
		t.Errorf("el error dice qué se abría y con qué adaptador: %v", err)
	}
	tg.SetPassword("mala")
	_, err = session.Open(context.Background(), tg, session.Options{})
	if !session.WrongPassword(err) {
		t.Errorf("contraseña escrita y rechazada: %v", err)
	}
}

func TestContrasenaEnLaURL(t *testing.T) {
	tg, err := session.FromArg(nil, "falso://u:buena@h/db")
	if err != nil {
		t.Fatal(err)
	}
	if len(tg.Warnings) == 0 || strings.Contains(tg.Label, "buena") || strings.Contains(tg.Key, "buena") || tg.Config.Password != "" {
		t.Fatalf("la contraseña de la URL no se muestra: %+v", tg)
	}
	c, err := session.Open(context.Background(), tg, session.Options{})
	if err != nil {
		t.Fatal(err)
	}
	_ = c.Close()
}

func TestConexionGuardadaConVariable(t *testing.T) {
	t.Setenv("SQLARK_PW_PRUEBA", "buena")
	tg, err := session.FromSaved(config.Connection{Name: "x", URL: "falso://u@h/db", PasswordEnv: "SQLARK_PW_PRUEBA"})
	if err != nil {
		t.Fatal(err)
	}
	c, err := session.Open(context.Background(), tg, session.Options{})
	if err != nil {
		t.Fatal(err)
	}
	_ = c.Close()
	t.Setenv("SQLARK_PW_PRUEBA", "mala")
	_, err = session.Open(context.Background(), tg, session.Options{})
	if session.NeedsPassword(err) {
		t.Error("si la contraseña sale de una variable no se pide: hay que corregir la variable")
	}
}

func TestManagerReutilizaYReabre(t *testing.T) {
	m := session.NewManager(session.Options{})
	defer func() { _ = m.CloseAll() }()
	tg, _ := session.FromArg(nil, "falso://u@h/db")
	tg.SetPassword("buena")
	before := motor.opens.Load()

	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if _, err := m.Open(context.Background(), tg); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if n := motor.opens.Load() - before; n != 1 {
		t.Errorf("ocho pedidos simultáneos deben abrir una sola vez, abrieron %d", n)
	}
	s, _ := m.Get(tg.Key)
	dbs, err := s.Databases(context.Background())
	if err != nil || len(dbs) != 2 {
		t.Fatalf("Databases: %v %v", dbs, err)
	}

	// Se cae la conexión: Open la vuelve a abrir, y recuerda la contraseña.
	_ = s.Conn.Close()
	again, _ := session.FromArg(nil, "falso://u@h/db")
	s2, err := m.Open(context.Background(), again)
	if err != nil || s2 == s {
		t.Fatalf("debía reabrir: %v", err)
	}
	if err := m.Close(tg.Key); err != nil || m.Len() != 0 {
		t.Errorf("Close: %v", err)
	}
}

func TestSQLiteDeVerdad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.db")
	tg, err := session.FromArg(nil, path)
	if err != nil {
		t.Fatal(err)
	}
	m := session.NewManager(session.Options{})
	defer func() { _ = m.CloseAll() }()
	if _, err := m.Open(context.Background(), tg); !errors.Is(err, driver.ErrUnreachable) || !strings.Contains(tg.Hint(err), "archivo") {
		t.Fatalf("archivo inexistente: %v (%s)", err, tg.Hint(err))
	}
	tg.Config.Create = true
	s, err := m.Open(context.Background(), tg)
	if err != nil {
		t.Fatal(err)
	}
	if s.Server.Flavor != "sqlite" || !s.Has(driver.CapTables) {
		t.Errorf("sesión: %+v", s.Server)
	}
	if tables, err := s.Tables(context.Background(), "main"); err != nil || tables == nil {
		t.Errorf("Tables: %v %v", tables, err)
	}
}

func TestPideContrasenaAntesDeConectar(t *testing.T) {
	m := session.NewManager(session.Options{})
	defer func() { _ = m.CloseAll() }()
	tg, err := session.FromSaved(config.Connection{Name: "pide", Driver: "falso", Host: "h", User: "u"})
	if err != nil {
		t.Fatal(err)
	}
	if !m.ShouldPrompt(tg) {
		t.Fatal("sin origen de contraseña se pide antes de conectar")
	}
	tg.SetPassword("buena")
	if _, err := m.Open(context.Background(), tg); err != nil {
		t.Fatal(err)
	}
	otra, _ := session.FromSaved(config.Connection{Name: "pide", Driver: "falso", Host: "h", User: "u"})
	if m.ShouldPrompt(otra) {
		t.Error("con la sesión abierta no se vuelve a pedir")
	}
	_ = m.Close("pide")
	if m.ShouldPrompt(otra) {
		t.Error("la contraseña escrita se recuerda mientras sqlark está abierto")
	}
	env, _ := session.FromSaved(config.Connection{Name: "env", Driver: "falso", Host: "h", PasswordEnv: "X"})
	if m.ShouldPrompt(env) {
		t.Error("con variable de contraseña no se pide")
	}
}

func TestPistaServidorInexistente(t *testing.T) {
	err := driver.Wrap(driver.ErrUnreachable, &net.OpError{Op: "dial", Err: &net.DNSError{Name: "db", Err: "no such host", IsNotFound: true}})
	if h := session.Hint(err); !strings.Contains(h, "«db»") {
		t.Errorf("pista: %q", h)
	}
}

func newTestVault(t *testing.T) *vault.Vault {
	t.Helper()
	v := vault.New(filepath.Join(t.TempDir(), "vault.enc"), vault.NewMemoryCache(), 0)
	if err := v.Create("maestra-123456"); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestBovedaGuardaLeeEInvalida(t *testing.T) {
	v := newTestVault(t)
	m := session.NewManager(session.Options{Secrets: v})
	defer func() { _ = m.CloseAll() }()

	// Primera conexión: ShouldPrompt es true, el usuario escribe la contraseña y se guarda en la bóveda.
	tg, err := session.FromSaved(config.Connection{Name: "prod", Driver: "falso", Host: "h", User: "u"})
	if err != nil {
		t.Fatal(err)
	}
	if !m.ShouldPrompt(tg) {
		t.Fatal("sin contraseña guardada debe pedirla")
	}
	tg.SetPassword("buena")
	if _, err := m.Open(context.Background(), tg); err != nil {
		t.Fatal(err)
	}
	if pw, ok := v.GetDB("prod"); !ok || pw != "buena" {
		t.Fatalf("la contraseña debió guardarse en la bóveda: %q %v", pw, ok)
	}

	// Otra instancia de Manager: lee de la bóveda sin pedirla.
	m2 := session.NewManager(session.Options{Secrets: v})
	defer func() { _ = m2.CloseAll() }()
	tg2, _ := session.FromSaved(config.Connection{Name: "prod", Driver: "falso", Host: "h", User: "u"})
	if m2.ShouldPrompt(tg2) {
		t.Fatal("con la contraseña en la bóveda no debe pedirla")
	}
	if _, err := m2.Open(context.Background(), tg2); err != nil {
		t.Fatalf("debía abrir con la contraseña de la bóveda: %v", err)
	}

	// Si la contraseña guardada (incluso vacía) deja de servir, se invalida.
	if err := v.SetDB("prod", ""); err != nil {
		t.Fatal(err)
	}
	m3 := session.NewManager(session.Options{Secrets: v})
	defer func() { _ = m3.CloseAll() }()
	tg3, _ := session.FromSaved(config.Connection{Name: "prod", Driver: "falso", Host: "h", User: "u"})
	if _, err := m3.Open(context.Background(), tg3); !session.NeedsPassword(err) {
		t.Fatalf("esperaba NeedsPassword al rechazar contraseña vacía guardada: %v", err)
	}
	if _, ok := v.GetDB("prod"); ok {
		t.Fatal("la contraseña inválida debía borrarse de la bóveda")
	}

	// Las conexiones con password_env nunca guardan su secreto en la bóveda.
	t.Setenv("SQLARK_VAULT_ENV_TEST", "buena")
	envTg, _ := session.FromSaved(config.Connection{Name: "con-env", Driver: "falso", Host: "h", PasswordEnv: "SQLARK_VAULT_ENV_TEST"})
	if _, err := m3.Open(context.Background(), envTg); err != nil {
		t.Fatal(err)
	}
	if _, ok := v.GetDB("con-env"); ok {
		t.Fatal("no se debe duplicar en la bóveda una conexión con password_env")
	}
}
