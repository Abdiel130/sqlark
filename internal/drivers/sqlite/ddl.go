// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Abdiel130/sqlark/internal/driver"
)

// Estructura de tablas (CapDDL). SQLite tiene una sola base por archivo, así
// que no declara CapDatabaseDDL.
//
// ALTER TABLE de SQLite solo cambia nombres, agrega columnas al final y quita
// columnas sueltas. Para lo demás (tipo, nulo, llave, relaciones, orden) la
// tabla se reconstruye como indica la documentación de SQLite: se crea la
// tabla nueva, se copian las filas, se borra la anterior y la nueva toma su
// nombre, todo en una transacción con las relaciones apagadas, y al final se
// revisa que los datos las sigan cumpliendo.

var _ driver.TableEditor = (*Conn)(nil)

// rebuildPrefix nombra la tabla temporal de una reconstrucción.
const rebuildPrefix = "sqlark_nueva_"

// TableDef lee la definición de una tabla de la base principal.
func (c *Conn) TableDef(ctx context.Context, _, table string) (*driver.TableDef, error) {
	var typ string
	var src sql.NullString
	err := c.Row(ctx, `SELECT type, sql FROM sqlite_schema WHERE name = ? AND type IN ('table','view')`,
		[]any{table}, &typ, &src)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, driver.Errorf(driver.ErrNoTable, "«%s»", table)
	}
	if err != nil {
		return nil, err
	}
	if typ == "view" {
		return nil, fmt.Errorf("%w: «%s» es una vista; sqlark todavía no edita vistas", driver.ErrInvalidDef, table)
	}
	text := parseCreateTable(src.String)
	def := &driver.TableDef{Orig: table, Name: table, Extra: text.extra}
	var pk []struct {
		pos  int
		name string
	}
	err = c.Each(ctx, `SELECT name, type, "notnull", dflt_value, pk, hidden FROM pragma_table_xinfo(?) ORDER BY cid`,
		[]any{table}, func(r *sql.Rows) error {
			var name, typ string
			var notNull, pkPos, hidden int
			var dflt sql.NullString
			if err := r.Scan(&name, &typ, &notNull, &dflt, &pkPos, &hidden); err != nil {
				return err
			}
			if hidden == 1 {
				return nil
			}
			ex := text.cols[strings.ToLower(name)]
			col := driver.ColumnDef{
				Orig: name, Name: name, Type: typ, Nullable: notNull == 0,
				Default: dflt.String, AutoIncrement: ex.autoIncrement, Collation: ex.collation,
			}
			if hidden == 2 || hidden == 3 {
				col.Generated, col.Stored = ex.generated, hidden == 3
				if col.Generated == "" {
					col.Generated = "NULL" // no se pudo leer: el plan lo avisará
				}
			}
			if pkPos > 0 {
				pk = append(pk, struct {
					pos  int
					name string
				}{pkPos, name})
			}
			def.Columns = append(def.Columns, col)
			return nil
		})
	if err != nil {
		return nil, err
	}
	slices.SortFunc(pk, func(a, b struct {
		pos  int
		name string
	}) int {
		return a.pos - b.pos
	})
	for _, p := range pk {
		def.PrimaryKey = append(def.PrimaryKey, p.name)
	}
	for _, ch := range text.checks {
		def.Checks = append(def.Checks, driver.CheckDef{Name: ch.name, Expr: ch.expr})
	}
	if def.Indexes, err = c.indexDefs(ctx, table); err != nil {
		return nil, err
	}
	if def.ForeignKeys, err = c.fkDefs(ctx, table, text.fkNames); err != nil {
		return nil, err
	}
	return def, nil
}

func (c *Conn) indexDefs(ctx context.Context, table string) ([]driver.IndexDef, error) {
	type ixRow struct {
		name, origin string
		unique       bool
		partial      bool
	}
	var list []ixRow
	err := c.Each(ctx, `SELECT name, "unique", origin, partial FROM pragma_index_list(?) ORDER BY seq DESC`,
		[]any{table}, func(r *sql.Rows) error {
			var x ixRow
			var u, p int
			if err := r.Scan(&x.name, &u, &x.origin, &p); err != nil {
				return err
			}
			x.unique, x.partial = u == 1, p == 1
			list = append(list, x)
			return nil
		})
	if err != nil {
		return nil, err
	}
	out := []driver.IndexDef{}
	for _, x := range list {
		if x.origin == "pk" {
			continue
		}
		ix := driver.IndexDef{Orig: x.name, Name: x.name, Unique: x.unique}
		expr := false
		err := c.Each(ctx, `SELECT name FROM pragma_index_info(?) ORDER BY seqno`, []any{x.name}, func(r *sql.Rows) error {
			var col sql.NullString
			if err := r.Scan(&col); err != nil {
				return err
			}
			if !col.Valid {
				expr = true
			}
			ix.Columns = append(ix.Columns, driver.IndexPart{Column: col.String})
			return nil
		})
		if err != nil {
			return nil, err
		}
		if expr || x.partial {
			var raw sql.NullString
			if err := c.Row(ctx, `SELECT sql FROM sqlite_schema WHERE type = 'index' AND name = ?`, []any{x.name}, &raw); err != nil {
				return nil, err
			}
			ix.Raw = raw.String
		}
		out = append(out, ix)
	}
	return out, nil
}

func (c *Conn) fkDefs(ctx context.Context, table string, names map[string]string) ([]driver.ForeignKeyDef, error) {
	out := []driver.ForeignKeyDef{}
	err := c.Each(ctx, `SELECT id, "table", "from", "to", on_update, on_delete
		FROM pragma_foreign_key_list(?) ORDER BY id, seq`, []any{table}, func(r *sql.Rows) error {
		var id int
		var ref, from, onUpd, onDel string
		var to sql.NullString
		if err := r.Scan(&id, &ref, &from, &to, &onUpd, &onDel); err != nil {
			return err
		}
		orig := "#" + strconv.Itoa(id)
		if n := len(out); n > 0 && out[n-1].Orig == orig {
			out[n-1].Columns = append(out[n-1].Columns, from)
			out[n-1].RefColumns = append(out[n-1].RefColumns, to.String)
			return nil
		}
		out = append(out, driver.ForeignKeyDef{
			Orig: orig, Columns: []string{from}, RefTable: ref, RefColumns: []string{to.String},
			OnDelete: onDel, OnUpdate: onUpd,
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	for i := range out {
		fk := &out[i]
		fk.Name = names[fkKey(fk.Columns)]
		if slices.Contains(fk.RefColumns, "") {
			// Sin columnas de destino: apunta a la llave primaria.
			pk, err := c.Strings(ctx, `SELECT name FROM pragma_table_info(?) WHERE pk > 0 ORDER BY pk`, fk.RefTable)
			if err == nil && len(pk) == len(fk.Columns) {
				fk.RefColumns = pk
			}
		}
	}
	return out, nil
}

// TableChoices: SQLite acepta cualquier tipo; se sugieren los de siempre.
func (c *Conn) TableChoices(context.Context, string) (*driver.TableChoices, error) {
	return &driver.TableChoices{
		Features: driver.TableFeatures{Collation: true},
		Types: []string{"INTEGER", "TEXT", "REAL", "NUMERIC", "BLOB", "BOOLEAN", "DATE", "DATETIME",
			"VARCHAR(255)", "DECIMAL(10,2)", "JSON"},
		Collations: []driver.Collation{{Name: "BINARY", Default: true}, {Name: "NOCASE"}, {Name: "RTRIM"}},
		Actions:    []string{"NO ACTION", "RESTRICT", "CASCADE", "SET NULL", "SET DEFAULT"},
	}, nil
}

// PlanTable arma el plan para crear, editar o eliminar una tabla.
func (c *Conn) PlanTable(ctx context.Context, _ string, old, def *driver.TableDef) (*driver.Plan, error) {
	switch {
	case old == nil && def == nil:
		return nil, fmt.Errorf("%w: no hay tabla que crear ni que eliminar", driver.ErrInvalidDef)
	case def == nil:
		return c.planDrop(ctx, old.Name)
	}
	if err := validate(old, def); err != nil {
		return nil, err
	}
	if old == nil {
		p := &driver.Plan{Statements: []string{createTable(def, def.Name)}}
		for _, ix := range def.Indexes {
			if !autoIndex(ix.Name) {
				p.Statements = append(p.Statements, createIndex(def.Name, ix))
			}
		}
		return p, nil
	}
	diff := driver.Diff(old, def)
	if diff.Empty() {
		return &driver.Plan{}, nil
	}
	if p, ok := simpleAlter(old, def, diff); ok {
		return p, nil
	}
	return c.rebuild(ctx, old, def, diff)
}

// validate revisa lo común y las reglas propias de SQLite.
func validate(old, def *driver.TableDef) error {
	if err := driver.ValidateTable(def); err != nil {
		return err
	}
	if strings.HasPrefix(strings.ToLower(def.Name), "sqlite_") {
		return fmt.Errorf("%w: los nombres que empiezan con «sqlite_» son de SQLite", driver.ErrInvalidDef)
	}
	keptIx := map[string]bool{}
	if old != nil {
		for _, ix := range old.Indexes {
			keptIx[ix.Name] = true
		}
	}
	for _, ix := range def.Indexes {
		if strings.HasPrefix(strings.ToLower(ix.Name), "sqlite_") && (ix.Orig != ix.Name || !keptIx[ix.Name]) {
			return fmt.Errorf("%w: el índice %q usa un nombre reservado de SQLite", driver.ErrInvalidDef, ix.Name)
		}
		for _, p := range ix.Columns {
			if p.Length > 0 {
				return fmt.Errorf("%w: SQLite no indexa solo el principio de una columna (%s)", driver.ErrInvalidDef, p)
			}
		}
		if ix.Kind != "" {
			return fmt.Errorf("%w: SQLite no tiene índices %s", driver.ErrInvalidDef, ix.Kind)
		}
	}
	for _, col := range def.Columns {
		if !col.AutoIncrement {
			continue
		}
		if len(def.PrimaryKey) != 1 || !strings.EqualFold(def.PrimaryKey[0], col.Name) || !strings.EqualFold(col.Type, "INTEGER") {
			return fmt.Errorf("%w: en SQLite solo una llave primaria INTEGER de una columna es autoincremental (%s)",
				driver.ErrInvalidDef, col.Name)
		}
	}
	for _, col := range def.Columns {
		if col.Generated != "" && slices.ContainsFunc(def.PrimaryKey, func(s string) bool { return strings.EqualFold(s, col.Name) }) {
			return fmt.Errorf("%w: la columna calculada %q no puede ser llave primaria", driver.ErrInvalidDef, col.Name)
		}
		if col.OnUpdate != "" {
			return fmt.Errorf("%w: SQLite no tiene ON UPDATE en columnas (%s)", driver.ErrInvalidDef, col.Name)
		}
	}
	return nil
}

func (c *Conn) planDrop(ctx context.Context, table string) (*driver.Plan, error) {
	d := Dialect{}
	p := &driver.Plan{Statements: []string{"DROP TABLE " + d.QuoteIdent(table)}}
	var n int64
	if err := c.Row(ctx, "SELECT count(*) FROM "+d.QuoteIdent(table), nil, &n); err == nil {
		p.Notes = append(p.Notes, "Se eliminan sus "+plural(n, "fila", "filas")+", sus índices y sus disparadores.")
	}
	refs, err := c.Strings(ctx, `SELECT DISTINCT m.name FROM sqlite_schema m JOIN pragma_foreign_key_list(m.name) f
		WHERE m.type = 'table' AND f."table" = ? COLLATE NOCASE AND m.name <> ? ORDER BY m.name`, table, table)
	if err == nil && len(refs) > 0 {
		p.Notes = append(p.Notes, "Otras tablas apuntan a esta ("+strings.Join(refs, ", ")+
			"): según sus relaciones, sus filas se borran o la eliminación falla.")
	}
	return p, nil
}

func plural(n int64, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.FormatInt(n, 10) + " " + many
}

// autoIndex: índice que SQLite crea solo por un UNIQUE de la tabla.
func autoIndex(name string) bool {
	return strings.HasPrefix(strings.ToLower(name), "sqlite_autoindex_")
}

// simpleAlter arma el plan con ALTER TABLE si SQLite lo permite sin
// reconstruir la tabla.
func simpleAlter(old, def *driver.TableDef, diff *driver.TableDiff) (*driver.Plan, bool) {
	if diff.PrimaryKey || diff.Checks || diff.Extra || len(diff.DroppedFKs)+len(diff.AddedFKs) > 0 || diff.ColumnsAltered() {
		return nil, false
	}
	for _, ix := range append(slices.Clone(diff.DroppedIndexes), diff.AddedIndexes...) {
		if autoIndex(ix.Name) {
			return nil, false
		}
	}
	// Las nuevas van al final y sin restricciones que ALTER no acepta.
	lastKept := -1
	for i, col := range def.Columns {
		if col.Orig != "" {
			lastKept = i
		}
	}
	for i, col := range def.Columns {
		if col.Orig != "" {
			continue
		}
		if i < lastKept || col.AutoIncrement || col.Stored ||
			slices.ContainsFunc(def.PrimaryKey, func(s string) bool { return strings.EqualFold(s, col.Name) }) {
			return nil, false
		}
		if !col.Nullable && (col.Default == "" || strings.EqualFold(col.Default, "NULL")) && col.Generated == "" {
			return nil, false
		}
		if col.Default != "" && !constantDefault(col.Default) {
			return nil, false
		}
	}
	// Las que se quitan no pueden estar en llaves, índices ni restricciones.
	for _, col := range diff.DroppedColumns {
		if usedColumn(old, col.Name) {
			return nil, false
		}
	}
	d := Dialect{}
	q := d.QuoteIdent
	p := &driver.Plan{}
	add := func(s string) { p.Statements = append(p.Statements, s) }
	for _, ix := range diff.DroppedIndexes {
		add("DROP INDEX " + q(ix.Name))
	}
	table := old.Name
	if diff.Renamed {
		add("ALTER TABLE " + q(table) + " RENAME TO " + q(def.Name))
		table = def.Name
	}
	for _, ch := range diff.Changed {
		if ch.Renamed {
			add("ALTER TABLE " + q(table) + " RENAME COLUMN " + q(ch.Old.Name) + " TO " + q(ch.New.Name))
		}
	}
	for _, col := range diff.DroppedColumns {
		add("ALTER TABLE " + q(table) + " DROP COLUMN " + q(col.Name))
	}
	for _, col := range diff.AddedColumns {
		add("ALTER TABLE " + q(table) + " ADD COLUMN " + columnSQL(col, false))
	}
	for _, ix := range diff.AddedIndexes {
		add(createIndex(table, ix))
	}
	if len(diff.DroppedColumns) > 0 {
		p.Notes = append(p.Notes, "Se pierden los datos de "+names(diff.DroppedColumns)+".")
	}
	return p, true
}

func names(cols []driver.ColumnDef) string {
	out := make([]string, len(cols))
	for i, c := range cols {
		out[i] = c.Name
	}
	return strings.Join(out, ", ")
}

// usedColumn indica si la columna está en la llave, un índice, una relación,
// un CHECK o una columna calculada de la tabla.
func usedColumn(t *driver.TableDef, name string) bool {
	eq := func(s string) bool { return strings.EqualFold(s, name) }
	if slices.ContainsFunc(t.PrimaryKey, eq) {
		return true
	}
	for _, ix := range t.Indexes {
		if ix.Raw != "" && strings.Contains(strings.ToLower(ix.Raw), strings.ToLower(name)) {
			return true
		}
		for _, p := range ix.Columns {
			if eq(p.Column) {
				return true
			}
		}
	}
	for _, fk := range t.ForeignKeys {
		if slices.ContainsFunc(fk.Columns, eq) {
			return true
		}
	}
	low := strings.ToLower(name)
	for _, ch := range t.Checks {
		if strings.Contains(strings.ToLower(ch.Expr), low) {
			return true
		}
	}
	for _, c := range t.Columns {
		if c.Generated != "" && strings.Contains(strings.ToLower(c.Generated), low) {
			return true
		}
	}
	return false
}

var constantRE = regexp.MustCompile(`(?i)^(null|true|false|[+-]?\d+(\.\d+)?([eE][+-]?\d+)?|'(?:[^']|'')*'|x'[0-9a-f]*')$`)

// constantDefault: un valor por omisión que ADD COLUMN acepta (no
// CURRENT_TIMESTAMP ni expresiones).
func constantDefault(v string) bool { return constantRE.MatchString(strings.TrimSpace(v)) }

var bareDefaultRE = regexp.MustCompile(`(?i)^(current_time|current_date|current_timestamp)$`)

// defaultSQL escribe el valor por omisión: las expresiones van entre
// paréntesis, como pide SQLite.
func defaultSQL(v string) string {
	v = strings.TrimSpace(v)
	if constantDefault(v) || bareDefaultRE.MatchString(v) || strings.HasPrefix(v, "(") && strings.HasSuffix(v, ")") {
		return v
	}
	return "(" + v + ")"
}

// columnSQL escribe la definición de una columna. inlinePK pone PRIMARY KEY
// AUTOINCREMENT en la columna (SQLite solo lo acepta así).
func columnSQL(col driver.ColumnDef, inlinePK bool) string {
	d := Dialect{}
	var b strings.Builder
	b.WriteString(d.QuoteIdent(col.Name))
	if col.Type != "" {
		b.WriteString(" " + col.Type)
	}
	if inlinePK {
		b.WriteString(" PRIMARY KEY AUTOINCREMENT")
	}
	if !col.Nullable {
		b.WriteString(" NOT NULL")
	}
	if col.Default != "" && col.Generated == "" {
		b.WriteString(" DEFAULT " + defaultSQL(col.Default))
	}
	if col.Collation != "" {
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
	return b.String()
}

func quoteList(names []string) string {
	d := Dialect{}
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = d.QuoteIdent(n)
	}
	return strings.Join(out, ", ")
}

// createTable escribe el CREATE TABLE de def con el nombre name.
func createTable(def *driver.TableDef, name string) string {
	d := Dialect{}
	var lines []string
	inline := ""
	for _, col := range def.Columns {
		if col.AutoIncrement {
			inline = col.Name
		}
	}
	for _, col := range def.Columns {
		lines = append(lines, columnSQL(col, col.Name == inline))
	}
	if len(def.PrimaryKey) > 0 && inline == "" {
		lines = append(lines, "PRIMARY KEY ("+quoteList(def.PrimaryKey)+")")
	}
	for _, ix := range def.Indexes {
		if autoIndex(ix.Name) {
			cols := make([]string, len(ix.Columns))
			for i, p := range ix.Columns {
				cols[i] = p.Column
			}
			lines = append(lines, "UNIQUE ("+quoteList(cols)+")")
		}
	}
	for _, fk := range def.ForeignKeys {
		s := ""
		if fk.Name != "" {
			s = "CONSTRAINT " + d.QuoteIdent(fk.Name) + " "
		}
		s += "FOREIGN KEY (" + quoteList(fk.Columns) + ") REFERENCES " + d.QuoteIdent(fk.RefTable) +
			" (" + quoteList(fk.RefColumns) + ")"
		if fk.OnDelete != "" && !strings.EqualFold(fk.OnDelete, "NO ACTION") {
			s += " ON DELETE " + strings.ToUpper(fk.OnDelete)
		}
		if fk.OnUpdate != "" && !strings.EqualFold(fk.OnUpdate, "NO ACTION") {
			s += " ON UPDATE " + strings.ToUpper(fk.OnUpdate)
		}
		lines = append(lines, s)
	}
	for _, ch := range def.Checks {
		s := ""
		if ch.Name != "" {
			s = "CONSTRAINT " + d.QuoteIdent(ch.Name) + " "
		}
		lines = append(lines, s+"CHECK ("+ch.Expr+")")
	}
	out := "CREATE TABLE " + d.QuoteIdent(name) + " (\n  " + strings.Join(lines, ",\n  ") + "\n)"
	if def.Extra != "" {
		out += " " + def.Extra
	}
	return out
}

// createIndex escribe el CREATE INDEX (o su definición original, si sqlark
// no la edita).
func createIndex(table string, ix driver.IndexDef) string {
	if ix.Raw != "" {
		return ix.Raw
	}
	d := Dialect{}
	cols := make([]string, len(ix.Columns))
	for i, p := range ix.Columns {
		cols[i] = p.Column
	}
	kw := "CREATE INDEX "
	if ix.Unique {
		kw = "CREATE UNIQUE INDEX "
	}
	return kw + d.QuoteIdent(ix.Name) + " ON " + d.QuoteIdent(table) + " (" + quoteList(cols) + ")"
}

// rebuild arma el plan que reconstruye la tabla.
func (c *Conn) rebuild(ctx context.Context, old, def *driver.TableDef, diff *driver.TableDiff) (*driver.Plan, error) {
	d := Dialect{}
	q := d.QuoteIdent
	tmp := rebuildPrefix + old.Name
	p := &driver.Plan{Rebuild: true}
	add := func(s string) { p.Statements = append(p.Statements, s) }
	add("PRAGMA legacy_alter_table = ON")
	add(createTable(def, tmp))
	var to, from []string
	for _, ch := range diff.Changed {
		if ch.New.Generated != "" || ch.Old.Generated != "" {
			continue
		}
		to = append(to, q(ch.New.Name))
		from = append(from, q(ch.Old.Name))
	}
	if len(to) > 0 {
		add("INSERT INTO " + q(tmp) + " (" + strings.Join(to, ", ") + ") SELECT " + strings.Join(from, ", ") + " FROM " + q(old.Name))
	}
	add("DROP TABLE " + q(old.Name))
	add("ALTER TABLE " + q(tmp) + " RENAME TO " + q(old.Name))
	for _, ix := range def.Indexes {
		if !autoIndex(ix.Name) {
			add(createIndex(old.Name, ix))
		}
	}
	triggers, err := c.Strings(ctx, `SELECT sql FROM sqlite_schema WHERE type = 'trigger' AND tbl_name = ? AND sql IS NOT NULL ORDER BY name`, old.Name)
	if err != nil {
		return nil, err
	}
	for _, t := range triggers {
		add(t)
	}
	add("PRAGMA legacy_alter_table = OFF")
	if diff.Renamed {
		add("ALTER TABLE " + q(old.Name) + " RENAME TO " + q(def.Name))
	}
	var n int64
	_ = c.Row(ctx, "SELECT count(*) FROM "+q(old.Name), nil, &n)
	p.Notes = append(p.Notes, "SQLite no puede cambiar esto con ALTER TABLE: la tabla se reconstruye "+
		"(se crea de nuevo y se copian sus "+plural(n, "fila", "filas")+"), todo en una transacción.")
	if len(triggers) > 0 {
		p.Notes = append(p.Notes, "Sus disparadores se vuelven a crear tal como estaban.")
	}
	if len(diff.DroppedColumns) > 0 {
		p.Notes = append(p.Notes, "Se pierden los datos de "+names(diff.DroppedColumns)+".")
	}
	return p, nil
}

// ApplyPlan aplica el plan en una transacción. Una reconstrucción apaga las
// relaciones mientras copia (así borrar la tabla anterior no borra ni
// rechaza filas de otras tablas) y, antes de confirmar, revisa que los datos
// las sigan cumpliendo.
func (c *Conn) ApplyPlan(ctx context.Context, plan *driver.Plan) (err error) {
	if plan.Empty() {
		return nil
	}
	conn, err := c.SQL().Conn(ctx)
	if err != nil {
		return c.Err(err)
	}
	defer conn.Close()
	exec := func(s string) error {
		_, err := conn.ExecContext(ctx, s)
		return err
	}
	if plan.Rebuild {
		if err := exec("PRAGMA foreign_keys = OFF"); err != nil {
			return c.Err(err)
		}
		defer func() {
			// La conexión vuelve al pool: se deja como estaba.
			_, _ = conn.ExecContext(context.Background(), "PRAGMA legacy_alter_table = OFF")
			_, _ = conn.ExecContext(context.Background(), "PRAGMA foreign_keys = ON")
		}()
	}
	if err := exec("BEGIN IMMEDIATE"); err != nil {
		return c.Err(err)
	}
	defer func() {
		if err != nil {
			_, _ = conn.ExecContext(context.Background(), "ROLLBACK")
		}
	}()
	for _, s := range plan.Statements {
		if err := exec(s); err != nil {
			return c.Err(fmt.Errorf("%w\n  en: %s", err, firstLine(s)))
		}
	}
	if plan.Rebuild {
		var bad int
		row := conn.QueryRowContext(ctx, "SELECT count(*) FROM pragma_foreign_key_check")
		if err := row.Scan(&bad); err != nil {
			return c.Err(err)
		}
		if bad > 0 {
			return fmt.Errorf("%w: %s no cumplen las relaciones de la tabla; no se cambió nada",
				driver.ErrInvalidDef, plural(int64(bad), "fila", "filas"))
		}
	}
	if err := exec("COMMIT"); err != nil {
		return c.Err(err)
	}
	return nil
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i] + " …"
	}
	return s
}
