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

func TestPreferenciasDeTablas(t *testing.T) {
	path := filepath.Join(t.TempDir(), "estado", "prefs.toml")
	s := config.NewFilePrefs(path)
	p, err := s.LoadPrefs()
	if err != nil || len(p.Bases) != 0 {
		t.Fatalf("sin archivo, preferencias vacías: %v", err)
	}
	b := p.Base("plazas/plazas")
	if b.Sort != config.SortSmart {
		t.Errorf("el orden por omisión es el inteligente: %q", b.Sort)
	}
	at := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	b.Use("pagos", at)
	b.Use("pagos", at.Add(time.Hour))
	if !b.TogglePin("huespedes") || b.TogglePin("huespedes") || b.IsPinned("huespedes") {
		t.Error("fijar y soltar")
	}
	b.TogglePin("reservaciones")
	b.Sort, b.Custom = config.SortCustom, []string{"pagos", "reservaciones"}
	p.SidebarWidth = 31
	if err := s.SavePrefs(p); err != nil {
		t.Fatal(err)
	}
	got, err := s.LoadPrefs()
	if err != nil {
		t.Fatal(err)
	}
	gb := got.Base("plazas/plazas")
	if gb.Sort != config.SortCustom || gb.Usage["pagos"].Count != 2 || !gb.Usage["pagos"].Last.Equal(at.Add(time.Hour)) ||
		!gb.IsPinned("reservaciones") || len(gb.Custom) != 2 || got.SidebarWidth != 31 {
		t.Errorf("se guarda y se lee igual: %+v %+v", got, gb)
	}
	// Un archivo dañado no impide abrir: se empieza de cero.
	if err := os.WriteFile(path, []byte("esto [no es toml"), 0o600); err != nil {
		t.Fatal(err)
	}
	if p, err := s.LoadPrefs(); err != nil || len(p.Bases) != 0 {
		t.Errorf("archivo dañado: %v %+v", err, p)
	}
	// Un modo desconocido vuelve al inteligente.
	p = &config.Prefs{Bases: map[string]*config.BasePrefs{"x/y": {Sort: "raro"}}}
	if p.Base("x/y").Sort != config.SortSmart {
		t.Error("modo desconocido")
	}
}

func TestEspacioDeTrabajoSeGuardaYSeLee(t *testing.T) {
	path := filepath.Join(t.TempDir(), "prefs.toml")
	s := config.NewFilePrefs(path)
	p, _ := s.LoadPrefs()
	at := time.Date(2026, 12, 4, 18, 30, 0, 0, time.UTC)
	p.Base("plazas/plazas").Space = &config.Space{
		Saved: at, Active: 1, Focus: "datos", History: []string{"estado = 'cerrada'"},
		Tabs: []config.SpaceTab{
			{Table: "reservaciones", Pane: "datos", Where: "estado = 'cerrada'", Order: "total desc", Limit: 50,
				Row: 12, RowOff: 4, Col: "total", Record: true, Widths: map[string]int{"notas": 8},
				Selected: []string{"folio", "total"}, Lists: map[string]int{"columnas": 3}},
			{Table: "huespedes", Where: "id = 17", Opener: 1},
			{},
		},
	}
	if err := s.SavePrefs(p); err != nil {
		t.Fatal(err)
	}
	got, err := s.LoadPrefs()
	if err != nil {
		t.Fatal(err)
	}
	sp := got.Base("plazas/plazas").Space
	if sp == nil || !sp.Saved.Equal(at) || sp.Active != 1 || len(sp.Tabs) != 3 || sp.History[0] != "estado = 'cerrada'" {
		t.Fatalf("el espacio se lee igual: %+v", sp)
	}
	t0 := sp.Tabs[0]
	if t0.Where != "estado = 'cerrada'" || t0.Limit != 50 || t0.Row != 12 || t0.Col != "total" || !t0.Record ||
		t0.Widths["notas"] != 8 || len(t0.Selected) != 2 || t0.Lists["columnas"] != 3 {
		t.Errorf("la pestaña conserva filtro, posición y ajustes: %+v", t0)
	}
	if sp.Tabs[1].Opener != 1 || sp.Tabs[2].Table != "" {
		t.Errorf("pestaña abierta desde otra y pestaña vacía: %+v", sp.Tabs[1:])
	}
	// Sin espacio, no queda nada en el archivo.
	got.Base("plazas/plazas").Space = nil
	if err := s.SavePrefs(got); err != nil {
		t.Fatal(err)
	}
	if again, _ := s.LoadPrefs(); again.Base("plazas/plazas").Space != nil {
		t.Error("al no guardar el espacio, se borra")
	}
}

func TestRenombrarYOlvidarTabla(t *testing.T) {
	b := &config.BasePrefs{Pinned: []string{"a", "b"}, Custom: []string{"b", "a"},
		Usage: map[string]config.TableUsage{"a": {Count: 3}}, Views: map[string]string{"a": config.ViewRecord}}
	b.RenameTable("a", "z")
	if !b.IsPinned("z") || b.IsPinned("a") || b.Custom[1] != "z" || b.Usage["z"].Count != 3 || b.Views["z"] != config.ViewRecord {
		t.Fatalf("al renombrar se pierde lo recordado: %+v", b)
	}
	b.ForgetTable("z")
	if b.IsPinned("z") || len(b.Custom) != 1 || len(b.Usage) != 0 || len(b.Views) != 0 {
		t.Fatalf("al olvidar queda algo: %+v", b)
	}
}
