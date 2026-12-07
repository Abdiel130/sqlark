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

	"github.com/Abdiel130/sqlark/internal/driver"
)

// Estructura de bases y tablas (CapDatabaseDDL y CapDDL).
//
// MySQL y MariaDB confirman cada sentencia de estructura por su cuenta: no
// hay transacción que las deshaga juntas. Por eso un cambio de tabla va, en
// lo posible, en un solo ALTER TABLE (que el servidor aplica entero o nada).
// Van aparte las relaciones que se quitan o se agregan (antes y después: el
// servidor no acepta quitar y crear la misma en una sentencia) y el cambio de
// nombre (MariaDB pierde las relaciones si va junto con otros cambios).

var (
	_ driver.DatabaseEditor = (*Conn)(nil)
	_ driver.TableEditor    = (*Conn)(nil)
)

// --- Bases -------------------------------------------------------------------

// DatabaseDef lee el cotejamiento de una base.
func (c *Conn) DatabaseDef(ctx context.Context, name string) (*driver.DatabaseDef, error) {
	var coll string
	err := c.Row(ctx, `SELECT DEFAULT_COLLATION_NAME FROM information_schema.SCHEMATA WHERE SCHEMA_NAME = ?`,
		[]any{name}, &coll)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, driver.Errorf(driver.ErrNotFound, "%q", name)
	}
	if err != nil {
		return nil, err
	}
	return &driver.DatabaseDef{Name: name, Collation: coll}, nil
}

// collations lee los cotejamientos del servidor.
func (c *Conn) collations(ctx context.Context) ([]driver.Collation, error) {
	var out []driver.Collation
	err := c.Each(ctx, `SELECT COLLATION_NAME, CHARACTER_SET_NAME, IS_DEFAULT FROM information_schema.COLLATIONS
		WHERE CHARACTER_SET_NAME IS NOT NULL ORDER BY CHARACTER_SET_NAME, IS_DEFAULT <> 'Yes', COLLATION_NAME`, nil,
		func(r *sql.Rows) error {
			var name, cs string
			var def sql.NullString
			if err := r.Scan(&name, &cs, &def); err != nil {
				return err
			}
			out = append(out, driver.Collation{Name: name, Charset: cs, Default: def.String == "Yes"})
			return nil
		})
	return out, err
}

// DatabaseChoices: los cotejamientos del servidor. MySQL no renombra bases.
func (c *Conn) DatabaseChoices(ctx context.Context) (*driver.DatabaseChoices, error) {
	colls, err := c.collations(ctx)
	if err != nil {
		return nil, err
	}
	out := &driver.DatabaseChoices{Collations: colls}
	if err := c.Row(ctx, "SELECT @@collation_server", nil, &out.DefaultCollation); err != nil {
		return nil, err
	}
	return out, nil
}

// PlanDatabase arma el plan para crear, editar o eliminar una base.
func (c *Conn) PlanDatabase(ctx context.Context, old, def *driver.DatabaseDef) (*driver.Plan, error) {
	q := Dialect{}.QuoteIdent
	switch {
	case old == nil && def == nil:
		return nil, fmt.Errorf("%w: no hay base que crear ni que eliminar", driver.ErrInvalidDef)
	case def == nil:
		p := &driver.Plan{Statements: []string{"DROP DATABASE " + q(old.Name)}}
		var tables, views int64
		_ = c.Row(ctx, `SELECT COALESCE(SUM(TABLE_TYPE <> 'VIEW'), 0), COALESCE(SUM(TABLE_TYPE = 'VIEW'), 0)
			FROM information_schema.TABLES WHERE TABLE_SCHEMA = ?`, []any{old.Name}, &tables, &views)
		note := "Se elimina con " + plural(tables, "tabla", "tablas")
		if views > 0 {
			note += ", " + plural(views, "vista", "vistas")
		}
		p.Notes = append(p.Notes, note+" y todos sus datos.")
		if strings.EqualFold(old.Name, c.database) {
			p.Notes = append(p.Notes, "Es la base con la que abre esta conexión.")
		}
		return p, nil
	}
	if err := driver.ValidateDatabase(def); err != nil {
		return nil, err
	}
	if old == nil {
		s := "CREATE DATABASE " + q(def.Name)
		if def.Collation != "" {
			s += " COLLATE " + def.Collation
		}
		return &driver.Plan{Statements: []string{s}}, nil
	}
	if old.Name != def.Name {
		return nil, fmt.Errorf("%w: MySQL y MariaDB no cambian el nombre de una base", driver.ErrInvalidDef)
	}
	if def.Collation == "" || strings.EqualFold(def.Collation, old.Collation) {
		return &driver.Plan{}, nil
	}
	return &driver.Plan{
		Statements: []string{"ALTER DATABASE " + q(def.Name) + " COLLATE " + def.Collation},
		Notes:      []string{"Las tablas que ya existen conservan su cotejamiento; el nuevo vale para las que se creen."},
	}, nil
}

// --- Tablas ------------------------------------------------------------------

func (c *Conn) dbOr(database string) (string, error) {
	if database == "" {
		database = c.database
	}
	if database == "" {
		return "", driver.Errorf(driver.ErrConfig, "no hay base de datos seleccionada")
	}
	return database, nil
}

var onUpdateRE = regexp.MustCompile(`(?i)on update ([a-z_]+(?:\(\d*\))?)`)

// TableDef lee la definición de una tabla.
func (c *Conn) TableDef(ctx context.Context, database, table string) (*driver.TableDef, error) {
	db, err := c.dbOr(database)
	if err != nil {
		return nil, err
	}
	mariadb := c.isMariaDB(ctx)
	var typ string
	var engine, coll, comment sql.NullString
	err = c.Row(ctx, `SELECT TABLE_TYPE, ENGINE, TABLE_COLLATION, TABLE_COMMENT FROM information_schema.TABLES
		WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ?`, []any{db, table}, &typ, &engine, &coll, &comment)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, driver.Errorf(driver.ErrNoTable, "«%s.%s»", db, table)
	}
	if err != nil {
		return nil, err
	}
	if tableKind(typ) == driver.KindView {
		return nil, fmt.Errorf("%w: «%s» es una vista; sqlark todavía no edita vistas", driver.ErrInvalidDef, table)
	}
	def := &driver.TableDef{Orig: table, Name: table, Engine: engine.String, Collation: coll.String, Comment: comment.String}
	err = c.Each(ctx, `SELECT COLUMN_NAME, COLUMN_TYPE, DATA_TYPE, IS_NULLABLE, COLUMN_DEFAULT, EXTRA,
		COLUMN_COMMENT, COLLATION_NAME, GENERATION_EXPRESSION
		FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ?
		ORDER BY ORDINAL_POSITION`, []any{db, table}, func(r *sql.Rows) error {
		var name, colType, dataType, nullable, extra, comment string
		var dflt, colColl, gen sql.NullString
		if err := r.Scan(&name, &colType, &dataType, &nullable, &dflt, &extra, &comment, &colColl, &gen); err != nil {
			return err
		}
		col := driver.ColumnDef{
			Orig: name, Name: name, Type: colType, Nullable: nullable == "YES", Comment: comment,
			AutoIncrement: strings.Contains(strings.ToLower(extra), "auto_increment"),
		}
		if colColl.Valid && !strings.EqualFold(colColl.String, coll.String) {
			col.Collation = colColl.String
		}
		if m := onUpdateRE.FindStringSubmatch(extra); m != nil {
			col.OnUpdate = m[1]
		}
		lx := strings.ToLower(extra)
		if strings.TrimSpace(gen.String) != "" {
			col.Generated = gen.String
			col.Stored = strings.Contains(lx, "stored") || strings.Contains(lx, "persistent")
		} else if dflt.Valid {
			col.Default = defaultFromSchema(dflt.String, dataType, lx, mariadb)
		}
		def.Columns = append(def.Columns, col)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if mariadb {
		if err := c.columnChecks(ctx, db, table, def); err != nil {
			return nil, err
		}
	}
	err = c.Each(ctx, `SELECT INDEX_NAME, NON_UNIQUE, COLUMN_NAME, SUB_PART, INDEX_TYPE
		FROM information_schema.STATISTICS WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ?
		ORDER BY INDEX_NAME = 'PRIMARY' DESC, INDEX_NAME, SEQ_IN_INDEX`, []any{db, table}, func(r *sql.Rows) error {
		var name, kind string
		var nonUnique int
		var col sql.NullString
		var sub sql.NullInt64
		if err := r.Scan(&name, &nonUnique, &col, &sub, &kind); err != nil {
			return err
		}
		if name == "PRIMARY" {
			def.PrimaryKey = append(def.PrimaryKey, col.String)
			return nil
		}
		part := driver.IndexPart{Column: col.String, Length: int(sub.Int64)}
		if n := len(def.Indexes); n > 0 && def.Indexes[n-1].Name == name {
			ix := &def.Indexes[n-1]
			ix.Columns = append(ix.Columns, part)
			if !col.Valid {
				ix.Raw = "(expresión)"
			}
			return nil
		}
		ix := driver.IndexDef{Orig: name, Name: name, Unique: nonUnique == 0, Columns: []driver.IndexPart{part}}
		switch k := strings.ToUpper(kind); k {
		case "FULLTEXT", "SPATIAL":
			ix.Kind = k
		}
		if !col.Valid {
			ix.Raw = "(expresión)"
		}
		def.Indexes = append(def.Indexes, ix)
		return nil
	})
	if err != nil {
		return nil, err
	}
	err = c.Each(ctx, `SELECT k.CONSTRAINT_NAME, k.COLUMN_NAME, k.REFERENCED_TABLE_SCHEMA,
		k.REFERENCED_TABLE_NAME, k.REFERENCED_COLUMN_NAME, r.UPDATE_RULE, r.DELETE_RULE
		FROM information_schema.KEY_COLUMN_USAGE k
		JOIN information_schema.REFERENTIAL_CONSTRAINTS r
		  ON r.CONSTRAINT_SCHEMA = k.CONSTRAINT_SCHEMA AND r.CONSTRAINT_NAME = k.CONSTRAINT_NAME
		 AND r.TABLE_NAME = k.TABLE_NAME
		WHERE k.TABLE_SCHEMA = ? AND k.TABLE_NAME = ? AND k.REFERENCED_TABLE_NAME IS NOT NULL
		ORDER BY k.CONSTRAINT_NAME, k.ORDINAL_POSITION`, []any{db, table}, func(r *sql.Rows) error {
		var name, col, refDB, refTbl, refCol, onUpd, onDel string
		if err := r.Scan(&name, &col, &refDB, &refTbl, &refCol, &onUpd, &onDel); err != nil {
			return err
		}
		if n := len(def.ForeignKeys); n > 0 && def.ForeignKeys[n-1].Name == name {
			fk := &def.ForeignKeys[n-1]
			fk.Columns = append(fk.Columns, col)
			fk.RefColumns = append(fk.RefColumns, refCol)
			return nil
		}
		fk := driver.ForeignKeyDef{Orig: name, Name: name, Columns: []string{col}, RefTable: refTbl,
			RefColumns: []string{refCol}, OnDelete: onDel, OnUpdate: onUpd}
		if refDB != db {
			fk.RefDatabase = refDB
		}
		def.ForeignKeys = append(def.ForeignKeys, fk)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return def, nil
}

var (
	numberRE  = regexp.MustCompile(`^[+-]?(\d+(\.\d*)?|\.\d+)([eE][+-]?\d+)?$`)
	literalRE = regexp.MustCompile(`(?i)^(null|true|false|[+-]?(\d+(\.\d*)?|\.\d+)([eE][+-]?\d+)?|'(?:[^'\\]|''|\\.)*'|[bx]'[0-9a-f]*'|0x[0-9a-f]+)$`)
	nowRE     = regexp.MustCompile(`(?i)^(current_timestamp|now|localtime|localtimestamp|current_date|current_time|curdate|curtime)(\(\d*\))?$`)
)

// defaultFromSchema escribe como SQL el valor por omisión que guarda
// information_schema: MariaDB ya lo da como SQL; MySQL da el valor y marca
// las expresiones con DEFAULT_GENERATED.
func defaultFromSchema(v, dataType, extra string, mariadb bool) string {
	if mariadb {
		if strings.EqualFold(v, "NULL") {
			return ""
		}
		return v
	}
	switch {
	case strings.Contains(extra, "default_generated"), nowRE.MatchString(v):
		return v
	case numberRE.MatchString(v) && columnFamily(dataType, dataType) == driver.FamilyNumber:
		return v
	case strings.HasPrefix(strings.ToLower(v), "b'") && strings.EqualFold(dataType, "bit"):
		return v
	}
	return Dialect{}.QuoteString(v)
}

// defaultSQL escribe el valor por omisión: las expresiones van entre
// paréntesis (MySQL 8 y MariaDB las aceptan así).
func defaultSQL(v string) string {
	v = strings.TrimSpace(v)
	if literalRE.MatchString(v) || nowRE.MatchString(v) || strings.HasPrefix(v, "(") && strings.HasSuffix(v, ")") {
		return v
	}
	return "(" + v + ")"
}

var textTypeRE = regexp.MustCompile(`(?i)^\s*(var)?char|^\s*(tiny|medium|long)?text|^\s*enum|^\s*set\b`)

// columnSQL escribe la definición de una columna.
func columnSQL(col driver.ColumnDef) string {
	d := Dialect{}
	var b strings.Builder
	b.WriteString(d.QuoteIdent(col.Name) + " " + col.Type)
	if col.Collation != "" && textTypeRE.MatchString(col.Type) {
		b.WriteString(" COLLATE " + col.Collation)
	}
	if col.Generated != "" {
		b.WriteString(" GENERATED ALWAYS AS (" + col.Generated + ")")
		if col.Stored {
			b.WriteString(" STORED")
		} else {
			b.WriteString(" VIRTUAL")
		}
	}
	switch {
	case !col.Nullable:
		b.WriteString(" NOT NULL")
	case col.Generated == "": // MariaDB no acepta NULL en una calculada
		b.WriteString(" NULL")
	}
	if col.Default != "" && col.Generated == "" {
		b.WriteString(" DEFAULT " + defaultSQL(col.Default))
	}
	if col.OnUpdate != "" {
		b.WriteString(" ON UPDATE " + col.OnUpdate)
	}
	if col.AutoIncrement {
		b.WriteString(" AUTO_INCREMENT")
	}
	if col.Comment != "" {
		b.WriteString(" COMMENT " + d.QuoteString(col.Comment))
	}
	if col.Check != "" {
		b.WriteString(" CHECK (" + col.Check + ")")
	}
	return b.String()
}

// columnChecks lee las restricciones CHECK que MariaDB guarda con la columna
// (llevan el nombre de la columna): si se vuelve a escribir la columna sin
// ellas, se pierden. La de JSON se escribe como tipo JSON, que la crea sola.
func (c *Conn) columnChecks(ctx context.Context, db, table string, def *driver.TableDef) error {
	return c.Each(ctx, `SELECT CONSTRAINT_NAME, CHECK_CLAUSE FROM information_schema.CHECK_CONSTRAINTS
		WHERE CONSTRAINT_SCHEMA = ? AND TABLE_NAME = ?`, []any{db, table}, func(r *sql.Rows) error {
		var name, clause string
		if err := r.Scan(&name, &clause); err != nil {
			return err
		}
		col := def.Column(name)
		if col == nil || col.Name != name {
			return nil
		}
		if m := jsonCheckRE.FindStringSubmatch(strings.TrimSpace(clause)); m != nil && m[1] == name {
			col.Type, col.Collation = "json", ""
			return nil
		}
		col.Check = clause
		return nil
	})
}

func quoteList(names []string) string {
	q := Dialect{}.QuoteIdent
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = q(n)
	}
	return strings.Join(out, ", ")
}

func indexParts(parts []driver.IndexPart) string {
	q := Dialect{}.QuoteIdent
	out := make([]string, len(parts))
	for i, p := range parts {
		out[i] = q(p.Column)
		if p.Length > 0 {
			out[i] += "(" + strconv.Itoa(p.Length) + ")"
		}
	}
	return strings.Join(out, ", ")
}

// indexSQL escribe un índice como parte de CREATE o ALTER TABLE.
func indexSQL(ix driver.IndexDef) string {
	kw := "INDEX "
	switch {
	case ix.Kind != "":
		kw = strings.ToUpper(ix.Kind) + " INDEX "
	case ix.Unique:
		kw = "UNIQUE INDEX "
	}
	return kw + Dialect{}.QuoteIdent(ix.Name) + " (" + indexParts(ix.Columns) + ")"
}

func fkSQL(fk driver.ForeignKeyDef) string {
	q := Dialect{}.QuoteIdent
	s := ""
	if fk.Name != "" {
		s = "CONSTRAINT " + q(fk.Name) + " "
	}
	ref := q(fk.RefTable)
	if fk.RefDatabase != "" {
		ref = q(fk.RefDatabase) + "." + ref
	}
	s += "FOREIGN KEY (" + quoteList(fk.Columns) + ") REFERENCES " + ref + " (" + quoteList(fk.RefColumns) + ")"
	if fk.OnDelete != "" {
		s += " ON DELETE " + strings.ToUpper(fk.OnDelete)
	}
	if fk.OnUpdate != "" {
		s += " ON UPDATE " + strings.ToUpper(fk.OnUpdate)
	}
	return s
}

func tableOptions(def *driver.TableDef, old *driver.TableDef) []string {
	var out []string
	if def.Engine != "" && (old == nil || !strings.EqualFold(old.Engine, def.Engine)) {
		out = append(out, "ENGINE="+def.Engine)
	}
	if def.Collation != "" && (old == nil || !strings.EqualFold(old.Collation, def.Collation)) {
		out = append(out, "COLLATE="+def.Collation)
	}
	if old == nil && def.Comment != "" || old != nil && old.Comment != def.Comment {
		out = append(out, "COMMENT="+Dialect{}.QuoteString(def.Comment))
	}
	return out
}

// TableChoices: tipos comunes, motores y cotejamientos del servidor.
func (c *Conn) TableChoices(ctx context.Context, database string) (*driver.TableChoices, error) {
	out := &driver.TableChoices{
		Features: driver.TableFeatures{Comments: true, Engines: true, Collation: true, TableCollation: true,
			OnUpdate: true, IndexPrefix: true},
		Types: []string{"INT", "INT UNSIGNED", "BIGINT", "BIGINT UNSIGNED", "TINYINT(1)", "SMALLINT",
			"DECIMAL(10,2)", "DOUBLE", "VARCHAR(255)", "VARCHAR(80)", "CHAR(36)", "TEXT", "MEDIUMTEXT", "LONGTEXT",
			"DATE", "DATETIME", "TIMESTAMP", "TIME", "YEAR", "JSON", "BLOB", "LONGBLOB", "ENUM('a','b')"},
		Actions:    []string{"RESTRICT", "CASCADE", "SET NULL", "NO ACTION"},
		IndexKinds: []string{"FULLTEXT", "SPATIAL"},
	}
	err := c.Each(ctx, `SELECT ENGINE, SUPPORT FROM information_schema.ENGINES
		WHERE SUPPORT IN ('YES', 'DEFAULT') ORDER BY SUPPORT = 'DEFAULT' DESC, ENGINE`, nil, func(r *sql.Rows) error {
		var name, support string
		if err := r.Scan(&name, &support); err != nil {
			return err
		}
		out.Engines = append(out.Engines, name)
		if support == "DEFAULT" {
			out.DefaultEngine = name
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if out.Collations, err = c.collations(ctx); err != nil {
		return nil, err
	}
	if db, err := c.dbOr(database); err == nil {
		_ = c.Row(ctx, `SELECT DEFAULT_COLLATION_NAME FROM information_schema.SCHEMATA WHERE SCHEMA_NAME = ?`,
			[]any{db}, &out.DefaultCollation)
	}
	return out, nil
}

// PlanTable arma el plan para crear, editar o eliminar una tabla.
func (c *Conn) PlanTable(ctx context.Context, database string, old, def *driver.TableDef) (*driver.Plan, error) {
	db, err := c.dbOr(database)
	if err != nil {
		return nil, err
	}
	q := Dialect{}.QuoteIdent
	switch {
	case old == nil && def == nil:
		return nil, fmt.Errorf("%w: no hay tabla que crear ni que eliminar", driver.ErrInvalidDef)
	case def == nil:
		return c.planDrop(ctx, db, old.Name)
	}
	if err := validate(def); err != nil {
		return nil, err
	}
	p := &driver.Plan{Database: db}
	if old == nil {
		var lines []string
		for _, col := range def.Columns {
			lines = append(lines, columnSQL(col))
		}
		if len(def.PrimaryKey) > 0 {
			lines = append(lines, "PRIMARY KEY ("+quoteList(def.PrimaryKey)+")")
		}
		for _, ix := range def.Indexes {
			lines = append(lines, indexSQL(ix))
		}
		for _, fk := range def.ForeignKeys {
			lines = append(lines, fkSQL(fk))
		}
		s := "CREATE TABLE " + q(def.Name) + " (\n  " + strings.Join(lines, ",\n  ") + "\n)"
		if opts := tableOptions(def, nil); len(opts) > 0 {
			s += " " + strings.Join(opts, " ")
		}
		p.Statements = []string{s}
		return p, nil
	}
	diff := driver.Diff(old, def)
	if diff.Empty() {
		return p, nil
	}
	if err := fkIndexes(def, diff); err != nil {
		return nil, err
	}
	if diff.Checks || diff.Extra {
		return nil, fmt.Errorf("%w: sqlark no edita las restricciones CHECK de MySQL", driver.ErrInvalidDef)
	}
	if len(diff.DroppedFKs) > 0 {
		var parts []string
		for _, fk := range diff.DroppedFKs {
			parts = append(parts, "DROP FOREIGN KEY "+q(fk.Orig))
		}
		p.Statements = append(p.Statements, "ALTER TABLE "+q(old.Name)+"\n  "+strings.Join(parts, ",\n  "))
	}
	var parts []string
	for _, ix := range diff.DroppedIndexes {
		parts = append(parts, "DROP INDEX "+q(ix.Name))
	}
	if diff.PrimaryKey && len(old.PrimaryKey) > 0 {
		parts = append(parts, "DROP PRIMARY KEY")
	}
	for _, col := range diff.DroppedColumns {
		parts = append(parts, "DROP COLUMN "+q(col.Name))
	}
	// Columnas en el orden final: cada una dice después de cuál va, así el
	// orden queda como se pidió.
	changed := map[string]driver.ColumnChange{}
	for _, ch := range diff.Changed {
		changed[ch.New.Name] = ch
	}
	var typeChanged []string
	for i, col := range def.Columns {
		pos := " FIRST"
		if i > 0 {
			pos = " AFTER " + q(def.Columns[i-1].Name)
		}
		if col.Orig == "" {
			parts = append(parts, "ADD COLUMN "+columnSQL(col)+pos)
			continue
		}
		ch, ok := changed[col.Name]
		if !ok || !ch.Renamed && !ch.Altered && !ch.Moved {
			continue
		}
		if !ch.Moved {
			pos = ""
		}
		parts = append(parts, "CHANGE COLUMN "+q(ch.Old.Name)+" "+columnSQL(col)+pos)
		if !strings.EqualFold(ch.Old.Type, ch.New.Type) {
			typeChanged = append(typeChanged, col.Name)
		}
	}
	if diff.PrimaryKey && len(def.PrimaryKey) > 0 {
		parts = append(parts, "ADD PRIMARY KEY ("+quoteList(def.PrimaryKey)+")")
	}
	for _, ix := range diff.AddedIndexes {
		if !ix.Editable() {
			return nil, fmt.Errorf("%w: el índice %q no se puede crear desde sqlark", driver.ErrInvalidDef, ix.Name)
		}
		parts = append(parts, "ADD "+indexSQL(ix))
	}
	parts = append(parts, tableOptions(def, old)...)
	if len(parts) > 0 {
		p.Statements = append(p.Statements, "ALTER TABLE "+q(old.Name)+"\n  "+strings.Join(parts, ",\n  "))
	}
	// El nombre cambia aparte: MariaDB pierde las relaciones de la tabla si
	// RENAME TO va en el mismo ALTER que otros cambios.
	if diff.Renamed {
		p.Statements = append(p.Statements, "RENAME TABLE "+q(old.Name)+" TO "+q(def.Name))
	}
	if len(diff.AddedFKs) > 0 {
		var fks []string
		for _, fk := range diff.AddedFKs {
			fks = append(fks, "ADD "+fkSQL(fk))
		}
		p.Statements = append(p.Statements, "ALTER TABLE "+q(def.Name)+"\n  "+strings.Join(fks, ",\n  "))
	}
	if len(diff.DroppedColumns) > 0 {
		var names []string
		for _, col := range diff.DroppedColumns {
			names = append(names, col.Name)
		}
		p.Notes = append(p.Notes, "Se pierden los datos de "+strings.Join(names, ", ")+".")
	}
	if len(typeChanged) > 0 {
		p.Notes = append(p.Notes, "Cambia el tipo de "+strings.Join(typeChanged, ", ")+
			": los valores que no quepan en el tipo nuevo hacen fallar el cambio o se convierten.")
	}
	if len(p.Statements) > 1 {
		p.Notes = append(p.Notes, "El servidor aplica cada sentencia por separado: si una falla, "+
			"las anteriores ya quedaron.")
	}
	return p, nil
}

// validate revisa lo común y las reglas de MySQL.
func validate(def *driver.TableDef) error {
	if err := driver.ValidateTable(def); err != nil {
		return err
	}
	if len(def.Name) > 64 {
		return fmt.Errorf("%w: el nombre de la tabla pasa de 64 caracteres", driver.ErrInvalidDef)
	}
	auto := 0
	for _, col := range def.Columns {
		if len(col.Name) > 64 {
			return fmt.Errorf("%w: el nombre de la columna %q pasa de 64 caracteres", driver.ErrInvalidDef, col.Name)
		}
		if col.AutoIncrement {
			auto++
			if !inKey(def, col.Name) {
				return fmt.Errorf("%w: la columna autoincremental %q debe ser llave primaria o tener un índice",
					driver.ErrInvalidDef, col.Name)
			}
		}
	}
	if auto > 1 {
		return fmt.Errorf("%w: solo una columna puede ser autoincremental", driver.ErrInvalidDef)
	}
	return nil
}

// inKey indica si la columna encabeza la llave primaria o algún índice.
func inKey(def *driver.TableDef, name string) bool {
	if len(def.PrimaryKey) > 0 && strings.EqualFold(def.PrimaryKey[0], name) {
		return true
	}
	for _, ix := range def.Indexes {
		if len(ix.Columns) > 0 && strings.EqualFold(ix.Columns[0].Column, name) {
			return true
		}
	}
	return false
}

func (c *Conn) planDrop(ctx context.Context, db, table string) (*driver.Plan, error) {
	p := &driver.Plan{Database: db, Statements: []string{"DROP TABLE " + Dialect{}.QuoteIdent(table)}}
	var rows sql.NullInt64
	if err := c.Row(ctx, `SELECT TABLE_ROWS FROM information_schema.TABLES WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ?`,
		[]any{db, table}, &rows); err == nil && rows.Valid {
		p.Notes = append(p.Notes, "Se elimina con sus ≈ "+plural(rows.Int64, "fila", "filas")+".")
	}
	refs, err := c.Strings(ctx, `SELECT DISTINCT TABLE_NAME FROM information_schema.KEY_COLUMN_USAGE
		WHERE REFERENCED_TABLE_SCHEMA = ? AND REFERENCED_TABLE_NAME = ? AND TABLE_NAME <> ?
		ORDER BY TABLE_NAME`, db, table, table)
	if err == nil && len(refs) > 0 {
		p.Notes = append(p.Notes, "Otras tablas apuntan a esta ("+strings.Join(refs, ", ")+
			"): el servidor no la deja eliminar mientras existan esas relaciones.")
	}
	return p, nil
}

func plural(n int64, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.FormatInt(n, 10) + " " + many
}

// ApplyPlan corre las sentencias una por una.
func (c *Conn) ApplyPlan(ctx context.Context, plan *driver.Plan) error {
	for _, s := range plan.Statements {
		if _, err := c.Exec(ctx, driver.Statement{Database: plan.Database, SQL: s}); err != nil {
			return fmt.Errorf("%w\n  en: %s", err, firstLine(s))
		}
	}
	return nil
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i] + " …"
	}
	return s
}

// fkIndexes revisa que cada relación que sigue conserve un índice que
// empiece con sus columnas: el servidor no deja quitarlo (MySQL) o se lleva
// la relación con él (MariaDB). Una relación nueva crea el suyo sola.
func fkIndexes(def *driver.TableDef, diff *driver.TableDiff) error {
	added := map[string]bool{}
	for _, fk := range diff.AddedFKs {
		added[fk.Orig+"\x00"+fk.Name] = true
	}
	covers := func(cols []string, fk []string) bool {
		if len(cols) < len(fk) {
			return false
		}
		for i := range fk {
			if !strings.EqualFold(cols[i], fk[i]) {
				return false
			}
		}
		return true
	}
	for _, fk := range def.ForeignKeys {
		if added[fk.Orig+"\x00"+fk.Name] {
			continue
		}
		ok := covers(def.PrimaryKey, fk.Columns)
		for _, ix := range def.Indexes {
			cols := make([]string, len(ix.Columns))
			for i, p := range ix.Columns {
				cols[i] = p.Column
			}
			ok = ok || covers(cols, fk.Columns)
		}
		if ok {
			continue
		}
		for _, ix := range diff.DroppedIndexes {
			for _, p := range ix.Columns {
				if strings.EqualFold(p.Column, fk.Columns[0]) {
					return fmt.Errorf("%w: el índice %q lo usa la relación %q; quita la relación primero o deja el índice",
						driver.ErrInvalidDef, ix.Name, fk.Name)
				}
			}
		}
	}
	return nil
}
