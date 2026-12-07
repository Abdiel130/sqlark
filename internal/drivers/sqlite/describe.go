// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"

	"github.com/Abdiel130/sqlark/internal/driver"
)

// Describe lee la estructura de una tabla con las funciones pragma_*, que
// devuelven lo mismo que los PRAGMA pero se pueden filtrar y unir.
func (c *Conn) Describe(ctx context.Context, _, table string) (*driver.TableSchema, error) {
	var typ string
	var def sql.NullString
	err := c.Row(ctx, `SELECT type, sql FROM sqlite_schema WHERE name = ? AND type IN ('table','view')`,
		[]any{table}, &typ, &def)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, driver.Errorf(driver.ErrNoTable, "«%s»", table)
	}
	if err != nil {
		return nil, err
	}
	s := &driver.TableSchema{Name: table, Kind: tableKind(typ), Rows: -1}
	if err := c.columns(ctx, table, s); err != nil {
		return nil, err
	}
	if s.Kind == driver.KindTable {
		if err := c.indexes(ctx, table, s); err != nil {
			return nil, err
		}
		if err := c.foreignKeys(ctx, table, s); err != nil {
			return nil, err
		}
	}
	if s.DDL, err = c.ddl(ctx, table); err != nil {
		return nil, err
	}
	c.properties(ctx, s, def.String)
	return s, nil
}

func (c *Conn) columns(ctx context.Context, table string, s *driver.TableSchema) error {
	var pk []int
	err := c.Each(ctx, `SELECT name, type, "notnull", dflt_value, pk, hidden FROM pragma_table_xinfo(?) ORDER BY cid`,
		[]any{table}, func(r *sql.Rows) error {
			var name, typ string
			var notNull, pkPos, hidden int
			var def sql.NullString
			if err := r.Scan(&name, &typ, &notNull, &def, &pkPos, &hidden); err != nil {
				return err
			}
			if hidden == 1 { // columna escondida de una tabla virtual
				return nil
			}
			col := driver.Column{
				Name: name, Type: typ, Family: columnFamily(typ), Nullable: notNull == 0 && pkPos == 0,
				Primary: pkPos > 0, Generated: hidden == 2 || hidden == 3,
			}
			if def.Valid {
				col.Default, col.HasDefault = unquoteDefault(def.String), true
			}
			if pkPos > 0 {
				pk = append(pk, len(s.Columns))
			}
			s.Columns = append(s.Columns, col)
			return nil
		})
	if err != nil {
		return err
	}
	// INTEGER PRIMARY KEY es el rowid: SQLite lo asigna solo al insertar.
	if len(pk) == 1 && strings.EqualFold(s.Columns[pk[0]].Type, "INTEGER") {
		s.Columns[pk[0]].AutoIncrement = true
	}
	return nil
}

// unquoteDefault deja el valor por omisión como valor: 'texto' → texto.
func unquoteDefault(v string) string {
	if len(v) >= 2 && v[0] == '\'' && v[len(v)-1] == '\'' {
		return strings.ReplaceAll(v[1:len(v)-1], "''", "'")
	}
	return v
}

// columnFamily usa las reglas de afinidad de SQLite sobre el tipo declarado,
// más las convenciones comunes (BOOLEAN, DATETIME, JSON).
func columnFamily(typ string) driver.Family {
	t := strings.ToUpper(typ)
	switch {
	case strings.Contains(t, "BOOL"):
		return driver.FamilyBool
	case strings.Contains(t, "JSON"):
		return driver.FamilyJSON
	case strings.Contains(t, "DATE") || strings.Contains(t, "TIME"):
		return driver.FamilyTime
	case strings.Contains(t, "INT"):
		return driver.FamilyNumber
	case strings.Contains(t, "CHAR") || strings.Contains(t, "CLOB") || strings.Contains(t, "TEXT"):
		return driver.FamilyText
	case strings.Contains(t, "BLOB"):
		return driver.FamilyBinary
	case strings.Contains(t, "REAL") || strings.Contains(t, "FLOA") || strings.Contains(t, "DOUB") ||
		strings.Contains(t, "NUM") || strings.Contains(t, "DEC"):
		return driver.FamilyNumber
	}
	return driver.FamilyText
}

func (c *Conn) indexes(ctx context.Context, table string, s *driver.TableSchema) error {
	hasPK := false
	err := c.Each(ctx, `SELECT il.name, il."unique", il.origin, ii.name
		FROM pragma_index_list(?) il JOIN pragma_index_info(il.name) ii
		ORDER BY il.origin = 'pk' DESC, il.name, ii.seqno`, []any{table}, func(r *sql.Rows) error {
		var name, origin string
		var unique int
		var col sql.NullString
		if err := r.Scan(&name, &unique, &origin, &col); err != nil {
			return err
		}
		colName := col.String
		if !col.Valid {
			colName = "(expresión)"
		}
		if n := len(s.Indexes); n > 0 && s.Indexes[n-1].Name == name {
			s.Indexes[n-1].Columns = append(s.Indexes[n-1].Columns, colName)
			return nil
		}
		ix := driver.Index{Name: name, Columns: []string{colName}, Unique: unique == 1, Primary: origin == "pk", Method: "btree"}
		hasPK = hasPK || ix.Primary
		s.Indexes = append(s.Indexes, ix)
		return nil
	})
	if err != nil {
		return err
	}
	// La llave del rowid no tiene índice propio: se muestra igual.
	if !hasPK {
		var cols []string
		for _, i := range s.PrimaryKey() {
			cols = append(cols, s.Columns[i].Name)
		}
		if len(cols) > 0 {
			s.Indexes = append([]driver.Index{{Name: "PRIMARY", Columns: cols, Unique: true, Primary: true, Method: "rowid"}}, s.Indexes...)
		}
	}
	for _, ix := range s.Indexes {
		if ix.Unique && !ix.Primary && len(ix.Columns) == 1 {
			for i := range s.Columns {
				if s.Columns[i].Name == ix.Columns[0] {
					s.Columns[i].Unique = true
				}
			}
		}
	}
	return nil
}

func (c *Conn) foreignKeys(ctx context.Context, table string, s *driver.TableSchema) error {
	// Salientes.
	err := c.Each(ctx, `SELECT id, "table", "from", "to", on_update, on_delete
		FROM pragma_foreign_key_list(?) ORDER BY id, seq`, []any{table}, func(r *sql.Rows) error {
		var id int
		var ref, from, onUpd, onDel string
		var to sql.NullString
		if err := r.Scan(&id, &ref, &from, &to, &onUpd, &onDel); err != nil {
			return err
		}
		name := "fk_" + table + "_" + strconv.Itoa(id)
		if n := len(s.ForeignKeys); n > 0 && s.ForeignKeys[n-1].Name == name {
			fk := &s.ForeignKeys[n-1]
			fk.Columns = append(fk.Columns, from)
			fk.RefColumns = append(fk.RefColumns, to.String)
			return nil
		}
		s.ForeignKeys = append(s.ForeignKeys, driver.ForeignKey{
			Name: name, Table: table, Columns: []string{from}, RefTable: ref,
			RefColumns: []string{to.String}, OnUpdate: onUpd, OnDelete: onDel,
		})
		return nil
	})
	if err != nil {
		return err
	}
	// Una llave que no nombra columnas apunta a la llave primaria.
	for i := range s.ForeignKeys {
		fk := &s.ForeignKeys[i]
		if len(fk.RefColumns) > 0 && fk.RefColumns[0] == "" {
			pk, err := c.Strings(ctx, `SELECT name FROM pragma_table_info(?) WHERE pk > 0 ORDER BY pk`, fk.RefTable)
			if err == nil && len(pk) == len(fk.Columns) {
				fk.RefColumns = pk
			}
		}
	}
	// Entrantes: las tablas cuyas llaves apuntan a esta.
	return c.Each(ctx, `SELECT m.name, f.id, f."from", f."to", f.on_update, f.on_delete
		FROM sqlite_schema m JOIN pragma_foreign_key_list(m.name) f
		WHERE m.type = 'table' AND f."table" = ? COLLATE NOCASE
		ORDER BY m.name, f.id, f.seq`, []any{table}, func(r *sql.Rows) error {
		var other, from, onUpd, onDel string
		var id int
		var to sql.NullString
		if err := r.Scan(&other, &id, &from, &to, &onUpd, &onDel); err != nil {
			return err
		}
		name := "fk_" + other + "_" + strconv.Itoa(id)
		if n := len(s.Referenced); n > 0 && s.Referenced[n-1].Name == name {
			fk := &s.Referenced[n-1]
			fk.Columns = append(fk.Columns, from)
			fk.RefColumns = append(fk.RefColumns, to.String)
			return nil
		}
		refCols := []string{to.String}
		if !to.Valid {
			refCols = nil
			for _, i := range s.PrimaryKey() {
				refCols = append(refCols, s.Columns[i].Name)
			}
		}
		s.Referenced = append(s.Referenced, driver.ForeignKey{
			Name: name, Table: other, Columns: []string{from}, RefTable: table,
			RefColumns: refCols, OnUpdate: onUpd, OnDelete: onDel,
		})
		return nil
	})
}

// ddl junta la definición de la tabla con la de sus índices y disparadores.
func (c *Conn) ddl(ctx context.Context, table string) (string, error) {
	parts, err := c.Strings(ctx, `SELECT sql FROM sqlite_schema WHERE tbl_name = ? AND sql IS NOT NULL
		ORDER BY type IN ('table','view') DESC, type = 'index' DESC, name`, table)
	if err != nil {
		return "", err
	}
	return strings.Join(parts, ";\n\n") + ";", nil
}

func (c *Conn) properties(ctx context.Context, s *driver.TableSchema, def string) {
	add := func(name, value string) {
		s.Properties = append(s.Properties, driver.Property{Name: name, Value: value})
	}
	if s.Kind == driver.KindView {
		add("Tipo", "VIEW")
		return
	}
	add("Tipo", "TABLE")
	upper := strings.ToUpper(def)
	yesNo := func(b bool) string {
		if b {
			return "sí"
		}
		return "no"
	}
	add("Sin rowid", yesNo(strings.Contains(upper, "WITHOUT ROWID")))
	add("Estricta", yesNo(strings.Contains(upper, "STRICT")))
	add("Columnas", strconv.Itoa(len(s.Columns)))
	add("Índices", strconv.Itoa(len(s.Indexes)))
	var triggers int
	if err := c.Row(ctx, `SELECT count(*) FROM sqlite_schema WHERE type = 'trigger' AND tbl_name = ?`,
		[]any{s.Name}, &triggers); err == nil {
		add("Disparadores", strconv.Itoa(triggers))
	}
	if strings.Contains(upper, "AUTOINCREMENT") {
		var seq sql.NullInt64
		if err := c.Row(ctx, `SELECT seq FROM sqlite_sequence WHERE name = ?`, []any{s.Name}, &seq); err == nil && seq.Valid {
			add("Siguiente id", strconv.FormatInt(seq.Int64+1, 10))
		}
	}
}
