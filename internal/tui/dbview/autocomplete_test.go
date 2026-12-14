// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package dbview

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/Abdiel130/sqlark/internal/data"
)

// openCompleting abre la consola sobre una base con clientes y pedidos
// (pedidos.cliente_id apunta a clientes.id) y la deja vacía.
func openCompleting(t *testing.T) (*Model, *data.DB) {
	t.Helper()
	m, db := openLive(t, Options{})
	for _, s := range []string{
		`CREATE TABLE pedidos (id INTEGER PRIMARY KEY, cliente_id INTEGER REFERENCES clientes(id), total REAL,
			estado TEXT CHECK (estado IN ('abierto', 'cerrado')))`,
	} {
		if _, err := db.Run(context.Background(), db.Classify(s)); err != nil {
			t.Fatal(err)
		}
	}
	run(m, m.loadTables())
	press(m, "ctrl+e")
	if !m.consoleOn {
		t.Fatal("ctrl+e abre la consola")
	}
	m.console.ta.set("")
	return m, db
}

func popupLabels(m *Model) []string {
	if m.complete == nil || !m.complete.pop.Open() {
		return nil
	}
	var out []string
	for _, it := range m.complete.pop.Result().Items {
		out = append(out, it.Label)
	}
	return out
}

func TestConsolaSugiereAlEscribirYTabConfirma(t *testing.T) {
	m, _ := openCompleting(t)
	press(m, "SELECT nom")
	if l := popupLabels(m); len(l) == 0 || l[0] != "nombre" {
		t.Fatalf("al escribir se abre la lista con la columna: %v", l)
	}
	if !strings.Contains(screen(m), "nombre") {
		t.Error("la lista se ve en pantalla")
	}
	press(m, "tab")
	if got := m.console.ta.value(); got != "SELECT nombre" {
		t.Fatalf("Tab escribe la sugerencia: %q", got)
	}
	press(m, " FROM ")
	l := popupLabels(m)
	if len(l) == 0 || !strings.Contains(strings.Join(l, " "), "pedidos") {
		t.Fatalf("después de FROM se ofrecen las tablas: %v", l)
	}
	press(m, "ped", "enter")
	if got := m.console.ta.value(); got != "SELECT nombre FROM ped\n" {
		t.Errorf("Enter sin elegir con flechas hace salto de línea: %q", got)
	}
}

func TestConsolaFlechasYEnterEligen(t *testing.T) {
	m, _ := openCompleting(t)
	press(m, "SELECT * FROM ")
	first := popupLabels(m)
	if len(first) < 2 {
		t.Fatalf("lista de tablas: %v", first)
	}
	press(m, "down", "enter")
	if got := m.console.ta.value(); got != "SELECT * FROM "+first[1] {
		t.Errorf("Enter escribe la elegida con flechas: %q", got)
	}
	press(m, " ")
	if !m.complete.pop.Open() {
		t.Fatal("después de la tabla se sugiere lo que sigue")
	}
	press(m, "esc")
	if m.complete.pop.Open() || m.focus != focusMain {
		t.Error("esc cierra la lista sin salir de la consola")
	}
}

func TestConsolaUnionPorLlaveForanea(t *testing.T) {
	m, _ := openCompleting(t)
	press(m, "SELECT * FROM pedidos p JOIN ")
	l := popupLabels(m)
	if len(l) == 0 || l[0] != "clientes c ON c.id = p.cliente_id" {
		t.Fatalf("la unión por llave foránea va primero (la estructura llega aparte): %v", l)
	}
	press(m, "tab", " WHERE p.est")
	if l := popupLabels(m); len(l) == 0 || l[0] != "estado" {
		t.Fatalf("columnas del alias: %v", l)
	}
}

func TestConsolaClicYRuedaSobreLaLista(t *testing.T) {
	m, _ := openCompleting(t)
	press(m, "SELECT * FROM ")
	scr := strings.Split(screen(m), "\n")
	y, x := -1, -1
	for i, l := range scr {
		// La de la lista flotante, no la del panel de tablas.
		if j := strings.LastIndex(l, "≡ pedidos"); j >= 0 && len([]rune(l[:j])) > 40 {
			y, x = i, len([]rune(l[:j]))+2
		}
	}
	if y < 0 {
		t.Fatal("la tabla pedidos se ve en la lista")
	}
	sel, _ := m.complete.pop.Selected()
	run(m, m.Update(tea.MouseWheelMsg{X: x, Y: y, Button: tea.MouseWheelDown}))
	if now, _ := m.complete.pop.Selected(); now.Label == sel.Label {
		t.Error("la rueda sobre la lista cambia la elección")
	}
	clickAt(m, x, y)
	if got := m.console.ta.value(); got != "SELECT * FROM pedidos" {
		t.Errorf("el clic escribe la sugerencia: %q", got)
	}
	press(m, " ")
	clickAt(m, 0, 0)
	if m.complete.pop.Open() {
		t.Error("un clic fuera cierra la lista")
	}
}

func TestConsolaTabSinListaSangra(t *testing.T) {
	m, _ := openCompleting(t)
	press(m, "tab")
	if got := m.console.ta.value(); got != jsonIndent {
		t.Errorf("Tab al inicio sangra: %q", got)
	}
	m.console.ta.set("")
	press(m, "SELECT * FROM clientes", "tab")
	if got := m.console.ta.value(); got != "SELECT * FROM clientes"+jsonIndent {
		t.Errorf("con la palabra ya completa, Tab sangra: %q", got)
	}
}

func TestBarraSugiereColumnasYValores(t *testing.T) {
	m, _ := openLive(t, Options{})
	press(m, "/", "ciu")
	if l := popupLabels(m); len(l) == 0 || l[0] != "ciudad" {
		t.Fatalf("la barra sugiere columnas: %v", l)
	}
	if !strings.Contains(screen(m), "ciudad") {
		t.Error("se ve la lista y lo que falta escribir")
	}
	press(m, "tab")
	if got := m.view().whereIn.value(); got != "ciudad" {
		t.Fatalf("Tab escribe la columna: %q", got)
	}
	press(m, " ")
	if l := popupLabels(m); len(l) == 0 || !strings.Contains(strings.Join(l, " "), "LIKE") {
		t.Errorf("después de la columna, los operadores: %v", l)
	}
	press(m, "esc")
	if m.complete.pop.Open() || m.focus != focusBar {
		t.Error("el primer esc solo cierra la lista")
	}
	press(m, "esc")
	if m.focus != focusMain {
		t.Error("el segundo esc sale de la barra como siempre")
	}
}
