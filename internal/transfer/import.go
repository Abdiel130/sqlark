// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package transfer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/Abdiel130/sqlark/internal/driver"
	"github.com/Abdiel130/sqlark/internal/transfer/script"
)

// Importar corre el guion sentencia por sentencia en una sesión fija, como la
// consola del motor: lo que deja una sentencia (USE, SET, una transacción) lo
// ven las siguientes. El archivo se lee por partes, así que no importa su
// tamaño. Se detiene en el primer error (salvo ContinueOnError) y lo reporta
// con su línea.

// ImportOptions configura una importación.
type ImportOptions struct {
	// Database es la base donde se corre ("" = en la raíz del servidor: el
	// guion elige la base con USE o crea las suyas).
	Database string
	// ContinueOnError sigue con la siguiente sentencia si una falla.
	ContinueOnError bool
	// Progress recibe el avance (unas cinco veces por segundo y al final).
	Progress func(Progress)
}

// Progress es el avance de una importación.
type Progress struct {
	// Bytes leídos del archivo de Total (0: no se sabe).
	Bytes, Total int64
	Statements   int
	Errors       int
	// Line es la línea en la que va.
	Line int
}

// Percent es el avance de 0 a 100 (-1 si no se sabe el total).
func (p Progress) Percent() int {
	if p.Total <= 0 {
		return -1
	}
	return int(min(p.Bytes*100/p.Total, 100))
}

// StatementError es el error de una sentencia del guion.
type StatementError struct {
	Line    int
	Excerpt string
	Err     error
}

func (e *StatementError) Error() string {
	return fmt.Sprintf("línea %d: %v\n  %s", e.Line, e.Err, e.Excerpt)
}

func (e *StatementError) Unwrap() error { return e.Err }

// maxFailures es cuántos errores se guardan con ContinueOnError.
const maxFailures = 50

// ImportResult es lo que dejó una importación.
type ImportResult struct {
	Statements int
	// Failures son los errores (hasta 50) si se siguió tras ellos.
	Failures []*StatementError
	Errors   int
	Bytes    int64
	Elapsed  time.Duration
}

// Import corre el guion de r (total: su tamaño, 0 si no se sabe). La
// confirmación según el modo la pide quien llama (ver Authorize).
func Import(ctx context.Context, c driver.Conn, info driver.Info, r io.Reader, total int64, o ImportOptions) (ImportResult, error) {
	return run(ctx, c, info, r, nil, total, o)
}

// ImportFile corre el guion del archivo path (.sql o .sql.gz).
func ImportFile(ctx context.Context, c driver.Conn, info driver.Info, path string, o ImportOptions) (ImportResult, error) {
	fi, err := Stat(path)
	if err != nil {
		return ImportResult{}, err
	}
	r, cnt, closeFile, err := openFile(fi)
	if err != nil {
		return ImportResult{}, err
	}
	defer func() { _ = closeFile() }()
	return run(ctx, c, info, r, cnt, fi.Size, o)
}

// run devuelve res con nombre: el defer completa Bytes y Elapsed también en
// los return.
func run(ctx context.Context, c driver.Conn, info driver.Info, r io.Reader, cnt *counter, total int64, o ImportOptions) (res ImportResult, err error) {
	start := time.Now()
	s, err := driver.SessionOf(ctx, c, info.Name, o.Database)
	if err != nil {
		return res, err
	}
	defer func() { _ = s.Close() }()

	rd := script.NewReader(r, driver.SyntaxOf(c.Dialect()))
	read := func() int64 {
		if cnt != nil {
			return cnt.n
		}
		return rd.Offset()
	}
	var last time.Time
	report := func(force bool) {
		if o.Progress == nil || !force && time.Since(last) < 200*time.Millisecond {
			return
		}
		last = time.Now()
		o.Progress(Progress{Bytes: read(), Total: total, Statements: res.Statements, Errors: res.Errors, Line: rd.Line()})
	}
	defer func() {
		res.Bytes = read()
		res.Elapsed = time.Since(start)
		report(true)
	}()

	for {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		st, err := rd.Next()
		if errors.Is(err, io.EOF) {
			return res, nil
		}
		if err != nil {
			return res, err
		}
		if _, err := s.Exec(ctx, st.SQL); err != nil {
			if ctx.Err() != nil {
				return res, ctx.Err()
			}
			se := &StatementError{Line: st.Line, Excerpt: excerpt(st.SQL, 160), Err: err}
			res.Errors++
			if !o.ContinueOnError {
				return res, se
			}
			if len(res.Failures) < maxFailures {
				res.Failures = append(res.Failures, se)
			}
		} else {
			res.Statements++
		}
		report(false)
	}
}
