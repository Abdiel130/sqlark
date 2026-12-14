// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

// Package data es el motor de datos de sqlark: todo lo que la interfaz hace
// con los datos de una base, sin conocer ningún motor concreto. Lee tablas por
// páginas, cuenta sin recorrer tablas enormes, guarda cambios en una sola
// transacción, ejecuta SQL escrito por el usuario (con resultados que se leen
// por partes) y, antes de escribir, muestra qué filas cambiarían.
//
// Habla solo con internal/driver: el SQL que arma sale de las reglas del
// Dialect, y el que escribe el usuario se analiza con sqltext según la
// sintaxis del motor.
package data

import (
	"context"
	"errors"
	"strings"

	"github.com/Abdiel130/sqlark/internal/data/sqltext"
	"github.com/Abdiel130/sqlark/internal/driver"
)

// ErrReadOnly: se pidió escribir en una conexión de solo lectura.
var ErrReadOnly = errors.New("la conexión es de solo lectura")

// DB es una base abierta para trabajar con sus datos.
type DB struct {
	conn     driver.Conn
	q        driver.Querier
	desc     driver.Describer // nil si el motor no lee estructura
	d        driver.Dialect
	syn      driver.Syntax
	driver   string
	database string
	readOnly bool
}

// Open prepara el trabajo con database sobre una conexión abierta. El motor
// debe tener la capacidad CapQuery.
func Open(conn driver.Conn, info driver.Info, database string, readOnly bool) (*DB, error) {
	q, err := driver.QuerierOf(conn, info.Name)
	if err != nil {
		return nil, err
	}
	db := &DB{
		conn: conn, q: q, d: conn.Dialect(), driver: info.Name,
		database: database, readOnly: readOnly,
	}
	db.syn = driver.SyntaxOf(db.d)
	if d, ok := driver.As[driver.Describer](conn); ok {
		db.desc = d
	}
	return db, nil
}

// Database es la base con la que se trabaja.
func (db *DB) Database() string { return db.database }

// ReadOnly indica si la conexión es de solo lectura.
func (db *DB) ReadOnly() bool { return db.readOnly }

// Dialect es el dialecto del motor.
func (db *DB) Dialect() driver.Dialect { return db.d }

// Syntax son las reglas léxicas del motor.
func (db *DB) Syntax() driver.Syntax { return db.syn }

// Vocabulary son las funciones, tipos y sentencias propias del motor, para
// el autocompletado.
func (db *DB) Vocabulary() driver.Vocabulary { return driver.VocabularyOf(db.d) }

// Tables lista las tablas y vistas de la base.
func (db *DB) Tables(ctx context.Context) ([]driver.TableInfo, error) {
	return driver.ListTables(ctx, db.conn, db.driver, db.database)
}

// Describe lee la estructura de una tabla.
func (db *DB) Describe(ctx context.Context, table string) (*driver.TableSchema, error) {
	if db.desc == nil {
		return nil, driver.Unsupported(db.driver, driver.CapSchema)
	}
	return db.desc.Describe(ctx, db.database, table)
}

// Ident escribe un nombre de columna o tabla: tal cual si se puede, entre
// comillas del motor si hace falta (espacios, acentos, palabras reservadas).
// Así lo que se arma en la barra de filtro se sigue leyendo fácil.
func (db *DB) Ident(name string) string {
	if sqltext.IsSimpleIdent(name) {
		return name
	}
	return db.d.QuoteIdent(name)
}

// Literal escribe s como texto literal del motor.
func (db *DB) Literal(s string) string { return driver.QuoteString(db.d, s) }

func (db *DB) stmt(sql string, args ...any) driver.Statement {
	return driver.Statement{Database: db.database, SQL: sql, Args: args}
}

// queryValues corre una consulta y lee hasta n filas.
func (db *DB) queryValues(ctx context.Context, ex driver.Executor, st driver.Statement, n int) ([]driver.ResultColumn, [][]driver.Value, error) {
	rows, err := ex.Query(ctx, st)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	out, err := rows.Fetch(n)
	return rows.Columns(), out, err
}

// scalar lee un número de la primera columna de la primera fila.
func (db *DB) scalar(ctx context.Context, st driver.Statement) (int64, error) {
	_, rows, err := db.queryValues(ctx, db.q, st, 1)
	if err != nil {
		return 0, err
	}
	if len(rows) == 0 || len(rows[0]) == 0 || rows[0][0].Null {
		return 0, nil
	}
	return parseInt(rows[0][0].S), nil
}

func parseInt(s string) int64 {
	var n int64
	for _, c := range strings.TrimSpace(s) {
		if c < '0' || c > '9' {
			break
		}
		n = n*10 + int64(c-'0')
	}
	return n
}

// checkFragment revisa que un pedazo de SQL escrito por el usuario (filtro u
// orden) sea uno solo: sin punto y coma fuera de los textos y con los
// paréntesis completos.
func (db *DB) checkFragment(what, s string) error {
	depth := 0
	for _, t := range sqltext.Scan(s, db.syn) {
		switch {
		case t.Kind == sqltext.Semicolon:
			return errors.New(what + ": no lleva punto y coma; escribe solo la condición")
		case t.Kind == sqltext.Punct && s[t.Start:t.End] == "(":
			depth++
		case t.Kind == sqltext.Punct && s[t.Start:t.End] == ")":
			depth--
			if depth < 0 {
				return errors.New(what + ": sobra un paréntesis de cierre")
			}
		}
	}
	if depth > 0 {
		return errors.New(what + ": falta cerrar un paréntesis")
	}
	return nil
}
