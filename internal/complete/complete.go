// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

// Package complete es el motor de autocompletado de SQL: lee la sentencia
// donde está el cursor (sin ejecutarla), entiende en qué parte va (qué
// cláusula, qué tablas y alias están a la vista, qué columna se compara) y
// sugiere lo que puede seguir: tablas, columnas, alias, funciones, palabras
// clave, valores de un enum, uniones por llave foránea y frases completas.
//
// No conoce motores ni la interfaz: recibe las reglas léxicas y las palabras
// propias del dialecto (driver.Syntax y driver.Vocabulary) y lo que se sabe
// de la base en un Catalog. Si para sugerir columnas le falta la estructura
// de una tabla, la pide en Result.Missing; quien llama la lee aparte y vuelve
// a completar cuando llega.
package complete

import (
	"sort"
	"strings"

	"github.com/Abdiel130/sqlark/internal/driver"
)

// Kind es el tipo de una sugerencia.
type Kind uint8

// Tipos de sugerencia.
const (
	KindKeyword Kind = iota
	KindTable
	KindView
	KindColumn
	KindAlias
	KindFunction
	KindType
	KindValue
	// KindJoin es una unión o condición armada con una llave foránea.
	KindJoin
	// KindSnippet es un fragmento armado: todas las columnas, por ejemplo.
	KindSnippet
)

// Item es una sugerencia.
type Item struct {
	// Label es lo que se ve en la lista; Insert, lo que se escribe en lugar
	// de Result.From…To.
	Label  string
	Insert string
	// Cursor es dónde queda el cursor dentro de Insert, en bytes (-1: al
	// final), para dejarlo dentro de los paréntesis de una función.
	Cursor int
	Kind   Kind
	// Detail es un dato corto para la derecha (tipo de la columna); Info, la
	// explicación completa de la sugerencia elegida.
	Detail string
	Info   string
	// Match son las posiciones, en runas, de las letras de Label que
	// coinciden con lo escrito.
	Match []int
	Score int
	seq   int
}

// Result son las sugerencias para una posición.
type Result struct {
	// From y To son lo que se reemplaza al elegir una sugerencia, en bytes de
	// Request.Text; Prefix, lo escrito que se completa.
	From, To int
	Prefix   string
	Items    []Item
	// Slot indica que la posición espera algo (una tabla después de FROM, una
	// columna después de WHERE, lo que sigue a una tabla): la lista se puede
	// abrir sola aunque no se haya escrito nada.
	Slot bool
	// Missing son las tablas cuya estructura hace falta para completar y el
	// catálogo todavía no tiene.
	Missing []string
}

// Request es lo que se completa.
type Request struct {
	// Text es el texto y Cursor la posición, en bytes.
	Text   string
	Cursor int
	Syntax driver.Syntax
	Vocab  driver.Vocabulary
	// Catalog es lo que se sabe de la base (nil: nada).
	Catalog Catalog
	// Quote escribe un nombre con comillas solo si hacen falta (nil: tal cual).
	Quote func(string) string
	// Prefix es texto que va antes de Text sin verse, para dar contexto a un
	// fragmento: la barra de filtro completa «SELECT * FROM t WHERE » + lo
	// escrito.
	Prefix string
	// Table es la tabla de la que se sugieren columnas cuando la sentencia
	// todavía no nombra ninguna ("" si no hay).
	Table string
	// Limit es lo más de sugerencias (0: 200).
	Limit int
}

// Prioridad de cada tipo de sugerencia (se suma a la calidad de la
// coincidencia): decide el orden cuando todas coinciden igual.
const (
	prioValue   = 700
	prioJoin    = 600
	prioNext    = 550 // la palabra que completa una frase: BY después de ORDER
	prioColumn  = 400
	prioTable   = 400
	prioAlias   = 300
	prioSnippet = 350
	prioExpect  = 250 // palabra clave esperada en esa posición
	prioFunc    = 150
	prioType    = 400
	prioKeyword = 100
)

// Complete devuelve las sugerencias para la posición r.Cursor de r.Text.
func Complete(r Request) Result {
	cur := min(max(r.Cursor, 0), len(r.Text))
	if r.Catalog == nil {
		r.Catalog = NewMemCatalog()
	}
	if r.Quote == nil {
		r.Quote = func(s string) string { return s }
	}
	a := analyze(r.Prefix+r.Text, len(r.Prefix)+cur, r)
	if a == nil {
		return Result{From: cur, To: cur}
	}
	a.suggest()
	return a.result(len(r.Prefix), len(r.Text))
}

func (a *analysis) result(shift, n int) Result {
	res := Result{Prefix: a.prefix, Slot: a.slot && len(a.items) > 0, Missing: a.missing}
	res.From = min(max(a.from-shift, 0), n)
	res.To = min(max(a.to-shift, res.From), n)
	sort.SliceStable(a.items, func(i, j int) bool {
		x, y := a.items[i], a.items[j]
		if x.Score != y.Score {
			return x.Score > y.Score
		}
		return x.seq < y.seq
	})
	limit := a.r.Limit
	if limit <= 0 {
		limit = 200
	}
	if len(a.items) > limit {
		a.items = a.items[:limit]
	}
	// Si lo único que queda es exactamente lo escrito, no hay nada que sugerir.
	if len(a.items) == 1 && a.items[0].Insert == a.src[a.from:a.to] {
		a.items = nil
		res.Slot = false
	}
	res.Items = a.items
	return res
}

// List filtra y ordena opciones fijas con lo escrito (prefix), para campos
// que no son SQL: tipos de columna, nombres de tabla o de columna sueltos.
// Las opciones conservan su orden cuando coinciden igual.
func List(prefix string, options []Item) []Item {
	out := make([]Item, 0, len(options))
	for i, o := range options {
		sc, pos := Match(prefix, o.Label)
		if sc == 0 {
			continue
		}
		o.Score, o.Match, o.seq = sc+o.Score, pos, i
		if o.Insert == "" {
			o.Insert = o.Label
		}
		if o.Cursor == 0 {
			o.Cursor = -1
		}
		out = append(out, o)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	if len(out) == 1 && strings.EqualFold(out[0].Insert, prefix) {
		return nil
	}
	return out
}
