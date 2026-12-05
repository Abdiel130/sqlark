// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package mysql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/sync/errgroup"

	"github.com/Abdiel130/sqlark/internal/driver"
	"github.com/Abdiel130/sqlark/internal/driver/sqlbase"
)

// Describe lee la estructura de una tabla desde information_schema. Las
// consultas (tabla, columnas, índices, relaciones y definición) van en
// paralelo: con un servidor lejano se nota la diferencia.
func (c *Conn) Describe(ctx context.Context, database, table string) (*driver.TableSchema, error) {
	if database == "" {
		database = c.database
	}
	if database == "" {
		return nil, driver.Errorf(driver.ErrConfig, "no hay base de datos seleccionada")
	}
	mariadb := c.isMariaDB(ctx)
	s := &driver.TableSchema{Name: table, Rows: -1}
	var (
		indexes []driver.Index
		fks     []driver.ForeignKey
		jsonCol map[string]bool
		ddl     string
	)
	found := false
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		var err error
		found, err = c.tableInfo(gctx, database, table, s)
		return err
	})
	g.Go(func() error { return c.columns(gctx, database, table, s, mariadb) })
	g.Go(func() error {
		var err error
		indexes, err = c.indexes(gctx, database, table)
		return err
	})
	g.Go(func() error {
		var err error
		fks, err = c.foreignKeys(gctx, database, table)
		return err
	})
	g.Go(func() error {
		var err error
		ddl, err = c.showCreate(gctx, database, table)
		return err
	})
	if mariadb {
		// MariaDB guarda JSON como texto con una restricción json_valid.
		g.Go(func() error {
			var err error
			jsonCol, err = c.jsonChecks(gctx, database, table)
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return nil, err
	}
	if !found {
		return nil, driver.Errorf(driver.ErrNoTable, "«%s.%s»", database, table)
	}
	s.Indexes, s.DDL = indexes, ddl
	for _, fk := range fks {
		if fk.Table == table {
			s.ForeignKeys = append(s.ForeignKeys, fk)
		}
		if fk.RefTable == table {
			s.Referenced = append(s.Referenced, fk)
		}
	}
	for i := range s.Columns {
		col := &s.Columns[i]
		if jsonCol[col.Name] {
			col.Family = driver.FamilyJSON
		}
	}
	markKeys(s)
	return s, nil
}

// markKeys marca las columnas primarias y únicas según los índices.
func markKeys(s *driver.TableSchema) {
	byName := map[string]int{}
	for i, c := range s.Columns {
		byName[c.Name] = i
	}
	for _, ix := range s.Indexes {
		for _, name := range ix.Columns {
			i, ok := byName[name]
			if !ok {
				continue
			}
			if ix.Primary {
				s.Columns[i].Primary = true
			} else if ix.Unique && len(ix.Columns) == 1 {
				s.Columns[i].Unique = true
			}
		}
	}
}

// isMariaDB detecta el sabor una vez por conexión.
func (c *Conn) isMariaDB(ctx context.Context) bool {
	c.flavorOnce.Do(func() {
		var v string
		if err := c.Row(ctx, "SELECT VERSION()", nil, &v); err == nil {
			c.flavor = FlavorOf(v)
		}
	})
	return c.flavor == "mariadb"
}

func (c *Conn) tableInfo(ctx context.Context, db, table string, s *driver.TableSchema) (bool, error) {
	var (
		typ, engine, collation, created, updated, comment sql.NullString
		rows, data, index, autoInc                        sql.NullInt64
	)
	err := c.Row(ctx, `SELECT TABLE_TYPE, ENGINE, TABLE_ROWS, DATA_LENGTH, INDEX_LENGTH, AUTO_INCREMENT,
		TABLE_COLLATION, CREATE_TIME, UPDATE_TIME, TABLE_COMMENT
		FROM information_schema.TABLES WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ?`,
		[]any{db, table}, &typ, &engine, &rows, &data, &index, &autoInc, &collation, &created, &updated, &comment)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	s.Kind = tableKind(typ.String)
	if rows.Valid {
		s.Rows = rows.Int64
	}
	prop := func(name, value string) {
		if value != "" {
			s.Properties = append(s.Properties, driver.Property{Name: name, Value: value})
		}
	}
	if s.Kind == driver.KindView {
		prop("Tipo", "VIEW")
		return true, nil
	}
	s.Comment = comment.String
	prop("Tipo", typ.String)
	prop("Motor", engine.String)
	if rows.Valid {
		prop("Filas", "≈ "+strconv.FormatInt(rows.Int64, 10))
	}
	if data.Valid {
		prop("Datos", sqlbase.Bytes(data.Int64))
	}
	if index.Valid {
		prop("Índices", sqlbase.Bytes(index.Int64))
	}
	if autoInc.Valid {
		prop("Siguiente id", strconv.FormatInt(autoInc.Int64, 10))
	}
	prop("Cotejamiento", collation.String)
	prop("Creada", created.String)
	prop("Actualizada", updated.String)
	prop("Comentario", comment.String)
	return true, nil
}

func (c *Conn) columns(ctx context.Context, db, table string, s *driver.TableSchema, mariadb bool) error {
	return c.Each(ctx, `SELECT COLUMN_NAME, COLUMN_TYPE, DATA_TYPE, IS_NULLABLE, COLUMN_DEFAULT,
		EXTRA, COLUMN_COMMENT
		FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ?
		ORDER BY ORDINAL_POSITION`, []any{db, table}, func(r *sql.Rows) error {
		var name, colType, dataType, nullable, extra, comment string
		var def sql.NullString
		if err := r.Scan(&name, &colType, &dataType, &nullable, &def, &extra, &comment); err != nil {
			return err
		}
		col := driver.Column{
			Name: name, Type: colType, Family: columnFamily(dataType, colType),
			Nullable: nullable == "YES", Comment: comment,
		}
		lx := strings.ToLower(extra)
		col.AutoIncrement = strings.Contains(lx, "auto_increment")
		col.Generated = strings.Contains(lx, "virtual") || strings.Contains(lx, "stored") || strings.Contains(lx, "persistent")
		if col.Family == driver.FamilyEnum {
			col.Enum = enumValues(colType)
		}
		if def.Valid {
			col.Default, col.HasDefault = normalizeDefault(def.String, mariadb)
		}
		s.Columns = append(s.Columns, col)
		return nil
	})
}

// normalizeDefault: MariaDB escribe el valor por omisión como expresión SQL
// ('texto', NULL, current_timestamp()); MySQL, como valor. Se deja como
// valor en los dos.
func normalizeDefault(v string, mariadb bool) (string, bool) {
	if !mariadb {
		return v, true
	}
	if strings.EqualFold(v, "NULL") {
		return "", false
	}
	if len(v) >= 2 && v[0] == '\'' && v[len(v)-1] == '\'' {
		inner := v[1 : len(v)-1]
		inner = strings.ReplaceAll(inner, "''", "'")
		inner = strings.ReplaceAll(inner, `\\`, `\`)
		return inner, true
	}
	return v, true
}

// columnFamily traduce el tipo de MySQL a su familia.
func columnFamily(dataType, colType string) driver.Family {
	dt := strings.ToLower(dataType)
	switch dt {
	case "tinyint":
		if strings.HasPrefix(strings.ToLower(colType), "tinyint(1)") {
			return driver.FamilyBool
		}
		return driver.FamilyNumber
	case "smallint", "mediumint", "int", "integer", "bigint", "decimal", "numeric", "float", "double", "real", "year":
		return driver.FamilyNumber
	case "date", "datetime", "timestamp", "time":
		return driver.FamilyTime
	case "enum":
		return driver.FamilyEnum
	case "json":
		return driver.FamilyJSON
	case "bit", "binary", "varbinary", "tinyblob", "blob", "mediumblob", "longblob",
		"geometry", "point", "linestring", "polygon", "multipoint", "multilinestring",
		"multipolygon", "geometrycollection", "geomcollection":
		return driver.FamilyBinary
	}
	return driver.FamilyText
}

// family es la familia de una columna de un resultado (el driver reporta el
// tipo en mayúsculas: VARCHAR, INT, BLOB…; los textos largos llegan como TEXT).
func family(dbType string) driver.Family {
	t := strings.ToUpper(dbType)
	t = strings.TrimPrefix(t, "UNSIGNED ")
	return columnFamily(t, t)
}

var enumRE = regexp.MustCompile(`'((?:[^']|'')*)'`)

// enumValues lee los valores de enum('a','b').
func enumValues(colType string) []string {
	var out []string
	for _, m := range enumRE.FindAllStringSubmatch(colType, -1) {
		out = append(out, strings.ReplaceAll(m[1], "''", "'"))
	}
	return out
}

func (c *Conn) indexes(ctx context.Context, db, table string) ([]driver.Index, error) {
	var out []driver.Index
	err := c.Each(ctx, `SELECT INDEX_NAME, NON_UNIQUE, COLUMN_NAME, INDEX_TYPE
		FROM information_schema.STATISTICS WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ?
		ORDER BY INDEX_NAME = 'PRIMARY' DESC, INDEX_NAME, SEQ_IN_INDEX`, []any{db, table}, func(r *sql.Rows) error {
		var name, method string
		var nonUnique int
		var col sql.NullString
		if err := r.Scan(&name, &nonUnique, &col, &method); err != nil {
			return err
		}
		colName := col.String
		if !col.Valid {
			colName = "(expresión)"
		}
		if n := len(out); n > 0 && out[n-1].Name == name {
			out[n-1].Columns = append(out[n-1].Columns, colName)
			return nil
		}
		out = append(out, driver.Index{
			Name: name, Columns: []string{colName}, Unique: nonUnique == 0,
			Primary: name == "PRIMARY", Method: method,
		})
		return nil
	})
	return out, err
}

// foreignKeys lee las llaves de la tabla hacia otras y las de otras hacia
// ella, de la misma base.
func (c *Conn) foreignKeys(ctx context.Context, db, table string) ([]driver.ForeignKey, error) {
	var out []driver.ForeignKey
	err := c.Each(ctx, `SELECT k.CONSTRAINT_NAME, k.TABLE_NAME, k.COLUMN_NAME,
		k.REFERENCED_TABLE_NAME, k.REFERENCED_COLUMN_NAME, r.UPDATE_RULE, r.DELETE_RULE
		FROM information_schema.KEY_COLUMN_USAGE k
		JOIN information_schema.REFERENTIAL_CONSTRAINTS r
		  ON r.CONSTRAINT_SCHEMA = k.CONSTRAINT_SCHEMA AND r.CONSTRAINT_NAME = k.CONSTRAINT_NAME
		 AND r.TABLE_NAME = k.TABLE_NAME
		WHERE k.TABLE_SCHEMA = ? AND k.REFERENCED_TABLE_SCHEMA = ?
		  AND (k.TABLE_NAME = ? OR k.REFERENCED_TABLE_NAME = ?)
		ORDER BY k.TABLE_NAME, k.CONSTRAINT_NAME, k.ORDINAL_POSITION`,
		[]any{db, db, table, table}, func(r *sql.Rows) error {
			var name, tbl, col, refTbl, refCol, onUpd, onDel string
			if err := r.Scan(&name, &tbl, &col, &refTbl, &refCol, &onUpd, &onDel); err != nil {
				return err
			}
			if n := len(out); n > 0 && out[n-1].Name == name && out[n-1].Table == tbl {
				out[n-1].Columns = append(out[n-1].Columns, col)
				out[n-1].RefColumns = append(out[n-1].RefColumns, refCol)
				return nil
			}
			out = append(out, driver.ForeignKey{
				Name: name, Table: tbl, Columns: []string{col}, RefTable: refTbl,
				RefColumns: []string{refCol}, OnUpdate: onUpd, OnDelete: onDel,
			})
			return nil
		})
	return out, err
}

// showCreate devuelve la definición (SHOW CREATE TABLE o VIEW: la segunda
// columna en los dos casos).
func (c *Conn) showCreate(ctx context.Context, db, table string) (string, error) {
	d := Dialect{}
	var ddl string
	err := c.Each(ctx, "SHOW CREATE TABLE "+d.QuoteIdent(db)+"."+d.QuoteIdent(table), nil, func(r *sql.Rows) error {
		cols, err := r.Columns()
		if err != nil {
			return err
		}
		vals := make([]sql.NullString, len(cols))
		dest := make([]any, len(cols))
		for i := range vals {
			dest[i] = &vals[i]
		}
		if err := r.Scan(dest...); err != nil {
			return err
		}
		if len(vals) > 1 {
			ddl = vals[1].String
		}
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("al leer la definición: %w", err)
	}
	return ddl, nil
}

var jsonCheckRE = regexp.MustCompile("(?i)^json_valid\\(`?([^`)]+)`?\\)$")

// jsonChecks encuentra las columnas JSON de MariaDB por su restricción.
func (c *Conn) jsonChecks(ctx context.Context, db, table string) (map[string]bool, error) {
	out := map[string]bool{}
	err := c.Each(ctx, `SELECT CHECK_CLAUSE FROM information_schema.CHECK_CONSTRAINTS
		WHERE CONSTRAINT_SCHEMA = ? AND TABLE_NAME = ?`, []any{db, table}, func(r *sql.Rows) error {
		var clause string
		if err := r.Scan(&clause); err != nil {
			return err
		}
		if m := jsonCheckRE.FindStringSubmatch(strings.TrimSpace(clause)); m != nil {
			out[m[1]] = true
		}
		return nil
	})
	return out, err
}
