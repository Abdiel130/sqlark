// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package dbview

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/Abdiel130/sqlark/internal/data"
	"github.com/Abdiel130/sqlark/internal/driver"
	"github.com/Abdiel130/sqlark/internal/drivers/sqlite"
	"github.com/Abdiel130/sqlark/internal/schema"
)

// openStructure abre la vista sobre un SQLite real con la estructura
// editable en el modo indicado.
func openStructure(t *testing.T, mode schema.Mode) (*Model, driver.Conn) {
	t.Helper()
	ctx := context.Background()
	d := sqlite.New()
	c, err := d.Open(ctx, driver.ConnConfig{Path: filepath.Join(t.TempDir(), "estructura.db"), Create: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	for _, s := range []string{
		"CREATE TABLE clientes (id INTEGER PRIMARY KEY, nombre TEXT NOT NULL)",
		"CREATE TABLE pagos (id INTEGER PRIMARY KEY, cliente_id INTEGER REFERENCES clientes (id))",
		"INSERT INTO clientes (nombre) VALUES ('Ana')",
	} {
		if _, err := c.(driver.Querier).Exec(ctx, driver.Statement{SQL: s}); err != nil {
			t.Fatal(err)
		}
	}
	db, err := data.Open(c, d.Info(), "main", mode == schema.ModeReadOnly)
	if err != nil {
		t.Fatal(err)
	}
	m := open(t, 140, 40, Options{
		Source: NewLiveSource(db), Conn: "local", Database: "main", Table: "clientes",
		ReadOnly: mode == schema.ModeReadOnly, Production: mode == schema.ModeProduction,
		Schema: schema.New(c, d.Info(), mode),
	})
	t.Cleanup(m.Close)
	press(m, "tab") // a la lista de tablas
	if m.focus != focusTables {
		t.Fatal("el foco debe estar en la lista de tablas")
	}
	return m, c
}

func tableNames(m *Model) string {
	var out []string
	for _, t := range m.tables {
		out = append(out, t.Name)
	}
	return strings.Join(out, ",")
}

func modalText(m *Model) string {
	title, body, _ := m.modal.view(m)
	return ansi.Strip(title + "\n" + strings.Join(body, "\n") + "\n" + m.modal.hints(m))
}

func TestCrearTablaDesdeLaLista(t *testing.T) {
	m, _ := openStructure(t, schema.ModeNormal)
	press(m, "n")
	if _, ok := m.modal.(*ddlModal); !ok {
		t.Fatal("n abre el editor de tabla")
	}
	press(m, "notas", "enter", "n", "texto", "tab", "TEXT", "enter", "ctrl+s")
	if m.modal != nil {
		t.Fatalf("en modo normal se crea sin preguntar:\n%s", modalText(m))
	}
	if !strings.Contains(tableNames(m), "notas") || m.table != "notas" {
		t.Fatalf("la tabla nueva aparece y se elige: %s (al frente %q)", tableNames(m), m.table)
	}
	if !m.StructureChanged() {
		t.Error("la pantalla de conexiones debe saber que cambió la estructura")
	}
}

func TestRenombrarTablaSigueEnLasPestanas(t *testing.T) {
	m, _ := openStructure(t, schema.ModeNormal)
	m.side.moveTo("clientes")
	m.base.TogglePin("clientes")
	press(m, "e")
	d, ok := m.modal.(*ddlModal)
	if !ok {
		t.Fatal("e abre el editor de la tabla")
	}
	press(m, "up") // al nombre
	for range len("clientes") {
		press(m, "backspace")
	}
	press(m, "personas", "ctrl+s")
	if m.modal != nil || !d.f.Done() {
		t.Fatalf("debe aplicarse:\n%s", modalText(m))
	}
	if strings.Contains(tableNames(m), "clientes") || !strings.Contains(tableNames(m), "personas") {
		t.Fatalf("tablas = %s", tableNames(m))
	}
	if m.table != "personas" || !m.base.IsPinned("personas") {
		t.Fatalf("la pestaña y lo fijado siguen a la tabla: %q", m.table)
	}
}

func TestEliminarTablaEnProduccionPideElNombre(t *testing.T) {
	m, c := openStructure(t, schema.ModeProduction)
	m.side.moveTo("pagos")
	press(m, "d")
	txt := modalText(m)
	if !strings.Contains(txt, "Escribe el nombre exacto") || !strings.Contains(txt, "DROP TABLE") {
		t.Fatalf("producción pide el nombre y muestra el SQL:\n%s", txt)
	}
	press(m, "pago", "enter")
	if m.modal == nil {
		t.Fatal("un nombre incompleto no elimina")
	}
	press(m, "s", "enter")
	if m.modal != nil || strings.Contains(tableNames(m), "pagos") {
		t.Fatalf("con el nombre exacto se elimina: %s", tableNames(m))
	}
	if _, err := c.(driver.TableEditor).TableDef(context.Background(), "", "pagos"); err == nil {
		t.Fatal("la tabla sigue en la base")
	}
}

func TestSoloLecturaNoOfreceCambiarLaEstructura(t *testing.T) {
	m, _ := openStructure(t, schema.ModeReadOnly)
	for _, k := range []string{"n", "e", "d"} {
		press(m, k)
		if m.modal != nil {
			t.Fatalf("%s no debe abrir nada en solo lectura", k)
		}
		if !strings.Contains(m.toast.text, "solo lectura") {
			t.Errorf("%s debe explicar por qué: %q", k, m.toast.text)
		}
	}
}

func TestNoSeEditaUnaTablaConCambiosSinGuardar(t *testing.T) {
	m, _ := openStructure(t, schema.ModeNormal)
	m.pendOf("clientes").deletes["1"] = true
	m.side.moveTo("clientes")
	press(m, "e")
	if m.modal != nil || !strings.Contains(m.toast.text, "cambios sin guardar") {
		t.Fatalf("debe pedir guardar o descartar antes: %q", m.toast.text)
	}
}

func TestLaDemostracionNoCambiaLaEstructura(t *testing.T) {
	m := open(t, 120, 30, Options{})
	m.focus = focusTables
	press(m, "n")
	if m.modal != nil || !strings.Contains(m.toast.text, "demostración") {
		t.Fatalf("la demostración no ofrece cambiar la estructura: %q", m.toast.text)
	}
}
