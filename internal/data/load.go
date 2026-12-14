// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package data

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/Abdiel130/sqlark/internal/driver"
)

// Cargar filas: escribir muchas filas que llegan de un archivo en una tabla,
// dentro de una sola transacción (o todas o ninguna). Al solo insertar, las
// filas van por lotes en un INSERT de varios renglones; si un lote falla se
// repite fila por fila para decir cuál fue. Al insertar o actualizar, cada
// fila se actualiza por su llave primaria y, si no existía, se inserta.

// LoadMode es qué se hace con cada fila.
type LoadMode int

const (
	// LoadInsert solo inserta: una fila con una llave que ya existe falla.
	LoadInsert LoadMode = iota
	// LoadUpsert actualiza la fila con esa llave primaria o, si no existe,
	// la inserta.
	LoadUpsert
)

// Errores de Load.
var (
	ErrLoadNoColumns = errors.New("no se eligió ninguna columna para cargar")
	ErrLoadKey       = errors.New("para insertar o actualizar hay que cargar todas las columnas de la llave primaria")
)

// Loader escribe filas en una tabla dentro de una transacción. Se usa desde
// una sola gorutina: Row varias veces y al final Commit (o Rollback).
type Loader struct {
	db    *DB
	tx    driver.Tx
	mode  LoadMode
	table string
	cols  []driver.Column
	key   []int // posiciones (en cols) de la llave primaria
	batch int
	buf   [][]driver.Value
	lines []int

	// Inserted y Updated cuentan las filas escritas hasta ahora (las de un
	// lote pendiente se cuentan al escribirse).
	Inserted, Updated int64
}

// RowError es el error de una fila de la carga: Line es la que dio quien
// llama (la línea del archivo).
type RowError struct {
	Line int
	Err  error
}

func (e *RowError) Error() string { return fmt.Sprintf("línea %d: %v", e.Line, e.Err) }
func (e *RowError) Unwrap() error { return e.Err }

// Load empieza a cargar filas en la tabla s: cada fila trae los valores de
// columns, en ese orden.
func (db *DB) Load(ctx context.Context, s *driver.TableSchema, columns []string, mode LoadMode) (*Loader, error) {
	if db.readOnly {
		return nil, ErrReadOnly
	}
	if len(columns) == 0 {
		return nil, ErrLoadNoColumns
	}
	byName := map[string]driver.Column{}
	for _, c := range s.Columns {
		byName[c.Name] = c
	}
	l := &Loader{db: db, mode: mode, table: db.d.QuoteIdent(s.Name)}
	seen := map[string]bool{}
	for _, n := range columns {
		c, ok := byName[n]
		switch {
		case !ok:
			return nil, fmt.Errorf("la tabla %s no tiene la columna «%s»", s.Name, n)
		case c.Generated:
			return nil, fmt.Errorf("la columna «%s» la calcula la base: no se carga", n)
		case seen[n]:
			return nil, fmt.Errorf("la columna «%s» se eligió dos veces", n)
		}
		seen[n] = true
		if c.Primary {
			l.key = append(l.key, len(l.cols))
		}
		l.cols = append(l.cols, c)
	}
	if mode == LoadUpsert {
		pk := s.PrimaryKey()
		if len(pk) == 0 {
			return nil, ErrNoKey
		}
		if len(l.key) != len(pk) {
			return nil, ErrLoadKey
		}
	}
	// Un lote cabe en el máximo de parámetros de cualquier motor.
	l.batch = max(1, min(500, 30000/len(l.cols)))
	tx, err := db.q.Begin(ctx, db.database)
	if err != nil {
		return nil, err
	}
	l.tx = tx
	return l, nil
}

// Row escribe (o deja en el lote) una fila; line la identifica en los
// errores.
func (l *Loader) Row(ctx context.Context, line int, vals []driver.Value) error {
	if len(vals) != len(l.cols) {
		return &RowError{Line: line, Err: fmt.Errorf("se esperaban %d valores, llegaron %d", len(l.cols), len(vals))}
	}
	if l.mode == LoadUpsert {
		return l.upsert(ctx, line, vals)
	}
	l.buf = append(l.buf, vals)
	l.lines = append(l.lines, line)
	if len(l.buf) >= l.batch {
		return l.flush(ctx)
	}
	return nil
}

// Commit escribe lo que queda del lote y confirma todo.
func (l *Loader) Commit(ctx context.Context) error {
	if err := l.flush(ctx); err != nil {
		return err
	}
	return l.tx.Commit()
}

// Rollback deshace todo (después de Commit no hace nada).
func (l *Loader) Rollback() error { return l.tx.Rollback() }

func (l *Loader) names() string {
	names := make([]string, len(l.cols))
	for i, c := range l.cols {
		names[i] = l.db.d.QuoteIdent(c.Name)
	}
	return strings.Join(names, ", ")
}

// flush inserta el lote pendiente.
func (l *Loader) flush(ctx context.Context) error {
	if len(l.buf) == 0 {
		return nil
	}
	rows, lines := l.buf, l.lines
	l.buf, l.lines = nil, nil
	if _, err := l.tx.Exec(ctx, l.insertStmt(rows)); err == nil {
		l.Inserted += int64(len(rows))
		return nil
	} else if len(rows) == 1 {
		return &RowError{Line: lines[0], Err: err}
	}
	// El lote falló completo (la sentencia no deja nada): fila por fila
	// para decir cuál fue.
	for i := range rows {
		if _, err := l.tx.Exec(ctx, l.insertStmt(rows[i:i+1])); err != nil {
			return &RowError{Line: lines[i], Err: err}
		}
		l.Inserted++
	}
	return nil
}

func (l *Loader) insertStmt(rows [][]driver.Value) driver.Statement {
	var b strings.Builder
	b.WriteString("INSERT INTO " + l.table + " (" + l.names() + ") VALUES ")
	args := make([]any, 0, len(rows)*len(l.cols))
	for i, r := range rows {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteByte('(')
		for j, v := range r {
			if j > 0 {
				b.WriteString(", ")
			}
			args = append(args, l.arg(j, v))
			b.WriteString(l.db.d.Placeholder(len(args)))
		}
		b.WriteByte(')')
	}
	return l.db.stmt(b.String(), args...)
}

// upsert actualiza la fila por su llave o, si no existe, la inserta.
func (l *Loader) upsert(ctx context.Context, line int, vals []driver.Value) error {
	var set []string
	var args []any
	isKey := map[int]bool{}
	for _, k := range l.key {
		isKey[k] = true
	}
	for j, c := range l.cols {
		if isKey[j] {
			continue
		}
		args = append(args, l.arg(j, vals[j]))
		set = append(set, l.db.d.QuoteIdent(c.Name)+" = "+l.db.d.Placeholder(len(args)))
	}
	where := make([]string, len(l.key))
	for i, k := range l.key {
		name := l.db.d.QuoteIdent(l.cols[k].Name)
		if vals[k].Null {
			return &RowError{Line: line, Err: fmt.Errorf("la llave «%s» viene vacía", l.cols[k].Name)}
		}
		args = append(args, l.arg(k, vals[k]))
		where[i] = name + " = " + l.db.d.Placeholder(len(args))
	}
	var found bool
	if len(set) > 0 {
		// La conexión cuenta las filas que coinciden, no solo las que cambian.
		res, err := l.tx.Exec(ctx, l.db.stmt("UPDATE "+l.table+" SET "+strings.Join(set, ", ")+" WHERE "+strings.Join(where, " AND "), args...))
		if err != nil {
			return &RowError{Line: line, Err: err}
		}
		found = res.RowsAffected > 0
	} else {
		// Solo llave: basta saber si ya está.
		rows, err := l.tx.Query(ctx, l.db.stmt("SELECT 1 FROM "+l.table+" WHERE "+strings.Join(where, " AND "), args...))
		if err != nil {
			return &RowError{Line: line, Err: err}
		}
		got, err := rows.Fetch(1)
		_ = rows.Close()
		if err != nil {
			return &RowError{Line: line, Err: err}
		}
		found = len(got) > 0
	}
	if found {
		l.Updated++
		return nil
	}
	if _, err := l.tx.Exec(ctx, l.insertStmt([][]driver.Value{vals})); err != nil {
		return &RowError{Line: line, Err: err}
	}
	l.Inserted++
	return nil
}

// arg convierte un valor de texto al parámetro de su columna: los bytes
// escritos como 0x… se vuelven bytes y true/false, 1/0 en una booleana.
func (l *Loader) arg(col int, v driver.Value) any {
	if v.Null {
		return nil
	}
	switch l.cols[col].Family {
	case driver.FamilyBinary:
		if s, ok := strings.CutPrefix(v.S, "0x"); ok {
			if b, err := hex.DecodeString(s); err == nil {
				return b
			}
		}
		return []byte(v.S)
	case driver.FamilyBool:
		switch strings.ToLower(strings.TrimSpace(v.S)) {
		case "true", "verdadero", "sí", "si":
			return "1"
		case "false", "falso", "no":
			return "0"
		}
	}
	return v.S
}
