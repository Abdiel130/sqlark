// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package config_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Abdiel130/sqlark/internal/config"
	_ "github.com/Abdiel130/sqlark/internal/drivers/all"
)

func write(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "connections.toml")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadAndConfig(t *testing.T) {
	p := write(t, `
[[connection]]
name = "local"
url = "mariadb://root@127.0.0.1:13307/app"
password_env = "SQLARK_TEST_PW"

[[connection]]
name = "campos"
driver = "mysql"
host = "db.local"
user = "app"
params = { tls = "true" }

[[connection]]
name = "archivo"
path = "/tmp/datos.sqlite"
read_only = true
`)
	conns, err := config.LoadConnectionsFrom(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(conns) != 3 {
		t.Fatalf("esperaba 3 conexiones, hay %d", len(conns))
	}

	c, _ := config.Find(conns, "local")
	cfg, err := c.Config()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Driver != "mysql" || cfg.Port != 13307 || cfg.Database != "app" {
		t.Errorf("local: %+v", cfg)
	}
	t.Setenv("SQLARK_TEST_PW", "secreto")
	if pw, err := c.ResolvePassword(context.Background(), nil); err != nil || pw != "secreto" {
		t.Errorf("password_env: %q %v", pw, err)
	}

	c, _ = config.Find(conns, "campos")
	cfg, err = c.Config()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != 3306 || cfg.Params["tls"] != "true" {
		t.Errorf("campos: %+v", cfg)
	}

	c, _ = config.Find(conns, "archivo")
	cfg, err = c.Config()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Driver != "sqlite" || !cfg.ReadOnly {
		t.Errorf("archivo: %+v", cfg)
	}
}

func TestRejectsPlainPassword(t *testing.T) {
	for _, body := range []string{
		"[[connection]]\nname='x'\ndriver='mysql'\npassword='abc'\n",
		"[[connection]]\nname='x'\nurl='mysql://u:abc@h/db'\n",
	} {
		_, err := config.LoadConnectionsFrom(write(t, body))
		if err == nil || !strings.Contains(err.Error(), "contraseña") {
			t.Errorf("debía rechazar contraseña en texto plano: %v", err)
		}
	}
}

func TestPasswordCmd(t *testing.T) {
	c := config.Connection{Name: "x", PasswordCmd: "printf 'abc\\n'"}
	pw, err := c.ResolvePassword(context.Background(), nil)
	if err != nil || pw != "abc" {
		t.Errorf("password_cmd: %q %v", pw, err)
	}
}

func TestMissingFile(t *testing.T) {
	conns, err := config.LoadConnectionsFrom(filepath.Join(t.TempDir(), "no.toml"))
	if err != nil || conns != nil {
		t.Errorf("archivo inexistente debe dar lista vacía: %v", err)
	}
}

func TestExpandHome(t *testing.T) {
	t.Setenv("HOME", "/home/prueba")
	cfg, err := config.Connection{Name: "x", Path: "~/datos/a.sqlite"}.Config()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Path != "/home/prueba/datos/a.sqlite" {
		t.Errorf("Path = %s", cfg.Path)
	}
}

func TestDirXDG(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/x")
	if d, _ := config.Dir(); d != "/x/sqlark" {
		t.Errorf("Dir = %s", d)
	}
}

func TestVaultPathsAndTTL(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/cfg")
	if p, err := config.VaultPath(); err != nil || p != "/cfg/sqlark/vault.enc" {
		t.Errorf("VaultPath = %q %v", p, err)
	}

	rt := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", rt)
	if p, err := config.AgentSockPath(); err != nil || p != filepath.Join(rt, "sqlark", "agent.sock") {
		t.Errorf("AgentSockPath con runtime = %q %v", p, err)
	}

	t.Setenv("XDG_RUNTIME_DIR", filepath.Join(rt, "inexistente"))
	t.Setenv("XDG_STATE_HOME", "/st")
	if p, err := config.AgentSockPath(); err != nil || p != "/st/sqlark/agent.sock" {
		t.Errorf("AgentSockPath respaldo = %q %v", p, err)
	}

	t.Setenv("SQLARK_VAULT_TTL", "")
	if got := config.ResolveVaultTTL(nil); got != config.DefaultVaultTTL {
		t.Errorf("TTL por omisión = %v", got)
	}
	st := config.DefaultSettings()
	st.Connection.VaultTTL = config.Duration(45 * time.Minute)
	if got := config.ResolveVaultTTL(st); got != 45*time.Minute {
		t.Errorf("TTL de los ajustes = %v", got)
	}
	t.Setenv("SQLARK_VAULT_TTL", "invalido")
	if got := config.ResolveVaultTTL(st); got != 45*time.Minute {
		t.Errorf("TTL inválido del entorno se ignora = %v", got)
	}
	t.Setenv("SQLARK_VAULT_TTL", "2h")
	if got := config.ResolveVaultTTL(st); got != 2*time.Hour {
		t.Errorf("TTL de entorno debe ganar = %v", got)
	}
}
