// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

// Package sqlite implementa el motor SQLite con modernc.org/sqlite
// (Go puro, sin CGO, para mantener un binario único y fácil de distribuir).
package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"sync"

	"github.com/Abdiel130/sqlark/internal/driver"

	_ "modernc.org/sqlite" // registra "sqlite" en database/sql
)

// MemoryPath abre una base en memoria (útil para pruebas).
const MemoryPath = ":memory:"

func init() { driver.Register(New()) }

// Driver es el motor SQLite.
type Driver struct{}

// New crea el motor.
func New() *Driver { return &Driver{} }

// Info describe el motor.
func (*Driver) Info() driver.Info {
	return driver.Info{
		Name:           "sqlite",
		Version:        EngineVersion(),
		DisplayName:    "SQLite",
		Aliases:        []string{"sqlite3"},
		Schemes:        []string{"sqlite", "sqlite3", "file"},
		FileExtensions: []string{".db", ".sqlite", ".sqlite3", ".db3"},
		Status:         driver.StatusStable,
		Capabilities:   []driver.Capability{driver.CapDatabases, driver.CapTables},
	}
}

// Open abre el archivo indicado en cfg.Path. No crea el archivo salvo que
// cfg.Create sea true, para no dejar bases vacías por un error de dedo.
func (d *Driver) Open(ctx context.Context, cfg driver.ConnConfig) (driver.Conn, error) {
	path := cfg.Path
	if path == "" {
		path = cfg.Database
	}
	if path == "" {
		return nil, driver.Wrap(driver.ErrUnreachable, errors.New("falta la ruta del archivo SQLite"))
	}
	memory := path == MemoryPath

	if !memory && !cfg.Create {
		if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
			return nil, driver.Wrap(driver.ErrUnreachable,
				fmt.Errorf("el archivo %q no existe (usa --create para crearlo)", path))
		}
	}

	db, err := sql.Open("sqlite", buildDSN(path, cfg))
	if err != nil {
		return nil, driver.Wrap(driver.ErrUnreachable, err)
	}
	if memory {
		// Cada conexión a :memory: es una base distinta: se usa una sola.
		db.SetMaxOpenConns(1)
	} else {
		db.SetMaxOpenConns(4)
	}
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, driver.Wrap(driver.ErrUnreachable, err)
	}
	return &Conn{db: db, path: path}, nil
}

func buildDSN(path string, cfg driver.ConnConfig) string {
	mode := "rw"
	switch {
	case cfg.ReadOnly:
		mode = "ro"
	case cfg.Create:
		mode = "rwc"
	}
	params := []string{
		"_pragma=foreign_keys(1)",
		"_pragma=busy_timeout(5000)",
	}
	if path == MemoryPath {
		return "file::memory:?" + strings.Join(params, "&")
	}
	esc := strings.NewReplacer("%", "%25", "?", "%3f", "#", "%23").Replace(path)
	return "file:" + esc + "?mode=" + mode + "&" + strings.Join(params, "&")
}

// Conn es una conexión SQLite.
type Conn struct {
	db        *sql.DB
	path      string
	closeOnce sync.Once
	closeErr  error
}

var (
	_ driver.Conn           = (*Conn)(nil)
	_ driver.DatabaseLister = (*Conn)(nil)
	_ driver.TableLister    = (*Conn)(nil)
)

// Ping verifica la conexión.
func (c *Conn) Ping(ctx context.Context) error { return c.db.PingContext(ctx) }

// Server devuelve la versión de la librería SQLite.
func (c *Conn) Server(ctx context.Context) (driver.ServerInfo, error) {
	var v string
	if err := c.db.QueryRowContext(ctx, "SELECT sqlite_version()").Scan(&v); err != nil {
		return driver.ServerInfo{}, err
	}
	return driver.ServerInfo{Flavor: "sqlite", Version: v, Database: c.path}, nil
}

// Dialect devuelve el dialecto SQLite.
func (c *Conn) Dialect() driver.Dialect { return Dialect{} }

// Close cierra la conexión.
func (c *Conn) Close() error {
	c.closeOnce.Do(func() { c.closeErr = c.db.Close() })
	return c.closeErr
}

// Databases lista las bases adjuntas ("main", "temp" y las de ATTACH).
func (c *Conn) Databases(ctx context.Context) ([]string, error) {
	rows, err := c.db.QueryContext(ctx, "PRAGMA database_list")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var seq int
		var name, file string
		if err := rows.Scan(&seq, &name, &file); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

// Tables lista tablas y vistas de la base indicada ("" = main).
func (c *Conn) Tables(ctx context.Context, database string) ([]driver.TableInfo, error) {
	if database == "" || database == c.path {
		database = "main"
	}
	q := fmt.Sprintf(`SELECT name, type FROM %s.sqlite_schema
		WHERE type IN ('table','view') AND name NOT LIKE 'sqlite\_%%' ESCAPE '\'
		ORDER BY name`, Dialect{}.QuoteIdent(database))
	rows, err := c.db.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []driver.TableInfo{}
	for rows.Next() {
		var t driver.TableInfo
		var kind string
		if err := rows.Scan(&t.Name, &kind); err != nil {
			return nil, err
		}
		t.Kind = driver.KindTable
		if kind == "view" {
			t.Kind = driver.KindView
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// Dialect es el dialecto SQL de SQLite.
type Dialect struct{}

// Name identifica el dialecto.
func (Dialect) Name() string { return "sqlite" }

// QuoteIdent usa comillas dobles y duplica las internas.
func (Dialect) QuoteIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

// Placeholder usa "?".
func (Dialect) Placeholder(int) string { return "?" }
