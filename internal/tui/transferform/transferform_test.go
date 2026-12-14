// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package transferform

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Abdiel130/sqlark/internal/driver"
	"github.com/Abdiel130/sqlark/internal/drivers/sqlite"
	"github.com/Abdiel130/sqlark/internal/schema"
	"github.com/Abdiel130/sqlark/internal/theme"
	"github.com/Abdiel130/sqlark/internal/transfer"
)

func openMemory(t *testing.T) (driver.Conn, driver.Info) {
	t.Helper()
	d := sqlite.New()
	c, err := d.Open(context.Background(), driver.ConnConfig{Path: sqlite.MemoryPath})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c, d.Info()
}

var specialKeys = map[string]rune{
	"up": tea.KeyUp, "down": tea.KeyDown, "left": tea.KeyLeft, "right": tea.KeyRight,
	"enter": tea.KeyEnter, "esc": tea.KeyEscape, "tab": tea.KeyTab, "space": tea.KeySpace,
	"backspace": tea.KeyBackspace,
}

// press simula teclas (nombres especiales o texto) y corre las tareas en
// orden, sin hilos.
func press(f *Flow, keys ...string) {
	run := func(cmd tea.Cmd) {
		if cmd != nil {
			if msg, ok := cmd().(Msg); ok {
				f.Handle(msg)
			}
		}
	}
	for _, k := range keys {
		if specialKeys[k] != 0 {
			run(f.Key(tea.KeyPressMsg{Code: specialKeys[k]}))
			continue
		}
		for _, r := range k {
			run(f.Key(tea.KeyPressMsg{Code: r, Text: string(r)}))
		}
	}
}

func body(f *Flow) string {
	return strings.Join(f.Body(theme.Default(), 70, 40), "\n")
}

func rows(t *testing.T, c driver.Conn, info driver.Info, table string) string {
	t.Helper()
	var b strings.Builder
	if _, err := transfer.ExportQuery(context.Background(), c, info, "", "SELECT count(*) AS n FROM "+table, nil, transfer.FormatCSV, &b); err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(strings.TrimPrefix(b.String(), "n\n"))
}

func run(t *testing.T, c driver.Conn, info driver.Info, sql string) {
	t.Helper()
	if _, err := transfer.Import(context.Background(), c, info, strings.NewReader(sql), 0, transfer.ImportOptions{}); err != nil {
		t.Fatal(err)
	}
}

func script(t *testing.T, sql string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "guion.sql")
	if err := os.WriteFile(p, []byte(sql), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestImportarEnProduccionPideElNombre(t *testing.T) {
	c, info := openMemory(t)
	path := script(t, "CREATE TABLE a (x); INSERT INTO a VALUES (1), (2);")
	f := Start(Request{Kind: Import, Conn: c, Info: info, Mode: schema.ModeProduction, Connection: "ventas"})

	press(f, "/no/existe.sql", "enter")
	if f.stage != stForm || !strings.Contains(f.err, "no existe") {
		t.Fatalf("un archivo que no existe se queda en el formulario: %q", f.err)
	}
	f.Key(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	press(f, path, "enter")
	if f.stage != stConfirm || !strings.Contains(body(f), "ventas") {
		t.Fatalf("debe pedir el nombre de la conexión:\n%s", body(f))
	}
	press(f, "venta", "enter")
	if f.stage != stConfirm || f.err == "" {
		t.Fatal("con otro nombre no se importa")
	}
	press(f, "s", "enter")
	if f.stage != stResult || f.failed {
		t.Fatalf("resultado: %v\n%s", f.stage, body(f))
	}
	if got := rows(t, c, info, "a"); got != "2" {
		t.Errorf("filas: %s", got)
	}
	press(f, "enter")
	if r := f.Result(); !f.Done() || !r.Changed || r.Failed || r.Message == "" {
		t.Errorf("Result: %+v", r)
	}
}

func TestImportarEnModoNormalYErrores(t *testing.T) {
	c, info := openMemory(t)
	path := script(t, "CREATE TABLE b (x);\nINSERT INTO nada VALUES (1);\nINSERT INTO b VALUES (1);\n")
	f := Start(Request{Kind: Import, Conn: c, Info: info, Mode: schema.ModeNormal, Connection: "local"})
	press(f, path, "tab", "space", "enter")
	if f.stage != stConfirm || !f.keepGoing {
		t.Fatalf("etapa %v, seguir %v", f.stage, f.keepGoing)
	}
	press(f, "n")
	if f.stage != stForm {
		t.Fatal("n vuelve al formulario")
	}
	press(f, "enter", "s")
	if !f.failed || !strings.Contains(body(f), "línea 2") {
		t.Errorf("debe mostrar el error de la línea 2:\n%s", body(f))
	}
	if got := rows(t, c, info, "b"); got != "1" {
		t.Errorf("con «seguir» corre lo que sigue: %s", got)
	}
}

func TestImportarEnSoloLecturaNoSePuede(t *testing.T) {
	c, info := openMemory(t)
	f := Start(Request{Kind: Import, Conn: c, Info: info, Mode: schema.ModeReadOnly, Connection: "x"})
	if f.stage != stResult || !strings.Contains(body(f), "solo lectura") {
		t.Fatalf("solo lectura:\n%s", body(f))
	}
	press(f, "esc")
	if !f.Done() || f.Result().Message != "" {
		t.Error("se cierra sin aviso")
	}
}

func TestExportarPideReemplazarYGuarda(t *testing.T) {
	c, info := openMemory(t)
	run(t, c, info, "CREATE TABLE t (id INTEGER PRIMARY KEY, n TEXT); INSERT INTO t VALUES (1, 'a'), (2, 'b');")
	f := Start(Request{Kind: Export, Conn: c, Info: info, Mode: schema.ModeProduction, Connection: "datos.db",
		Now: time.Date(2026, 12, 10, 9, 30, 0, 0, time.UTC)})
	if !strings.HasSuffix(f.path.Value(), "datos-20261210-0930.sql") {
		t.Errorf("nombre sugerido: %s", f.path.Value())
	}

	path := filepath.Join(t.TempDir(), "t.csv")
	if err := os.WriteFile(path, []byte("viejo"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.Key(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	press(f, path, "enter")
	if !strings.Contains(f.err, "CSV, JSON y XLSX exportan una tabla") {
		t.Fatalf("la base completa no va a CSV: %q", f.err)
	}

	f = Start(Request{Kind: Export, Conn: c, Info: info, Connection: "datos.db", Table: "t"})
	f.Key(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	press(f, path, "enter")
	if f.stage != stForm || !strings.Contains(f.err, "ya existe") {
		t.Fatalf("debe avisar que existe: %q", f.err)
	}
	press(f, "enter")
	if f.stage != stResult || f.failed {
		t.Fatalf("exportar:\n%s", body(f))
	}
	got, _ := os.ReadFile(path)
	if string(got) != "id,n\n1,a\n2,b\n" {
		t.Errorf("CSV: %q", got)
	}
}

func TestExportarCancelado(t *testing.T) {
	c, info := openMemory(t)
	path := filepath.Join(t.TempDir(), "r.sql")
	f := Start(Request{Kind: Export, Conn: c, Info: info, Connection: "x"})
	f.Key(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	press(f, path)
	cmd := f.Key(tea.KeyPressMsg{Code: tea.KeyEnter})
	if !f.Busy() {
		t.Fatal("debe estar corriendo")
	}
	press(f, "esc") // cancela antes de que corra la tarea
	f.Handle(cmd().(Msg))
	if !f.failed || !strings.Contains(body(f), "Se canceló") {
		t.Errorf("cancelado:\n%s", body(f))
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("cancelado no deja archivo")
	}
}

func TestExportarResultadoSoloCSVoJSON(t *testing.T) {
	c, info := openMemory(t)
	run(t, c, info, "CREATE TABLE t (n INTEGER); INSERT INTO t VALUES (1), (2), (3);")
	f := Start(Request{Kind: Export, Conn: c, Info: info, Connection: "x", Query: "SELECT n FROM t WHERE n > 1"})
	if !strings.HasSuffix(f.path.Value(), ".csv") || !strings.Contains(body(f), "WHERE n > 1") {
		t.Fatalf("formulario:\n%s\n%s", f.path.Value(), body(f))
	}
	dir := t.TempDir()
	f.Key(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	press(f, filepath.Join(dir, "r.sql"), "enter")
	if !strings.Contains(f.err, "CSV, JSON o XLSX") {
		t.Fatalf("SQL no aplica a un resultado: %q", f.err)
	}
	f.Key(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	path := filepath.Join(dir, "r.json")
	press(f, path, "enter")
	got, _ := os.ReadFile(path)
	if f.failed || !strings.Contains(string(got), `{"n": 2}`) || strings.Contains(string(got), `{"n": 1}`) {
		t.Errorf("JSON:\n%s\n%s", got, body(f))
	}
}

func csvFile(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "datos.csv")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestImportarCSVConColumnas(t *testing.T) {
	c, info := openMemory(t)
	run(t, c, info, "CREATE TABLE p (id INTEGER PRIMARY KEY, nombre TEXT NOT NULL, nota TEXT); INSERT INTO p VALUES (1, 'viejo', NULL);")
	f := Start(Request{Kind: Import, Conn: c, Info: info, Mode: schema.ModeProduction, Connection: "ventas", Database: "main", Table: "p"})
	if f.Title() != "Importar en la tabla p" {
		t.Errorf("título: %q", f.Title())
	}
	press(f, csvFile(t, "Nombre;ID\nnuevo;1\notro;2\n"), "enter")
	if f.stage != stMap {
		t.Fatalf("debe pasar a las columnas: %v %q", f.stage, f.err)
	}
	b := body(f)
	for _, want := range []string{"punto y coma", "nombre", "Nombre", "nuevo", "— no se carga"} {
		if !strings.Contains(b, want) {
			t.Errorf("falta %q en:\n%s", want, b)
		}
	}
	press(f, "down", "down", "down", "right") // modo: insertar o actualizar
	press(f, "enter")
	if f.stage != stConfirm || !strings.Contains(body(f), "2 de 3 columnas") {
		t.Fatalf("confirmación:\n%s\n%q", body(f), f.err)
	}
	press(f, "esc")
	if f.stage != stMap {
		t.Fatal("esc vuelve a las columnas")
	}
	press(f, "enter", f.target(), "enter")
	if f.stage != stResult || f.failed {
		t.Fatalf("resultado:\n%s", body(f))
	}
	if !strings.Contains(body(f), "1 filas nuevas · 1 actualizadas") || !f.Result().Changed {
		t.Errorf("resumen:\n%s", body(f))
	}
	if rows(t, c, info, "p WHERE nombre IN ('nuevo', 'otro')") != "2" {
		t.Error("no se cargaron las filas")
	}
}

func TestImportarCSVRevisaLasColumnas(t *testing.T) {
	c, info := openMemory(t)
	run(t, c, info, "CREATE TABLE p (id INTEGER PRIMARY KEY, nombre TEXT NOT NULL); CREATE TABLE s (a TEXT);")
	f := Start(Request{Kind: Import, Conn: c, Info: info, Connection: "x", Table: "p"})
	press(f, csvFile(t, "id,otro\n1,x\n"), "enter")
	press(f, "enter")
	if f.stage != stMap || !strings.Contains(f.err, "falta el campo de nombre") {
		t.Fatalf("debe pedir la columna obligatoria: %q", f.err)
	}
	f = Start(Request{Kind: Import, Conn: c, Info: info, Connection: "x", Table: "s"})
	press(f, csvFile(t, "a\nx\n"), "enter", "down", "down", "down", "right", "enter")
	if !strings.Contains(f.err, "no tiene llave primaria") {
		t.Fatalf("sin llave no se actualiza: %q", f.err)
	}
	f = Start(Request{Kind: Import, Conn: c, Info: info, Connection: "x"})
	press(f, csvFile(t, "a\nx\n"), "enter")
	if !strings.Contains(f.err, "a una tabla") {
		t.Fatalf("un CSV sin tabla: %q", f.err)
	}
}

func TestImportarCSVFallaYDiceLaLinea(t *testing.T) {
	c, info := openMemory(t)
	run(t, c, info, "CREATE TABLE p (id INTEGER PRIMARY KEY, nombre TEXT NOT NULL);")
	f := Start(Request{Kind: Import, Conn: c, Info: info, Connection: "x", Table: "p"})
	press(f, csvFile(t, "id,nombre\n1,a\n1,b\n"), "enter", "enter", "s")
	if f.stage != stResult || !f.failed || !strings.Contains(body(f), "línea 3") {
		t.Fatalf("resultado:\n%s", body(f))
	}
	if rows(t, c, info, "p") != "0" {
		t.Error("no debe quedar ninguna fila")
	}
}
