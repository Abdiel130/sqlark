// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/Abdiel130/sqlark/internal/config"
	"github.com/Abdiel130/sqlark/internal/theme"
)

// typeIn escribe texto tecla por tecla.
func typeIn(m *model, s string) {
	for _, r := range s {
		k := tea.KeyPressMsg{Code: r, Text: string(r)}
		if r == ' ' {
			k = tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
		}
		drain(m, second(m.Update(k)))
	}
}

func second(_ tea.Model, c tea.Cmd) tea.Cmd { return c }

func pressCode(m *model, code rune, mod tea.KeyMod) tea.Cmd {
	_, cmd := m.Update(tea.KeyPressMsg{Code: code, Mod: mod})
	return cmd
}

func paletteModel(t *testing.T) (*model, *config.MemorySettings, *config.MemoryKeymap) {
	t.Helper()
	st, km := config.NewMemorySettings(), config.NewMemoryKeymap()
	m := newModel(Options{Version: "0.0.0", NoSplash: true, Store: config.NewMemoryStore(nil), Settings: st, Keymap: km})
	m.Init()
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	return m, st, km
}

func TestPaletaAbreConF1YCorreUnComando(t *testing.T) {
	m, _, _ := paletteModel(t)
	pressCode(m, tea.KeyF1, 0)
	if m.palette == nil {
		t.Fatal("F1 abre la paleta")
	}
	view := m.View().Content
	for _, want := range []string{"Paleta", "Comandos", "Agregar (conexión", "Salir de sqlark"} {
		if !strings.Contains(view, want) {
			t.Errorf("la paleta muestra %q", want)
		}
	}
	typeIn(m, "salir de sqlark")
	if cmd := pressCode(m, tea.KeyEnter, 0); cmd == nil || m.palette != nil {
		t.Fatal("enter corre el comando (salir) y cierra la paleta")
	}
	if !m.home.Quit() {
		t.Error("el comando salir pide salir")
	}
}

func TestPaletaCambiaUnAjusteYLoGuarda(t *testing.T) {
	m, st, _ := paletteModel(t)
	m.Update(tea.BackgroundColorMsg{Color: lightBg{}})
	if m.th.P != theme.ForBackground(false).P {
		t.Fatal("con fondo claro el tema es claro")
	}
	pressCode(m, tea.KeyF1, 0)
	pressCode(m, tea.KeyTab, 0)
	typeIn(m, "tema")
	pressCode(m, tea.KeyEnter, 0)
	saved, err := st.LoadSettings()
	if err != nil {
		t.Fatal(err)
	}
	if saved.Appearance.Theme != config.ThemeDark {
		t.Fatalf("enter pasa a la siguiente opción y se guarda: %q", saved.Appearance.Theme)
	}
	if m.th.P != theme.ForBackground(true).P {
		t.Error("el tema oscuro se aplica en vivo aunque el fondo sea claro")
	}

	// Un valor escrito se valida.
	pressCode(m, tea.KeyEscape, 0) // limpia la búsqueda
	typeIn(m, "filas por página")
	pressCode(m, tea.KeyEnter, 0)
	pressCode(m, 'u', tea.ModCtrl)
	typeIn(m, "5")
	pressCode(m, tea.KeyEnter, 0)
	if !strings.Contains(m.View().Content, "10") || m.settings.Data.PageRows != config.DefaultPageRows {
		t.Fatalf("fuera de rango no se acepta: %d", m.settings.Data.PageRows)
	}
	pressCode(m, 'u', tea.ModCtrl)
	typeIn(m, "300")
	pressCode(m, tea.KeyEnter, 0)
	if saved, _ := st.LoadSettings(); saved.Data.PageRows != 300 {
		t.Fatalf("un valor válido se guarda: %d", saved.Data.PageRows)
	}
}

func TestPaletaCambiaUnAtajo(t *testing.T) {
	m, _, km := paletteModel(t)
	pressCode(m, tea.KeyF1, 0)
	pressCode(m, tea.KeyTab, tea.ModShift) // a los atajos
	typeIn(m, "agregar (conexión")
	pressCode(m, tea.KeyEnter, 0)
	if !m.palette.Capturing() {
		t.Fatal("enter espera la tecla nueva")
	}
	if cmd := pressCode(m, 'c', tea.ModCtrl); cmd != nil {
		t.Fatal("ctrl+c mientras se espera la tecla no sale de sqlark")
	}
	if !strings.Contains(m.View().Content, "No se cambió") {
		t.Error("ctrl+c es fija")
	}
	pressCode(m, tea.KeyEnter, 0)
	typeIn(m, "n")
	if !strings.Contains(m.View().Content, "No se cambió: n ya es") {
		t.Errorf("una tecla en uso avisa con qué choca\n%s", m.View().Content)
	}
	pressCode(m, tea.KeyEnter, 0)
	typeIn(m, "z")
	user, err := km.LoadKeymap()
	if err != nil {
		t.Fatal(err)
	}
	if got := user["conexiones"]["add"]; len(got) != 1 || got[0] != "z" {
		t.Fatalf("el atajo se guarda en keymap.toml: %v", user)
	}
	// La tecla de la paleta no se puede quitar.
	pressCode(m, tea.KeyEscape, 0)
	typeIn(m, "paleta")
	pressCode(m, 'd', tea.ModAlt)
	if k := m.keys.Keys("global", "palette"); len(k) != 1 || k[0] != "f1" || !strings.Contains(m.View().Content, "La paleta necesita una tecla") {
		t.Fatalf("alt+d no deja la paleta sin tecla: %v", k)
	}
	pressCode(m, tea.KeyEscape, 0)
	pressCode(m, tea.KeyEscape, 0)
	if m.palette != nil {
		t.Fatal("esc cierra la paleta")
	}
	typeIn(m, "z")
	if !strings.Contains(m.View().Content, "Agregar") {
		t.Error("la tecla nueva abre el menú de agregar")
	}
}

// lightBg es un color de fondo claro para las pruebas.
type lightBg struct{}

func (lightBg) RGBA() (r, g, b, a uint32) { return 0xffff, 0xffff, 0xffff, 0xffff }
