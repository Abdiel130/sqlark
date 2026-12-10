// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package driver

import (
	"strconv"
	"strings"
)

// Reglas opcionales del dialecto. Un Dialect implementa solo las que difieren
// del SQL estándar; para las demás se usa el comportamiento común. Así un
// motor nuevo funciona con lo mínimo y ajusta lo que su SQL haga distinto.

// Syntax son las reglas léxicas del motor: qué comillas y comentarios
// entiende. Sirve para partir un guion en sentencias y analizarlas sin
// equivocarse con un punto y coma dentro de un texto.
type Syntax struct {
	// Backtick: `identificador` (MySQL).
	Backtick bool
	// Brackets: [identificador] (SQLite, SQL Server).
	Brackets bool
	// Backslash: la barra invertida escapa dentro de los textos (MySQL).
	Backslash bool
	// HashComment: # inicia un comentario de línea (MySQL).
	HashComment bool
	// DollarQuote: $$texto$$ (PostgreSQL).
	DollarQuote bool
	// SequentialSet: en UPDATE … SET a = …, b = a, la segunda asignación ve
	// el valor nuevo de a (MySQL). En el estándar ve el anterior.
	SequentialSet bool
	// ConditionalComments: /*! … */ no es un comentario sino SQL que el
	// motor corre (MySQL). Una sentencia hecha solo de ellos no está vacía.
	ConditionalComments bool
}

// SyntaxDialect es un Dialect con reglas léxicas propias.
type SyntaxDialect interface {
	Syntax() Syntax
}

// SyntaxOf devuelve las reglas léxicas del dialecto (las estándar si no
// declara otras).
func SyntaxOf(d Dialect) Syntax {
	if s, ok := d.(SyntaxDialect); ok {
		return s.Syntax()
	}
	return Syntax{}
}

// Paginator es un Dialect que pagina distinto de LIMIT … OFFSET ….
type Paginator interface {
	Paginate(limit, offset int) string
}

// Paginate devuelve la cláusula para leer limit filas desde offset.
func Paginate(d Dialect, limit, offset int) string {
	if p, ok := d.(Paginator); ok {
		return p.Paginate(limit, offset)
	}
	s := "LIMIT " + strconv.Itoa(limit)
	if offset > 0 {
		s += " OFFSET " + strconv.Itoa(offset)
	}
	return s
}

// EmptyInserter es un Dialect que inserta una fila sin columnas de otra
// forma que INSERT INTO t DEFAULT VALUES.
type EmptyInserter interface {
	InsertDefaults(quotedTable string) string
}

// InsertDefaults devuelve la sentencia que inserta una fila con todos los
// valores por omisión.
func InsertDefaults(d Dialect, quotedTable string) string {
	if e, ok := d.(EmptyInserter); ok {
		return e.InsertDefaults(quotedTable)
	}
	return "INSERT INTO " + quotedTable + " DEFAULT VALUES"
}

// StringQuoter es un Dialect que escribe los textos literales de otra forma
// que entre comillas simples duplicando las internas.
type StringQuoter interface {
	QuoteString(s string) string
}

// QuoteString escribe s como texto literal del dialecto.
func QuoteString(d Dialect, s string) string {
	if q, ok := d.(StringQuoter); ok {
		return q.QuoteString(s)
	}
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}
