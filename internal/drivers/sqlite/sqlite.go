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
	"slices"
	"strings"

	"modernc.org/sqlite"

	"github.com/Abdiel130/sqlark/internal/driver"
	"github.com/Abdiel130/sqlark/internal/driver/sqlbase"
)

// MemoryPath abre una base en memoria (útil para pruebas).
const MemoryPath = ":memory:"

// Códigos primarios de SQLite que sqlark distingue.
const (
	codePerm     = 3
	codeBusy     = 5
	codeLocked   = 6
	codeReadOnly = 8
	codeCantOpen = 14
	codeAuth     = 23
	codeNotADB   = 26
)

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
		Capabilities: []driver.Capability{driver.CapDatabases, driver.CapTables, driver.CapSchema, driver.CapQuery, driver.CapDDL,
			driver.CapImport, driver.CapExport},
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
		return nil, driver.Errorf(driver.ErrConfig, "falta la ruta del archivo SQLite")
	}
	memory := path == MemoryPath

	if !memory {
		st, err := os.Stat(path)
		switch {
		case errors.Is(err, fs.ErrNotExist) && !cfg.Create:
			return nil, driver.Errorf(driver.ErrUnreachable, "el archivo %q no existe (usa --create para crearlo)", path)
		case errors.Is(err, fs.ErrPermission):
			return nil, driver.Wrap(driver.ErrAuth, err)
		case err == nil && st.IsDir():
			return nil, driver.Errorf(driver.ErrConfig, "%q es una carpeta, no un archivo SQLite", path)
		}
	}

	db, err := sql.Open("sqlite", buildDSN(path, cfg))
	if err != nil {
		return nil, driver.Wrap(driver.ErrConfig, err)
	}
	pool := sqlbase.DefaultPool
	if memory {
		// Cada conexión a :memory: es una base distinta: se usa una sola y
		// nunca se cierra por inactividad (se perderían los datos).
		pool = sqlbase.Pool{MaxOpen: 1, MaxIdle: 1}
	}
	base, err := sqlbase.Open(ctx, db, sqlbase.Options{
		Pool: pool, Classify: classify, Check: checkFile, Family: columnFamily, KeepSessions: memory,
	})
	if err != nil {
		return nil, err
	}
	return &Conn{DB: base, path: path}, nil
}

// checkFile lee el esquema: el ping de SQLite no abre el archivo de verdad,
// así que un archivo que no es base de datos pasaría sin esta consulta.
func checkFile(ctx context.Context, db *sql.DB) error {
	var n int
	return db.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_schema").Scan(&n)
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

// classify reconoce los códigos de SQLite.
func classify(err error) error {
	var se *sqlite.Error
	if !errors.As(err, &se) {
		return nil
	}
	switch se.Code() & 0xff {
	case codeCantOpen:
		return driver.ErrUnreachable
	case codeNotADB:
		return driver.ErrConfig
	case codePerm, codeAuth, codeReadOnly:
		return driver.ErrAuth
	case codeBusy, codeLocked:
		return driver.ErrTimeout
	}
	return nil
}

// Conn es una conexión SQLite.
type Conn struct {
	*sqlbase.DB
	path string
}

var (
	_ driver.Conn           = (*Conn)(nil)
	_ driver.DatabaseLister = (*Conn)(nil)
	_ driver.TableLister    = (*Conn)(nil)
	_ driver.Describer      = (*Conn)(nil)
	_ driver.Querier        = (*Conn)(nil)
	_ driver.SessionOpener  = (*Conn)(nil)
)

// Server devuelve la versión de la librería SQLite.
func (c *Conn) Server(ctx context.Context) (driver.ServerInfo, error) {
	var v string
	if err := c.Row(ctx, "SELECT sqlite_version()", nil, &v); err != nil {
		return driver.ServerInfo{}, err
	}
	return driver.ServerInfo{Flavor: "sqlite", Version: v, Database: c.path}, nil
}

// Dialect devuelve el dialecto SQLite.
func (c *Conn) Dialect() driver.Dialect { return Dialect{} }

// Databases lista las bases adjuntas ("main", "temp" y las de ATTACH).
func (c *Conn) Databases(ctx context.Context) ([]string, error) {
	return c.Strings(ctx, "SELECT name FROM pragma_database_list ORDER BY seq")
}

// Tables lista tablas y vistas de la base indicada ("" = main).
func (c *Conn) Tables(ctx context.Context, database string) ([]driver.TableInfo, error) {
	if database == "" || database == c.path {
		database = "main"
	}
	dbs, err := c.Databases(ctx)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(dbs, database) {
		return nil, driver.Errorf(driver.ErrNotFound, "%q", database)
	}
	q := fmt.Sprintf(`SELECT name, type FROM %s.sqlite_schema
		WHERE type IN ('table','view') AND name NOT LIKE 'sqlite\_%%' ESCAPE '\'
		ORDER BY name`, Dialect{}.QuoteIdent(database))
	return c.DB.Tables(ctx, q, tableKind)
}

func tableKind(t string) driver.TableKind {
	if t == "view" {
		return driver.KindView
	}
	return driver.KindTable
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

// Syntax: SQLite también acepta `identificadores` y [identificadores].
func (Dialect) Syntax() driver.Syntax { return driver.Syntax{Backtick: true, Brackets: true} }

var _ driver.SyntaxDialect = Dialect{}
