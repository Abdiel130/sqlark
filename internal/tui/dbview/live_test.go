// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package dbview

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/Abdiel130/sqlark/internal/config"
	"github.com/Abdiel130/sqlark/internal/data"
	"github.com/Abdiel130/sqlark/internal/driver"
	"github.com/Abdiel130/sqlark/internal/drivers/sqlite"
)

// openLive abre la vista sobre un SQLite real con 1 200 clientes.
func openLive(t *testing.T, o Options) (*Model, *data.DB) {
	t.Helper()
	ctx := context.Background()
	d := sqlite.New()
	c, err := d.Open(ctx, driver.ConnConfig{Path: filepath.Join(t.TempDir(), "vista.db"), Create: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	for _, s := range []string{
		`CREATE TABLE clientes (id INTEGER PRIMARY KEY, nombre TEXT NOT NULL, ciudad TEXT, saldo REAL DEFAULT 0,
			foto BLOB, doble REAL GENERATED ALWAYS AS (saldo * 2) VIRTUAL)`,
		`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 1200)
		 INSERT INTO clientes (id, nombre, ciudad, saldo, foto) SELECT i, 'cliente ' || i,
		 CASE WHEN i % 3 = 0 THEN 'León' ELSE 'Puebla' END, i, CASE WHEN i = 1 THEN X'CAFE' END FROM n`,
	} {
		if _, err := c.(driver.Querier).Exec(ctx, driver.Statement{SQL: s}); err != nil {
			t.Fatal(err)
		}
	}
	db, err := data.Open(c, d.Info(), "main", o.ReadOnly)
	if err != nil {
		t.Fatal(err)
	}
	o.Source = NewLiveSource(db)
	o.Conn, o.Database = "local", "main"
	if o.Table == "" {
		o.Table = "clientes"
	}
	m := open(t, 140, 40, o)
	t.Cleanup(m.Close)
	return m, db
}

// scalar lee un número de la base (con la consola ya sin cursores).
func scalar(t *testing.T, m *Model, db *data.DB, sql string) string {
	t.Helper()
	m.console.release()
	res, err := db.Run(context.Background(), db.Classify(sql))
	if err != nil {
		t.Fatal(err)
	}
	rows, err := res.Cursor.Fetch(1)
	res.Cursor.Close()
	if err != nil || len(rows) == 0 {
		t.Fatalf("%s: %v", sql, err)
	}
	return rows[0][0].S
}

// typeSQL borra el editor y escribe el texto.
func typeSQL(m *Model, sql string) {
	m.console.ta.set("")
	press(m, sql)
}

func keyCode(m *Model, code rune, mod tea.KeyMod) {
	run(m, m.Update(tea.KeyPressMsg{Code: code, Mod: mod}))
}

func TestVistaRealLeeYGuardaEnLaBase(t *testing.T) {
	m, db := openLive(t, Options{})
	v := m.mustTable(t, "clientes")
	if !v.res.More || len(v.res.Rows) != config.DefaultPageRows || v.res.Total != 1200 {
		t.Fatalf("primera página: %d filas, more=%v, total=%d", len(v.res.Rows), v.res.More, v.res.Total)
	}
	s := screen(m)
	for _, want := range []string{"1 200 filas", "cliente 1", "0xcafe"} {
		if !strings.Contains(s, want) {
			t.Errorf("falta %q en la pantalla:\n%s", want, s)
		}
	}
	// Las columnas calculadas y de bytes no se editan.
	v.col = v.schema.Col("doble")
	press(m, "enter")
	if m.edit != nil {
		t.Fatal("la columna calculada no debía abrir el editor")
	}
	v.col = v.schema.Col("ciudad")
	press(m, "enter")
	if m.edit == nil {
		t.Fatal("ciudad se edita")
	}
	m.edit.in.set("Oaxaca")
	press(m, "enter", "ctrl+s")
	if got := scalar(t, m, db, "SELECT ciudad FROM clientes WHERE id = 1"); got != "Oaxaca" {
		t.Fatalf("se guardó %q", got)
	}
	// El filtro usa las reglas del motor.
	v.col = v.schema.Col("ciudad")
	press(m, "f")
	if v.where != "ciudad = 'Oaxaca'" || v.res.Total != 1 {
		t.Errorf("filtro %q → %d filas", v.where, v.res.Total)
	}
}

func TestConsolaLeePorPartes(t *testing.T) {
	m, _ := openLive(t, Options{})
	press(m, "ctrl+e")
	if !m.consoleOn || !strings.Contains(screen(m), "Consola SQL") {
		t.Fatal("ctrl+e abre la consola")
	}
	if m.console.ta.value() != "SELECT * FROM clientes" {
		t.Errorf("la consola empieza con la tabla abierta: %q", m.console.ta.value())
	}
	press(m, "ctrl+r")
	o := m.console.output()
	if o == nil || o.sheet == nil || len(o.sheet.v.res.Rows) != sheetPage || !o.sheet.v.res.More {
		t.Fatalf("resultado: %+v", o)
	}
	if !strings.Contains(screen(m), "500+ filas") {
		t.Errorf("el estado dice que hay más:\n%s", screen(m))
	}
	press(m, "esc") // a los resultados
	keyCode(m, tea.KeyEnd, 0)
	keyCode(m, tea.KeyEnd, 0)
	keyCode(m, tea.KeyEnd, 0)
	if n := len(o.sheet.v.res.Rows); n != 1200 || o.sheet.v.res.More || o.sheet.cursor != nil {
		t.Fatalf("al final: %d filas, more=%v", n, o.sheet.v.res.More)
	}
	if !strings.Contains(screen(m), "1 200 filas") {
		t.Errorf("estado final:\n%s", screen(m))
	}

	// Un guion corre en una transacción: si algo falla no queda nada.
	press(m, "esc")
	typeSQL(m, "DELETE FROM clientes WHERE id < 10; SELECT nada FROM clientes")
	keyCode(m, tea.KeyF5, 0)
	if len(m.console.out) != 1 || m.console.out[0].err == nil || m.console.out[0].stmt.Verb != "SELECT" {
		t.Fatalf("guion: %+v", m.console.out)
	}
	if !strings.Contains(m.toast.text, "se deshizo") || !strings.Contains(screen(m), "Falló la sentencia 2") {
		t.Errorf("aviso: %q\n%s", m.toast.text, screen(m))
	}
	m.console.release()
	press(m, "ctrl+e")
	if m.consoleOn {
		t.Fatal("ctrl+e cierra la consola")
	}
}

func TestProduccionPrevisualizaUpdateYConfirma(t *testing.T) {
	m, db := openLive(t, Options{Production: true})
	press(m, "ctrl+e")
	typeSQL(m, "UPDATE clientes SET saldo = saldo + 1000 WHERE ciudad = 'León' AND id <= 9")
	press(m, "ctrl+r")
	pv, ok := m.modal.(*sqlPreview)
	if !ok {
		t.Fatalf("en producción una escritura abre la vista previa; modal=%T", m.modal)
	}
	s := screen(m)
	for _, want := range []string{"3 filas cambiarían", "saldo antes", "saldo después", "1003", "1009"} {
		if !strings.Contains(s, want) {
			t.Errorf("falta %q en la vista previa:\n%s", want, s)
		}
	}
	if pv.needs() != "" {
		t.Error("con WHERE basta ⏎")
	}
	if got := scalar(t, m, db, "SELECT saldo FROM clientes WHERE id = 3"); got != "3" {
		t.Fatalf("la vista previa escribió: %s", got)
	}
	press(m, "enter")
	if m.modal != nil {
		t.Fatal("⏎ ejecuta")
	}
	o := m.console.output()
	if o.err != nil || o.affected != 3 || o.expected != 3 || !strings.Contains(screen(m), "como se previó") {
		t.Fatalf("ejecución: %+v\n%s", o, screen(m))
	}
	if got := scalar(t, m, db, "SELECT saldo FROM clientes WHERE id = 3"); got != "1003" {
		t.Fatalf("saldo = %s", got)
	}
	// La tabla abierta quedó vieja y se relee al volver.
	if v := m.mustTable(t, "clientes"); !v.stale {
		t.Error("la tabla debía marcarse para releer")
	}
}

func TestProduccionDeleteSinWherePideElNombre(t *testing.T) {
	m, db := openLive(t, Options{Production: true})
	press(m, "ctrl+e")
	typeSQL(m, "DELETE FROM clientes")
	press(m, "ctrl+r")
	pv, ok := m.modal.(*sqlPreview)
	if !ok || pv.needs() != "clientes" {
		t.Fatalf("vista previa: %T", m.modal)
	}
	if s := screen(m); !strings.Contains(s, "1 200 filas se eliminarían") || !strings.Contains(s, "No tiene WHERE") {
		t.Errorf("pantalla:\n%s", s)
	}
	press(m, "enter")
	if m.modal == nil {
		t.Fatal("sin escribir el nombre no se ejecuta")
	}
	press(m, "esc")
	if m.modal != nil || scalar(t, m, db, "SELECT COUNT(*) FROM clientes") != "1200" {
		t.Fatal("esc cancela sin tocar nada")
	}
	press(m, "ctrl+r", "clientes", "enter")
	if got := scalar(t, m, db, "SELECT COUNT(*) FROM clientes"); got != "0" {
		t.Fatalf("quedan %s filas", got)
	}
}

func TestVistaPreviaDeVariasSentencias(t *testing.T) {
	m, db := openLive(t, Options{Production: true})
	press(m, "ctrl+e")
	typeSQL(m, "UPDATE clientes SET ciudad = 'X' WHERE id = 1; SELECT 1; DELETE FROM clientes WHERE id > 1100")
	m.console.ta.row, m.console.ta.col = 0, 0
	keyCode(m, 'p', tea.ModCtrl)
	if pv, ok := m.modal.(*sqlPreview); !ok || len(pv.items) != 1 || pv.items[0].p.Action != data.ActionUpdate {
		t.Fatalf("ctrl+p previsualiza la sentencia del cursor: %T", m.modal)
	}
	press(m, "esc")
	keyCode(m, tea.KeyF5, 0)
	pv, ok := m.modal.(*sqlPreview)
	if !ok || len(pv.items) != 2 {
		t.Fatalf("f5 en producción previsualiza cada escritura: %T", m.modal)
	}
	press(m, "tab")
	if s := screen(m); !strings.Contains(s, "Sentencia 3 de 3") || !strings.Contains(s, "100 filas se eliminarían") {
		t.Errorf("segunda vista previa:\n%s", s)
	}
	press(m, "enter")
	if len(m.console.out) != 3 || m.console.out[0].expected != 1 || m.console.out[2].affected != 100 {
		t.Fatalf("resultados: %+v", m.console.out)
	}
	if got := scalar(t, m, db, "SELECT COUNT(*) FROM clientes"); got != "1100" {
		t.Fatalf("quedan %s", got)
	}
	// ctrl+p en una lectura solo avisa.
	typeSQL(m, "SELECT 1")
	keyCode(m, 'p', tea.ModCtrl)
	if m.modal != nil || !strings.Contains(m.toast.text, "no cambia nada") {
		t.Errorf("ctrl+p en un SELECT: %T %q", m.modal, m.toast.text)
	}
}

func TestVistaPreviaCambiaAFilasYTablaCompletas(t *testing.T) {
	m, db := openLive(t, Options{Production: true})
	press(m, "ctrl+e")
	typeSQL(m, "UPDATE clientes SET saldo = saldo + 1000 WHERE ciudad = 'León' AND id <= 9")
	press(m, "ctrl+r")
	pv, ok := m.modal.(*sqlPreview)
	if !ok {
		t.Fatalf("modal=%T", m.modal)
	}
	if s := screen(m); !strings.Contains(s, "Vista: ") || !strings.Contains(s, "tabla completa") {
		t.Fatalf("falta la línea de vistas:\n%s", s)
	}
	it := pv.items[0]
	press(m, "v")
	if it.scopes[it.scope] != data.ScopeRows || it.current() == nil {
		t.Fatalf("v pasa a filas completas: %+v", it.wide)
	}
	if s := screen(m); !strings.Contains(s, "nombre") || !strings.Contains(s, "cliente 3") || !strings.Contains(s, "1003") {
		t.Errorf("filas completas:\n%s", s)
	}
	press(m, "v")
	s := it.current()
	if it.scopes[it.scope] != data.ScopeTable || s == nil || s.v.res.Rows[0][0].S != "" {
		t.Fatalf("v pasa a la tabla completa")
	}
	press(m, "n")
	if r := s.v.res.Rows[s.v.row]; r[0].S != "cambia" || r[1].S != "3" {
		t.Fatalf("n lleva a la primera fila que cambia: %+v", r)
	}
	if !strings.Contains(screen(m), "siguiente que cambia") {
		t.Errorf("faltan las pistas:\n%s", screen(m))
	}
	press(m, "v")
	if it.scope != 0 || it.current() != it.sheet {
		t.Fatal("v regresa a lo que cambia")
	}
	press(m, "enter")
	if got := scalar(t, m, db, "SELECT saldo FROM clientes WHERE id = 3"); got != "1003" {
		t.Fatalf("saldo = %s", got)
	}
}

func TestVistaPreviaPeligrosaCambiaDeVistaConCtrlT(t *testing.T) {
	m, db := openLive(t, Options{Production: true})
	press(m, "ctrl+e")
	typeSQL(m, "DELETE FROM clientes")
	press(m, "ctrl+r")
	pv := m.modal.(*sqlPreview)
	press(m, "v")
	if pv.items[0].scope != 0 || pv.confirm.value() != "v" {
		t.Fatal("con un nombre por escribir, v va al campo")
	}
	press(m, "ctrl+t")
	if it := pv.items[0]; it.scopes[it.scope] != data.ScopeTable || it.current() == nil {
		t.Fatal("ctrl+t cambia de vista")
	}
	if !strings.Contains(screen(m), "se borra") {
		t.Errorf("la tabla completa marca lo que se borra:\n%s", screen(m))
	}
	press(m, "esc")
	if m.modal != nil || scalar(t, m, db, "SELECT COUNT(*) FROM clientes") != "1200" {
		t.Fatal("esc cancela sin tocar nada")
	}
}
