// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package driver

import "context"

// Este archivo define el contrato para leer la estructura de las tablas
// (CapSchema) y para consultar y escribir datos (CapQuery). Los valores viajan
// como texto listo para mostrarse: la interfaz nunca recibe tipos propios de
// un motor.

// Family es la familia de un tipo de columna. Decide cómo se alinea, cómo se
// valida al editar y si se puede editar como texto.
type Family int

// Familias de tipos.
const (
	FamilyText Family = iota
	FamilyNumber
	FamilyTime
	FamilyBool
	FamilyEnum
	FamilyJSON
	// FamilyBinary son bytes: se muestran en hexadecimal y no se editan
	// como texto.
	FamilyBinary
)

// Value es el valor de una celda: su texto o NULL. Los números, fechas y
// booleanos llegan ya escritos como texto; los bytes, en hexadecimal (0x…).
type Value struct {
	S    string
	Null bool
}

// Column describe una columna de una tabla.
type Column struct {
	Name string
	// Type es el tipo como lo escribe el motor: varchar(80), decimal(10,2)…
	Type       string
	Family     Family
	Nullable   bool
	Default    string
	HasDefault bool
	Primary    bool
	Unique     bool
	// AutoIncrement: el motor asigna el valor al insertar.
	AutoIncrement bool
	// Generated: la calcula el motor; nunca se escribe.
	Generated bool
	Enum      []string
	Comment   string
}

// Index es un índice de una tabla.
type Index struct {
	Name    string
	Columns []string
	Unique  bool
	Primary bool
	Method  string
}

// ForeignKey es una llave foránea: Table.Columns apunta a RefTable.RefColumns.
type ForeignKey struct {
	Name       string
	Table      string
	Columns    []string
	RefTable   string
	RefColumns []string
	OnDelete   string
	OnUpdate   string
}

// Property es un dato general de una tabla (motor, tamaño, cotejamiento…),
// ya escrito para mostrarse.
type Property struct{ Name, Value string }

// TableSchema es la estructura completa de una tabla o vista.
type TableSchema struct {
	Name    string
	Kind    TableKind
	Comment string
	// Rows es la cantidad aproximada de filas (-1: no se sabe).
	Rows    int64
	Columns []Column
	Indexes []Index
	// ForeignKeys son las llaves de esta tabla hacia otras; Referenced, las
	// de otras tablas que apuntan a esta.
	ForeignKeys []ForeignKey
	Referenced  []ForeignKey
	DDL         string
	Properties  []Property
}

// PrimaryKey devuelve los índices (en Columns) de la llave primaria.
func (s *TableSchema) PrimaryKey() []int {
	var out []int
	for i, c := range s.Columns {
		if c.Primary {
			out = append(out, i)
		}
	}
	return out
}

// Describer es la capacidad CapSchema: leer la estructura de una tabla. Una
// tabla que no existe responde ErrNoTable.
type Describer interface {
	Describe(ctx context.Context, database, table string) (*TableSchema, error)
}

// Statement es una sentencia con sus parámetros, para correr en database
// ("" = la base de la conexión). Los parámetros se marcan con
// Dialect.Placeholder.
type Statement struct {
	Database string
	SQL      string
	Args     []any
}

// ResultColumn describe una columna de un resultado.
type ResultColumn struct {
	Name string
	// Type es el tipo que reporta el motor (puede ir vacío).
	Type   string
	Family Family
}

// Rows es un resultado que se lee por partes: así una consulta enorme no se
// carga entera en memoria y la primera página llega enseguida.
type Rows interface {
	Columns() []ResultColumn
	// Fetch lee hasta n filas más. Devuelve menos de n (o ninguna) cuando ya
	// no hay más; en ese caso el resultado queda cerrado.
	Fetch(n int) ([][]Value, error)
	// Close libera el resultado. Llamarlo más de una vez no es error.
	Close() error
}

// ExecResult es lo que dejó una sentencia que no devuelve filas.
type ExecResult struct {
	RowsAffected int64
	// LastInsertID es el último id asignado (0 si el motor no lo reporta).
	LastInsertID int64
}

// Executor corre sentencias: Query las que devuelven filas, Exec las demás.
type Executor interface {
	Query(ctx context.Context, st Statement) (Rows, error)
	Exec(ctx context.Context, st Statement) (ExecResult, error)
}

// Tx es una transacción: todas sus sentencias van por la misma conexión y se
// confirman o se deshacen juntas. Statement.Database se ignora: la base es la
// de Begin.
type Tx interface {
	Executor
	Commit() error
	Rollback() error
}

// Querier es la capacidad CapQuery: consultar, escribir y abrir
// transacciones en una base.
type Querier interface {
	Executor
	Begin(ctx context.Context, database string) (Tx, error)
}
