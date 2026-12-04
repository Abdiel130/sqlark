// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

// Package sqlbase reúne lo que comparten los adaptadores construidos sobre
// database/sql: abrir y validar el pool, cerrar una sola vez, clasificar
// errores y leer listas comunes (nombres, tablas). Así cada adaptador solo
// escribe su SQL y sus códigos de error.
//
// Es parte del motor driver: no conoce ningún motor concreto.
package sqlbase

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Abdiel130/sqlark/internal/driver"
)

// Pool configura el pool de conexiones de database/sql.
type Pool struct {
	MaxOpen     int
	MaxIdle     int
	MaxIdleTime time.Duration
	MaxLifetime time.Duration
}

// DefaultPool sirve a un cliente interactivo: pocas conexiones, que se
// liberan si no se usan y se renuevan antes de que el servidor las corte.
var DefaultPool = Pool{MaxOpen: 4, MaxIdle: 2, MaxIdleTime: 5 * time.Minute, MaxLifetime: 30 * time.Minute}

// Apply aplica la configuración al pool.
func (p Pool) Apply(db *sql.DB) {
	db.SetMaxOpenConns(p.MaxOpen)
	db.SetMaxIdleConns(p.MaxIdle)
	db.SetConnMaxIdleTime(p.MaxIdleTime)
	db.SetConnMaxLifetime(p.MaxLifetime)
}

// Classifier reconoce los códigos de error propios de un motor y devuelve su
// categoría (driver.ErrAuth, driver.ErrNotFound…) o nil si no los reconoce.
type Classifier func(error) error

// Options configura Open.
type Options struct {
	Pool Pool
	// Classify reconoce los errores propios del motor (puede ser nil).
	Classify Classifier
	// Check valida la conexión después del ping (por ejemplo, que un archivo
	// sea realmente una base). Puede ser nil.
	Check func(ctx context.Context, db *sql.DB) error
}

// Open configura el pool, hace ping y corre Check. Si algo falla cierra el
// pool y devuelve el error con categoría (ErrUnreachable si no tiene otra).
func Open(ctx context.Context, db *sql.DB, o Options) (*DB, error) {
	if o.Pool == (Pool{}) {
		o.Pool = DefaultPool
	}
	o.Pool.Apply(db)
	fail := func(err error) (*DB, error) {
		_ = db.Close()
		return nil, driver.Classify(err, o.Classify, driver.ErrUnreachable)
	}
	if err := db.PingContext(ctx); err != nil {
		return fail(err)
	}
	if o.Check != nil {
		if err := o.Check(ctx, db); err != nil {
			return fail(err)
		}
	}
	return &DB{db: db, classify: o.Classify}, nil
}

// DB es la base común de una conexión de database/sql: ping, cierre único y
// consultas con errores clasificados. Los adaptadores la incrustan en su Conn.
type DB struct {
	db       *sql.DB
	classify Classifier

	closed    atomic.Bool
	closeOnce sync.Once
	closeErr  error
}

// SQL da acceso al pool para las consultas propias del adaptador.
func (b *DB) SQL() *sql.DB { return b.db }

// Err clasifica un error de consulta: si la conexión está cerrada devuelve
// ErrClosed; si es de red, tiempo o contexto le pone su categoría; los demás
// (por ejemplo, de sintaxis) quedan tal cual.
func (b *DB) Err(err error) error {
	switch {
	case err == nil:
		return nil
	case b.closed.Load() || errors.Is(err, sql.ErrConnDone) || err.Error() == "sql: database is closed":
		return driver.Wrap(driver.ErrClosed, err)
	}
	return driver.Classify(err, b.classify, nil)
}

// Ping verifica que la conexión siga viva.
func (b *DB) Ping(ctx context.Context) error {
	if b.closed.Load() {
		return driver.ErrClosed
	}
	if err := b.db.PingContext(ctx); err != nil {
		return driver.Classify(err, b.classify, driver.ErrUnreachable)
	}
	return nil
}

// Close cierra el pool. Llamarlo más de una vez no es error.
func (b *DB) Close() error {
	b.closeOnce.Do(func() {
		b.closed.Store(true)
		b.closeErr = b.db.Close()
	})
	return b.closeErr
}

// Closed indica si ya se cerró.
func (b *DB) Closed() bool { return b.closed.Load() }

// Row lee una sola fila en dest.
func (b *DB) Row(ctx context.Context, query string, args []any, dest ...any) error {
	if b.closed.Load() {
		return driver.ErrClosed
	}
	return b.Err(b.db.QueryRowContext(ctx, query, args...).Scan(dest...))
}

// Each corre la consulta y llama a scan por cada fila. Cierra las filas y
// revisa el error final de la iteración.
func (b *DB) Each(ctx context.Context, query string, args []any, scan func(*sql.Rows) error) error {
	if b.closed.Load() {
		return driver.ErrClosed
	}
	rows, err := b.db.QueryContext(ctx, query, args...)
	if err != nil {
		return b.Err(err)
	}
	defer rows.Close()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return b.Err(err)
		}
	}
	return b.Err(rows.Err())
}

// Strings lee la primera columna de cada fila como texto. Nunca devuelve nil
// sin error: una lista vacía es []string{}.
func (b *DB) Strings(ctx context.Context, query string, args ...any) ([]string, error) {
	out := []string{}
	err := b.Each(ctx, query, args, func(r *sql.Rows) error {
		var s sql.NullString
		if err := scanFirst(r, &s); err != nil {
			return err
		}
		out = append(out, s.String)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Tables lee filas (nombre, tipo) y convierte el tipo con kind. Nunca
// devuelve nil sin error.
func (b *DB) Tables(ctx context.Context, query string, kind func(string) driver.TableKind, args ...any) ([]driver.TableInfo, error) {
	out := []driver.TableInfo{}
	err := b.Each(ctx, query, args, func(r *sql.Rows) error {
		var name, typ string
		if err := r.Scan(&name, &typ); err != nil {
			return err
		}
		out = append(out, driver.TableInfo{Name: name, Kind: kind(typ)})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// scanFirst lee la primera columna e ignora las demás (PRAGMA y SHOW pueden
// devolver más columnas según la versión del servidor).
func scanFirst(r *sql.Rows, dest any) error {
	cols, err := r.Columns()
	if err != nil {
		return err
	}
	if len(cols) <= 1 {
		return r.Scan(dest)
	}
	args := make([]any, len(cols))
	args[0] = dest
	for i := 1; i < len(args); i++ {
		args[i] = new(sql.RawBytes)
	}
	return r.Scan(args...)
}
