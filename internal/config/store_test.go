// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package config_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Abdiel130/sqlark/internal/config"
)

func TestGuardarYLeer(t *testing.T) {
	dir := t.TempDir()
	s := config.NewFileStore(filepath.Join(dir, "sqlark", "connections.toml"), filepath.Join(dir, "estado", "history.toml"))
	_, err := s.Update(func(f *config.File) error {
		if err := f.AddGroup("Producción"); err != nil {
			return err
		}
		return f.AddConnection(config.Connection{Name: "ventas", URL: "mariadb://lectura@db/ventas", Group: "producción", PasswordEnv: "VENTAS_PW", ReadOnly: true})
	})
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(s.Path())
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("el archivo debe quedar con permisos 600: %v %v", info, err)
	}
	f, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	c, ok := f.Connection("ventas")
	if !ok || c.Group != "Producción" || !c.ReadOnly || c.PasswordEnv != "VENTAS_PW" {
		t.Fatalf("leído: %+v", f)
	}
	data, _ := os.ReadFile(s.Path())
	if strings.Contains(string(data), "port = 0") || strings.Contains(string(data), "read_only = false") {
		t.Errorf("no se escriben valores vacíos:\n%s", data)
	}

	// Un cambio inválido no se guarda.
	_, err = s.Update(func(f *config.File) error {
		return f.AddConnection(config.Connection{Name: "ventas"})
	})
	if !errors.Is(err, config.ErrNameTaken) {
		t.Errorf("nombre repetido: %v", err)
	}
	_, err = s.Update(func(f *config.File) error {
		return f.AddConnection(config.Connection{Name: "x", URL: "mysql://u:clave@h/db"})
	})
	if err == nil {
		t.Error("contraseña en la URL debe rechazarse")
	}

	// Quitar el grupo deja sus conexiones sin grupo.
	f, err = s.Update(func(f *config.File) error { return f.RemoveGroup("PRODUCCIÓN") })
	if err != nil {
		t.Fatal(err)
	}
	if c, _ := f.Connection("ventas"); c.Group != "" || len(f.Groups) != 0 {
		t.Errorf("quitar grupo: %+v", f)
	}

	// Historial de uso.
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	if err := s.Touch("ventas", now); err != nil {
		t.Fatal(err)
	}
	used, _ := s.LastUsed()
	if !used["ventas"].Equal(now) {
		t.Errorf("LastUsed = %v", used)
	}
}

func TestRespaldoDelArchivoEscritoAMano(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "connections.toml")
	hand := "# mis notas\n[[connection]]\nname = 'local'\npath = '/tmp/a.sqlite'\n"
	if err := os.WriteFile(p, []byte(hand), 0o600); err != nil {
		t.Fatal(err)
	}
	s := config.NewFileStore(p, filepath.Join(dir, "h.toml"))
	if _, err := s.Update(func(f *config.File) error { return f.AddGroup("G") }); err != nil {
		t.Fatal(err)
	}
	bak, err := os.ReadFile(p + ".bak")
	if err != nil || string(bak) != hand {
		t.Fatalf("debe quedar el respaldo con los comentarios: %q %v", bak, err)
	}
	f, _ := s.Load()
	if _, ok := f.Connection("local"); !ok || len(f.Groups) != 1 {
		t.Errorf("se conserva lo que había: %+v", f)
	}
}

func TestAlmacenEnMemoria(t *testing.T) {
	s := config.NewMemoryStore(nil)
	if _, err := s.Update(func(f *config.File) error { return f.AddGroup("G") }); err != nil {
		t.Fatal(err)
	}
	f, _ := s.Load()
	f.Groups = nil // la copia no afecta al almacén
	f2, _ := s.Load()
	if len(f2.Groups) != 1 || s.Path() != "" {
		t.Errorf("memoria: %+v", f2)
	}
}

func TestEditarConexion(t *testing.T) {
	f := &config.File{}
	for _, n := range []string{"a", "b"} {
		if err := f.AddConnection(config.Connection{Name: n, Driver: "mysql", Host: "h"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.UpdateConnection("a", config.Connection{Name: "b", Driver: "mysql"}); !errors.Is(err, config.ErrNameTaken) {
		t.Errorf("renombrar a un nombre ocupado: %v", err)
	}
	if err := f.UpdateConnection("x", config.Connection{Name: "x"}); !errors.Is(err, config.ErrNotFound) {
		t.Errorf("editar una que no existe: %v", err)
	}
	if err := f.UpdateConnection("a", config.Connection{Name: "c", Driver: "mysql", Host: "otro", Group: "Nuevo"}); err != nil {
		t.Fatal(err)
	}
	c, ok := f.Connection("c")
	if _, viejo := f.Connection("a"); !ok || viejo || c.Host != "otro" || f.GroupIndex("Nuevo") < 0 {
		t.Errorf("editada: %+v %+v", c, f.Groups)
	}
	if f.Connections[0].Name != "c" {
		t.Error("la conexión editada conserva su lugar")
	}
}
