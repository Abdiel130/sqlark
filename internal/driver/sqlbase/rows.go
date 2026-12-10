// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package sqlbase

import (
	"database/sql"
	"encoding/hex"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Abdiel130/sqlark/internal/driver"
)

// Lectura de resultados por partes, pensada para tablas grandes:
//
//   - Cada celda se escribe como texto directo en un búfer compartido por un
//     bloque de filas, sin pasar por interface{} ni copiar los bytes del
//     driver dos veces.
//   - Al cerrar el bloque se crea un solo string con todas sus celdas y cada
//     celda es un pedazo de él: dos reservas de memoria por bloque, no una por
//     celda. Con miles de filas eso es la diferencia entre fluido y trabado.
//   - Los bytes se muestran en hexadecimal y se recortan; el texto que no es
//     UTF-8 válido también se trata como bytes. En modo exacto (las sesiones
//     de importar y exportar) los bytes van crudos y completos.

// chunkRows es cuántas filas comparten un búfer.
const chunkRows = 256

// maxBinaryShown es cuántos bytes de un valor binario se muestran.
const maxBinaryShown = 1024

type span struct {
	start, end int
	null       bool
}

type rows struct {
	b     *DB
	r     *sql.Rows
	cols  []driver.ResultColumn
	dest  []any
	arena []byte
	spans []span
	// exact: los bytes van crudos, sin hexadecimal ni recorte.
	exact bool

	closeOnce sync.Once
	closeErr  error
}

// cell recibe el valor de una columna directo del driver (sql.Scanner): así
// los bytes se copian una sola vez, al búfer del bloque.
type cell struct {
	rs  *rows
	fam driver.Family
	typ string
}

func (c *cell) Scan(src any) error {
	c.rs.put(c, src)
	return nil
}

func (b *DB) newRows(r *sql.Rows) (*rows, error) { return b.openRows(r, false) }

func (b *DB) openRows(r *sql.Rows, exact bool) (*rows, error) {
	types, err := r.ColumnTypes()
	if err != nil {
		_ = r.Close()
		return nil, b.Err(err)
	}
	rs := &rows{b: b, r: r, exact: exact, cols: make([]driver.ResultColumn, len(types)), dest: make([]any, len(types))}
	for i, ct := range types {
		typ := ct.DatabaseTypeName()
		fam := b.family(typ)
		rs.cols[i] = driver.ResultColumn{Name: ct.Name(), Type: typ, Family: fam}
		rs.dest[i] = &cell{rs: rs, fam: fam, typ: strings.ToUpper(typ)}
	}
	return rs, nil
}

func (r *rows) Columns() []driver.ResultColumn { return r.cols }

// Fetch lee hasta n filas más.
func (r *rows) Fetch(n int) ([][]driver.Value, error) {
	ncol := len(r.cols)
	out := make([][]driver.Value, 0, min(max(n, 0), 4*chunkRows))
	for len(out) < n {
		want := min(n-len(out), chunkRows)
		r.arena, r.spans = r.arena[:0], r.spans[:0]
		got := 0
		for got < want && r.r.Next() {
			if err := r.r.Scan(r.dest...); err != nil {
				_ = r.Close()
				return out, r.b.Err(err)
			}
			got++
		}
		if got > 0 {
			text := string(r.arena)
			vals := make([]driver.Value, got*ncol)
			for i, sp := range r.spans {
				if sp.null {
					vals[i].Null = true
				} else {
					vals[i].S = text[sp.start:sp.end]
				}
			}
			for i := range got {
				out = append(out, vals[i*ncol:(i+1)*ncol:(i+1)*ncol])
			}
		}
		if got < want {
			err := r.r.Err()
			_ = r.Close()
			if err != nil {
				return out, r.b.Err(err)
			}
			break
		}
	}
	// Los búferes no se quedan grandes después de una fila enorme.
	if cap(r.arena) > 1<<20 {
		r.arena = nil
	}
	return out, nil
}

func (r *rows) Close() error {
	r.closeOnce.Do(func() { r.closeErr = r.b.Err(r.r.Close()) })
	return r.closeErr
}

// put escribe el valor de una celda como texto al final del búfer.
func (r *rows) put(c *cell, src any) {
	start := len(r.arena)
	switch v := src.(type) {
	case nil:
		r.spans = append(r.spans, span{null: true})
		return
	case []byte:
		if !r.exact && (c.fam == driver.FamilyBinary || !utf8.Valid(v)) {
			r.arena = appendHex(r.arena, v)
		} else {
			r.arena = append(r.arena, v...)
		}
	case string:
		if !r.exact && (c.fam == driver.FamilyBinary || !utf8.ValidString(v)) {
			r.arena = appendHex(r.arena, []byte(v))
		} else {
			r.arena = append(r.arena, v...)
		}
	case int64:
		r.arena = strconv.AppendInt(r.arena, v, 10)
	case float64:
		r.arena = appendFloat(r.arena, v)
	case bool:
		if v {
			r.arena = append(r.arena, '1')
		} else {
			r.arena = append(r.arena, '0')
		}
	case time.Time:
		r.arena = appendTime(r.arena, v, c.typ)
	default:
		r.arena = fmt.Append(r.arena, v)
	}
	r.spans = append(r.spans, span{start: start, end: len(r.arena)})
}

func appendHex(dst, src []byte) []byte {
	cut := len(src) > maxBinaryShown
	if cut {
		src = src[:maxBinaryShown]
	}
	dst = append(dst, "0x"...)
	dst = hex.AppendEncode(dst, src)
	if cut {
		dst = append(dst, "…"...)
	}
	return dst
}

// appendFloat escribe un número sin notación científica mientras sea legible.
func appendFloat(dst []byte, f float64) []byte {
	if a := math.Abs(f); a != 0 && (a >= 1e21 || a < 1e-6) {
		return strconv.AppendFloat(dst, f, 'g', -1, 64)
	}
	return strconv.AppendFloat(dst, f, 'f', -1, 64)
}

// appendTime escribe una fecha como la escribiría el motor: solo la fecha en
// las columnas DATE, solo la hora en TIME y sin zona horaria.
func appendTime(dst []byte, t time.Time, typ string) []byte {
	switch {
	case strings.Contains(typ, "DATE") && !strings.Contains(typ, "TIME"):
		return t.AppendFormat(dst, time.DateOnly)
	case typ == "TIME":
		return t.AppendFormat(dst, "15:04:05.999999")
	}
	return t.AppendFormat(dst, "2006-01-02 15:04:05.999999")
}
