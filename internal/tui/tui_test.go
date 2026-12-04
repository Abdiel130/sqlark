// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Abdiel130/sqlark/internal/config"
)

// TestDelArranqueALaPantallaPrincipal: una tecla adelanta el splash, al
// terminar se ve la pantalla principal y ya no se piden más cuadros.
func TestDelArranqueALaPantallaPrincipal(t *testing.T) {
	m := newModel(Options{Version: "0.0.0", Store: config.NewMemoryStore(nil)})
	if m.Init() == nil {
		t.Fatal("con splash, Init debe pedir el primer cuadro")
	}
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m.Update(tea.KeyPressMsg{Code: 'x', Text: "x"}) // salta el splash
	if m.splash == nil {
		t.Fatal("la tecla adelanta la salida, no la corta de golpe")
	}
	for i := 0; m.splash != nil && i < 200; i++ {
		m.Update(frameMsg(m.start.Add(time.Duration(i) * 50 * time.Millisecond)))
	}
	if m.splash != nil {
		t.Fatal("el splash no terminó")
	}
	if _, cmd := m.Update(frameMsg(time.Now().Add(time.Hour))); cmd != nil {
		t.Error("en reposo no se deben pedir cuadros")
	}
	v := m.View()
	if !v.AltScreen || v.BackgroundColor == nil {
		t.Error("la vista usa pantalla alterna y pinta el fondo del tema")
	}
	if !strings.Contains(ansi.Strip(v.Content), "Aún no hay conexiones") {
		t.Error("tras el arranque se ve la pantalla principal")
	}
}

func TestSinSplashYSalir(t *testing.T) {
	m := newModel(Options{Version: "0.0.0", NoSplash: true, Store: config.NewMemoryStore(nil)})
	m.Init()
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if m.splash != nil {
		t.Fatal("--no-splash abre directo la pantalla principal")
	}
	if _, cmd := m.Update(tea.KeyPressMsg{Code: 'q', Text: "q"}); cmd == nil {
		t.Error("q debe salir")
	}
}
