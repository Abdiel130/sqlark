// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package sqlbase_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/Abdiel130/sqlark/internal/driver"
	"github.com/Abdiel130/sqlark/internal/driver/sqlbase"

	_ "modernc.org/sqlite"
)

func open(t *testing.T, o sqlbase.Options) *sqlbase.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file::memory:")
	if err != nil {
		t.Fatal(err)
	}
	o.Pool = sqlbase.Pool{MaxOpen: 1, MaxIdle: 1}
	b, err := sqlbase.Open(context.Background(), db, o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = b.Close() })
	return b
}

func TestListasYFilas(t *testing.T) {
	ctx := context.Background()
	b := open(t, sqlbase.Options{})
	if _, err := b.SQL().ExecContext(ctx, `CREATE TABLE a (x TEXT); CREATE VIEW v AS SELECT x FROM a`); err != nil {
		t.Fatal(err)
	}
	names, err := b.Strings(ctx, "SELECT name, type FROM sqlite_schema ORDER BY name")
	if err != nil || len(names) != 2 || names[0] != "a" {
		t.Fatalf("Strings = %v, %v", names, err)
	}
	empty, err := b.Strings(ctx, "SELECT x FROM a")
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("una consulta sin filas da lista vacía, no nil: %v %v", empty, err)
	}
	tables, err := b.Tables(ctx, "SELECT name, type FROM sqlite_schema ORDER BY name", func(s string) driver.TableKind {
		if s == "view" {
			return driver.KindView
		}
		return driver.KindTable
	})
	if err != nil || len(tables) != 2 || tables[1].Kind != driver.KindView {
		t.Fatalf("Tables = %+v, %v", tables, err)
	}
	var n int
	if err := b.Row(ctx, "SELECT count(*) FROM a", nil, &n); err != nil || n != 0 {
		t.Fatalf("Row = %d, %v", n, err)
	}
}

func TestCerradaDaErrClosed(t *testing.T) {
	ctx := context.Background()
	b := open(t, sqlbase.Options{})
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	if err := b.Close(); err != nil {
		t.Error("cerrar dos veces no es error")
	}
	if err := b.Ping(ctx); !errors.Is(err, driver.ErrClosed) {
		t.Errorf("Ping: %v", err)
	}
	if _, err := b.Strings(ctx, "SELECT 1"); !errors.Is(err, driver.ErrClosed) {
		t.Errorf("Strings: %v", err)
	}
}

func TestErroresDeConsultaSinCategoriaQuedanIgual(t *testing.T) {
	b := open(t, sqlbase.Options{})
	_, err := b.Strings(context.Background(), "SELEC mal")
	if err == nil || driver.KindOf(err) != nil {
		t.Errorf("un error de sintaxis no es de conexión: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := b.Strings(ctx, "SELECT 1"); !errors.Is(err, driver.ErrCanceled) {
		t.Errorf("contexto cancelado: %v", err)
	}
}

func TestCheckFallidoCierraYClasifica(t *testing.T) {
	db, _ := sql.Open("sqlite", "file::memory:")
	want := errors.New("no es una base")
	_, err := sqlbase.Open(context.Background(), db, sqlbase.Options{
		Check:    func(context.Context, *sql.DB) error { return want },
		Classify: func(error) error { return driver.ErrConfig },
	})
	if !errors.Is(err, driver.ErrConfig) || !errors.Is(err, want) {
		t.Fatalf("Check: %v", err)
	}
	if err := db.Ping(); err == nil {
		t.Error("si Open falla, el pool queda cerrado")
	}
}
