// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package mysql

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/Abdiel130/sqlark/internal/driver"
)

// Respaldo (CapExport): como lo haría la consola del motor. La sesión del
// respaldo está en la base, así que SHOW CREATE escribe los nombres sin la
// base delante y el guion se puede cargar en otra base.

var _ driver.Dumper = (*Conn)(nil)

// Snapshot: una transacción con foto consistente (en InnoDB los datos no
// cambian mientras dura) y las fechas TIMESTAMP en UTC, igual que al cargar.
func (c *Conn) Snapshot() []string {
	return []string{
		"SET NAMES utf8mb4",
		"SET TIME_ZONE = '+00:00'",
		"SET SESSION TRANSACTION ISOLATION LEVEL REPEATABLE READ",
		"START TRANSACTION WITH CONSISTENT SNAPSHOT",
	}
}

// Dump describe la base para respaldarla.
func (c *Conn) Dump(ctx context.Context, s driver.Session, database string, tables []string) (*driver.DumpScript, error) {
	if database == "" {
		database = c.database
	}
	if database == "" {
		return nil, driver.Errorf(driver.ErrConfig, "elige la base que se respalda")
	}
	d := Dialect{}
	lit := func(v string) string { return d.QuoteString(v) }
	qdb := d.QuoteIdent(database)
	all := len(tables) == 0
	want := func(name string) bool { return all || slices.Contains(tables, name) }

	out := &driver.DumpScript{
		Header: []string{
			"SET NAMES utf8mb4",
			"SET TIME_ZONE = '+00:00'",
			"SET FOREIGN_KEY_CHECKS = 0",
			"SET UNIQUE_CHECKS = 0",
			"SET SQL_MODE = 'NO_AUTO_VALUE_ON_ZERO'",
		},
		Footer:    []string{"SET UNIQUE_CHECKS = 1", "SET FOREIGN_KEY_CHECKS = 1"},
		Delimiter: true,
	}
	createDB, err := showCreate(ctx, s, "SHOW CREATE DATABASE "+qdb)
	if err != nil {
		return nil, err
	}
	createDB = strings.Replace(createDB, "CREATE DATABASE ", "CREATE DATABASE IF NOT EXISTS ", 1)
	out.CreateDatabase = []string{createDB, "USE " + qdb}

	list, err := readAll(ctx, s, "SELECT TABLE_NAME, TABLE_TYPE FROM information_schema.TABLES WHERE TABLE_SCHEMA = "+
		lit(database)+" ORDER BY TABLE_NAME")
	if err != nil {
		return nil, err
	}
	cols, err := c.dumpColumns(ctx, s, database)
	if err != nil {
		return nil, err
	}
	for _, t := range list {
		name, typ := t[0], t[1]
		if !want(name) {
			continue
		}
		q := d.QuoteIdent(name)
		if typ == "VIEW" {
			create, err := showCreate(ctx, s, "SHOW CREATE VIEW "+q)
			if err != nil {
				return nil, err
			}
			out.Objects = append(out.Objects, driver.DumpObject{
				Kind: driver.DumpView, Name: name, Create: stripDefiner(create),
				Drop: "DROP VIEW IF EXISTS " + q,
			})
			continue
		}
		create, err := showCreate(ctx, s, "SHOW CREATE TABLE "+q)
		if err != nil {
			return nil, err
		}
		o := driver.DumpObject{Kind: driver.DumpTable, Name: name, Create: create, Drop: "DROP TABLE IF EXISTS " + q}
		if typ == "SEQUENCE" {
			o.Drop = "DROP SEQUENCE IF EXISTS " + q
		} else if names := cols[name]; len(names) > 0 {
			quoted := make([]string, len(names))
			for i, n := range names {
				quoted[i] = d.QuoteIdent(n)
			}
			o.Columns = names
			o.Select = "SELECT " + strings.Join(quoted, ", ") + " FROM " + q
		}
		out.Objects = append(out.Objects, o)
	}

	triggers, err := readAll(ctx, s, "SELECT TRIGGER_NAME, EVENT_OBJECT_TABLE FROM information_schema.TRIGGERS WHERE TRIGGER_SCHEMA = "+
		lit(database)+" ORDER BY EVENT_OBJECT_TABLE, ACTION_ORDER")
	if err != nil {
		return nil, err
	}
	for _, t := range triggers {
		if !want(t[1]) {
			continue
		}
		q := d.QuoteIdent(t[0])
		create, err := showCreate(ctx, s, "SHOW CREATE TRIGGER "+q)
		if err != nil {
			return nil, err
		}
		out.Objects = append(out.Objects, driver.DumpObject{
			Kind: driver.DumpTrigger, Name: t[0], Table: t[1], Create: stripDefiner(create),
			Drop: "DROP TRIGGER IF EXISTS " + q,
		})
	}
	if !all {
		return out, nil
	}

	routines, err := readAll(ctx, s, "SELECT ROUTINE_NAME, ROUTINE_TYPE FROM information_schema.ROUTINES WHERE ROUTINE_SCHEMA = "+
		lit(database)+" ORDER BY ROUTINE_TYPE, ROUTINE_NAME")
	if err != nil {
		return nil, err
	}
	for _, r := range routines {
		kind := strings.ToUpper(r[1]) // PROCEDURE o FUNCTION
		if kind != "PROCEDURE" && kind != "FUNCTION" {
			continue // PACKAGE de MariaDB: no se respalda
		}
		q := d.QuoteIdent(r[0])
		create, err := showCreate(ctx, s, "SHOW CREATE "+kind+" "+q)
		if err != nil {
			return nil, err
		}
		out.Objects = append(out.Objects, driver.DumpObject{
			Kind: driver.DumpRoutine, Name: r[0], Create: stripDefiner(create),
			Drop: "DROP " + kind + " IF EXISTS " + q,
		})
	}

	events, err := readAll(ctx, s, "SELECT EVENT_NAME FROM information_schema.EVENTS WHERE EVENT_SCHEMA = "+
		lit(database)+" ORDER BY EVENT_NAME")
	if err != nil {
		return nil, err
	}
	for _, e := range events {
		q := d.QuoteIdent(e[0])
		create, err := showCreate(ctx, s, "SHOW CREATE EVENT "+q)
		if err != nil {
			return nil, err
		}
		out.Objects = append(out.Objects, driver.DumpObject{
			Kind: driver.DumpEvent, Name: e[0], Create: stripDefiner(create),
			Drop: "DROP EVENT IF EXISTS " + q,
		})
	}
	return out, nil
}

// dumpColumns lee las columnas de todas las tablas de la base, sin las
// calculadas (que no se insertan).
func (c *Conn) dumpColumns(ctx context.Context, s driver.Session, database string) (map[string][]string, error) {
	rows, err := readAll(ctx, s, "SELECT TABLE_NAME, COLUMN_NAME, EXTRA FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = "+
		Dialect{}.QuoteString(database)+" ORDER BY TABLE_NAME, ORDINAL_POSITION")
	if err != nil {
		return nil, err
	}
	out := map[string][]string{}
	for _, r := range rows {
		extra := strings.ToUpper(r[2])
		if strings.Contains(extra, "VIRTUAL GENERATED") || strings.Contains(extra, "STORED GENERATED") ||
			strings.Contains(extra, "PERSISTENT GENERATED") {
			continue
		}
		out[r[0]] = append(out[r[0]], r[1])
	}
	return out, nil
}

// showCreate corre un SHOW CREATE y devuelve la sentencia.
func showCreate(ctx context.Context, s driver.Session, query string) (string, error) {
	rows, err := s.Query(ctx, query)
	if err != nil {
		return "", err
	}
	defer func() { _ = rows.Close() }()
	col := -1
	for i, c := range rows.Columns() {
		if strings.HasPrefix(c.Name, "Create ") || c.Name == "SQL Original Statement" {
			col = i
			break
		}
	}
	got, err := rows.Fetch(1)
	if err != nil {
		return "", err
	}
	if col < 0 || len(got) == 0 || got[0][col].Null || got[0][col].S == "" {
		return "", driver.Errorf(driver.ErrAuth, "%s: el servidor no dio la definición (¿falta permiso?)", query)
	}
	return got[0][col].S, nil
}

// definer es la cláusula DEFINER=usuario@equipo: se quita para que el guion
// se pueda cargar con otro usuario (el objeto queda a nombre de quien lo
// carga).
var definer = regexp.MustCompile("(?i)\\s*DEFINER\\s*=\\s*(`[^`]*`|'[^']*'|[^\\s@]+)@(`[^`]*`|'[^']*'|[^\\s]+)")

func stripDefiner(sql string) string {
	loc := definer.FindStringIndex(sql)
	if loc == nil {
		return sql
	}
	return sql[:loc[0]] + sql[loc[1]:]
}

// readAll lee todas las filas de una consulta como texto.
func readAll(ctx context.Context, s driver.Session, query string) ([][]string, error) {
	rows, err := s.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", strings.Fields(query)[0], err)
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
