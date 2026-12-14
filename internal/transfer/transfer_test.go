// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package transfer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Abdiel130/sqlark/internal/driver"
	"github.com/Abdiel130/sqlark/internal/drivers/sqlite"
	"github.com/Abdiel130/sqlark/internal/schema"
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

const seed = `
CREATE TABLE clientes (id INTEGER PRIMARY KEY AUTOINCREMENT, nombre TEXT NOT NULL, alta DATETIME, foto BLOB,
  saldo REAL, total INTEGER GENERATED ALWAYS AS (id * 10) VIRTUAL);
CREATE TABLE pedidos (id INTEGER PRIMARY KEY, cliente INTEGER REFERENCES clientes(id), nota TEXT);
CREATE INDEX pedidos_cliente ON pedidos(cliente);
CREATE VIEW v2 AS SELECT * FROM v1;
CREATE VIEW v1 AS SELECT nombre FROM clientes;
CREATE TABLE bitacora (n INTEGER);
CREATE TRIGGER t_ins AFTER INSERT ON pedidos BEGIN
  INSERT INTO bitacora VALUES (1);
  INSERT INTO bitacora VALUES (2);
END;
INSERT INTO clientes (nombre, alta, foto, saldo) VALUES
  ('Ana; O''Neil', '2024-01-02T03:04:05Z', X'00FF10', 1.5),
  ('Beto', 1700000000, NULL, -0.25),
  ('Ñandú "x"', NULL, X'', NULL);
INSERT INTO pedidos VALUES (1, 1, 'línea 1
línea 2'), (2, 2, NULL);
DELETE FROM clientes WHERE id = 3;
`

func load(t *testing.T, c driver.Conn, info driver.Info, src string) {
	t.Helper()
	if _, err := Import(context.Background(), c, info, strings.NewReader(src), 0, ImportOptions{}); err != nil {
		t.Fatalf("Import: %v", err)
	}
}

func query(t *testing.T, c driver.Conn, info driver.Info, sql string) string {
	t.Helper()
	var b bytes.Buffer
	if _, err := ExportQuery(context.Background(), c, info, "", sql, nil, FormatCSV, &b); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return b.String()
}

func TestRespaldoYCargaDeIdaYVuelta(t *testing.T) {
	ctx := context.Background()
	src, info := openMemory(t)
	load(t, src, info, seed)

	var dump bytes.Buffer
	res, err := Dump(ctx, src, info, "", &dump, DumpOptions{BatchBytes: 40})
	if err != nil {
		t.Fatalf("Dump: %v", err)
	}
	if res.Rows != 8 { // 2 clientes + 2 pedidos + 4 de la bitácora (el disparador)
		t.Errorf("filas respaldadas: %d, quería 8\n%s", res.Rows, dump.String())
	}
	text := dump.String()
	if strings.Index(text, "VIEW \"v1\"") > strings.Index(text, "VIEW \"v2\"") {
		t.Errorf("v2 usa v1: v1 debe crearse antes\n%s", text)
	}
	if strings.Index(text, "TRIGGER") < strings.LastIndex(text, "INSERT INTO \"pedidos\"") {
		t.Errorf("los disparadores van después de los datos\n%s", text)
	}

	dst, _ := openMemory(t)
	load(t, dst, info, text)
	for _, q := range []string{
		"SELECT id, nombre, alta, typeof(alta), hex(foto), saldo, total FROM clientes ORDER BY id",
		"SELECT * FROM pedidos ORDER BY id",
		"SELECT * FROM bitacora",
		"SELECT * FROM v2",
		"SELECT name, seq FROM sqlite_sequence",
		"SELECT type, name FROM sqlite_schema ORDER BY name",
	} {
		if a, b := query(t, src, info, q), query(t, dst, info, q); a != b {
			t.Errorf("%s\norigen:\n%s\ndestino:\n%s", q, a, b)
		}
	}
	// El contador de AUTOINCREMENT sigue: el id 3 (borrado) no se repite.
	load(t, dst, info, "INSERT INTO clientes (nombre) VALUES ('nuevo');")
	if got := query(t, dst, info, "SELECT max(id) FROM clientes"); !strings.Contains(got, "4") {
		t.Errorf("el nuevo id debe ser 4: %s", got)
	}
}

func TestRespaldoDeUnaTablaSoloDatos(t *testing.T) {
	src, info := openMemory(t)
	load(t, src, info, seed)
	var b bytes.Buffer
	_, err := Dump(context.Background(), src, info, "", &b, DumpOptions{Tables: []string{"pedidos"}, NoStructure: true})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(b.String(), "CREATE") || strings.Contains(b.String(), "clientes") ||
		!strings.Contains(b.String(), `INSERT INTO "pedidos"`) {
		t.Errorf("respaldo inesperado:\n%s", b.String())
	}
	if _, err := Dump(context.Background(), src, info, "", &b, DumpOptions{Tables: []string{"no_existe"}}); !errors.Is(err, driver.ErrNoTable) {
		t.Errorf("una tabla que no existe debe dar ErrNoTable: %v", err)
	}
}

func TestImportSeDetieneEnElErrorConSuLinea(t *testing.T) {
	c, info := openMemory(t)
	src := "CREATE TABLE a (x);\nINSERT INTO a VALUES (1);\n\nINSERT INTO nada VALUES (2);\nINSERT INTO a VALUES (3);\n"
	res, err := Import(context.Background(), c, info, strings.NewReader(src), int64(len(src)), ImportOptions{})
	var se *StatementError
	if !errors.As(err, &se) || se.Line != 4 || !strings.Contains(se.Excerpt, "nada") {
		t.Fatalf("esperaba error en la línea 4: %v", err)
	}
	if res.Statements != 2 || res.Errors != 1 {
		t.Errorf("resultado: %+v", res)
	}

	res, err = Import(context.Background(), c, info, strings.NewReader(src), 0, ImportOptions{ContinueOnError: true})
	if err != nil || len(res.Failures) != 2 { // la tabla ya existe y la que no existe
		t.Fatalf("con ContinueOnError: %v %+v", err, res)
	}
}

func TestImportFileConGzipYProgreso(t *testing.T) {
	c, info := openMemory(t)
	dir := t.TempDir()
	src, _ := openMemory(t)
	load(t, src, info, seed)
	path := filepath.Join(dir, "respaldo.sql.gz")
	if _, err := DumpFile(context.Background(), src, info, "", path, DumpOptions{}); err != nil {
		t.Fatal(err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("no deben quedar temporales: %v", entries)
	}
	var last Progress
	res, err := ImportFile(context.Background(), c, info, path, ImportOptions{Progress: func(p Progress) { last = p }})
	if err != nil {
		t.Fatal(err)
	}
	if last.Percent() != 100 || last.Statements != res.Statements || res.Bytes == 0 || res.Elapsed == 0 {
		t.Errorf("último avance %+v, resultado %+v", last, res)
	}
	if got := query(t, c, info, "SELECT count(*) FROM clientes"); !strings.Contains(got, "2") {
		t.Errorf("clientes: %s", got)
	}
}

func TestImportCancelado(t *testing.T) {
	c, info := openMemory(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Import(ctx, c, info, strings.NewReader("SELECT 1;"), 0, ImportOptions{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("esperaba Canceled: %v", err)
	}
}

func TestExportarTablaACSVYJSON(t *testing.T) {
	c, info := openMemory(t)
	load(t, c, info, seed)
	var b bytes.Buffer
	n, err := ExportTable(context.Background(), c, info, "", "clientes", FormatCSV, &b)
	if err != nil || n != 2 {
		t.Fatalf("CSV: %d %v", n, err)
	}
	want := "id,nombre,alta,foto,saldo\n1,Ana; O'Neil,2024-01-02T03:04:05Z,0x00ff10,1.5\n2,Beto,1700000000,,-0.25\n"
	if b.String() != want {
		t.Errorf("CSV:\n%s\nquería:\n%s", b.String(), want)
	}

	b.Reset()
	if _, err := ExportQuery(context.Background(), c, info, "", "SELECT id, nombre, saldo, json_object('a', 1) AS j, 1 AS id FROM clientes", nil, FormatJSON, &b); err != nil {
		t.Fatal(err)
	}
	var got []map[string]any
	if err := json.Unmarshal(b.Bytes(), &got); err != nil {
		t.Fatalf("JSON inválido: %v\n%s", err, b.String())
	}
	if len(got) != 2 || got[0]["nombre"] != "Ana; O'Neil" || got[1]["saldo"] != -0.25 || got[0]["id_2"] != 1.0 {
		t.Errorf("JSON: %s", b.String())
	}

	b.Reset()
	if _, err := ExportQuery(context.Background(), c, info, "", "SELECT * FROM clientes WHERE 0", nil, FormatJSON, &b); err != nil || b.String() != "[]\n" {
		t.Errorf("JSON vacío: %q %v", b.String(), err)
	}
}

func TestAutorizar(t *testing.T) {
	if err := Authorize(schema.ModeReadOnly, "x", "x"); !errors.Is(err, ErrReadOnly) {
		t.Errorf("solo lectura: %v", err)
	}
	if err := Authorize(schema.ModeProduction, "ventas", "venta"); err == nil {
		t.Error("producción con otro nombre debe fallar")
	}
	if err := Authorize(schema.ModeProduction, "ventas", " ventas "); err != nil {
		t.Errorf("producción con el nombre: %v", err)
	}
	if err := Authorize(schema.ModeNormal, "x", ""); err != nil {
		t.Errorf("normal: %v", err)
	}
	if ImportTarget("", "prod") != "prod" || ImportTarget("db", "prod") != "db" {
		t.Error("ImportTarget")
	}
}

func TestFormatos(t *testing.T) {
	for path, want := range map[string]Format{"a.sql": FormatSQL, "a.SQL.gz": FormatSQL, "b.csv": FormatCSV, "c.json": FormatJSON, "e.XLSX": FormatXLSX, "e.xlsx.gz": "", "d.txt": ""} {
		if got := FormatOf(path); got != want {
			t.Errorf("FormatOf(%q) = %q", path, got)
		}
	}
}
