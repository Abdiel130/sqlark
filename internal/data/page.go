// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package data

import (
	"context"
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
	from := " FROM " + db.d.QuoteIdent(s.Name)
	if w := strings.TrimSpace(q.Where); w != "" {
		// El salto de línea cierra un posible comentario -- del usuario.
		from += " WHERE (" + w + "\n)"
	}
	cols := make([]string, len(s.Columns))
	for i, c := range s.Columns {
		cols[i] = db.d.QuoteIdent(c.Name)
	}
	sel := "*"
	if len(cols) > 0 {
		sel = strings.Join(cols, ", ")
	}
	query := "SELECT " + sel + from
	if o := strings.TrimSpace(q.Order); o != "" {
		query += " ORDER BY " + o + "\n"
	}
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
