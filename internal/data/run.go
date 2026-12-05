// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package data

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/Abdiel130/sqlark/internal/data/sqltext"
	"github.com/Abdiel130/sqlark/internal/driver"
)

// --- Sentencias --------------------------------------------------------------

// Kind dice qué hace una sentencia.
type Kind int

// Tipos de sentencia.
const (
	// KindRead solo lee (SELECT, SHOW, EXPLAIN…).
	KindRead Kind = iota
	// KindWrite cambia datos (INSERT, UPDATE, DELETE…). Lo desconocido
	// también cuenta como escritura: es lo prudente.
	KindWrite
	// KindSchema cambia la estructura (CREATE, ALTER, DROP, TRUNCATE…).
	KindSchema
	// KindSession ajusta la sesión (SET, PRAGMA x = y).
	KindSession
	// KindTx abre o cierra transacciones (BEGIN, COMMIT…).
	KindTx
	// KindUse cambia de base.
	KindUse
)

// Statement es una sentencia de un guion, ya analizada.
type Statement struct {
	Text       string
	Start, End int // posición en el guion
	// Verb es la palabra que dice qué hace: SELECT, UPDATE, DELETE…
	Verb string
	Kind Kind
	// Rows indica que devuelve filas.
	Rows bool
}

// Writes indica si la sentencia puede cambiar datos o estructura.
func (s Statement) Writes() bool { return s.Kind == KindWrite || s.Kind == KindSchema }

// Split parte un guion en sentencias analizadas.
func (db *DB) Split(script string) []Statement {
	parts := sqltext.Split(script, db.syn)
	out := make([]Statement, len(parts))
	for i, p := range parts {
		st := db.Classify(p.Text)
		st.Start, st.End = p.Start, p.End
		out[i] = st
	}
	return out
}

// Classify analiza una sentencia.
func (db *DB) Classify(text string) Statement {
	ts := sqltext.Parse(text, db.syn)
	st := Statement{Text: text, End: len(text)}
	main := mainVerb(ts)
	st.Verb = ts.Upper(main)
	if main >= 0 && ts.Text(main) == "(" {
		st.Verb = "SELECT"
	}
	switch st.Verb {
	case "SELECT", "SHOW", "EXPLAIN", "DESCRIBE", "DESC", "VALUES", "TABLE", "HELP", "CHECKSUM":
		st.Kind, st.Rows = KindRead, true
	case "PRAGMA":
		st.Kind, st.Rows = KindRead, true
		for i := range ts.Len() {
			if ts.Text(i) == "=" {
				st.Kind, st.Rows = KindSession, false
			}
		}
	case "INSERT", "UPDATE", "DELETE", "REPLACE", "MERGE", "UPSERT", "LOAD":
		st.Kind = KindWrite
		st.Rows = ts.Find(main, 0, "RETURNING") >= 0
	case "CALL", "EXEC", "EXECUTE", "DO", "HANDLER":
		st.Kind, st.Rows = KindWrite, st.Verb == "CALL" || st.Verb == "HANDLER"
	case "CREATE", "ALTER", "DROP", "TRUNCATE", "RENAME", "GRANT", "REVOKE", "VACUUM", "REINDEX",
		"ANALYZE", "OPTIMIZE", "REPAIR", "COMMENT", "ATTACH", "DETACH", "FLUSH", "LOCK", "UNLOCK", "KILL":
		st.Kind = KindSchema
		st.Rows = st.Verb == "ANALYZE" || st.Verb == "OPTIMIZE" || st.Verb == "REPAIR"
	case "BEGIN", "START", "COMMIT", "ROLLBACK", "SAVEPOINT", "RELEASE", "END":
		st.Kind = KindTx
	case "USE":
		st.Kind = KindUse
	case "SET", "RESET":
		st.Kind = KindSession
	default:
		st.Kind = KindWrite
	}
	return st
}

// mainVerb encuentra la palabra principal, saltando un WITH inicial.
func mainVerb(ts sqltext.Tokens) int {
	if ts.Len() == 0 {
		return -1
	}
	if !ts.Is(0, "WITH") {
		return 0
	}
	if i := ts.Find(1, 0, "SELECT", "INSERT", "UPDATE", "DELETE", "REPLACE", "MERGE"); i >= 0 {
		return i
	}
	return 0
}

// StatementAt devuelve la sentencia en la posición pos (byte) del guion: la
// que la contiene o, si pos cae entre dos, la anterior. -1 si no hay ninguna.
func StatementAt(stmts []Statement, pos int) int {
	parts := make([]sqltext.Stmt, len(stmts))
	for i, s := range stmts {
		parts[i] = sqltext.Stmt{Text: s.Text, Start: s.Start, End: s.End}
	}
	return sqltext.At(parts, pos)
}

// Check dice si la sentencia se puede ejecutar en esta conexión, y por qué no.
func (db *DB) Check(st Statement) error {
	switch {
	case st.Kind == KindTx:
		return errors.New("las transacciones las maneja sqlark: al ejecutar varias sentencias van juntas en una sola")
	case st.Kind == KindUse:
		return errors.New("para cambiar de base ábrela desde las conexiones")
	case db.readOnly && st.Writes():
		return ErrReadOnly
	}
	return nil
}

// --- Ejecutar ----------------------------------------------------------------

// Cursor es un resultado que se lee por partes. Lo pueden usar varias
// goroutines, una a la vez.
type Cursor struct {
	Columns []driver.ResultColumn

	mu     sync.Mutex
	rows   driver.Rows
	done   bool
	closed bool
}

func newCursor(r driver.Rows) *Cursor { return &Cursor{Columns: r.Columns(), rows: r} }

// Fetch lee hasta n filas más. Al llegar al final el cursor se cierra solo.
func (c *Cursor) Fetch(n int) ([][]driver.Value, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.done {
		return nil, nil
	}
	out, err := c.rows.Fetch(n)
	if err != nil || len(out) < n {
		c.done, c.closed = true, true
		_ = c.rows.Close()
	}
	return out, err
}

// Done indica que ya se leyó todo (o que se cerró).
func (c *Cursor) Done() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.done
}

// Close libera el resultado. Llamarlo más de una vez no es error.
func (c *Cursor) Close() error {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.done = true
	if c.closed {
		return nil
	}
	c.closed = true
	return c.rows.Close()
}

// Result es lo que dejó una sentencia.
type Result struct {
	Stmt Statement
	// Columns son las columnas del resultado, si devuelve filas.
	Columns []driver.ResultColumn
	// Cursor trae las filas, si la sentencia las devuelve (se cierra al
	// leerlas todas o con Close).
	Cursor *Cursor
	// Rows son las filas ya leídas en un guion (ahí no quedan cursores
	// abiertos).
	Rows [][]driver.Value
	// More indica que el guion no trajo todas las filas.
	More         bool
	Affected     int64
	LastInsertID int64
	Elapsed      time.Duration
}

// Run ejecuta una sentencia sola. Si devuelve filas, el cursor queda abierto
// para leerlas por partes: el contexto debe vivir hasta cerrarlo.
func (db *DB) Run(ctx context.Context, st Statement) (*Result, error) {
	if err := db.Check(st); err != nil {
		return nil, err
	}
	start := time.Now()
	res := &Result{Stmt: st}
	if st.Rows {
		rows, err := db.q.Query(ctx, db.stmt(st.Text))
		if err != nil {
			return nil, err
		}
		res.Cursor, res.Elapsed = newCursor(rows), time.Since(start)
		res.Columns = res.Cursor.Columns
		return res, nil
	}
	er, err := db.q.Exec(ctx, db.stmt(st.Text))
	if err != nil {
		return nil, err
	}
	res.Affected, res.LastInsertID, res.Elapsed = er.RowsAffected, er.LastInsertID, time.Since(start)
	return res, nil
}

// ScriptError dice qué sentencia de un guion falló.
type ScriptError struct {
	Index int // desde 0
	Stmt  Statement
	Err   error
}

func (e *ScriptError) Error() string {
	return fmt.Sprintf("sentencia %d (%s): %v", e.Index+1, e.Stmt.Verb, e.Err)
}

func (e *ScriptError) Unwrap() error { return e.Err }

// RunAll ejecuta un guion en una sola transacción y por la misma conexión
// (así las variables de sesión sirven de una sentencia a otra): si una falla,
// se deshace todo. De las que devuelven filas se leen hasta maxRows.
//
// Algunos motores confirman solos al cambiar la estructura (MySQL con CREATE,
// ALTER o DROP): lo anterior a esa sentencia ya no se puede deshacer.
func (db *DB) RunAll(ctx context.Context, stmts []Statement, maxRows int) ([]*Result, error) {
	for i, st := range stmts {
		if err := db.Check(st); err != nil {
			return nil, &ScriptError{Index: i, Stmt: st, Err: err}
		}
	}
	tx, err := db.q.Begin(ctx, db.database)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	out := make([]*Result, 0, len(stmts))
	for i, st := range stmts {
		start := time.Now()
		res := &Result{Stmt: st}
		if st.Rows {
			var rows [][]driver.Value
			res.Columns, rows, err = db.queryValues(ctx, tx, db.stmt(st.Text), maxRows+1)
			if len(rows) > maxRows {
				rows, res.More = rows[:maxRows], true
			}
			res.Rows = rows
		} else {
			var er driver.ExecResult
			er, err = tx.Exec(ctx, db.stmt(st.Text))
			res.Affected, res.LastInsertID = er.RowsAffected, er.LastInsertID
		}
		if err != nil {
			return nil, &ScriptError{Index: i, Stmt: st, Err: err}
		}
		res.Elapsed = time.Since(start)
		out = append(out, res)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return out, nil
}
