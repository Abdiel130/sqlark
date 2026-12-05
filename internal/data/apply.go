// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package data

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Abdiel130/sqlark/internal/driver"
)

// ChangeKind es el tipo de un cambio.
type ChangeKind int

// Tipos de cambio.
const (
	ChangeUpdate ChangeKind = iota
	ChangeInsert
	ChangeDelete
)

// Change es un cambio sobre una fila. Key son los valores de la llave
// primaria (en el orden de sus columnas) para editar o borrar; Values, las
// columnas que cambian o que se escriben al insertar.
type Change struct {
	Kind   ChangeKind
	Key    []driver.Value
	Values map[string]driver.Value
}

// ChangeError dice qué cambio falló.
type ChangeError struct {
	Kind ChangeKind
	Key  []driver.Value
	Err  error
}

func (e *ChangeError) Error() string {
	what := "la fila nueva"
	if len(e.Key) > 0 {
		parts := make([]string, len(e.Key))
		for i, k := range e.Key {
			parts[i] = k.S
			if k.Null {
				parts[i] = "NULL"
			}
		}
		what = "la fila #" + strings.Join(parts, ",")
	}
	return what + ": " + e.Err.Error()
}

func (e *ChangeError) Unwrap() error { return e.Err }

// Errores de Apply.
var (
	ErrNoKey      = errors.New("la tabla no tiene llave primaria: no se puede saber qué fila cambiar")
	ErrRowMissing = errors.New("ya no existe o cambió su llave: no se guardó nada")
	ErrRowsMany   = errors.New("la llave coincide con varias filas: no se guardó nada")
)

// Apply guarda los cambios de una tabla en una sola transacción: o se guardan
// todos o ninguno. Cada edición y cada borrado debe tocar exactamente una
// fila; si otra persona la borró o cambió su llave mientras tanto, nada se
// guarda. Primero se borra, luego se edita y al final se inserta, para que
// una fila nueva pueda reusar un valor único de una que se borra.
func (db *DB) Apply(ctx context.Context, s *driver.TableSchema, changes []Change) (int, error) {
	if db.readOnly {
		return 0, ErrReadOnly
	}
	if len(changes) == 0 {
		return 0, nil
	}
	key := s.PrimaryKey()
	cols := map[string]driver.Column{}
	for _, c := range s.Columns {
		cols[c.Name] = c
	}
	tx, err := db.q.Begin(ctx, db.database)
	if err != nil {
		return 0, err
	}
	// Después de Commit no hace nada; si algo falló, deshace todo.
	defer func() { _ = tx.Rollback() }()

	table := db.d.QuoteIdent(s.Name)
	n := 0
	for _, kind := range []ChangeKind{ChangeDelete, ChangeUpdate, ChangeInsert} {
		for _, ch := range changes {
			if ch.Kind != kind {
				continue
			}
			var st driver.Statement
			switch kind {
			case ChangeInsert:
				st, err = db.insertStmt(table, s, cols, ch)
			case ChangeUpdate:
				st, err = db.updateStmt(table, s, key, cols, ch)
			case ChangeDelete:
				st, err = db.deleteStmt(table, s, key, ch)
			}
			if err == nil && st.SQL != "" {
				var res driver.ExecResult
				res, err = tx.Exec(ctx, st)
				if err == nil && kind != ChangeInsert {
					switch {
					case res.RowsAffected == 0:
						err = ErrRowMissing
					case res.RowsAffected > 1:
						err = ErrRowsMany
					}
				}
			}
			if err != nil {
				return 0, &ChangeError{Kind: kind, Key: ch.Key, Err: err}
			}
			n++
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return n, nil
}

func arg(v driver.Value) any {
	if v.Null {
		return nil
	}
	return v.S
}

// ordered devuelve las columnas de values en el orden del esquema.
func ordered(s *driver.TableSchema, cols map[string]driver.Column, values map[string]driver.Value) ([]driver.Column, error) {
	out := make([]driver.Column, 0, len(values))
	for name := range values {
		c, ok := cols[name]
		if !ok {
			return nil, fmt.Errorf("la columna «%s» no existe", name)
		}
		if c.Generated {
			return nil, fmt.Errorf("la columna «%s» la calcula la base: no se escribe", name)
		}
	}
	for _, c := range s.Columns {
		if _, ok := values[c.Name]; ok {
			out = append(out, c)
		}
	}
	return out, nil
}

func (db *DB) insertStmt(table string, s *driver.TableSchema, cols map[string]driver.Column, ch Change) (driver.Statement, error) {
	set, err := ordered(s, cols, ch.Values)
	if err != nil {
		return driver.Statement{}, err
	}
	if len(set) == 0 {
		return db.stmt(driver.InsertDefaults(db.d, table)), nil
	}
	names := make([]string, len(set))
	marks := make([]string, len(set))
	args := make([]any, len(set))
	for i, c := range set {
		names[i] = db.d.QuoteIdent(c.Name)
		marks[i] = db.d.Placeholder(i + 1)
		args[i] = arg(ch.Values[c.Name])
	}
	return db.stmt("INSERT INTO "+table+" ("+strings.Join(names, ", ")+") VALUES ("+strings.Join(marks, ", ")+")", args...), nil
}

func (db *DB) updateStmt(table string, s *driver.TableSchema, key []int, cols map[string]driver.Column, ch Change) (driver.Statement, error) {
	set, err := ordered(s, cols, ch.Values)
	if err != nil {
		return driver.Statement{}, err
	}
	if len(set) == 0 {
		return driver.Statement{}, nil
	}
	parts := make([]string, len(set))
	args := make([]any, 0, len(set)+len(key))
	for i, c := range set {
		parts[i] = db.d.QuoteIdent(c.Name) + " = " + db.d.Placeholder(len(args)+1)
		args = append(args, arg(ch.Values[c.Name]))
	}
	where, args, err := db.keyWhere(s, key, ch.Key, args)
	if err != nil {
		return driver.Statement{}, err
	}
	return db.stmt("UPDATE "+table+" SET "+strings.Join(parts, ", ")+" WHERE "+where, args...), nil
}

func (db *DB) deleteStmt(table string, s *driver.TableSchema, key []int, ch Change) (driver.Statement, error) {
	where, args, err := db.keyWhere(s, key, ch.Key, nil)
	if err != nil {
		return driver.Statement{}, err
	}
	return db.stmt("DELETE FROM "+table+" WHERE "+where, args...), nil
}

// keyWhere arma la condición que identifica una fila por su llave primaria.
func (db *DB) keyWhere(s *driver.TableSchema, key []int, vals []driver.Value, args []any) (string, []any, error) {
	if len(key) == 0 {
		return "", nil, ErrNoKey
	}
	if len(vals) != len(key) {
		return "", nil, fmt.Errorf("se esperaban %d valores de llave, llegaron %d", len(key), len(vals))
	}
	parts := make([]string, len(key))
	for i, c := range key {
		name := db.d.QuoteIdent(s.Columns[c].Name)
		if vals[i].Null {
			parts[i] = name + " IS NULL"
			continue
		}
		args = append(args, vals[i].S)
		parts[i] = name + " = " + db.d.Placeholder(len(args))
	}
	return strings.Join(parts, " AND "), args, nil
}
