// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package dbview

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/Abdiel130/sqlark/internal/config"
	"github.com/Abdiel130/sqlark/internal/tui/keys"
)

func TestHistorialGuardaLoQueSeEjecuta(t *testing.T) {
	q := config.NewMemoryQueryLog()
	m, _ := openLive(t, Options{Queries: q})
	press(m, "ctrl+e")
	typeSQL(m, "SELECT * FROM clientes")
	press(m, "ctrl+r")
	m.console.release()
	press(m, "ctrl+r")
	m.console.release()
	typeSQL(m, "SELECT nada FROM clientes")
	press(m, "ctrl+r")
	typeSQL(m, "UPDATE clientes SET saldo = 1 WHERE id = 1; SELECT * FROM clientes WHERE id = 1")
	keyCode(m, tea.KeyF5, 0)
	m.console.release()

	list, err := q.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 {
		t.Fatalf("tres consultas distintas (la repetida se junta): %+v", list)
	}
	script, bad, sel := list[0], list[1], list[2]
	if sel.SQL != "SELECT * FROM clientes" || sel.Count != 2 || sel.Conn != "local" || sel.DB != "main" || sel.Err != "" || sel.Rows != sheetPage {
		t.Errorf("la consulta repetida: %+v", sel)
	}
	if bad.Err == "" || !strings.Contains(bad.SQL, "nada") {
		t.Errorf("la que falló guarda su error: %+v", bad)
	}
	if !strings.Contains(script.SQL, "UPDATE clientes") || !strings.Contains(script.SQL, "WHERE id = 1;") || script.Count != 1 {
		t.Errorf("un guion es una sola entrada con todas sus sentencias: %+v", script)
	}
}

func TestHistorialApagadoNoGuarda(t *testing.T) {
	q := config.NewMemoryQueryLog()
	st := config.DefaultSettings()
	st.History.Enabled = false
	m, _ := openLive(t, Options{Queries: q, Settings: st})
	press(m, "ctrl+e", "ctrl+r")
	m.console.release()
	if list, _ := q.List(); len(list) != 0 {
		t.Fatalf("con el historial apagado no se guarda nada: %+v", list)
	}
}

func TestHistorialAltFlechasRecorrenYRegresanElBorrador(t *testing.T) {
	q := config.NewMemoryQueryLog()
	for _, sql := range []string{"SELECT 1", "SELECT 2"} {
		_ = q.Add(config.QueryEntry{Conn: "local", DB: "main", SQL: sql, Count: 1})
	}
	_ = q.Add(config.QueryEntry{Conn: "otra", DB: "main", SQL: "SELECT de otra", Count: 1})
	m, _ := openLive(t, Options{Queries: q})
	press(m, "ctrl+e")
	typeSQL(m, "SELECT borrador")
	keyCode(m, tea.KeyUp, tea.ModAlt)
	if got := m.console.ta.value(); got != "SELECT 2" {
		t.Fatalf("alt+↑ trae la más reciente de esta base: %q", got)
	}
	keyCode(m, tea.KeyUp, tea.ModAlt)
	keyCode(m, tea.KeyUp, tea.ModAlt) // ya no hay más viejas: se queda
	if got := m.console.ta.value(); got != "SELECT 1" {
		t.Fatalf("alt+↑ sigue a la anterior y no pasa a otras bases: %q", got)
	}
	keyCode(m, tea.KeyDown, tea.ModAlt)
	keyCode(m, tea.KeyDown, tea.ModAlt)
	if got := m.console.ta.value(); got != "SELECT borrador" {
		t.Fatalf("alt+↓ al final regresa el borrador: %q", got)
	}
}

func TestHistorialF2BuscaYLlevaAlEditor(t *testing.T) {
	q := config.NewMemoryQueryLog()
	for _, sql := range []string{"SELECT * FROM pagos", "SELECT * FROM clientes WHERE ciudad = 'León'"} {
		_ = q.Add(config.QueryEntry{Conn: "local", DB: "main", SQL: sql, Count: 1})
	}
	_ = q.Add(config.QueryEntry{Conn: "otra", DB: "ventas", SQL: "SELECT * FROM facturas", Count: 1})
	m, _ := openLive(t, Options{Queries: q})
	keyCode(m, tea.KeyF2, 0)
	h, ok := m.modal.(*historyModal)
	if !ok || !m.consoleOn {
		t.Fatal("F2 abre la consola y el historial")
	}
	if len(h.shown) != 2 || !strings.Contains(screen(m), "Historial de main") {
		t.Fatalf("abre filtrado a esta base: %d\n%s", len(h.shown), screen(m))
	}
	press(m, "tab")
	if len(h.shown) != 3 || !strings.Contains(screen(m), "ventas") {
		t.Fatalf("tab cambia a todas las bases: %d", len(h.shown))
	}
	press(m, "león")
	if len(h.shown) != 1 {
		t.Fatalf("la búsqueda filtra: %d", len(h.shown))
	}
	press(m, "enter")
	if m.modal != nil || m.console.ta.value() != "SELECT * FROM clientes WHERE ciudad = 'León'" {
		t.Fatalf("enter lleva la consulta al editor: %q", m.console.ta.value())
	}
}

func TestCtrlQSaleSinPreguntarPorElEspacio(t *testing.T) {
	prefs := config.NewMemoryPrefs()
	m := open(t, 160, 36, Options{Table: "reservaciones", Prefs: prefs})
	press(m, "ctrl+q")
	if !m.Closed() || m.modal != nil {
		t.Fatal("ctrl+q sale directo")
	}
	if m.base.Space != nil {
		t.Fatal("por omisión no guarda el espacio")
	}

	st := config.DefaultSettings()
	st.Exit.QuitSpace = config.QuitSaveSpace
	m = open(t, 160, 36, Options{Table: "reservaciones", Prefs: prefs, Settings: st})
	press(m, "ctrl+q")
	if !m.Closed() {
		t.Fatal("ctrl+q sale directo")
	}
	m2 := open(t, 160, 36, Options{Prefs: prefs})
	if got := tabNamesOf(m2); len(got) != 1 || got[0] != "reservaciones" {
		t.Fatalf("con «guardar» se guarda el espacio: %v", got)
	}
}

func TestCtrlQConCambiosPreguntaSoloPorEllos(t *testing.T) {
	m := open(t, 140, 36, Options{Table: "productos"})
	press(m, "d", "ctrl+q")
	lc, ok := m.modal.(*leaveConfirm)
	if !ok || !lc.quit || m.Closed() {
		t.Fatal("con cambios pendientes ctrl+q pregunta")
	}
	press(m, "D")
	if !m.Closed() || m.modal != nil {
		t.Fatal("al descartar sale sin preguntar por el espacio")
	}
}

func TestAtajoCambiadoMandaEnLaRejilla(t *testing.T) {
	km, errs := keys.New(config.Keymap{"datos": {"filter_value": {"z"}}})
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	m := open(t, 140, 36, Options{Table: "reservaciones", Keys: km})
	v := m.view()
	v.col = v.schema.Col("canal")
	press(m, "f")
	if v.where != "" {
		t.Fatalf("f ya no filtra: %q", v.where)
	}
	if !strings.Contains(screen(m), "z este valor") {
		t.Errorf("el pie muestra la tecla nueva\n%s", screen(m))
	}
	press(m, "z")
	if !strings.HasPrefix(v.where, "canal = ") {
		t.Fatalf("z filtra por el valor: %q", v.where)
	}
	press(m, "?")
	if !strings.Contains(screen(m), "z") || !strings.Contains(screen(m), "filtrar, excluir este valor") {
		t.Errorf("la ayuda muestra la tecla nueva\n%s", screen(m))
	}
}

func TestRunDesdeLaPaleta(t *testing.T) {
	m := open(t, 140, 36, Options{Table: "reservaciones"})
	m.focus = focusMain
	if m.Commands() != keys.Data {
		t.Fatalf("en la rejilla los comandos son los de datos: %q", m.Commands())
	}
	a, _ := m.keys().Lookup(keys.Data, "vertical")
	run(m, m.Run(a))
	if !m.view().vertical {
		t.Error("la paleta corre la acción")
	}
	press(m, "?")
	if m.Commands() != "" {
		t.Error("con una ventana abierta no hay comandos")
	}
}
