// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package drivertest

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Abdiel130/sqlark/internal/driver"
)

// Verificación de las capacidades de datos. Se crean dos tablas propias
// (padre e hija con llave foránea) y se borran al terminar; los nombres no
// chocan con nada real.

const (
	parentTable = "sqlark_conformidad_padre"
	childTable  = "sqlark_conformidad_hija"
)

// fixture crea las tablas de prueba y las borra al terminar la prueba.
func fixture(t *testing.T, ctx context.Context, c driver.Conn, cfg driver.ConnConfig) driver.Querier { //nolint:revive // misma firma que capChecks
	t.Helper()
	q, ok := c.(driver.Querier)
	if !ok {
		t.Fatal("declara CapQuery pero no implementa driver.Querier")
	}
	d := c.Dialect()
	parent, child := d.QuoteIdent(parentTable), d.QuoteIdent(childTable)
	db := dbOf(cfg)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := q.Exec(ctx, driver.Statement{Database: db, SQL: sql, Args: args}); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	drop := func() {
		for _, tb := range []string{child, parent} {
			_, _ = q.Exec(context.Background(), driver.Statement{Database: db, SQL: "DROP TABLE IF EXISTS " + tb})
		}
	}
	drop()
	t.Cleanup(drop)
	exec("CREATE TABLE " + parent + " (id INTEGER PRIMARY KEY, nombre VARCHAR(40) NOT NULL, nota VARCHAR(40))")
	exec("CREATE TABLE " + child + " (id INTEGER PRIMARY KEY, padre_id INTEGER, " +
		"FOREIGN KEY (padre_id) REFERENCES " + parent + " (id))")
	p := d.Placeholder
	exec("INSERT INTO "+parent+" (id, nombre, nota) VALUES ("+p(1)+", "+p(2)+", "+p(3)+"), ("+p(4)+", "+p(5)+", "+p(6)+"), ("+p(7)+", "+p(8)+", "+p(9)+")",
		1, "uno", "con nota", 2, "dos", nil, 3, "tres ñandú", "")
	return q
}

// dbOf es la base para las sentencias: la de la conexión (en motores de
// archivo, la que se abrió).
func dbOf(cfg driver.ConnConfig) string {
	if cfg.Path != "" {
		return ""
	}
	return cfg.Database
}

func checkQuery(t *testing.T, ctx context.Context, c driver.Conn, cfg driver.ConnConfig) { //nolint:revive // misma firma que capChecks
	q := fixture(t, ctx, c, cfg)
	d := c.Dialect()
	db := dbOf(cfg)
	parent := d.QuoteIdent(parentTable)

	t.Run("PorPartes", func(t *testing.T) {
		rows, err := q.Query(ctx, driver.Statement{Database: db,
			SQL: "SELECT id, nombre, nota FROM " + parent + " ORDER BY id"})
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		if cols := rows.Columns(); len(cols) != 3 || !strings.EqualFold(cols[1].Name, "nombre") {
			t.Fatalf("columnas = %+v", cols)
		}
		first, err := rows.Fetch(2)
		if err != nil || len(first) != 2 {
			t.Fatalf("Fetch(2) = %d filas, %v", len(first), err)
		}
		rest, err := rows.Fetch(10)
		if err != nil || len(rest) != 1 {
			t.Fatalf("Fetch(10) = %d filas, %v (esperaba la última)", len(rest), err)
		}
		if got := first[0][0]; got.Null || got.S != "1" {
			t.Errorf("id = %+v, esperaba «1»", got)
		}
		if got := first[1][2]; !got.Null {
			t.Errorf("nota de la fila 2 debe ser NULL: %+v", got)
		}
		if got := rest[0]; got[1].S != "tres ñandú" || got[2].Null || got[2].S != "" {
			t.Errorf("fila 3 = %+v (texto vacío no es NULL)", got)
		}
		if more, err := rows.Fetch(5); err != nil || len(more) != 0 {
			t.Errorf("Fetch después del final = %d filas, %v", len(more), err)
		}
		if err := rows.Close(); err != nil {
			t.Errorf("Close dos veces: %v", err)
		}
	})

	count := func(t *testing.T) string {
		t.Helper()
		rows, err := q.Query(ctx, driver.Statement{Database: db, SQL: "SELECT COUNT(*) FROM " + parent})
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		r, err := rows.Fetch(1)
		if err != nil || len(r) != 1 {
			t.Fatalf("COUNT: %v", err)
		}
		return r[0][0].S
	}

	t.Run("FilasAfectadas", func(t *testing.T) {
		res, err := q.Exec(ctx, driver.Statement{Database: db,
			SQL: "UPDATE " + parent + " SET nota = " + d.Placeholder(1) + " WHERE id >= " + d.Placeholder(2), Args: []any{"x", 2}})
		if err != nil {
			t.Fatal(err)
		}
		if res.RowsAffected != 2 {
			t.Errorf("RowsAffected = %d, esperaba 2", res.RowsAffected)
		}
		// Mismo valor otra vez: cuentan las filas que coinciden.
		res, err = q.Exec(ctx, driver.Statement{Database: db,
			SQL: "UPDATE " + parent + " SET nota = " + d.Placeholder(1) + " WHERE id = " + d.Placeholder(2), Args: []any{"x", 2}})
		if err != nil || res.RowsAffected != 1 {
			t.Errorf("RowsAffected sin cambio de valor = %d, %v; esperaba 1 (filas que coinciden)", res.RowsAffected, err)
		}
	})

	t.Run("Transaccion", func(t *testing.T) {
		tx, err := q.Begin(ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, driver.Statement{SQL: "DELETE FROM " + parent + " WHERE id = 3"}); err != nil {
			t.Fatal(err)
		}
		if err := tx.Rollback(); err != nil {
			t.Fatal(err)
		}
		if err := tx.Rollback(); err != nil {
			t.Errorf("Rollback después de terminar no debe fallar: %v", err)
		}
		if n := count(t); n != "3" {
			t.Fatalf("después de deshacer hay %s filas, esperaba 3", n)
		}
		tx, err = q.Begin(ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, driver.Statement{SQL: "DELETE FROM " + parent + " WHERE id = 3"}); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		if n := count(t); n != "2" {
			t.Fatalf("después de confirmar hay %s filas, esperaba 2", n)
		}
	})

	t.Run("ErrorDeSintaxis", func(t *testing.T) {
		if _, err := q.Query(ctx, driver.Statement{Database: db, SQL: "SELEC 1"}); err == nil {
			t.Fatal("una sentencia inválida debe fallar")
		}
	})

	t.Run("ContextoCancelado", func(t *testing.T) {
		cctx, cancel := context.WithCancel(ctx)
		cancel()
		if _, err := q.Query(cctx, driver.Statement{Database: db, SQL: "SELECT 1"}); !errors.Is(err, driver.ErrCanceled) {
			t.Fatalf("Query con el contexto cancelado debe devolver ErrCanceled, devolvió %v", err)
		}
	})
}

func checkSchema(t *testing.T, ctx context.Context, c driver.Conn, cfg driver.ConnConfig) { //nolint:revive // misma firma que capChecks
	ds, ok := c.(driver.Describer)
	if !ok {
		t.Fatal("declara CapSchema pero no implementa driver.Describer")
	}
	db := dbOf(cfg)
	if _, err := ds.Describe(ctx, db, "sqlark_no_existe_tabla"); !errors.Is(err, driver.ErrNoTable) {
		t.Errorf("Describe de una tabla que no existe debe devolver ErrNoTable, devolvió %v", err)
	}
	if _, ok := c.(driver.Querier); !ok {
		t.Skip("sin CapQuery no se pueden crear tablas de prueba")
	}
	fixture(t, ctx, c, cfg)

	p, err := ds.Describe(ctx, db, parentTable)
	if err != nil {
		t.Fatal(err)
	}
	if p.Kind != driver.KindTable || len(p.Columns) != 3 {
		t.Fatalf("padre = %+v", p)
	}
	id, name, note := p.Columns[0], p.Columns[1], p.Columns[2]
	if id.Name != "id" || !id.Primary || id.Family != driver.FamilyNumber {
		t.Errorf("columna id = %+v", id)
	}
	if name.Nullable || !note.Nullable || name.Family != driver.FamilyText {
		t.Errorf("nombre = %+v, nota = %+v", name, note)
	}
	if pk := p.PrimaryKey(); len(pk) != 1 || pk[0] != 0 {
		t.Errorf("llave primaria = %v", pk)
	}
	if p.DDL == "" {
		t.Error("falta la definición (DDL)")
	}
	if len(p.Referenced) != 1 || p.Referenced[0].Table != childTable {
		t.Errorf("relaciones entrantes del padre = %+v", p.Referenced)
	}
	h, err := ds.Describe(ctx, db, childTable)
	if err != nil {
		t.Fatal(err)
	}
	if len(h.ForeignKeys) != 1 {
		t.Fatalf("llaves de la hija = %+v", h.ForeignKeys)
	}
	fk := h.ForeignKeys[0]
	if fk.RefTable != parentTable || len(fk.Columns) != 1 || fk.Columns[0] != "padre_id" || fk.RefColumns[0] != "id" {
		t.Errorf("llave de la hija = %+v", fk)
	}
}
