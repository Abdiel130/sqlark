// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package sqlite_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Abdiel130/sqlark/internal/driver"
	"github.com/Abdiel130/sqlark/internal/driver/drivertest"
	"github.com/Abdiel130/sqlark/internal/drivers/sqlite"

	_ "modernc.org/sqlite"
)

// fixture crea un archivo SQLite con una tabla y una vista.
func fixture(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "prueba.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range []string{
		`CREATE TABLE clientes (id INTEGER PRIMARY KEY, nombre TEXT)`,
		`CREATE VIEW v_clientes AS SELECT nombre FROM clientes`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func TestConformanceFile(t *testing.T) {
	path := fixture(t)
	drivertest.Run(t, sqlite.New(), func(*testing.T) driver.ConnConfig {
		return driver.ConnConfig{Driver: "sqlite", Path: path}
	})
}

func TestConformanceMemory(t *testing.T) {
	drivertest.Run(t, sqlite.New(), func(*testing.T) driver.ConnConfig {
		return driver.ConnConfig{Driver: "sqlite", Path: sqlite.MemoryPath}
	})
}

func TestTables(t *testing.T) {
	ctx := context.Background()
	c, err := sqlite.New().Open(ctx, driver.ConnConfig{Path: fixture(t)})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	tables, err := driver.ListTables(ctx, c, "sqlite", "")
	if err != nil {
		t.Fatal(err)
	}
	want := []driver.TableInfo{{Name: "clientes", Kind: driver.KindTable}, {Name: "v_clientes", Kind: driver.KindView}}
	if len(tables) != len(want) {
		t.Fatalf("tablas = %+v, esperaba %+v", tables, want)
	}
	for i := range want {
		if tables[i] != want[i] {
			t.Errorf("tabla %d = %+v, esperaba %+v", i, tables[i], want[i])
		}
	}
}

func TestMissingFileNotCreated(t *testing.T) {
	path := filepath.Join(t.TempDir(), "no-existe.db")
	_, err := sqlite.New().Open(context.Background(), driver.ConnConfig{Path: path})
	if !errors.Is(err, driver.ErrUnreachable) {
		t.Fatalf("esperaba ErrUnreachable, fue %v", err)
	}
	c, err := sqlite.New().Open(context.Background(), driver.ConnConfig{Path: path, Create: true})
	if err != nil {
		t.Fatalf("con Create debe abrir: %v", err)
	}
	_ = c.Close()
}

func TestPathEscaping(t *testing.T) {
	// "?" y "#" tienen significado en una URI file:; deben escaparse.
	path := filepath.Join(t.TempDir(), "raro?#%.db")
	c, err := sqlite.New().Open(context.Background(), driver.ConnConfig{Path: path, Create: true})
	if err != nil {
		t.Fatal(err)
	}
	_ = c.Close()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("el archivo debía crearse con su nombre exacto: %v", err)
	}
}

func TestReadOnly(t *testing.T) {
	ctx := context.Background()
	c, err := sqlite.New().Open(ctx, driver.ConnConfig{Path: fixture(t), ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.Server(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestDialect(t *testing.T) {
	d := sqlite.Dialect{}
	if got := d.QuoteIdent(`a"b`); got != `"a""b"` {
		t.Errorf("QuoteIdent = %s", got)
	}
}

func TestArchivosQueNoSonBase(t *testing.T) {
	dir := t.TempDir()
	texto := filepath.Join(dir, "notas.db")
	if err := os.WriteFile(texto, []byte("esto no es una base de datos, solo texto suficiente para el encabezado"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		path string
		want error
	}{
		{texto, driver.ErrConfig},
		{dir, driver.ErrConfig},
	} {
		_, err := driver.Open(context.Background(), sqlite.New(), driver.ConnConfig{Path: c.path})
		if !errors.Is(err, c.want) {
			t.Errorf("%s: esperaba %v, fue %v", c.path, c.want, err)
		}
	}
}

func TestSoloLecturaNoEscribe(t *testing.T) {
	ctx := context.Background()
	c, err := sqlite.New().Open(ctx, driver.ConnConfig{Path: fixture(t), ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.(*sqlite.Conn).SQL().ExecContext(ctx, "INSERT INTO clientes (nombre) VALUES ('x')"); err == nil {
		t.Fatal("en solo lectura no se debe poder escribir")
	}
}
