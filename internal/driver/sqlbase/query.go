// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package sqlbase

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"

	"github.com/Abdiel130/sqlark/internal/driver"
)

// La capacidad CapQuery para los adaptadores sobre database/sql: basta con
// incrustar *DB y declarar la capacidad. Los errores salen clasificados y los
// resultados se leen por partes (ver rows.go).

var (
	_ driver.Querier = (*DB)(nil)
	_ driver.Tx      = (*tx)(nil)
)

// Query corre una sentencia que devuelve filas.
func (b *DB) Query(ctx context.Context, st driver.Statement) (driver.Rows, error) {
	db, err := b.For(st.Database)
	if err != nil {
		return nil, err
	}
	r, err := db.QueryContext(ctx, st.SQL, st.Args...)
	if err != nil {
		return nil, b.Err(err)
	}
	return b.newRows(r)
}

// Exec corre una sentencia que no devuelve filas.
func (b *DB) Exec(ctx context.Context, st driver.Statement) (driver.ExecResult, error) {
	db, err := b.For(st.Database)
	if err != nil {
		return driver.ExecResult{}, err
	}
	res, err := db.ExecContext(ctx, st.SQL, st.Args...)
	if err != nil {
		return driver.ExecResult{}, b.Err(err)
	}
	return execResult(res), nil
}

// Begin abre una transacción en database. Si ctx se cancela antes de
// confirmarla, se deshace.
func (b *DB) Begin(ctx context.Context, database string) (driver.Tx, error) {
	db, err := b.For(database)
	if err != nil {
		return nil, err
	}
	t, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, b.Err(err)
	}
	return &tx{b: b, tx: t}, nil
}

func execResult(res sql.Result) driver.ExecResult {
	var out driver.ExecResult
	out.RowsAffected, _ = res.RowsAffected()
	out.LastInsertID, _ = res.LastInsertId()
	return out
}

type tx struct {
	b  *DB
	tx *sql.Tx
}

func (t *tx) Query(ctx context.Context, st driver.Statement) (driver.Rows, error) {
	r, err := t.tx.QueryContext(ctx, st.SQL, st.Args...)
	if err != nil {
		return nil, t.b.Err(err)
	}
	return t.b.newRows(r)
}

func (t *tx) Exec(ctx context.Context, st driver.Statement) (driver.ExecResult, error) {
	res, err := t.tx.ExecContext(ctx, st.SQL, st.Args...)
	if err != nil {
		return driver.ExecResult{}, t.b.Err(err)
	}
	return execResult(res), nil
}

func (t *tx) Commit() error { return t.b.Err(t.tx.Commit()) }

// Rollback deshace la transacción. Si ya terminó (confirmada o deshecha) no
// es error: así se puede diferir sin revisar cómo acabó.
func (t *tx) Rollback() error {
	if err := t.tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
		return t.b.Err(err)
	}
	return nil
}

// Bytes escribe un tamaño en bytes para leerse: 840 B, 12 KiB, 3.4 MiB.
func Bytes(n int64) string {
	switch {
	case n >= 1<<30:
		return strconv.FormatFloat(float64(n)/(1<<30), 'f', 1, 64) + " GiB"
	case n >= 1<<20:
		return strconv.FormatFloat(float64(n)/(1<<20), 'f', 1, 64) + " MiB"
	case n >= 1<<10:
		return strconv.FormatInt(n>>10, 10) + " KiB"
	}
	return strconv.FormatInt(n, 10) + " B"
}

// GuessFamily deduce la familia de un tipo por su nombre. Sirve para casi
// cualquier motor; un adaptador puede afinarla con Options.Family.
func GuessFamily(dbType string) driver.Family {
	t := strings.ToUpper(dbType)
	has := func(parts ...string) bool {
		for _, p := range parts {
			if strings.Contains(t, p) {
				return true
			}
		}
		return false
	}
	switch {
	case t == "":
		return driver.FamilyText
	case has("JSON"):
		return driver.FamilyJSON
	case has("BOOL"):
		return driver.FamilyBool
	case has("ENUM"):
		return driver.FamilyEnum
	case has("BLOB", "BINARY", "BYTEA", "GEOMETRY", "POINT", "POLYGON", "LINESTRING") || t == "BIT":
		return driver.FamilyBinary
	case has("INT", "DEC", "NUM", "FLOAT", "DOUBLE", "REAL", "YEAR", "MONEY"):
		return driver.FamilyNumber
	case has("DATE", "TIME"):
		return driver.FamilyTime
	}
	return driver.FamilyText
}
