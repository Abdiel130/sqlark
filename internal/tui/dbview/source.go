// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package dbview

import (
	"context"
	"strings"
	"time"

	"github.com/Abdiel130/sqlark/internal/data"
	"github.com/Abdiel130/sqlark/internal/driver"
)

// Source es de donde la vista lee y a donde escribe. La vista nunca arma
// consultas de un motor: pide tablas, estructura y filas con un filtro y un
// orden en texto, y entrega los cambios como una lista. La implementan la
// base real (LiveSource, sobre el motor de datos) y la demostración en
// memoria (DemoSource).
type Source interface {
	Tables(ctx context.Context) ([]Table, error)
	Describe(ctx context.Context, table string) (*Schema, error)
	Query(ctx context.Context, q Query) (*Result, error)
	Apply(ctx context.Context, table string, changes []Change) error
	// Ident escribe un nombre de columna para el filtro o el orden (con
	// comillas solo si hacen falta); Literal, un texto literal.
	Ident(name string) string
	Literal(s string) string
}

// SQLRunner ejecuta SQL escrito por el usuario y previsualiza escrituras.
// Lo implementa el motor de datos (*data.DB).
type SQLRunner interface {
	Syntax() driver.Syntax
	Vocabulary() driver.Vocabulary
	Split(script string) []data.Statement
	Check(st data.Statement) error
	Run(ctx context.Context, st data.Statement) (*data.Result, error)
	RunAll(ctx context.Context, stmts []data.Statement, maxRows int) ([]*data.Result, error)
	Preview(ctx context.Context, st data.Statement) *data.Preview
	Widen(ctx context.Context, p *data.Preview, scope data.Scope) (*data.Preview, error)
}

var _ SQLRunner = (*data.DB)(nil)

// SQLSource es una fuente que además ejecuta SQL libre (la consola).
type SQLSource interface {
	SQL() SQLRunner
}

// Selector arma la consulta que lee una tabla entera con las columnas, el
// filtro y el orden de la rejilla: así se exporta lo que se ve. La demo no lo
// tiene.
type Selector interface {
	SelectQuery(ctx context.Context, table string, columns []string, where, order string) (string, error)
}

// Table es una tabla o vista de la base.
type Table struct {
	Name    string
	View    bool
	Rows    int // aproximado (-1: no se sabe)
	Comment string
}

// ValueKind es la familia de un tipo de columna: decide la alineación y cómo
// se edita.
type ValueKind int

// Familias de tipos.
const (
	KindText ValueKind = iota
	KindNumber
	KindTime
	KindBool
	KindEnum
	KindJSON
	// KindBinary son bytes: se ven en hexadecimal y no se editan.
	KindBinary
)

// Column describe una columna.
type Column struct {
	Name     string
	Type     string // como lo muestra el motor: varchar(80), decimal(10,2)…
	Kind     ValueKind
	Nullable bool
	Default  string
	HasDef   bool
	Primary  bool
	Unique   bool
	Auto     bool // autoincremento: no se escribe al insertar
	// Generated: la calcula la base; no se escribe nunca.
	Generated bool
	Ref       *Ref // llave foránea
	Enum      []string
	Comment   string
}

// auto indica que la base pone el valor al insertar (autoincremento o
// calculada): en una fila nueva no se escribe.
func (c Column) auto() bool { return c.Auto || c.Generated }

// locked explica por qué la columna no se edita ("" si se puede).
func (c Column) locked() string {
	switch {
	case c.Generated:
		return c.Name + " la calcula la base"
	case c.Kind == KindBinary:
		return c.Name + " guarda bytes: no se edita como texto"
	}
	return ""
}

// Ref es el destino de una llave foránea.
type Ref struct{ Table, Column string }

// Index es un índice de la tabla.
type Index struct {
	Name    string
	Columns []string
	Unique  bool
	Primary bool
	Method  string
}

// Relation es una llave foránea, saliente (esta tabla apunta a otra) o
// entrante (otra tabla apunta a esta).
type Relation struct {
	Name     string
	Incoming bool
	Table    string // la otra tabla
	Column   string // columna de esta tabla (saliente) o de la otra (entrante)
	RefCol   string // columna de la otra tabla (saliente) o de esta (entrante)
	OnDelete string
	OnUpdate string
}

// Schema es la estructura completa de una tabla.
type Schema struct {
	Table     Table
	Columns   []Column
	Indexes   []Index
	Relations []Relation
	DDL       string
	Info      [][2]string // datos generales: motor, tamaño, cotejamiento…
}

// Col devuelve el índice de la columna name (-1 si no existe).
func (s *Schema) Col(name string) int {
	for i, c := range s.Columns {
		if strings.EqualFold(c.Name, name) {
			return i
		}
	}
	return -1
}

// Key devuelve los índices de las columnas de la llave primaria.
func (s *Schema) Key() []int {
	var out []int
	for i, c := range s.Columns {
		if c.Primary {
			out = append(out, i)
		}
	}
	return out
}

// Query pide filas de una tabla. Where y Order van en texto, tal como los
// escribe el usuario; el motor los interpreta.
type Query struct {
	Table  string
	Where  string
	Order  string
	Limit  int
	Offset int
}

// Value es un valor de una celda: el mismo del contrato de motores, así las
// filas pasan de la base a la rejilla sin copiarse.
type Value = driver.Value

// Null es el valor NULL.
var Null = Value{Null: true}

// V crea un valor no nulo.
func V(s string) Value { return Value{S: s} }

// Result son las filas de una consulta, en el orden de las columnas del
// esquema.
type Result struct {
	Rows [][]Value
	// Total son las filas que cumplen el filtro, sin el límite (-1: no se
	// contaron; en una página siguiente, se conserva el anterior).
	Total int
	// Capped: Total es un mínimo (hay al menos esas filas).
	Capped bool
	// More: hay filas después de las que se trajeron.
	More    bool
	Elapsed time.Duration
}

// ChangeKind es el tipo de un cambio.
type ChangeKind int

// Tipos de cambio.
const (
	ChangeEdit ChangeKind = iota
	ChangeInsert
	ChangeDelete
)

// Change es un cambio pendiente sobre una fila. Key son los valores de la
// llave primaria (edición y borrado); Values, las columnas que cambian
// (edición) o las que se escriben (inserción).
type Change struct {
	Kind   ChangeKind
	Key    []Value
	Values map[string]Value
}
