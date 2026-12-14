// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package ddlform

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Abdiel130/sqlark/internal/driver"
	"github.com/Abdiel130/sqlark/internal/drivers/sqlite"
	"github.com/Abdiel130/sqlark/internal/schema"
	"github.com/Abdiel130/sqlark/internal/theme"
)

// base abre una SQLite en memoria con una tabla clientes (2 filas).
func base(t *testing.T) (driver.Conn, driver.Info) {
	t.Helper()
	d := sqlite.New()
	c, err := d.Open(context.Background(), driver.ConnConfig{Path: sqlite.MemoryPath})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	q := c.(driver.Querier)
	for _, s := range []string{
		"CREATE TABLE clientes (id INTEGER PRIMARY KEY, nombre TEXT NOT NULL)",
		"INSERT INTO clientes (nombre) VALUES ('Ana'), ('Luis')",
	} {
		if _, err := q.Exec(context.Background(), driver.Statement{SQL: s}); err != nil {
			t.Fatal(err)
		}
	}
	return c, d.Info()
}

func exists(t *testing.T, c driver.Conn, table string) bool {
	t.Helper()
	_, err := c.(driver.TableEditor).TableDef(context.Background(), "", table)
	return err == nil
}

// drive corre las tareas como Bubble Tea, en orden y sin hilos.
func drive(f *Flow, cmd tea.Cmd) {
	for cmd != nil {
		msg := cmd()
		fm, ok := msg.(Msg)
		if !ok {
			return
		}
		cmd = f.Handle(fm)
	}
}

var specialKeys = map[string]rune{
	"up": tea.KeyUp, "down": tea.KeyDown, "left": tea.KeyLeft, "right": tea.KeyRight,
	"enter": tea.KeyEnter, "esc": tea.KeyEscape, "tab": tea.KeyTab, "space": tea.KeySpace,
	"backspace": tea.KeyBackspace,
}

// press simula teclas: nombres especiales, «ctrl+x» o texto.
func press(f *Flow, keys ...string) {
	for _, k := range keys {
		switch {
		case specialKeys[k] != 0:
			drive(f, f.Key(tea.KeyPressMsg{Code: specialKeys[k]}))
		case strings.HasPrefix(k, "ctrl+"):
			drive(f, f.Key(tea.KeyPressMsg{Code: rune(k[5]), Mod: tea.ModCtrl}))
		default:
			for _, r := range k {
				drive(f, f.Key(tea.KeyPressMsg{Code: r, Text: string(r)}))
			}
		}
	}
}

func start(t *testing.T, req Request) *Flow {
	t.Helper()
	f, cmd := Start(req)
	drive(f, cmd)
	return f
}

func screen(f *Flow) string {
	th := theme.Default()
	w := f.Width(120)
	return ansi.Strip(f.Title() + "\n" + strings.Join(f.Body(th, w-4, 30), "\n") + "\n" + f.Hints(th))
}

func TestCrearEnModoNormalSeAplicaDirecto(t *testing.T) {
	c, info := base(t)
	ed := schema.New(c, info, schema.ModeNormal)
	f := start(t, Request{Editor: ed, Kind: KindTable, Action: schema.Create})
	if f.stage != stForm {
		t.Fatalf("debe abrir el formulario: %s", screen(f))
	}
	// Nombre, luego una columna nueva «nota» de tipo TEXT.
	press(f, "pagos", "enter", "n", "nota", "tab", "TEXT", "enter", "ctrl+s")
	if !f.Done() || !f.Result().Applied {
		t.Fatalf("en modo normal crear no pregunta: %s", screen(f))
	}
	if f.Result().Name != "pagos" || !exists(t, c, "pagos") {
		t.Fatalf("no se creó la tabla: %+v", f.Result())
	}
	def, _ := c.(driver.TableEditor).TableDef(context.Background(), "", "pagos")
	if len(def.Columns) != 2 || def.Columns[1].Name != "nota" || def.Columns[1].Type != "TEXT" {
		t.Fatalf("columnas = %+v", def.Columns)
	}
}

func TestCrearEnProduccionPreguntaYMuestraElSQL(t *testing.T) {
	c, info := base(t)
	ed := schema.New(c, info, schema.ModeProduction)
	f := start(t, Request{Editor: ed, Kind: KindTable, Action: schema.Create})
	press(f, "pagos", "ctrl+s")
	if f.stage != stConfirm || f.conf.how != schema.ConfirmYesNo {
		t.Fatalf("en producción crear pide s/n: %s", screen(f))
	}
	if s := screen(f); !strings.Contains(s, "CREATE TABLE") || !strings.Contains(s, "¿Aplicar") {
		t.Fatalf("la confirmación debe mostrar el SQL y la pregunta:\n%s", s)
	}
	press(f, "n")
	if f.stage != stForm || exists(t, c, "pagos") {
		t.Fatal("n vuelve al formulario sin aplicar")
	}
	press(f, "ctrl+s", "s")
	if !f.Done() || !exists(t, c, "pagos") {
		t.Fatalf("s aplica: %s", screen(f))
	}
}

func TestEditarEnModoNormalYProduccion(t *testing.T) {
	c, info := base(t)
	// Normal: se cambia el nombre de la tabla y se guarda sin preguntar.
	f := start(t, Request{Editor: schema.New(c, info, schema.ModeNormal), Kind: KindTable, Action: schema.Edit, Name: "clientes"})
	press(f, "up")
	f.form.(*tableForm).onName = true
	press(f, "backspace", "backspace", "backspace", "backspace", "backspace", "backspace", "backspace", "backspace", "personas", "ctrl+s")
	if !f.Done() || !exists(t, c, "personas") || exists(t, c, "clientes") {
		t.Fatalf("en modo normal editar no pregunta: %s", screen(f))
	}
	if msg := f.Result().Message(); !strings.Contains(msg, "ahora se llama personas") {
		t.Errorf("aviso = %q", msg)
	}
	// Producción: la misma edición pide s/n.
	f = start(t, Request{Editor: schema.New(c, info, schema.ModeProduction), Kind: KindTable, Action: schema.Edit, Name: "personas"})
	press(f, "down", "right", "right", "space", "ctrl+s") // nombre: acepta NULL
	if f.stage != stConfirm || f.conf.how != schema.ConfirmYesNo {
		t.Fatalf("en producción editar pide s/n: %s", screen(f))
	}
	if s := screen(f); !strings.Contains(s, "reconstruye") {
		t.Errorf("SQLite avisa que reconstruye la tabla:\n%s", s)
	}
	press(f, "s")
	if !f.Done() || !f.Result().Applied {
		t.Fatalf("no se aplicó: %s", screen(f))
	}
}

func TestSinCambiosNoAplicaNada(t *testing.T) {
	c, info := base(t)
	f := start(t, Request{Editor: schema.New(c, info, schema.ModeProduction), Kind: KindTable, Action: schema.Edit, Name: "clientes"})
	press(f, "ctrl+s")
	if f.stage != stForm || !strings.Contains(screen(f), "No hay cambios") {
		t.Fatalf("sin cambios se avisa y no se pregunta: %s", screen(f))
	}
}

func TestEliminarEnModoNormalPreguntaSiEstasSeguro(t *testing.T) {
	c, info := base(t)
	f := start(t, Request{Editor: schema.New(c, info, schema.ModeNormal), Kind: KindTable, Action: schema.Drop, Name: "clientes"})
	if f.stage != stConfirm || f.conf.how != schema.ConfirmYesNo {
		t.Fatalf("eliminar en modo normal pide s/n: %s", screen(f))
	}
	s := screen(f)
	if !strings.Contains(s, "¿Estás seguro?") || !strings.Contains(s, "2 filas") {
		t.Fatalf("debe preguntar y decir cuántas filas se van:\n%s", s)
	}
	if strings.Contains(s, "DROP TABLE") {
		t.Errorf("en modo normal el SQL no se muestra si no se pide:\n%s", s)
	}
	press(f, "n")
	if !f.Done() || f.Result().Applied || !exists(t, c, "clientes") {
		t.Fatal("n cancela sin eliminar")
	}
	f = start(t, Request{Editor: schema.New(c, info, schema.ModeNormal), Kind: KindTable, Action: schema.Drop, Name: "clientes"})
	press(f, "s")
	if !f.Done() || exists(t, c, "clientes") {
		t.Fatal("s elimina")
	}
}

func TestEliminarEnProduccionPideElNombreExacto(t *testing.T) {
	c, info := base(t)
	f := start(t, Request{Editor: schema.New(c, info, schema.ModeProduction), Kind: KindTable, Action: schema.Drop, Name: "clientes"})
	if f.stage != stConfirm || f.conf.how != schema.ConfirmName {
		t.Fatalf("en producción eliminar pide el nombre: %s", screen(f))
	}
	if s := screen(f); !strings.Contains(s, "DROP TABLE") {
		t.Errorf("en producción se ve el SQL:\n%s", s)
	}
	// «s» no basta: se escribe en el campo.
	press(f, "s", "enter")
	if f.Done() || !exists(t, c, "clientes") || !strings.Contains(screen(f), "no coincide") {
		t.Fatalf("un nombre que no coincide no elimina: %s", screen(f))
	}
	press(f, "backspace", "Clientes", "enter")
	if f.Done() || !exists(t, c, "clientes") {
		t.Fatal("el nombre debe ser exacto (mayúsculas incluidas)")
	}
	for range len("Clientes") {
		press(f, "backspace")
	}
	press(f, "clientes", "enter")
	if !f.Done() || !f.Result().Applied || exists(t, c, "clientes") {
		t.Fatalf("con el nombre exacto se elimina: %s", screen(f))
	}
}

func TestSoloLecturaNoAbreNada(t *testing.T) {
	c, info := base(t)
	f := start(t, Request{Editor: schema.New(c, info, schema.ModeReadOnly), Kind: KindTable, Action: schema.Create})
	if f.form != nil || !strings.Contains(screen(f), "solo lectura") {
		t.Fatalf("en solo lectura solo se explica por qué: %s", screen(f))
	}
	f = start(t, Request{Editor: schema.New(c, info, schema.ModeReadOnly), Kind: KindTable, Action: schema.Drop, Name: "clientes"})
	press(f, "s", "enter")
	if f.Result().Applied || !exists(t, c, "clientes") {
		t.Fatal("en solo lectura no se elimina nada")
	}
}

func TestErrorDelMotorVuelveAlFormulario(t *testing.T) {
	c, info := base(t)
	f := start(t, Request{Editor: schema.New(c, info, schema.ModeNormal), Kind: KindTable, Action: schema.Create})
	press(f, "clientes", "ctrl+s") // ya existe
	if f.stage != stForm || f.form.(*tableForm).err == "" {
		t.Fatalf("el error se muestra en el formulario: %s", screen(f))
	}
	if !strings.Contains(screen(f), "clientes") {
		t.Errorf("se conserva lo escrito: %s", screen(f))
	}
}

func TestQuitarColumnaLimpiaLlaveEIndices(t *testing.T) {
	tf := &tableForm{def: &driver.TableDef{
		Columns:     []driver.ColumnDef{{Name: "a"}, {Name: "b"}},
		PrimaryKey:  []string{"a", "b"},
		Indexes:     []driver.IndexDef{{Name: "ix", Columns: []driver.IndexPart{{Column: "b"}}}},
		ForeignKeys: []driver.ForeignKeyDef{{Columns: []string{"b"}, RefTable: "x", RefColumns: []string{"id"}}},
	}}
	tf.dropColumn(1)
	if len(tf.def.PrimaryKey) != 1 || len(tf.def.Indexes) != 0 || len(tf.def.ForeignKeys) != 0 {
		t.Fatalf("quedaron referencias a la columna quitada: %+v", tf.def)
	}
	tf.renameColumn(0, "z")
	if tf.def.PrimaryKey[0] != "z" {
		t.Fatalf("la llave debe seguir el nombre nuevo: %v", tf.def.PrimaryKey)
	}
}

func TestBaseDeDatosNoSeOfreceEnSQLite(t *testing.T) {
	c, info := base(t)
	f := start(t, Request{Editor: schema.New(c, info, schema.ModeNormal), Kind: KindDatabase, Action: schema.Create})
	if f.form != nil || !errors.Is(driver.Unsupported("sqlite", driver.CapDatabaseDDL), driver.ErrUnsupported) {
		t.Fatalf("SQLite no crea bases: %s", screen(f))
	}
}

func TestPartesDeIndice(t *testing.T) {
	got := parseParts("a, nombre(10) ,  b ( 3 )")
	if len(got) != 3 || got[1].Column != "nombre" || got[1].Length != 10 || got[2].Column != "b" || got[2].Length != 3 {
		t.Fatalf("parseParts = %+v", got)
	}
}

func TestNombreDeIndiceNuevoNoSeRepite(t *testing.T) {
	tf := &tableForm{name: newInput("cuartos"), def: &driver.TableDef{
		Indexes: []driver.IndexDef{{Name: "ix_cuartos_2"}},
	}}
	if got := tf.freeIndexName(); got != "ix_cuartos_3" {
		t.Fatalf("freeIndexName = %q", got)
	}
}

func TestTipoSugiereConListaYFlechas(t *testing.T) {
	c, info := base(t)
	f := start(t, Request{Editor: schema.New(c, info, schema.ModeNormal), Kind: KindTable, Action: schema.Create})
	press(f, "pagos", "enter", "n", "nota", "tab", "te")
	tf := f.form.(*tableForm)
	if !tf.pop.Open() {
		t.Fatalf("al escribir el tipo se abre la lista: %s", screen(f))
	}
	if !strings.Contains(screen(f), tf.pop.Result().Items[0].Label) {
		t.Errorf("la lista se ve en el formulario:\n%s", screen(f))
	}
	press(f, "tab")
	if got := tf.in.value(); !strings.EqualFold(got, "TEXT") {
		t.Fatalf("Tab escribe el tipo elegido: %q", got)
	}
	press(f, "enter")
	if col := tf.def.Columns[len(tf.def.Columns)-1]; !strings.EqualFold(col.Type, "TEXT") {
		t.Errorf("Enter guarda la celda: %+v", col)
	}
}

func TestColumnasDeIndiceSugierenLaUltimaParte(t *testing.T) {
	tf := &tableForm{def: &driver.TableDef{Columns: []driver.ColumnDef{{Name: "id"}, {Name: "nombre"}, {Name: "nivel"}}}}
	f := &field{suggest: func(f *tableForm) []string { return f.columnNames() }}
	tf.editing, tf.in = true, newInput("id, n")
	tf.suggestCell(f, false)
	if !tf.pop.Open() || len(tf.pop.Result().Items) != 2 {
		t.Fatalf("sugiere las columnas que empiezan con n: %+v", tf.pop.Result())
	}
	tf.pop.Move(1)
	want, _ := tf.pop.Selected()
	tf.acceptSuggestion()
	if got := tf.in.value(); got != "id, "+want.Label {
		t.Errorf("solo cambia la última parte: %q", got)
	}
}
