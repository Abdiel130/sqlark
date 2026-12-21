// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package data

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/Abdiel130/sqlark/internal/driver"
	"github.com/Abdiel130/sqlark/internal/drivers/sqlite"
)

// Meta de rendimiento: abrir una tabla de un millón de filas sin trabarse.
// La base es un SQLite desechable en un directorio temporal; nunca se toca
// una base real. Se corren con `make bench`.

const benchRows = 1_000_000

var (
	benchOnce sync.Once
	benchDir  string
	benchErr  error
)

// benchDB abre la tabla de un millón de filas, creándola la primera vez.
func benchDB(b *testing.B) (*DB, *driver.TableSchema) {
	b.Helper()
	ctx := context.Background()
	d := sqlite.New()
	benchOnce.Do(func() {
		benchDir, benchErr = makeBenchDir()
		if benchErr != nil {
			return
		}
		var c driver.Conn
		c, benchErr = d.Open(ctx, driver.ConnConfig{Path: filepath.Join(benchDir, "millon.db"), Create: true})
		if benchErr != nil {
			return
		}
		defer func() { _ = c.Close() }()
		q := c.(driver.Querier)
		for _, s := range []string{
			`CREATE TABLE movimientos (id INTEGER PRIMARY KEY, cuenta TEXT NOT NULL, concepto TEXT, importe REAL, fecha TEXT)`,
			`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 1000000)
			 INSERT INTO movimientos SELECT i, 'C-' || (i % 5000), 'concepto de prueba ' || i,
			   (i % 997) * 1.5, date('2026-01-01', '+' || (i % 365) || ' days') FROM n`,
		} {
			if _, benchErr = q.Exec(ctx, driver.Statement{SQL: s}); benchErr != nil {
				return
			}
		}
	})
	if benchErr != nil {
		b.Fatal(benchErr)
	}
	c, err := d.Open(ctx, driver.ConnConfig{Path: filepath.Join(benchDir, "millon.db"), ReadOnly: true})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = c.Close() })
	db, err := Open(c, d.Info(), "main", true)
	if err != nil {
		b.Fatal(err)
	}
	s, err := db.Describe(ctx, "movimientos")
	if err != nil {
		b.Fatal(err)
	}
	return db, s
}

// makeBenchDir es un directorio temporal que dura todo el proceso de
// benchmarks (b.TempDir se borra al terminar cada uno y la tabla se reusa);
// TestMain lo borra al final.
func makeBenchDir() (string, error) {
	return os.MkdirTemp("", "sqlark-bench-")
}

func TestMain(m *testing.M) {
	code := m.Run()
	if benchDir != "" {
		_ = os.RemoveAll(benchDir)
	}
	os.Exit(code)
}

func benchPage(b *testing.B, q PageQuery) {
	db, s := benchDB(b)
	ctx := context.Background()
	b.ResetTimer()
	for b.Loop() {
		p, err := db.Page(ctx, s, q)
		if err != nil {
			b.Fatal(err)
		}
		if len(p.Rows) == 0 {
			b.Fatal("página vacía")
		}
	}
}

// Abrir la tabla: primera página con el conteo, como lo hace la rejilla.
func BenchmarkAbrirTablaMillon(b *testing.B) {
	benchPage(b, PageQuery{Limit: 200, Count: true})
}

// Saltar a media tabla.
func BenchmarkPaginaMediaTablaMillon(b *testing.B) {
	benchPage(b, PageQuery{Limit: 200, Offset: benchRows / 2})
}

// Filtro y orden escritos por el usuario sobre columnas sin índice.
func BenchmarkFiltroYOrdenMillon(b *testing.B) {
	benchPage(b, PageQuery{Limit: 200, Count: true, Where: "cuenta = 'C-42'", Order: "importe DESC"})
}
