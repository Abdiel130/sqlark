// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package driver

import (
	"context"
	"encoding/hex"
	"strings"
	"unicode/utf8"
)

// Este archivo define el contrato para importar y exportar (CapImport y
// CapExport). El motor de transferencias (internal/transfer) arma el guion y
// lo corre; el adaptador solo da una sesión fija y, para exportar, dice qué
// objetos tiene la base y cómo se recrean.

// Session es una conexión fija al servidor: todas sus sentencias van por la
// misma conexión, así que lo que cambia una (USE, SET, variables, una
// transacción abierta) lo ven las siguientes. Es lo que necesita un guion
// .sql para correr como lo haría la consola del motor.
//
// Al cerrarla, la conexión se descarta (no vuelve al pool con la base o las
// variables cambiadas) y lo que quedó abierto se deshace.
type Session interface {
	// Exec corre una sentencia tal cual, sin parámetros.
	Exec(ctx context.Context, sql string) (ExecResult, error)
	// Query corre una consulta y devuelve los valores exactos: los bytes
	// llegan crudos en Value.S (sin hexadecimal ni recorte) y las fechas,
	// números y textos tal como los dio el motor. Sirven para escribirse en
	// un archivo, no para mostrarse.
	Query(ctx context.Context, sql string) (Rows, error)
	// Close libera la conexión. Llamarlo más de una vez no es error.
	Close() error
}

// SessionOpener es la capacidad CapImport: abrir una sesión fija en database
// ("" = sin base, en la raíz del servidor o la base de la conexión).
type SessionOpener interface {
	Session(ctx context.Context, database string) (Session, error)
}

// SessionOf abre una sesión, o devuelve ErrUnsupported.
func SessionOf(ctx context.Context, c Conn, driverName, database string) (Session, error) {
	if o, ok := As[SessionOpener](c); ok {
		return o.Session(ctx, database)
	}
	return nil, Unsupported(driverName, CapImport)
}

// DumpKind es el tipo de un objeto de un respaldo.
type DumpKind int

// Tipos de objeto, en el orden en que se recrean: las tablas con sus datos,
// luego sus índices, las rutinas (que las vistas pueden usar), las vistas,
// los disparadores (después de los datos, para que no se disparen al
// cargarlos) y los eventos.
const (
	DumpTable DumpKind = iota
	DumpIndex
	DumpRoutine
	DumpView
	DumpTrigger
	DumpEvent
)

// DumpObject es un objeto de la base y cómo se recrea.
type DumpObject struct {
	Kind DumpKind
	Name string
	// Table es la tabla a la que pertenece (índices y disparadores).
	Table string
	// Create es la sentencia que lo crea, sin el ; final.
	Create string
	// Drop es la sentencia que lo elimina si ya existe ("" = no hace falta,
	// como un índice que cae con su tabla).
	Drop string
	// Select lee las filas de una tabla con los valores exactos, en el orden
	// de Columns ("" = la tabla no lleva datos).
	Select string
	// Columns son las columnas que se insertan (sin las calculadas).
	Columns []string
}

// DumpScript es lo que el adaptador sabe de una base para respaldarla.
type DumpScript struct {
	// Header y Footer van al principio y al final del guion (por ejemplo,
	// apagar y volver a prender las llaves foráneas).
	Header, Footer []string
	// CreateDatabase crea la base si no existe y entra a ella; solo se
	// escribe si se pide (nil: el motor no separa bases).
	CreateDatabase []string
	Objects        []DumpObject
	// Delimiter: los cuerpos con ; (rutinas, disparadores) se escriben entre
	// DELIMITER ;; … DELIMITER ; para que la consola del motor no los corte.
	Delimiter bool
}

// Dumper es, junto con SessionOpener, la capacidad CapExport: describir una
// base para respaldarla.
type Dumper interface {
	// Snapshot son las sentencias que se corren en la sesión del respaldo
	// antes de leer nada: una foto consistente de los datos mientras dura.
	Snapshot() []string
	// Dump lee por s (la sesión del respaldo, ya con la foto tomada) los
	// objetos de database. tables limita a esas tablas o vistas y sus
	// índices y disparadores (vacío: toda la base, con rutinas y eventos).
	Dump(ctx context.Context, s Session, database string, tables []string) (*DumpScript, error)
}

// DumperOf devuelve el Dumper de la conexión, o ErrUnsupported.
func DumperOf(c Conn, driverName string) (Dumper, error) {
	if d, ok := As[Dumper](c); ok {
		return d, nil
	}
	return nil, Unsupported(driverName, CapExport)
}

// LiteralWriter es un Dialect que escribe los valores literales de otra forma
// que la común (ver Literal).
type LiteralWriter interface {
	Literal(v Value, col ResultColumn) string
}

// Literal escribe un valor exacto (de Session.Query) como literal de SQL:
// NULL, el número tal cual, los bytes como X'…' y el resto como texto del
// dialecto.
func Literal(d Dialect, v Value, col ResultColumn) string {
	if w, ok := d.(LiteralWriter); ok {
		return w.Literal(v, col)
	}
	switch {
	case v.Null:
		return "NULL"
	case col.Family == FamilyBinary || !utf8.ValidString(v.S):
		return "X'" + hex.EncodeToString([]byte(v.S)) + "'"
	case (col.Family == FamilyNumber || col.Family == FamilyBool) && IsNumber(v.S):
		return v.S
	}
	return QuoteString(d, v.S)
}

// IsNumber indica si s es un número decimal que se puede escribir sin
// comillas: signo opcional, dígitos, punto y exponente.
func IsNumber(s string) bool {
	s = strings.TrimPrefix(strings.TrimPrefix(s, "-"), "+")
	digits, dot, exp := false, false, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= '0' && c <= '9':
			digits = true
		case c == '.' && !dot && !exp:
			dot = true
		case (c == 'e' || c == 'E') && digits && !exp:
			exp = true
			digits = false
			if i+1 < len(s) && (s[i+1] == '+' || s[i+1] == '-') {
				i++
			}
		default:
			return false
		}
	}
	return digits
}
