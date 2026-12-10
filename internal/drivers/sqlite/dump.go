// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package sqlite

import (
	"context"
	"slices"
	"strings"

	"github.com/Abdiel130/sqlark/internal/driver"
)

// Respaldo (CapExport): los objetos salen de sqlite_schema en el orden en que
// se crearon. Todo se lee por la sesión del respaldo (en una base en memoria
// el pool tiene una sola conexión y la sesión la ocupa).

var _ driver.Dumper = (*Conn)(nil)

// Snapshot abre una transacción de lectura: los datos no cambian mientras
// dura el respaldo.
func (c *Conn) Snapshot() []string { return []string{"BEGIN"} }

type schemaRow struct{ kind, name, table, sql string }

// Dump describe la base para respaldarla.
func (c *Conn) Dump(ctx context.Context, s driver.Session, database string, tables []string) (*driver.DumpScript, error) {
	if database == "" || database == c.path {
		database = "main"
	}
	d := Dialect{}
	schemaTable := d.QuoteIdent(database) + ".sqlite_schema"
	objs, err := readAll(ctx, s, `SELECT type, name, tbl_name, sql FROM `+schemaTable+`
		WHERE sql IS NOT NULL AND name NOT LIKE 'sqlite\_%' ESCAPE '\' ORDER BY rowid`)
	if err != nil {
		return nil, err
	}
	var rows []schemaRow
	var virtual []string
	for _, o := range objs {
		r := schemaRow{kind: o[0], name: o[1], table: o[2], sql: o[3]}
		if r.kind == "table" && hasPrefixFold(strings.TrimSpace(r.sql), "CREATE VIRTUAL TABLE") {
			virtual = append(virtual, r.name)
		}
		rows = append(rows, r)
	}
	// Las tablas internas de una tabla virtual (nombre_data, nombre_idx…)
	// las crea la virtual: no se respaldan aparte.
	shadow := func(name string) bool {
		for _, v := range virtual {
			if strings.HasPrefix(name, v+"_") {
				return true
			}
		}
		return false
	}
	want := func(r schemaRow) bool {
		return len(tables) == 0 || slices.Contains(tables, r.name) || slices.Contains(tables, r.table)
	}

	out := &driver.DumpScript{
		Header: []string{"PRAGMA foreign_keys=OFF", "BEGIN TRANSACTION"},
	}
	for _, r := range rows {
		if !want(r) || r.kind == "table" && shadow(r.name) {
			continue
		}
		o := driver.DumpObject{Name: r.name, Table: r.table, Create: r.sql}
		switch r.kind {
		case "table":
			o.Kind = driver.DumpTable
			o.Drop = "DROP TABLE IF EXISTS " + d.QuoteIdent(r.name)
			if err := c.dumpColumns(ctx, s, database, &o); err != nil {
				return nil, err
			}
		case "index":
			o.Kind = driver.DumpIndex
		case "view":
			o.Kind = driver.DumpView
			o.Drop = "DROP VIEW IF EXISTS " + d.QuoteIdent(r.name)
		case "trigger":
			o.Kind = driver.DumpTrigger
			o.Drop = "DROP TRIGGER IF EXISTS " + d.QuoteIdent(r.name)
		default:
			continue
		}
		out.Objects = append(out.Objects, o)
	}
	if len(tables) == 0 {
		seq, err := c.sequences(ctx, s, database)
		if err != nil {
			return nil, err
		}
		out.Footer = append(out.Footer, seq...)
	}
	out.Footer = append(out.Footer, "COMMIT", "PRAGMA foreign_keys=ON")
	return out, nil
}

// dumpColumns arma la consulta que lee las filas, sin las columnas calculadas
// ni ocultas.
func (c *Conn) dumpColumns(ctx context.Context, s driver.Session, database string, o *driver.DumpObject) error {
	d := Dialect{}
	cols, err := readAll(ctx, s, "SELECT name, type, hidden FROM pragma_table_xinfo("+
		driver.QuoteString(d, o.Name)+", "+driver.QuoteString(d, database)+")")
	if err != nil {
		return err
	}
	var exprs []string
	for _, col := range cols {
		if col[2] != "0" {
			continue
		}
		q := d.QuoteIdent(col[0])
		switch strings.ToUpper(strings.TrimSpace(col[1])) {
		case "DATE", "DATETIME", "TIMESTAMP":
			// El driver convierte a fecha los textos de estas columnas y
			// perdería su formato: se leen como texto tal cual.
			q = "CASE WHEN typeof(" + q + ") = 'text' THEN " + q + " || '' ELSE " + q + " END AS " + d.QuoteIdent(col[0])
		}
		o.Columns = append(o.Columns, col[0])
		exprs = append(exprs, q)
	}
	if len(exprs) > 0 {
		o.Select = "SELECT " + strings.Join(exprs, ", ") + " FROM " + d.QuoteIdent(database) + "." + d.QuoteIdent(o.Name)
	}
	return nil
}

// sequences recupera los contadores de AUTOINCREMENT: sin ellos, un id ya
// usado y borrado se volvería a asignar.
func (c *Conn) sequences(ctx context.Context, s driver.Session, database string) ([]string, error) {
	d := Dialect{}
	exists, err := readAll(ctx, s, "SELECT 1 FROM "+d.QuoteIdent(database)+
		".sqlite_schema WHERE name = 'sqlite_sequence'")
	if err != nil || len(exists) == 0 {
		return nil, err
	}
	rows, err := readAll(ctx, s, "SELECT name, seq FROM "+d.QuoteIdent(database)+".sqlite_sequence")
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	out := []string{"DELETE FROM sqlite_sequence"}
	for _, r := range rows {
		out = append(out, "INSERT INTO sqlite_sequence (name, seq) VALUES ("+
			driver.QuoteString(d, r[0])+", "+r[1]+")")
	}
	return out, nil
}

// readAll lee todas las filas de una consulta como texto.
func readAll(ctx context.Context, s driver.Session, query string) ([][]string, error) {
	rows, err := s.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out [][]string
	for {
		batch, err := rows.Fetch(256)
		if err != nil {
			return nil, err
		}
		for _, r := range batch {
			row := make([]string, len(r))
			for i, v := range r {
				row[i] = v.S
			}
			out = append(out, row)
		}
		if len(batch) < 256 {
			return out, nil
		}
	}
}

func hasPrefixFold(s, prefix string) bool {
	return len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix)
}
