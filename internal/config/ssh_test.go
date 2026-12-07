// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package config_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Abdiel130/sqlark/internal/config"
	"github.com/Abdiel130/sqlark/internal/driver"
)

func TestSSH_LeeElTunelYEsProduccionPorOmision(t *testing.T) {
	f, err := config.Parse([]byte(`
[[connection]]
name = "prod"
driver = "mysql"
host = "127.0.0.1"
database = "ventas"
user = "app"
password_env = "PROD_PW"
[connection.ssh]
host = "bastion.ejemplo.com"
port = 2222
user = "deploy"
key = "~/.ssh/prod"
password_cmd = "pass show ssh/prod"
known_hosts = "~/.ssh/known_hosts_trabajo"

[[connection]]
name = "prod-sin-confirmar"
url = "mysql://app@127.0.0.1/ventas"
production = false
[connection.ssh]
host = "bastion"

[[connection]]
name = "prod-lectura"
url = "mysql://app@127.0.0.1/ventas"
read_only = true
[connection.ssh]
host = "bastion"

[[connection]]
name = "local"
url = "mysql://app@127.0.0.1/ventas"
`))
	if err != nil {
		t.Fatal(err)
	}
	prod, _ := f.Connection("prod")
	if prod.SSH == nil || prod.SSH.Host != "bastion.ejemplo.com" || prod.SSH.Port != 2222 || prod.SSH.User != "deploy" ||
		prod.SSH.Key != "~/.ssh/prod" || prod.SSH.KnownHosts != "~/.ssh/known_hosts_trabajo" {
		t.Fatalf("túnel leído: %+v", prod.SSH)
	}
	if !prod.IsProduction() {
		t.Fatal("una conexión por túnel SSH es de producción por omisión")
	}
	if prod.SSH.String() != "deploy@bastion.ejemplo.com:2222" || prod.SSH.PasswordSource() != "comando pass show ssh/prod" {
		t.Fatalf("String/PasswordSource: %q %q", prod.SSH.String(), prod.SSH.PasswordSource())
	}
	if c, _ := f.Connection("prod-sin-confirmar"); c.IsProduction() {
		t.Fatal("production = false manda sobre el túnel")
	}
	if c, _ := f.Connection("prod-lectura"); c.IsProduction() || !c.ReadOnly {
		t.Fatal("solo lectura manda sobre producción")
	}
	if c, _ := f.Connection("local"); c.IsProduction() {
		t.Fatal("sin túnel ni production no es producción")
	}
}

func TestSSH_Validacion(t *testing.T) {
	cases := map[string]string{
		"sin host": `[[connection]]
name = "x"
url = "mysql://u@h/db"
[connection.ssh]
user = "deploy"`,
		"contraseña en texto plano": `[[connection]]
name = "x"
url = "mysql://u@h/db"
[connection.ssh]
host = "b"
password = "secreta"`,
		"archivo por túnel": `[[connection]]
name = "x"
path = "/tmp/a.sqlite"
[connection.ssh]
host = "b"`,
		"url de archivo por túnel": `[[connection]]
name = "x"
url = "sqlite:/tmp/a.db"
[connection.ssh]
host = "b"`,
		"dos orígenes": `[[connection]]
name = "x"
url = "mysql://u@h/db"
[connection.ssh]
host = "b"
password_env = "A"
password_cmd = "echo b"`,
		"puerto": `[[connection]]
name = "x"
url = "mysql://u@h/db"
[connection.ssh]
host = "b"
port = 70000`,
		"clave desconocida": `[[connection]]
name = "x"
url = "mysql://u@h/db"
[connection.ssh]
host = "b"
proxy_jump = "c"`,
	}
	for name, body := range cases {
		if _, err := config.Parse([]byte(body)); err == nil {
			t.Errorf("%s: debía rechazarse", name)
		} else if name == "contraseña en texto plano" && !strings.Contains(err.Error(), "texto plano") {
			t.Errorf("%s: %v", name, err)
		}
	}
	f := &config.File{}
	if err := f.AddConnection(config.Connection{Name: "x", Path: "/tmp/a.db", SSH: &config.SSHTunnel{Host: "b"}}); err == nil {
		t.Error("AddConnection debe validar el túnel")
	}
	_ = f.AddConnection(config.Connection{Name: "y", URL: "mysql://u@h/db"})
	if err := f.UpdateConnection("y", config.Connection{Name: "y", URL: "mysql://u@h/db", SSH: &config.SSHTunnel{}}); err == nil {
		t.Error("UpdateConnection debe validar el túnel")
	}
}

func TestSSH_SeGuardaYSeVuelveALeer(t *testing.T) {
	dir := t.TempDir()
	s := config.NewFileStore(filepath.Join(dir, "connections.toml"), filepath.Join(dir, "history.toml"))
	_, err := s.Update(func(f *config.File) error {
		if err := f.AddConnection(config.Connection{Name: "prod", Driver: "mysql", Host: "127.0.0.1",
			SSH: &config.SSHTunnel{Host: "bastion", User: "deploy", PasswordEnv: "SSH_PW"}}); err != nil {
			return err
		}
		return f.AddConnection(config.Connection{Name: "prod2", Driver: "mysql", Host: "127.0.0.1", Production: new(false),
			SSH: &config.SSHTunnel{Host: "bastion"}})
	})
	if err != nil {
		t.Fatal(err)
	}
	f, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	c, _ := f.Connection("prod")
	if c.SSH == nil || c.SSH.Host != "bastion" || c.SSH.PasswordEnv != "SSH_PW" || c.Production != nil || !c.IsProduction() {
		t.Fatalf("releído: %+v %+v", c, c.SSH)
	}
	c2, _ := f.Connection("prod2")
	if c2.Production == nil || *c2.Production || c2.IsProduction() {
		t.Fatalf("production = false debe conservarse: %+v", c2)
	}
	// Clone no comparte el túnel.
	cl := f.Clone()
	cc, _ := cl.Connection("prod")
	cc.SSH.Host = "otro"
	if c, _ := f.Connection("prod"); c.SSH.Host != "bastion" {
		t.Fatal("Clone debe copiar el túnel")
	}
}

func TestSSH_ContrasenaDelTunel(t *testing.T) {
	s := config.SSHTunnel{Host: "b"}
	if _, ok, err := s.ResolvePassword(context.Background(), "x", nil); ok || err != nil {
		t.Fatal("sin origen no hay contraseña (llave, agente o se pide)")
	}
	t.Setenv("SSH_PW_PRUEBA", "de-variable")
	s.PasswordEnv = "SSH_PW_PRUEBA"
	if pw, ok, err := s.ResolvePassword(context.Background(), "x", nil); !ok || err != nil || pw != "de-variable" {
		t.Fatalf("variable: %q %v %v", pw, ok, err)
	}
	s.PasswordEnv = "NO_EXISTE_SSH"
	if _, _, err := s.ResolvePassword(context.Background(), "x", nil); !errors.Is(err, driver.ErrConfig) {
		t.Fatalf("variable faltante: %v", err)
	}
	s.PasswordEnv, s.PasswordCmd = "", "printf 'de-comando\n'"
	if pw, ok, err := s.ResolvePassword(context.Background(), "x", nil); !ok || err != nil || pw != "de-comando" {
		t.Fatalf("comando: %q %v %v", pw, ok, err)
	}
	s.PasswordCmd = "echo fallo >&2; exit 3"
	if _, _, err := s.ResolvePassword(context.Background(), "x", nil); !errors.Is(err, driver.ErrConfig) || !strings.Contains(err.Error(), "fallo") {
		t.Fatalf("comando que falla: %v", err)
	}
}
