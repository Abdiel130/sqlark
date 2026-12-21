// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Abdiel130/sqlark/internal/config"
)

func TestAjustesPorOmision(t *testing.T) {
	s := config.NewFileSettings(filepath.Join(t.TempDir(), "config.toml"))
	st, err := s.LoadSettings()
	if err != nil {
		t.Fatal(err)
	}
	if st.Data.PageRows != 200 || st.Data.QueryTimeout.D() != 15*time.Second ||
		st.Data.PreviewTimeout.D() != time.Minute || st.Data.AutoRefresh.D() != time.Minute ||
		st.Data.ScriptRows != 1000 || st.Connection.ConnectTimeout.D() != 10*time.Second ||
		st.Connection.SSHKeepalive.D() != 15*time.Second || st.Connection.VaultTTL.D() != 8*time.Hour ||
		st.Appearance.Theme != config.ThemeAuto || !st.Appearance.Splash || !st.Appearance.Animations ||
		!st.History.Enabled || st.History.Limit != 5000 || st.Exit.QuitSpace != config.QuitDiscardSpace {
		t.Errorf("valores por omisión = %+v", st)
	}
}

func TestAjustesGuardarYLeer(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sqlark", "config.toml")
	s := config.NewFileSettings(path)
	st := config.DefaultSettings()
	st.Data.PageRows = 500
	st.Data.AutoRefresh = 0
	st.Appearance.Theme = config.ThemeLight
	st.Appearance.Animations = false
	st.Exit.QuitSpace = config.QuitSaveSpace
	if err := s.SaveSettings(st); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("permisos = %v %v", info, err)
	}
	data, _ := os.ReadFile(path)
	for _, want := range []string{"[data]", "page_rows = 500", `auto_refresh = "0"`, `theme = "claro"`, "# Filas por página."} {
		if !strings.Contains(string(data), want) {
			t.Errorf("falta %q en:\n%s", want, data)
		}
	}
	got, err := s.LoadSettings()
	if err != nil {
		t.Fatal(err)
	}
	if *got != *st {
		t.Errorf("leído = %+v, quiero %+v", got, st)
	}
}

func TestAjustesFueraDeRango(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	body := "[data]\npage_rows = 3\nquery_timeout = \"5h\"\nauto_refresh = \"1s\"\n" +
		"[appearance]\ntheme = \"morado\"\nsidebar_width = 500\n[history]\nlimit = -4\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := config.NewFileSettings(path).LoadSettings()
	if err != nil {
		t.Fatal(err)
	}
	if st.Data.PageRows != 10 || st.Data.QueryTimeout.D() != time.Hour || st.Data.AutoRefresh.D() != 5*time.Second ||
		st.Appearance.Theme != config.ThemeAuto || st.Appearance.SidebarWidth != 80 || st.History.Limit != 5000 {
		t.Errorf("normalizado = %+v", st)
	}
	// Lo que no se escribió queda por omisión.
	if st.Data.ScriptRows != 1000 || !st.Appearance.Splash {
		t.Errorf("faltantes = %+v", st)
	}
}

func TestAjustesArchivoDanado(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("[data\npage_rows = "), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := config.NewFileSettings(path).LoadSettings()
	if err == nil {
		t.Error("un archivo dañado debe avisar")
	}
	if st == nil || st.Data.PageRows != 200 {
		t.Errorf("debe devolver los valores por omisión: %+v", st)
	}
}

func TestAjusteSetValida(t *testing.T) {
	st := config.DefaultSettings()
	def := func(key string) config.SettingDef {
		d, ok := config.SettingDefByKey(key)
		if !ok {
			t.Fatalf("no existe %s", key)
		}
		return d
	}
	casos := []struct {
		key, text string
		ok        bool
		want      string
	}{
		{"data.page_rows", "1000", true, "1000"},
		{"data.page_rows", "5", false, "1000"},
		{"data.page_rows", "mucho", false, "1000"},
		{"data.query_timeout", "30s", true, "30s"},
		{"data.query_timeout", "45", true, "45s"},
		{"data.query_timeout", "2h", false, "45s"},
		{"data.query_timeout", "1.5s", false, "45s"},
		{"data.auto_refresh", "0", true, "apagado"},
		{"data.auto_refresh", "2m", true, "2m"},
		{"appearance.theme", "OSCURO", true, "oscuro"},
		{"appearance.theme", "azul", false, "oscuro"},
		{"appearance.splash", "no", true, "no"},
		{"appearance.sidebar_width", "0", true, "predeterminado"},
		{"connection.vault_ttl", "1h30m", true, "1h30m"},
	}
	for _, c := range casos {
		d := def(c.key)
		err := d.Set(st, c.text)
		if (err == nil) != c.ok {
			t.Errorf("%s=%q: error %v, quiero ok=%v", c.key, c.text, err, c.ok)
		}
		if got := d.Value(st); got != c.want {
			t.Errorf("%s=%q: valor %q, quiero %q", c.key, c.text, got, c.want)
		}
	}
	th := def("appearance.theme")
	th.Toggle(st)
	if st.Appearance.Theme != config.ThemeLight {
		t.Errorf("alternar tema = %q", st.Appearance.Theme)
	}
	th.Toggle(st)
	if st.Appearance.Theme != config.ThemeAuto {
		t.Errorf("alternar tema da la vuelta = %q", st.Appearance.Theme)
	}
}

func TestAjustesClavesUnicasYConTitulo(t *testing.T) {
	seen := map[string]bool{}
	for _, d := range config.SettingDefs {
		if seen[d.Key] || d.Title == "" || d.Help == "" || d.Group == "" || !strings.Contains(d.Key, ".") {
			t.Errorf("ajuste mal descrito: %+v", d)
		}
		seen[d.Key] = true
	}
}

func TestAjustesMigranDePrefs(t *testing.T) {
	dir := t.TempDir()
	prefs := config.NewFilePrefs(filepath.Join(dir, "prefs.toml"))
	if err := prefs.SavePrefs(&config.Prefs{VaultTTL: "45m", SidebarWidth: 31}); err != nil {
		t.Fatal(err)
	}
	store := config.NewFileSettings(filepath.Join(dir, "config.toml"))
	st, err := config.LoadSettingsMigrating(store, prefs)
	if err != nil {
		t.Fatal(err)
	}
	if st.Connection.VaultTTL.D() != 45*time.Minute || st.Appearance.SidebarWidth != 31 {
		t.Errorf("migrado = %+v", st)
	}
	p, _ := prefs.LoadPrefs()
	if p.VaultTTL != "" || p.SidebarWidth != 0 {
		t.Errorf("prefs debe quedar sin esos valores: %+v", p)
	}
	again, _ := store.LoadSettings()
	if again.Connection.VaultTTL.D() != 45*time.Minute {
		t.Errorf("config.toml no guardó la migración: %+v", again)
	}
	// La segunda vez no hay nada que migrar y config.toml manda.
	again.Appearance.SidebarWidth = 40
	if err := store.SaveSettings(again); err != nil {
		t.Fatal(err)
	}
	st, _ = config.LoadSettingsMigrating(store, prefs)
	if st.Appearance.SidebarWidth != 40 {
		t.Errorf("sin migración = %+v", st)
	}
}

func TestDuracionTexto(t *testing.T) {
	for d, want := range map[time.Duration]string{
		0: "0", 15 * time.Second: "15s", time.Minute: "1m", 90 * time.Second: "1m30s",
		8 * time.Hour: "8h", 90 * time.Minute: "1h30m",
	} {
		if got := config.Duration(d).String(); got != want {
			t.Errorf("%v = %q, quiero %q", d, got, want)
		}
	}
}

func TestAtajosGuardarYLeer(t *testing.T) {
	path := filepath.Join(t.TempDir(), "keymap.toml")
	s := config.NewFileKeymap(path)
	k, err := s.LoadKeymap()
	if err != nil || len(k) != 0 {
		t.Fatalf("sin archivo = %v %v", k, err)
	}
	k = config.Keymap{"data": {"filter_value": {"ctrl+f"}, "copy_cell": {}}, "global": {"palette": {"f1", "ctrl+p"}}}
	if err := s.SaveKeymap(k); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), `copy_cell = []`) || !strings.Contains(string(data), `palette = ["f1", "ctrl+p"]`) {
		t.Errorf("archivo:\n%s", data)
	}
	got, err := s.LoadKeymap()
	if err != nil {
		t.Fatal(err)
	}
	if len(got["data"]["copy_cell"]) != 0 || got["data"]["filter_value"][0] != "ctrl+f" || len(got["global"]["palette"]) != 2 {
		t.Errorf("leído = %v", got)
	}
	if _, ok := got["data"]["copy_cell"]; !ok {
		t.Error("una lista vacía debe conservarse (acción sin tecla)")
	}
	if err := s.SaveKeymap(config.Keymap{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("sin cambios el archivo se borra")
	}
}
