// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package data

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Abdiel130/sqlark/internal/driver"
)

// CountCap es hasta dónde se cuentan las filas de un filtro. Contar una tabla
// de millones de filas entera tarda; pasado este número basta saber que hay
// «más de 100 000».
const CountCap = 100_000

// PageQuery pide una página de una tabla. Where y Order van como los escribe
// el usuario (en el SQL del motor).
type PageQuery struct {
	Where, Order  string
	Limit, Offset int
	// Count pide contar las filas que cumplen el filtro.
	Count bool
}

// Page es una página de filas, en el orden de las columnas del esquema.
type Page struct {
	Rows [][]driver.Value
	// More indica que hay filas después de esta página.
	More bool
	// Total son las filas que cumplen el filtro (-1 si no se contaron).
	Total int64
	// Capped indica que Total es un mínimo: hay al menos CountCap filas.
	Capped  bool
	Elapsed time.Duration
}

// Page lee una página de la tabla. La lectura y el conteo van en paralelo;
// si la página ya trae todas las filas, el conteo no hace falta y se cancela.
func (db *DB) Page(ctx context.Context, s *driver.TableSchema, q PageQuery) (*Page, error) {
	if err := db.checkFragment("El filtro", q.Where); err != nil {
		return nil, err
	}
	if err := db.checkFragment("El orden", q.Order); err != nil {
		return nil, err
	}
	if q.Limit <= 0 {
		q.Limit = 200
	}
	from := db.from(s, q.Where)
	query := "SELECT " + db.columns(s, nil) + from + db.orderBy(q.Order)
	// Una fila de más dice si hay otra página sin tener que contar.
	query += " " + driver.Paginate(db.d, q.Limit+1, q.Offset)

	type counted struct {
		n   int64
		err error
	}
	var countCh chan counted
	cctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if q.Count {
		countCh = make(chan counted, 1)
		go func() {
			n, err := db.scalar(cctx, db.stmt("SELECT COUNT(*) FROM (SELECT 1"+from+" "+
				driver.Paginate(db.d, CountCap+1, 0)+") AS sqlark_n"))
			countCh <- counted{n, err}
		}()
	}

	start := time.Now()
	_, rows, err := db.queryValues(ctx, db.q, db.stmt(query), q.Limit+1)
	if err != nil {
		return nil, err
	}
	p := &Page{Rows: rows, Total: -1, Elapsed: time.Since(start)}
	if len(rows) > q.Limit {
		p.Rows, p.More = rows[:q.Limit], true
	}
	if !q.Count {
		return p, nil
	}
	if !p.More {
		// La página ya tiene todo lo que queda: el total sale sin contar.
		p.Total = int64(q.Offset + len(p.Rows))
		return p, nil
	}
	if c := <-countCh; c.err == nil {
		p.Total = c.n
		if c.n > CountCap {
			p.Total, p.Capped = CountCap, true
		}
	}
	return p, nil
}

// from es « FROM tabla [WHERE (filtro)]».
func (db *DB) from(s *driver.TableSchema, where string) string {
	from := " FROM " + db.d.QuoteIdent(s.Name)
	if w := strings.TrimSpace(where); w != "" {
		// El salto de línea cierra un posible comentario -- del usuario.
		from += " WHERE (" + w + "\n)"
	}
	return from
}

// orderBy es « ORDER BY orden» (vacío sin orden).
func (db *DB) orderBy(order string) string {
	if o := strings.TrimSpace(order); o != "" {
		return " ORDER BY " + o + "\n"
	}
	return ""
}

// columns es la lista de columnas del SELECT: las de names (o todas las del
// esquema si va vacío), entrecomilladas.
func (db *DB) columns(s *driver.TableSchema, names []string) string {
	if len(names) == 0 {
		for _, c := range s.Columns {
			names = append(names, c.Name)
		}
	}
	if len(names) == 0 {
		return "*"
	}
	cols := make([]string, len(names))
	for i, n := range names {
		cols[i] = db.d.QuoteIdent(n)
	}
	return strings.Join(cols, ", ")
}

// SelectQuery es la consulta que lee la tabla entera con solo las columnas
// columns (por nombre, en ese orden; vacío: todas), el filtro y el orden
// como los escribe el usuario. Sirve para exportar lo que se ve en la
// rejilla sin el límite de filas de la pantalla.
func (db *DB) SelectQuery(s *driver.TableSchema, columns []string, where, order string) (string, error) {
	if err := db.checkFragment("El filtro", where); err != nil {
		return "", err
	}
	if err := db.checkFragment("El orden", order); err != nil {
		return "", err
	}
	for _, n := range columns {
		if !slices.ContainsFunc(s.Columns, func(c driver.Column) bool { return c.Name == n }) {
			return "", fmt.Errorf("la tabla %s no tiene la columna «%s»", s.Name, n)
		}
	}
	return "SELECT " + db.columns(s, columns) + db.from(s, where) + db.orderBy(order), nil
}
