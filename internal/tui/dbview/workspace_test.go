// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package dbview

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Abdiel130/sqlark/internal/config"
)

// key manda una tecla con modificadores (alt+1, shift+→…).
func key(m *Model, code rune, mod tea.KeyMod) {
	run(m, m.Update(tea.KeyPressMsg{Code: code, Mod: mod}))
}

// copied manda una tecla y devuelve lo que se copió al portapapeles.
func copied(t *testing.T, m *Model, k string) string {
	t.Helper()
	cmd := m.Update(tea.KeyPressMsg{Code: rune(k[0]), Text: k})
	if cmd == nil {
		t.Fatalf("%s no copió nada", k)
	}
	return fmt.Sprint(cmd())
}

func tabNamesOf(m *Model) []string {
	var out []string
	for _, t := range m.tabs {
		out = append(out, t.table)
	}
	return out
}

func TestSeguirRelacionAbreOtraPestanaYVuelve(t *testing.T) {
	m := open(t, 160, 36, Options{Table: "reservaciones"})
	v := m.view()
	press(m, "j", "j", "j")
	v.col = v.schema.Col("huesped_id")
	id := v.res.Rows[3][v.col].S
	press(m, ">")
	if got := tabNamesOf(m); len(got) != 2 || got[1] != "huespedes" {
		t.Fatalf("> abre la referencia en otra pestaña: %v", got)
	}
	if h := m.mustTable(t, "huespedes"); h.where != "id = "+id {
		t.Fatalf("filtrada en la fila: %q", h.where)
	}
	if s := screen(m); !strings.Contains(s, "reservaciones") || !strings.Contains(s, "huespedes · id = "+id) {
		t.Errorf("la franja muestra las dos pestañas:\n%s", s)
	}
	press(m, "<")
	if r := m.mustTable(t, "reservaciones"); r.row != 3 || r != v {
		t.Fatalf("< regresa a la pestaña de origen tal como estaba: fila %d", r.row)
	}
	press(m, ">")
	if len(m.tabs) != 2 || m.table != "huespedes" {
		t.Errorf("la misma referencia no se repite: pasa a su pestaña %v", tabNamesOf(m))
	}
	// Desde Relaciones también abre otra pestaña.
	press(m, "<", "4")
	for i, r := range v.schema.Relations {
		if r.Incoming && r.Table == "pagos" {
			v.lcur[tabRelations] = i
		}
	}
	press(m, "enter")
	if got := tabNamesOf(m); len(got) != 3 || got[1] != "pagos" || m.table != "pagos" {
		t.Errorf("la relación se abre junto a la pestaña de origen: %v", got)
	}
}

func TestCtrlEnterAbreLaTablaEnOtraPestana(t *testing.T) {
	m := open(t, 160, 36, Options{Table: "reservaciones"})
	first := m.view()
	press(m, "tab", "j", "j")
	if m.table == "reservaciones" {
		t.Fatal("al recorrer la lista, la pestaña muestra cada tabla")
	}
	browsed := m.side.current()
	press(m, "ctrl+enter")
	if got := tabNamesOf(m); len(got) != 2 || got[0] != "reservaciones" || got[1] != browsed {
		t.Fatalf("ctrl+⏎ abre la elegida en otra pestaña y la actual conserva la suya: %v", got)
	}
	if m.focus != focusMain || m.tabs[0].views["reservaciones"] != first {
		t.Error("la pestaña original sigue igual y el foco va a la nueva")
	}
	// Desde la búsqueda, igual.
	press(m, "tab", "/", "pagos", "ctrl+enter")
	if got := tabNamesOf(m); len(got) != 3 || got[2] != "pagos" {
		t.Errorf("desde la búsqueda también: %v", got)
	}
}

func TestTeclasDePestanas(t *testing.T) {
	m := open(t, 160, 36, Options{Table: "reservaciones"})
	press(m, "ctrl+t")
	if len(m.tabs) != 2 || m.table != "" || m.focus != focusTables {
		t.Fatalf("ctrl+t abre una pestaña vacía con el foco en la lista: %v", tabNamesOf(m))
	}
	if !strings.Contains(screen(m), "nueva pestaña") {
		t.Error("la pestaña vacía se ve en la franja")
	}
	press(m, "/", "pagos", "enter")
	m.mustTable(t, "pagos")
	key(m, '1', tea.ModAlt)
	m.mustTable(t, "reservaciones")
	key(m, tea.KeyRight, tea.ModAlt)
	m.mustTable(t, "pagos")
	key(m, tea.KeyRight, tea.ModAlt)
	m.mustTable(t, "reservaciones")
	press(m, "ctrl+w")
	if got := tabNamesOf(m); len(got) != 1 || got[0] != "pagos" {
		t.Fatalf("ctrl+w cierra la pestaña: %v", got)
	}
	press(m, "ctrl+w")
	if len(m.tabs) != 1 || m.table != "" {
		t.Error("la última pestaña no se cierra: se vacía")
	}
}

func TestCerrarPestanaNoPierdeCambios(t *testing.T) {
	m := open(t, 160, 36, Options{Table: "productos"})
	press(m, "ctrl+t", "/", "productos", "ctrl+enter")
	if len(m.tabs) != 3 {
		t.Fatalf("tres pestañas: %v", tabNamesOf(m))
	}
	press(m, "d")
	if m.tabs[0].views["productos"].pend.count() != 1 {
		t.Fatal("los cambios son de la tabla: todas sus pestañas los ven")
	}
	press(m, "ctrl+w")
	key(m, '1', tea.ModAlt)
	if m.view().pend.count() != 1 {
		t.Error("cerrar una pestaña no descarta los cambios de su tabla")
	}
	press(m, "ctrl+s", "enter")
	if m.view().pend.count() != 0 || m.view().res.Total != 41 {
		t.Errorf("se guardan desde cualquier pestaña: %d", m.view().res.Total)
	}
}

func TestEspacioDeTrabajoSeGuardaYSeRestaura(t *testing.T) {
	prefs := config.NewMemoryPrefs()
	m := open(t, 160, 36, Options{Table: "reservaciones", Prefs: prefs})
	v := m.view()
	press(m, "/", "estado = 'cerrada'", "enter", "j", "j", "j", "j", "l", "l")
	key(m, tea.KeyRight, tea.ModShift)
	press(m, "+", "space")
	col := v.schema.Columns[v.col].Name
	v.col = v.schema.Col("huesped_id")
	press(m, ">")
	press(m, "q")
	if _, ok := m.modal.(*spaceModal); !ok {
		t.Fatal("al salir pregunta si guardar el espacio")
	}
	s := screen(m)
	for _, want := range []string{"¿Guardar el espacio de trabajo?", "reservaciones", "estado = 'cerrada'", "huespedes"} {
		if !strings.Contains(s, want) {
			t.Errorf("la pregunta muestra las pestañas: falta %q\n%s", want, s)
		}
	}
	press(m, "enter")
	if !m.Closed() {
		t.Fatal("⏎ guarda y sale")
	}

	m2 := open(t, 160, 36, Options{Prefs: prefs})
	if got := tabNamesOf(m2); len(got) != 2 || got[0] != "reservaciones" || got[1] != "huespedes" || m2.table != "huespedes" {
		t.Fatalf("al volver se abren las mismas pestañas con la misma al frente: %v %q", got, m2.table)
	}
	if !strings.Contains(m2.toast.text, "Espacio restaurado · 2 pestañas") {
		t.Error("avisa que restauró el espacio")
	}
	press(m2, "<")
	r := m2.mustTable(t, "reservaciones")
	if r.where != "estado = 'cerrada'" || r.row != 4 || !m2.record || r.adjust[r.schema.Col(col)] != 4 {
		t.Errorf("la pestaña conserva filtro, fila, ficha y anchos: %q fila %d ficha %v ajuste %v", r.where, r.row, m2.record, r.adjust)
	}
	if len(r.sel) != 2 {
		t.Errorf("y las columnas elegidas: %v", r.sel)
	}

	// Si no se guarda, la próxima vez empieza de cero.
	press(m2, "q", "n")
	m3 := open(t, 160, 36, Options{Prefs: prefs})
	if len(m3.tabs) != 1 || m3.table != m3.side.firstTable() {
		t.Errorf("sin guardar, empieza vacío: %v", tabNamesOf(m3))
	}
}

func TestAbrirTablaConEspacioGuardado(t *testing.T) {
	prefs := config.NewMemoryPrefs()
	m := open(t, 160, 36, Options{Table: "reservaciones", Prefs: prefs})
	press(m, "tab", "/", "pagos", "ctrl+enter", "q", "enter")
	// Abrir desde el árbol una tabla que ya estaba: pasa a su pestaña.
	m2 := open(t, 160, 36, Options{Table: "reservaciones", Prefs: prefs})
	if len(m2.tabs) != 2 || m2.table != "reservaciones" || m2.focus != focusMain {
		t.Errorf("pasa a la pestaña que ya tenía la tabla: %v %q", tabNamesOf(m2), m2.table)
	}
	// Una que no estaba: se agrega.
	m3 := open(t, 160, 36, Options{Table: "huespedes", Prefs: prefs})
	if got := tabNamesOf(m3); len(got) != 3 || m3.table != "huespedes" {
		t.Errorf("se agrega al espacio: %v", got)
	}
}

func TestCopiarCeldaColumnasElegidasYFila(t *testing.T) {
	m := open(t, 160, 36, Options{Table: "reservaciones"})
	v := m.view()
	press(m, "l")
	if got := copied(t, m, "c"); got != v.res.Rows[0][1].S {
		t.Errorf("c copia la celda: %q", got)
	}
	key(m, tea.KeyRight, tea.ModShift)
	key(m, tea.KeyRight, tea.ModShift)
	if len(v.sel) != 3 || !v.sel[1] || !v.sel[3] || v.col != 3 {
		t.Fatalf("shift+→ elige columnas: %v (cursor %d)", v.sel, v.col)
	}
	if s := screen(m); !strings.Contains(s, "copiar 3 columnas") {
		t.Errorf("el pie dice qué copia c:\n%s", s)
	}
	press(m, "j")
	want := strings.Join([]string{v.schema.Columns[1].Name, v.schema.Columns[2].Name, v.schema.Columns[3].Name}, "\t") + "\n" +
		strings.Join([]string{v.res.Rows[1][1].S, v.res.Rows[1][2].S, v.res.Rows[1][3].S}, "\t")
	if got := copied(t, m, "c"); got != want {
		t.Errorf("c copia las columnas elegidas de la fila del cursor:\n%q\n%q", got, want)
	}
	if got := copied(t, m, "C"); !strings.HasPrefix(got, "id\t") || strings.Count(got, "\t") != 2*(len(v.schema.Columns)-1) {
		t.Errorf("C copia la fila completa: %q", got)
	}
	// m suelta una columna; esc quita la selección.
	press(m, "m")
	if len(v.sel) != 2 || v.sel[3] {
		t.Errorf("m suelta la columna del cursor: %v", v.sel)
	}
	press(m, "esc")
	if len(v.sel) != 0 || m.focus != focusMain {
		t.Error("esc quita la selección antes que salir de los datos")
	}
	// En el registro, shift+↓ elige hacia abajo.
	press(m, "v")
	key(m, tea.KeyDown, tea.ModShift)
	if len(v.sel) != 2 {
		t.Errorf("en el registro las columnas se eligen con shift+↓: %v", v.sel)
	}
	// n y N siguen creando filas (N, copia de la del cursor).
	press(m, "esc", "v", "N")
	if m.edit == nil || v.rowMark(0) != markAdded {
		t.Error("N agrega una copia de la fila")
	}
}

func TestRatonEnPestanasYSeleccion(t *testing.T) {
	m := open(t, 160, 36, Options{Table: "reservaciones"})
	v := m.view()
	g := m.geom()
	// Shift+clic (o alt+clic) elige columnas sin mover la fila.
	slots := m.slots(v, g.grid.w)
	for _, s := range slots[2:4] {
		run(m, m.Update(tea.MouseClickMsg{X: g.grid.x + s.x + 1, Y: g.grid.y + 2, Button: tea.MouseLeft, Mod: tea.ModShift}))
	}
	if len(v.sel) != 3 || !v.sel[0] || !v.sel[slots[2].c] || !v.sel[slots[3].c] {
		t.Fatalf("shift+clic agrega columnas a la del cursor: %v", v.sel)
	}
	run(m, m.Update(tea.MouseClickMsg{X: g.grid.x + slots[3].x + 1, Y: g.grid.y + 2, Button: tea.MouseLeft, Mod: tea.ModAlt}))
	if v.sel[slots[3].c] {
		t.Error("otra vez la quita")
	}
	// Clic medio en la lista: abre la tabla en otra pestaña.
	for i, r := range m.side.rows {
		if r.table == "pagos" {
			run(m, m.Update(tea.MouseClickMsg{X: g.side.x + 4, Y: g.side.y + 3 + i - m.side.off, Button: tea.MouseMiddle}))
		}
	}
	if got := tabNamesOf(m); len(got) != 2 || m.table != "pagos" {
		t.Fatalf("clic medio en una tabla la abre en otra pestaña: %v", got)
	}
	// Clic en la franja: cambia de pestaña; en el «+», abre otra; clic medio cierra.
	items, _, _ := m.stripLayout(g.strip.w)
	clickAt(m, g.strip.x+items[0].x+2, g.strip.y)
	m.mustTable(t, "reservaciones")
	items, _, _ = m.stripLayout(g.strip.w)
	clickAt(m, g.strip.x+items[len(items)-1].x, g.strip.y)
	if len(m.tabs) != 3 || m.table != "" {
		t.Fatalf("clic en + abre una pestaña vacía: %v", tabNamesOf(m))
	}
	items, _, _ = m.stripLayout(g.strip.w)
	run(m, m.Update(tea.MouseClickMsg{X: g.strip.x + items[1].x + 2, Y: g.strip.y, Button: tea.MouseMiddle}))
	if got := tabNamesOf(m); len(got) != 2 || got[1] != "" {
		t.Errorf("clic medio en una pestaña la cierra: %v", got)
	}
	// La × de la pestaña del frente la cierra.
	items, _, _ = m.stripLayout(g.strip.w)
	for _, it := range items {
		if it.closeX >= 0 {
			clickAt(m, g.strip.x+it.closeX, g.strip.y)
		}
	}
	if len(m.tabs) != 1 {
		t.Errorf("× cierra la pestaña: %v", tabNamesOf(m))
	}
}

func TestMuchasPestanasCabenEnLaFranja(t *testing.T) {
	for _, w := range []int{70, 100, 160} {
		m := open(t, w, 30, Options{Table: "reservaciones"})
		for _, name := range []string{"pagos", "huespedes", "habitaciones", "productos", "tipos_habitacion", "bitacora", "ajustes", "importaciones", "pagos", "huespedes", "pagos"} {
			run(m, m.openTab(name, "", false, false))
		}
		key(m, '3', tea.ModAlt)
		for i, l := range m.Lines() {
			if lw := ansi.StringWidth(l); lw != w {
				t.Fatalf("%d: la línea %d mide %d\n%s", w, i, lw, ansi.Strip(l))
			}
		}
		strip := ansi.Strip(m.Lines()[2])
		if !strings.Contains(strip, "habitaciones") && !strings.Contains(strip, "habitacio") {
			t.Errorf("%d: la pestaña del frente siempre se ve: %q", w, strip)
		}
		if w < 160 && !strings.Contains(strip, "›") {
			t.Errorf("%d: las escondidas se cuentan: %q", w, strip)
		}
	}
}
