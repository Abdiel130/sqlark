// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package data

import (
	"context"
	"slices"
	"testing"

	"github.com/Abdiel130/sqlark/internal/driver"
)

func widen(t *testing.T, db *DB, sql string, scope Scope) (*Preview, [][]driver.Value) {
	t.Helper()
	ctx := context.Background()
	p := db.Preview(ctx, db.Classify(sql))
	t.Cleanup(p.Close)
	if p.Err != nil {
		t.Fatal(p.Err)
	}
	p.Close() // la conexión lee un cursor a la vez
	w, err := db.Widen(ctx, p, scope)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(w.Close)
	return w, fetchAll(t, w)
}

func roles(p *Preview) []Role {
	out := make([]Role, len(p.Columns))
	for i, c := range p.Columns {
		out[i] = c.Role
	}
	return out
}

func TestWidenUpdateFilasConTodasLasColumnas(t *testing.T) {
	db := openTest(t, false)
	w, rows := widen(t, db, "UPDATE clientes SET saldo = saldo * 2 WHERE id IN (2, 3)", ScopeRows)
	// id, nombre, ciudad, saldo antes, saldo después, año
	want := []Role{RoleKey, RoleValue, RoleValue, RoleBefore, RoleAfter, RoleValue}
	if got := roles(w); !slices.Equal(got, want) {
		t.Fatalf("papeles = %v, esperaba %v", got, want)
	}
	if len(rows) != 2 || rows[0][1].S != "cliente 2" || rows[0][2].S != "León" || rows[0][3].S != "20" || rows[0][4].S != "40" {
		t.Fatalf("filas = %+v", rows)
	}
	if w.Count != 2 || w.Action != ActionUpdate {
		t.Fatalf("vista: %+v", w)
	}
}

func TestWidenUpdateTablaCompletaMarcaLasQueCambian(t *testing.T) {
	db := openTest(t, false)
	w, rows := widen(t, db,
		"WITH pocos AS (SELECT id FROM clientes WHERE id <= 5) UPDATE clientes SET ciudad = 'CDMX' WHERE id IN (SELECT id FROM pocos) AND ciudad = 'León'",
		ScopeTable)
	if w.Columns[0].Role != RoleMark || w.Columns[3].Role != RoleBefore || w.Columns[4].Role != RoleAfter {
		t.Fatalf("columnas = %+v", w.Columns)
	}
	if len(rows) != 20 {
		t.Fatalf("filas = %d, esperaba la tabla entera", len(rows))
	}
	var marked []string
	for _, r := range rows {
		if r[0].S != "" {
			marked = append(marked, r[1].S)
			if r[0].S != "cambia" || r[4].S != "CDMX" || r[3].S != "León" {
				t.Fatalf("fila marcada = %+v", r)
			}
		} else if !r[4].Null {
			t.Fatalf("fila sin cambio con después: %+v", r)
		}
	}
	if !slices.Equal(marked, []string{"2", "4"}) {
		t.Fatalf("marcadas = %v", marked)
	}
}

func TestWidenUpdateConAliasYFrom(t *testing.T) {
	db := openTest(t, false)
	sql := "UPDATE clientes AS c SET saldo = p.total FROM pedidos p WHERE p.cliente_id = c.id AND p.total > 60"
	w, rows := widen(t, db, sql, ScopeRows)
	if len(rows) != 2 || len(w.Columns) != 6 {
		t.Fatalf("filas %+v, columnas %+v", rows, w.Columns)
	}
	_, rows = widen(t, db, sql, ScopeTable)
	n := 0
	for _, r := range rows {
		if r[0].S == "cambia" {
			n++
		}
	}
	if len(rows) != 20 || n != 2 {
		t.Fatalf("filas %d, marcadas %d", len(rows), n)
	}
}

func TestWidenDeleteSoloTablaCompleta(t *testing.T) {
	db := openTest(t, false)
	p := db.Preview(context.Background(), db.Classify("DELETE FROM pedidos WHERE total < 80"))
	p.Close()
	if got := p.Scopes(); !slices.Equal(got, []Scope{ScopeChanges, ScopeTable}) {
		t.Fatalf("alcances = %v", got)
	}
	_, rows := widen(t, db, "DELETE FROM pedidos WHERE total < 80", ScopeTable)
	if len(rows) != 3 || rows[0][0].S != "" || rows[1][0].S != "se borra" || rows[2][0].S != "se borra" {
		t.Fatalf("filas = %+v", rows)
	}
}

func TestWidenNoDisponible(t *testing.T) {
	db := openTest(t, false)
	ctx := context.Background()
	for _, sql := range []string{
		"INSERT INTO pedidos (cliente_id, total) VALUES (3, 1)",
		"UPDATE no_existe SET a = 1",
		"DROP TABLE pedidos",
	} {
		p := db.Preview(ctx, db.Classify(sql))
		p.Close()
		if got := p.Scopes(); len(got) != 1 {
			t.Errorf("%s: alcances = %v", sql, got)
		}
		if _, err := db.Widen(ctx, p, ScopeTable); err == nil {
			t.Errorf("%s: se abrió una vista que no existe", sql)
		}
	}
}
