// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package keys_test

import (
	"errors"
	"testing"

	"github.com/Abdiel130/sqlark/internal/config"
	"github.com/Abdiel130/sqlark/internal/tui/keys"
)

func TestPredeterminadosSinChoques(t *testing.T) {
	m := keys.Default()
	seen := map[string]bool{}
	for _, a := range keys.Actions {
		k := string(a.Scope) + "." + a.ID
		if seen[k] {
			t.Errorf("acción repetida: %s", k)
		}
		seen[k] = true
		if a.Title == "" {
			t.Errorf("%s sin título", k)
		}
		if _, ok := keys.ScopeTitles[a.Scope]; !ok {
			t.Errorf("%s en un ámbito sin nombre", k)
		}
		// Cada tecla predeterminada debe pasar la misma revisión que una
		// asignada por la persona.
		if err := m.Set(a.Scope, a.ID, a.Keys); err != nil {
			t.Errorf("%s %v: %v", k, a.Keys, err)
		}
	}
	if len(m.User()) != 0 {
		t.Errorf("volver a poner los predeterminados no es un cambio: %v", m.User())
	}
}

func TestAccionPorPanel(t *testing.T) {
	m := keys.Default()
	casos := []struct {
		panel keys.Scope
		key   string
		want  string
	}{
		{keys.Data, "f", "filter_value"},
		{keys.Data, "ctrl+q", keys.Quit},
		{keys.Data, "ctrl+e", "console"},
		{keys.Data, "q", "leave"},
		{keys.Console, "ctrl+e", "console"},
		{keys.Console, "q", ""},
		{keys.Console, "f2", "history"},
		{keys.Console, "f5", "run_all"},
		{keys.Tables, "f5", "refresh_all"},
		{keys.Home, "q", "quit"},
		{keys.Home, "f1", keys.Palette},
		{keys.Results, "?", "help"},
		{keys.Results, "[", "prev"},
	}
	for _, c := range casos {
		if got := m.Action(c.panel, c.key); got != c.want {
			t.Errorf("%s %q = %q, quiero %q", c.panel, c.key, got, c.want)
		}
	}
}

func TestCambiarTeclaRevisaChoques(t *testing.T) {
	m := keys.Default()
	var ce *keys.ConflictError
	if err := m.Replace(keys.Data, "filter_value", "c"); !errors.As(err, &ce) || ce.Action.ID != "copy" {
		t.Errorf("c ya es copiar: %v", err)
	}
	if err := m.Replace(keys.Data, "filter_value", "j"); !errors.Is(err, keys.ErrReserved) {
		t.Errorf("j es fija en datos: %v", err)
	}
	if err := m.Replace(keys.Data, "filter_value", "ctrl+e"); !errors.As(err, &ce) || ce.Action.ID != "console" {
		t.Errorf("ctrl+e es de la vista de base: %v", err)
	}
	if err := m.Replace(keys.Console, "run", "x"); !errors.Is(err, keys.ErrModifier) {
		t.Errorf("en la consola las letras se escriben: %v", err)
	}
	if err := m.Replace(keys.Global, keys.Quit, "Q"); !errors.Is(err, keys.ErrModifier) {
		t.Errorf("lo global necesita modificador: %v", err)
	}
	// La misma tecla en paneles que nunca valen a la vez no choca.
	if err := m.Replace(keys.Results, "export", "x"); err != nil {
		t.Errorf("x en resultados no choca con datos: %v", err)
	}
	if err := m.Replace(keys.Data, "filter_value", "ctrl+f"); err != nil {
		t.Fatal(err)
	}
	if m.Action(keys.Data, "f") != "" || m.Action(keys.Data, "ctrl+f") != "filter_value" {
		t.Error("la tecla nueva no quedó")
	}
	if !m.Modified(keys.Data, "filter_value") {
		t.Error("debe marcarse como cambiada")
	}
	u := m.User()
	if u["datos"]["filter_value"][0] != "ctrl+f" || u["resultados"]["export"][0] != "x" || len(u) != 2 {
		t.Errorf("cambios = %v", u)
	}
	if err := m.Reset(keys.Data, "filter_value"); err != nil {
		t.Fatal(err)
	}
	if m.Modified(keys.Data, "filter_value") {
		t.Error("tras restablecer no hay cambio")
	}
	if err := m.Set(keys.Data, "copy", nil); err != nil {
		t.Fatal(err)
	}
	if m.Action(keys.Data, "c") != "" || m.Label(keys.Data, "copy") != "" {
		t.Error("sin tecla")
	}
	if v, ok := m.User()["datos"]["copy"]; !ok || len(v) != 0 {
		t.Errorf("sin tecla se guarda como lista vacía: %v", m.User())
	}
}

func TestCargarKeymapConErrores(t *testing.T) {
	m, errs := keys.New(config.Keymap{
		"datos":   {"filter_value": {"Ctrl+F"}, "no_existe": {"z"}, "copy": {"j"}},
		"consola": {"run": {}},
	})
	if len(errs) != 2 {
		t.Errorf("avisos = %v", errs)
	}
	if m.Action(keys.Data, "ctrl+f") != "filter_value" {
		t.Error("Ctrl+F se normaliza a ctrl+f")
	}
	if m.Action(keys.Data, "c") != "copy" {
		t.Error("una tecla inválida conserva la anterior")
	}
	if m.Action(keys.Console, "ctrl+r") != "" {
		t.Error("una lista vacía deja la acción sin tecla")
	}
}

func TestLaTeclaDeLaPersonaGanaALaPredeterminada(t *testing.T) {
	// Un keymap.toml de antes de que existieran las favoritas (f, *).
	m, errs := keys.New(config.Keymap{"conexiones": {"export": {"f"}}})
	if len(errs) != 0 {
		t.Fatalf("no es un error de la persona: %v", errs)
	}
	if m.Action(keys.Home, "f") != "export" || m.Action(keys.Home, "*") != "favorite" {
		t.Error("f es de exportar y la favorita se queda con *")
	}
	// Lo guardado se vuelve a leer igual.
	if again, errs := keys.New(m.User()); len(errs) != 0 || again.Action(keys.Home, "f") != "export" || again.Action(keys.Home, "*") != "favorite" {
		t.Errorf("al volver a abrir cambia: %v %v", again.User(), errs)
	}
	// Intercambiar dos teclas también se puede, siempre.
	for range 20 {
		m, errs = keys.New(config.Keymap{"conexiones": {"edit": {"m"}, "move": {"e"}}})
		if len(errs) != 0 || m.Action(keys.Home, "m") != "edit" || m.Action(keys.Home, "e") != "move" {
			t.Fatalf("intercambio: %v", errs)
		}
	}
	// La misma tecla en dos acciones de la persona sí se avisa.
	if m, errs = keys.New(config.Keymap{"conexiones": {"edit": {"z"}, "move": {"z"}}}); len(errs) != 1 ||
		m.Action(keys.Home, "z") != "edit" || m.Action(keys.Home, "m") != "move" {
		t.Errorf("repetida: %v", errs)
	}
	// La paleta nunca pierde su tecla.
	if m, errs = keys.New(config.Keymap{"conexiones": {"edit": {"f1"}}}); len(errs) != 1 ||
		m.Action(keys.Home, "f1") != keys.Palette || m.Action(keys.Home, "e") != "edit" {
		t.Errorf("global: %v", errs)
	}
}

func TestMostrarTecla(t *testing.T) {
	for in, want := range map[string]string{"enter": "⏎", "ctrl+enter": "ctrl+⏎", "alt+left": "alt+←", "G": "G", "f2": "f2"} {
		if got := keys.Display(in); got != want {
			t.Errorf("%q = %q, quiero %q", in, got, want)
		}
	}
	if keys.Normalize(" ") != "space" || keys.Normalize("Ctrl+Shift+Up") != "ctrl+shift+up" || keys.Normalize("G") != "G" {
		t.Error("normalizar")
	}
}
