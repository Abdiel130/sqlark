// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package data

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Abdiel130/sqlark/internal/driver"
	"github.com/Abdiel130/sqlark/internal/drivers/sqlite"
)

// openTest abre una base SQLite en un archivo temporal con dos tablas de
// ejemplo: clientes (20 filas) y pedidos.
func openTest(t *testing.T, readOnly bool) *DB {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "prueba.db")
	d := sqlite.New()
	c, err := d.Open(ctx, driver.ConnConfig{Path: path, Create: true})
	if err != nil {
		t.Fatal(err)
	}
	q := c.(driver.Querier)
	for _, s := range []string{
		`CREATE TABLE clientes (id INTEGER PRIMARY KEY, nombre TEXT NOT NULL, ciudad TEXT, saldo REAL DEFAULT 0, "año" INTEGER)`,
		`CREATE TABLE pedidos (id INTEGER PRIMARY KEY, cliente_id INTEGER REFERENCES clientes(id), total REAL)`,
		`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 20)
		 INSERT INTO clientes (id, nombre, ciudad, saldo) SELECT i, 'cliente ' || i, CASE WHEN i % 2 = 0 THEN 'León' ELSE 'Puebla' END, i * 10 FROM n`,
		`INSERT INTO pedidos (cliente_id, total) VALUES (1, 100), (1, 50), (2, 75)`,
	} {
		if _, err := q.Exec(ctx, driver.Statement{SQL: s}); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
	if readOnly {
		_ = c.Close()
		c, err = d.Open(ctx, driver.ConnConfig{Path: path, ReadOnly: true})
		if err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { _ = c.Close() })
	db, err := Open(c, d.Info(), "main", readOnly)
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func describe(t *testing.T, db *DB, table string) *driver.TableSchema {
	t.Helper()
	s, err := db.Describe(context.Background(), table)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestPaginaYConteo(t *testing.T) {
	db := openTest(t, false)
	ctx := context.Background()
	s := describe(t, db, "clientes")

	p, err := db.Page(ctx, s, PageQuery{Limit: 7, Count: true, Order: "id"})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Rows) != 7 || !p.More || p.Total != 20 || p.Capped {
		t.Fatalf("primera página: %d filas, more=%v, total=%d", len(p.Rows), p.More, p.Total)
	}
	if p.Rows[0][1].S != "cliente 1" || !p.Rows[0][4].Null {
		t.Errorf("fila 1 = %+v", p.Rows[0])
	}
	last, err := db.Page(ctx, s, PageQuery{Limit: 7, Offset: 14, Order: "id"})
	if err != nil {
		t.Fatal(err)
	}
	if len(last.Rows) != 6 || last.More || last.Total != -1 {
		t.Fatalf("última página: %d filas, more=%v, total=%d", len(last.Rows), last.More, last.Total)
	}
	f, err := db.Page(ctx, s, PageQuery{Where: "ciudad = 'León' -- comentario", Limit: 50, Count: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Rows) != 10 || f.More || f.Total != 10 {
		t.Fatalf("filtro: %d filas, total %d", len(f.Rows), f.Total)
	}
	for _, bad := range []string{"1=1; DROP TABLE clientes", "(id = 1", "id = 1)"} {
		if _, err := db.Page(ctx, s, PageQuery{Where: bad}); err == nil {
			t.Errorf("el filtro %q debía rechazarse", bad)
		}
	}
}

func TestIdentYLiteral(t *testing.T) {
	db := openTest(t, false)
	if db.Ident("ciudad") != "ciudad" || db.Ident("año") != `"año"` || db.Ident("order") != `"order"` {
		t.Errorf("Ident: %s %s %s", db.Ident("ciudad"), db.Ident("año"), db.Ident("order"))
	}
	if db.Literal("O'Brien") != "'O''Brien'" {
		t.Errorf("Literal = %s", db.Literal("O'Brien"))
	}
}

func TestApplyTransaccional(t *testing.T) {
	db := openTest(t, false)
	ctx := context.Background()
	s := describe(t, db, "clientes")
	v := func(s string) driver.Value { return driver.Value{S: s} }

	n, err := db.Apply(ctx, s, []Change{
		{Kind: ChangeInsert, Values: map[string]driver.Value{"nombre": v("nuevo"), "ciudad": {Null: true}}},
		{Kind: ChangeUpdate, Key: []driver.Value{v("3")}, Values: map[string]driver.Value{"ciudad": v("Mérida"), "saldo": v("12.5")}},
		{Kind: ChangeDelete, Key: []driver.Value{v("20")}},
	})
	if err != nil || n != 3 {
		t.Fatalf("Apply = %d, %v", n, err)
	}
	p, _ := db.Page(ctx, s, PageQuery{Where: "id IN (3, 20, 21)", Order: "id", Limit: 10})
	if len(p.Rows) != 2 || p.Rows[0][2].S != "Mérida" || p.Rows[0][3].S != "12.5" || p.Rows[1][1].S != "nuevo" || !p.Rows[1][2].Null {
		t.Fatalf("después de guardar: %+v", p.Rows)
	}

	// Si una fila ya no existe no se guarda nada (ni lo que iba antes).
	_, err = db.Apply(ctx, s, []Change{
		{Kind: ChangeUpdate, Key: []driver.Value{v("4")}, Values: map[string]driver.Value{"ciudad": v("Tijuana")}},
		{Kind: ChangeDelete, Key: []driver.Value{v("999")}},
	})
	var ce *ChangeError
	if !errors.As(err, &ce) || !errors.Is(err, ErrRowMissing) || !strings.Contains(err.Error(), "#999") {
		t.Fatalf("esperaba ErrRowMissing de la fila 999, fue %v", err)
	}
	p, _ = db.Page(ctx, s, PageQuery{Where: "id = 4", Limit: 1})
	if p.Rows[0][2].S == "Tijuana" {
		t.Fatal("la edición de la fila 4 se guardó aunque otro cambio falló")
	}

	ro := openTest(t, true)
	if _, err := ro.Apply(ctx, s, []Change{{Kind: ChangeDelete, Key: []driver.Value{v("1")}}}); !errors.Is(err, ErrReadOnly) {
		t.Errorf("en solo lectura esperaba ErrReadOnly, fue %v", err)
	}
}

func TestClasificar(t *testing.T) {
	db := openTest(t, false)
	cases := []struct {
		sql  string
		verb string
		kind Kind
		rows bool
	}{
		{"select 1", "SELECT", KindRead, true},
		{"WITH x AS (SELECT 1) SELECT * FROM x", "SELECT", KindRead, true},
		{"WITH x AS (SELECT 1) DELETE FROM t WHERE id IN (SELECT * FROM x)", "DELETE", KindWrite, false},
		{"(SELECT 1) UNION (SELECT 2)", "SELECT", KindRead, true},
		{"update t set a = 1", "UPDATE", KindWrite, false},
		{"DELETE FROM t RETURNING id", "DELETE", KindWrite, true},
		{"PRAGMA table_info(t)", "PRAGMA", KindRead, true},
		{"PRAGMA foreign_keys = 0", "PRAGMA", KindSession, false},
		{"drop table t", "DROP", KindSchema, false},
		{"BEGIN", "BEGIN", KindTx, false},
		{"use otra", "USE", KindUse, false},
		{"frobnicate", "FROBNICATE", KindWrite, false},
	}
	for _, c := range cases {
		st := db.Classify(c.sql)
		if st.Verb != c.verb || st.Kind != c.kind || st.Rows != c.rows {
			t.Errorf("%q → %s %v filas=%v; esperaba %s %v %v", c.sql, st.Verb, st.Kind, st.Rows, c.verb, c.kind, c.rows)
		}
	}
	if err := db.Check(db.Classify("COMMIT")); err == nil {
		t.Error("COMMIT debe rechazarse")
	}
}

func TestRunPorPartes(t *testing.T) {
	db := openTest(t, false)
	ctx := context.Background()
	st := db.Split("SELECT id, nombre FROM clientes ORDER BY id; UPDATE clientes SET saldo = 0 WHERE id < 5")
	if len(st) != 2 {
		t.Fatalf("sentencias = %d", len(st))
	}
	res, err := db.Run(ctx, st[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Columns) != 2 || res.Cursor == nil {
		t.Fatalf("resultado = %+v", res)
	}
	a, _ := res.Cursor.Fetch(15)
	b, _ := res.Cursor.Fetch(15)
	if len(a) != 15 || len(b) != 5 || !res.Cursor.Done() || b[4][0].S != "20" {
		t.Fatalf("por partes: %d + %d, done=%v", len(a), len(b), res.Cursor.Done())
	}
	res, err = db.Run(ctx, st[1])
	if err != nil || res.Affected != 4 {
		t.Fatalf("UPDATE = %+v, %v", res, err)
	}
	ro := openTest(t, true)
	if _, err := ro.Run(ctx, st[1]); !errors.Is(err, ErrReadOnly) {
		t.Errorf("solo lectura: %v", err)
	}
}

func TestRunAllSeDeshaceSiFalla(t *testing.T) {
	db := openTest(t, false)
	ctx := context.Background()
	st := db.Split(`DELETE FROM pedidos; SELECT COUNT(*) FROM pedidos; INSERT INTO no_existe VALUES (1)`)
	_, err := db.RunAll(ctx, st, 100)
	var se *ScriptError
	if !errors.As(err, &se) || se.Index != 2 {
		t.Fatalf("esperaba el error en la sentencia 3, fue %v", err)
	}
	n, _ := db.scalar(ctx, db.stmt("SELECT COUNT(*) FROM pedidos"))
	if n != 3 {
		t.Fatalf("el DELETE no se deshizo: quedan %d pedidos", n)
	}
	res, err := db.RunAll(ctx, db.Split(`DELETE FROM pedidos WHERE total < 60; SELECT total FROM pedidos ORDER BY total`), 1)
	if err != nil {
		t.Fatal(err)
	}
	if res[0].Affected != 1 || len(res[1].Rows) != 1 || !res[1].More || res[1].Rows[0][0].S != "75" {
		t.Fatalf("guion: %+v / %+v", res[0], res[1])
	}
}

func fetchAll(t *testing.T, p *Preview) [][]driver.Value {
	t.Helper()
	if p.Cursor == nil {
		return p.Rows
	}
	rows, err := p.Cursor.Fetch(1000)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func TestPreviewUpdateAntesYDespues(t *testing.T) {
	db := openTest(t, false)
	ctx := context.Background()
	p := db.Preview(ctx, db.Classify("UPDATE clientes SET saldo = saldo * 2, ciudad = 'CDMX' WHERE id IN (1, 2, 3)"))
	defer p.Close()
	if p.Err != nil {
		t.Fatal(p.Err)
	}
	if p.Action != ActionUpdate || p.Table != "clientes" || p.Count != 3 || p.Whole || p.Danger {
		t.Fatalf("vista previa: %+v", p)
	}
	want := []PreviewColumn{
		{"id", RoleKey, driver.FamilyNumber}, {"saldo", RoleBefore, driver.FamilyNumber}, {"saldo", RoleAfter, driver.FamilyNumber},
		{"ciudad", RoleBefore, driver.FamilyText}, {"ciudad", RoleAfter, driver.FamilyText},
	}
	if len(p.Columns) != len(want) {
		t.Fatalf("columnas = %+v", p.Columns)
	}
	for i := range want {
		if p.Columns[i] != want[i] {
			t.Errorf("columna %d = %+v, esperaba %+v", i, p.Columns[i], want[i])
		}
	}
	rows := fetchAll(t, p)
	if len(rows) != 3 || rows[1][0].S != "2" || rows[1][1].S != "20" || rows[1][2].S != "40" || rows[1][4].S != "CDMX" {
		t.Fatalf("filas = %+v", rows)
	}
	p.Close()
	// Nada cambió.
	n, _ := db.scalar(ctx, db.stmt("SELECT COUNT(*) FROM clientes WHERE ciudad = 'CDMX'"))
	if n != 0 {
		t.Fatal("la vista previa escribió")
	}
}

func TestPreviewSinWhere(t *testing.T) {
	db := openTest(t, false)
	p := db.Preview(context.Background(), db.Classify("delete from pedidos"))
	defer p.Close()
	if p.Err != nil || p.Count != 3 || !p.Whole || !p.Danger || p.Action != ActionDelete {
		t.Fatalf("vista previa: %+v", p)
	}
	if rows := fetchAll(t, p); len(rows) != 3 || len(p.Columns) != 3 {
		t.Fatalf("filas %d, columnas %+v", len(rows), p.Columns)
	}
}

func TestPreviewDeleteConCTEYLimite(t *testing.T) {
	db := openTest(t, false)
	p := db.Preview(context.Background(), db.Classify(
		"WITH ricos AS (SELECT id FROM clientes WHERE saldo > 100) DELETE FROM clientes WHERE id IN (SELECT id FROM ricos)"))
	defer p.Close()
	if p.Err != nil || p.Count != 10 {
		t.Fatalf("vista previa: count=%d err=%v", p.Count, p.Err)
	}
	if rows := fetchAll(t, p); len(rows) != 10 || rows[0][1].S != "cliente 11" {
		t.Fatalf("filas: %+v", rows)
	}
}

func TestPreviewUpdateFrom(t *testing.T) {
	db := openTest(t, false)
	p := db.Preview(context.Background(), db.Classify(
		"UPDATE clientes AS c SET saldo = p.total FROM pedidos p WHERE p.cliente_id = c.id AND p.total > 60"))
	defer p.Close()
	if p.Err != nil || p.Count != 2 || !p.Approx {
		t.Fatalf("vista previa: %+v", p)
	}
	rows := fetchAll(t, p)
	if len(rows) != 2 || len(rows[0]) != 3 {
		t.Fatalf("filas: %+v", rows)
	}
}

func TestPreviewInsert(t *testing.T) {
	db := openTest(t, false)
	ctx := context.Background()
	p := db.Preview(ctx, db.Classify("INSERT INTO pedidos (cliente_id, total) VALUES (3, 10.5), (4, NULL), (5, 'x,y')"))
	if p.Err != nil || p.Count != 3 || len(p.Rows) != 3 || len(p.Columns) != 2 || p.Columns[1].Name != "total" {
		t.Fatalf("VALUES: %+v", p)
	}
	if !p.Rows[1][1].Null || p.Rows[2][1].S != "x,y" {
		t.Errorf("valores: %+v", p.Rows)
	}
	p = db.Preview(ctx, db.Classify("INSERT INTO pedidos (cliente_id, total) SELECT id, saldo FROM clientes WHERE id <= 4"))
	defer p.Close()
	if p.Err != nil || p.Count != 4 {
		t.Fatalf("SELECT: %+v", p)
	}
	if rows := fetchAll(t, p); len(rows) != 4 || p.Columns[0].Name != "cliente_id" {
		t.Fatalf("filas: %+v / %+v", rows, p.Columns)
	}
}

func TestPreviewDrop(t *testing.T) {
	db := openTest(t, false)
	p := db.Preview(context.Background(), db.Classify("DROP TABLE IF EXISTS pedidos, no_existe"))
	if p.Action != ActionDrop || !p.Danger || len(p.Tables) != 2 || p.Tables[0].Rows != 3 || p.Tables[1].Rows != -1 {
		t.Fatalf("vista previa: %+v", p)
	}
	p = db.Preview(context.Background(), db.Classify("CREATE INDEX ix ON pedidos (total)"))
	if p.Action != ActionOther || len(p.Notes) == 0 {
		t.Fatalf("CREATE: %+v", p)
	}
}

func TestPreviewErrorNoBloquea(t *testing.T) {
	db := openTest(t, false)
	p := db.Preview(context.Background(), db.Classify("UPDATE no_existe SET a = 1 WHERE b = 2"))
	if p.Err == nil || !p.Danger || p.Cursor != nil {
		t.Fatalf("esperaba un error de vista previa: %+v", p)
	}
}

func TestSustitucionSecuencial(t *testing.T) {
	syn := driver.Syntax{Backtick: true}
	cases := []struct{ expr, want string }{
		{"saldo + 1", "(saldo * 2) + 1"},
		{"c.saldo + `saldo`", "(saldo * 2) + (saldo * 2)"},
		{"otra.saldo", "otra.saldo"},
		{"saldo(3)", "saldo(3)"},
	}
	for _, c := range cases {
		if got := substitute(c.expr, "saldo", "c", "(saldo * 2)", syn); got != c.want {
			t.Errorf("substitute(%q) = %q, esperaba %q", c.expr, got, c.want)
		}
	}
}
