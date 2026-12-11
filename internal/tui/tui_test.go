// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package tui

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Abdiel130/sqlark/internal/config"
	"github.com/Abdiel130/sqlark/internal/driver"
	_ "github.com/Abdiel130/sqlark/internal/drivers/all"
	"github.com/Abdiel130/sqlark/internal/tui/home"
	"github.com/Abdiel130/sqlark/internal/vault"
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

// drain corre las tareas en orden y entrega sus resultados (sin cuadros).
func drain(m *model, cmd tea.Cmd) {
	queue := []tea.Cmd{cmd}
	for len(queue) > 0 {
		c := queue[0]
		queue = queue[1:]
		if c == nil {
			continue
		}
		switch msg := c().(type) {
		case nil, frameMsg:
		case tea.BatchMsg:
			queue = append(queue, msg...)
		default:
			_, next := m.Update(msg)
			queue = append(queue, next)
		}
	}
}

// TestAbrirUnaBaseYVolver: Enter en una conexión abre la vista de base con
// el telón; q vuelve a las conexiones cerrándolo sobre la misma fila.
func TestAbrirUnaBaseYVolver(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	f, err := home.Demo(root, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	// La vista abre la base real: se le pone una tabla al SQLite de la
	// demostración.
	path := filepath.Join(root, "datos/inventario.sqlite")
	d, err := driver.ByPath(path)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := driver.Open(context.Background(), d, driver.ConnConfig{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	_, err = conn.(driver.Querier).Exec(context.Background(), driver.Statement{
		SQL: "CREATE TABLE productos (id INTEGER PRIMARY KEY, nombre TEXT); INSERT INTO productos (nombre) VALUES ('taladro')"})
	_ = conn.Close()
	if err != nil {
		t.Fatal(err)
	}
	m := newModel(Options{Version: "0.0.0", NoSplash: true, Store: config.NewMemoryStore(f)})
	m.poll = false // run entrega las esperas de inmediato: el reloj no pararía
	t.Cleanup(func() { _ = m.home.Close() })
	m.Init()
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 32})
	for range 60 {
		if n := m.home.Selected(); n != nil && n.Name == "inventario-casa" {
			break
		}
		m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	}
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	drain(m, cmd)
	if m.db == nil || m.curtain == nil || !m.curtain.opening {
		t.Fatal("Enter abre la vista de base con la transición")
	}
	if v := m.View(); v.MouseMode != tea.MouseModeCellMotion || !strings.Contains(v.WindowTitle, "inventario-casa") {
		t.Error("el ratón está activo y el título dice qué base está abierta")
	}
	m.Update(frameMsg(m.curtain.start.Add(openDur / 2)))
	if lines := m.screen(); len(lines) != 32 {
		t.Fatalf("a media transición la pantalla mide la terminal: %d", len(lines))
	}
	m.Update(frameMsg(m.curtain.start.Add(openDur)))
	if m.curtain != nil {
		t.Fatal("la transición termina")
	}
	if v := ansi.Strip(m.View().Content); !strings.Contains(v, "productos") || !strings.Contains(v, "taladro") ||
		strings.Contains(v, "datos de ejemplo") {
		t.Errorf("se ve la vista de base con los datos reales:\n%s", v)
	}
	m.Update(tea.KeyPressMsg{Code: 'q', Text: "q"})
	if m.db == nil || !strings.Contains(ansi.Strip(m.View().Content), "¿Guardar el espacio de trabajo?") {
		t.Fatal("q pregunta si guardar el espacio de trabajo")
	}
	m.Update(tea.KeyPressMsg{Code: 'n', Text: "n"})
	if m.db != nil || m.curtain == nil || m.curtain.opening {
		t.Fatal("al responder, vuelve a las conexiones cerrando el telón")
	}
	m.Update(frameMsg(m.curtain.start.Add(closeDur)))
	if m.curtain != nil || !strings.Contains(ansi.Strip(m.View().Content), "inventario-casa") {
		t.Error("de vuelta en la pantalla principal")
	}
	if _, cmd := m.Update(tea.KeyPressMsg{Code: 'q', Text: "q"}); cmd == nil {
		t.Error("en la pantalla principal, q sale")
	}
}

func newTestVault(t *testing.T, cache *vault.MemoryCache) *vault.Vault {
	t.Helper()
	v := vault.New(filepath.Join(t.TempDir(), "vault.enc"), cache, time.Hour)
	if err := v.Create("maestra-123456"); err != nil {
		t.Fatal(err)
	}
	return v
}

func typeGate(m *model, s string) {
	for _, r := range s {
		m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

func TestBovedaDesbloqueoSplashYHome(t *testing.T) {
	cache := vault.NewMemoryCache()
	v := newTestVault(t, cache)
	_ = v.Lock() // fuerza a pedir contraseña al abrir

	m := newModel(Options{Version: "0.0.0", Store: config.NewMemoryStore(nil), Vault: v})
	m.Init()
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	if m.gate == nil || m.splash != nil {
		t.Fatalf("con bóveda bloqueada debe abrir primero el gate: gate=%v splash=%v", m.gate, m.splash)
	}

	typeGate(m, "maestra-123456")
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	drain(m, cmd)

	// Avanzar la disolución del input hasta que arranque el splash.
	now := time.Now()
	for i := 0; m.gate != nil && i < 40; i++ {
		now = now.Add(30 * time.Millisecond)
		m.Update(frameMsg(now))
	}
	if m.gate != nil || m.splash == nil {
		t.Fatalf("tras disolverse el input debe nacer el splash: gate=%v splash=%v", m.gate, m.splash)
	}

	// Saltar y terminar el splash hasta llegar a home.
	m.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
	for i := 0; m.splash != nil && i < 100; i++ {
		m.Update(frameMsg(m.start.Add(time.Duration(i) * 50 * time.Millisecond)))
	}
	if m.splash != nil {
		t.Fatal("el splash no terminó")
	}
	if !strings.Contains(ansi.Strip(m.View().Content), "Aún no hay conexiones") {
		t.Error("tras el splash se ve la pantalla principal")
	}
}

func TestBovedaTresErroresCierraConCRT(t *testing.T) {
	cache := vault.NewMemoryCache()
	v := newTestVault(t, cache)
	_ = v.Lock()

	m := newModel(Options{Version: "0.0.0", Store: config.NewMemoryStore(nil), Vault: v})
	m.Init()
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})

	for range 3 {
		typeGate(m, "equivocada")
		_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		drain(m, cmd)
	}

	now := time.Now()
	var quitCmd tea.Cmd
	for i := 0; m.gate != nil && i < 50; i++ {
		now = now.Add(40 * time.Millisecond)
		_, quitCmd = m.Update(frameMsg(now))
	}
	if m.gate != nil || m.exitErr == nil || quitCmd == nil {
		t.Fatalf("al 3er error debe terminar el apagado CRT y cerrar con error: gate=%v exitErr=%v quitCmd=%v", m.gate, m.exitErr, quitCmd)
	}
}

func TestBovedaYaDesbloqueadaOmiteGateYBloqueaConL(t *testing.T) {
	cache := vault.NewMemoryCache()
	v := newTestVault(t, cache)

	// Con la llave en el agente, omite el gate directo a home (NoSplash=true).
	m := newModel(Options{Version: "0.0.0", NoSplash: true, Store: config.NewMemoryStore(nil), Vault: v})
	m.Init()
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	if m.gate != nil || m.splash != nil {
		t.Fatalf("ya desbloqueada y --no-splash debe ir directo a home")
	}

	// Pulsar L en home bloquea la bóveda y abre el gate.
	m.Update(tea.KeyPressMsg{Code: 'L', Text: "L"})
	if m.gate == nil || v.IsUnlocked() {
		t.Fatalf("L debe bloquear la bóveda y abrir el gate: gate=%v unlocked=%v", m.gate, v.IsUnlocked())
	}

	typeGate(m, "maestra-123456")
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	drain(m, cmd)

	now := time.Now()
	for i := 0; m.gate != nil && i < 60; i++ {
		now = now.Add(30 * time.Millisecond)
		m.Update(frameMsg(now))
	}
	if m.gate != nil || m.splash != nil || !v.IsUnlocked() {
		t.Fatalf("al desbloquear tras L vuelve directo a home: gate=%v splash=%v unlocked=%v", m.gate, m.splash, v.IsUnlocked())
	}
}
