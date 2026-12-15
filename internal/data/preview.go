// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package data

import (
	"context"
	"errors"
	"strings"

	"github.com/Abdiel130/sqlark/internal/data/sqltext"
	"github.com/Abdiel130/sqlark/internal/driver"
)

// Vista previa: antes de escribir, ver qué filas cambiarían sin tocar nada.
// Cada escritura se traduce a una lectura con las mismas tablas y el mismo
// WHERE, ORDER BY y LIMIT, así las filas que se ven son las que la sentencia
// tocaría:
//
//	UPDATE t SET a = a + 1 WHERE b > 3
//	→ SELECT <llave>, a, (a + 1) FROM t WHERE b > 3     (antes y después)
//	DELETE FROM t WHERE b > 3
//	→ SELECT * FROM t WHERE b > 3                        (lo que se borra)
//	INSERT INTO t (…) SELECT … → las filas del SELECT    (lo que se inserta)
//
// Nada de esto corre la escritura, ni siquiera en una transacción que luego
// se deshaga: los disparadores, las tablas sin transacciones y los bloqueos
// harían de la prueba una escritura real.

// Action es lo que hace la sentencia.
type Action int

// Acciones.
const (
	ActionUpdate Action = iota
	ActionDelete
	ActionInsert
	ActionTruncate
	ActionDrop
	ActionOther
)

// Role es el papel de una columna de la vista previa.
type Role int

// Papeles.
const (
	RoleValue  Role = iota // un valor de la fila
	RoleKey                // la llave que identifica la fila
	RoleBefore             // el valor actual de una columna que cambia
	RoleAfter              // el valor que tendría después
	RoleMark               // si la fila cambia (vista de la tabla completa)
)

// PreviewColumn es una columna de la vista previa.
type PreviewColumn struct {
	Name   string
	Role   Role
	Family driver.Family
}

// TableCount son las filas de una tabla que se vacía o se elimina (-1: no se
// pudieron contar).
type TableCount struct {
	Table string
	Rows  int64
}

// Preview es lo que haría una sentencia.
type Preview struct {
	Stmt   Statement
	Action Action
	// Table es la tabla principal que cambia (sin comillas).
	Table string
	// Count son las filas que tocaría (-1: no se sabe).
	Count int64
	// Approx: el conteo puede pasarse (uniones que repiten filas).
	Approx bool
	// Whole: no tiene WHERE ni LIMIT, toca toda la tabla.
	Whole bool
	// Danger pide una confirmación más fuerte: toda una tabla, eliminar o
	// vaciar tablas, o una sentencia que no se pudo previsualizar.
	Danger  bool
	Notes   []string
	Columns []PreviewColumn
	// Cursor trae las filas afectadas, por partes (nil si no aplica).
	Cursor *Cursor
	// Rows son filas que se conocen sin consultar (los VALUES de un INSERT).
	Rows   [][]driver.Value
	Tables []TableCount
	// Err: no se pudo previsualizar. La sentencia igual se puede ejecutar.
	Err error
	// wide guarda lo necesario para las vistas completas (nil: no hay).
	wide *widePlan
}

// Close libera las filas de la vista previa.
func (p *Preview) Close() {
	if p != nil && p.Cursor != nil {
		_ = p.Cursor.Close()
	}
}

// maxStaticRows es cuántas filas de un VALUES se guardan para mostrar.
const maxStaticRows = 2000

// Preview calcula qué haría la sentencia. El cursor de filas queda abierto:
// ctx debe vivir hasta cerrarlo.
func (db *DB) Preview(ctx context.Context, st Statement) *Preview {
	p := &Preview{Stmt: st, Count: -1, Action: ActionOther}
	if !st.Writes() {
		p.Notes = append(p.Notes, "Esta sentencia no cambia datos.")
		return p
	}
	ts := sqltext.Parse(st.Text, db.syn)
	main := mainVerb(ts)
	pl := &planner{db: db, ts: ts, p: p, main: main}
	if main >= 0 {
		pl.depth = ts.List[main].Depth
		pl.prefix = ts.Src[:ts.List[main].Start]
	}
	var err error
	switch st.Verb {
	case "UPDATE":
		err = pl.update(ctx)
	case "DELETE":
		err = pl.delete(ctx)
	case "INSERT", "REPLACE":
		err = pl.insert(ctx)
	case "TRUNCATE":
		err = pl.truncate(ctx)
	case "DROP":
		err = pl.drop(ctx)
	default:
		p.Danger = st.Kind == KindSchema
		p.Notes = append(p.Notes, "No se puede previsualizar: revisa la sentencia antes de ejecutarla.")
	}
	if err != nil {
		p.Close()
		p.Cursor, p.Err, p.Danger = nil, err, true
	}
	return p
}

// planner traduce una escritura a sus lecturas.
type planner struct {
	db     *DB
	ts     sqltext.Tokens
	p      *Preview
	main   int
	depth  int
	prefix string // WITH … antes de la palabra principal
}

func (pl *planner) find(from int, words ...string) int { return pl.ts.Find(from, pl.depth, words...) }

// skip salta modificadores (LOW_PRIORITY, IGNORE, OR REPLACE…).
func (pl *planner) skip(i int, words ...string) int {
	for {
		switch {
		case pl.ts.Is(i, "OR") && i+1 < pl.ts.Len():
			i += 2
		case slicesContains(words, pl.ts.Upper(i)):
			i++
		default:
			return i
		}
	}
}

func slicesContains(list []string, s string) bool {
	for _, w := range list {
		if w == s && s != "" {
			return true
		}
	}
	return false
}

// next es la primera de las posiciones mayores que from (o el final).
func (pl *planner) next(from int, marks ...int) int {
	end := pl.ts.Len()
	for _, m := range marks {
		if m > from && m < end {
			end = m
		}
	}
	return end
}

// clauses ubica las cláusulas que siguen a from.
type clauses struct{ from, where, order, limit, returning int }

func (pl *planner) clauses(from int) clauses {
	return clauses{
		from:      pl.find(from, "FROM"),
		where:     pl.find(from, "WHERE"),
		order:     pl.find(from, "ORDER BY"),
		limit:     pl.find(from, "LIMIT"),
		returning: pl.find(from, "RETURNING"),
	}
}

func (c clauses) marks() []int { return []int{c.from, c.where, c.order, c.limit, c.returning} }

// text es el texto de la cláusula que empieza en at (saltando skip piezas)
// hasta la siguiente.
func (pl *planner) text(c clauses, at, skip int) string {
	if at < 0 {
		return ""
	}
	return pl.ts.Span(at+skip, pl.next(at, c.marks()...))
}

// tail arma WHERE, ORDER BY y LIMIT tal como venían.
func tail(where, order, limit string, withOrder bool) string {
	var b strings.Builder
	if where != "" {
		b.WriteString(" WHERE " + where + "\n")
	}
	if order != "" && withOrder {
		b.WriteString(" ORDER BY " + order + "\n")
	}
	if limit != "" {
		b.WriteString(" LIMIT " + limit + "\n")
	}
	return b.String()
}

// count cuenta las filas de «FROM …» con su tail. Con LIMIT se cuenta sobre
// una subconsulta para respetarlo.
func (pl *planner) count(ctx context.Context, from, where, order, limit string) error {
	var q string
	if limit != "" {
		q = pl.prefix + "SELECT COUNT(*) FROM (SELECT 1 FROM " + from + tail(where, order, limit, true) + ") AS sqlark_p"
	} else {
		q = pl.prefix + "SELECT COUNT(*) FROM " + from + tail(where, "", "", false)
	}
	n, err := pl.db.scalar(ctx, pl.db.stmt(q))
	if err != nil {
		return err
	}
	pl.p.Count = n
	return nil
}

// open abre el cursor con las filas.
func (pl *planner) open(ctx context.Context, sel string) error {
	rows, err := pl.db.q.Query(ctx, pl.db.stmt(sel))
	if err != nil {
		return err
	}
	pl.p.Cursor = newCursor(rows)
	return nil
}

// tableRef es una tabla tal como se nombra en la sentencia.
type tableRef struct {
	name  string // nombre sin comillas (la última parte)
	qual  string // el nombre tal como se escribió, sin alias
	ref   string // cómo nombrarla en la consulta: el alias o el nombre escrito
	multi bool   // hay más de una tabla (JOIN o comas)
}

var refStop = map[string]bool{
	"JOIN": true, "INNER": true, "LEFT": true, "RIGHT": true, "CROSS": true, "NATURAL": true, "FULL": true,
	"STRAIGHT_JOIN": true, "ON": true, "USING": true, "WHERE": true, "SET": true, "PARTITION": true,
	"FORCE": true, "USE": true, "IGNORE": true, "INDEXED": true, "NOT": true, "VALUES": true, "VALUE": true,
	"SELECT": true, "DEFAULT": true, "ORDER": true, "LIMIT": true, "RETURNING": true, "OUTER": true,
}

func (pl *planner) ref(from, to int) tableRef {
	ts := pl.ts
	var r tableRef
	i := from
	start := i
	for i < to && (ts.List[i].Kind == sqltext.Word || ts.List[i].Kind == sqltext.QuotedIdent) {
		r.name = unquote(ts.Text(i))
		i++
		if i < to && ts.Text(i) == "." {
			i++
			continue
		}
		break
	}
	r.ref = ts.Span(start, i)
	r.qual = r.ref
	if ts.Is(i, "AS") {
		i++
	}
	if i < to && (ts.List[i].Kind == sqltext.QuotedIdent || ts.List[i].Kind == sqltext.Word && !refStop[ts.Upper(i)]) {
		r.ref = ts.Text(i)
	}
	for j := from; j < to; j++ {
		if ts.List[j].Depth == pl.depth && (ts.Text(j) == "," || ts.Upper(j) == "JOIN") {
			r.multi = true
		}
	}
	return r
}

// unquote quita las comillas de un identificador.
func unquote(s string) string {
	if len(s) >= 2 {
		switch q := s[0]; q {
		case '`', '"':
			return strings.ReplaceAll(s[1:len(s)-1], string(q)+string(q), string(q))
		case '[':
			return s[1 : len(s)-1]
		}
	}
	return s
}

// lastPart es el nombre de columna sin calificar: t.col → col.
func lastPart(s string) string {
	ts := sqltext.Parse(s, driver.Syntax{Backtick: true, Brackets: true})
	if ts.Len() == 0 {
		return s
	}
	return unquote(ts.Text(ts.Len() - 1))
}

func (pl *planner) schema(ctx context.Context, table string) *driver.TableSchema {
	if pl.db.desc == nil || table == "" {
		return nil
	}
	s, err := pl.db.Describe(ctx, table)
	if err != nil {
		return nil
	}
	return s
}

func familyOf(s *driver.TableSchema, col string) driver.Family {
	if s == nil {
		return driver.FamilyText
	}
	for _, c := range s.Columns {
		if strings.EqualFold(c.Name, col) {
			return c.Family
		}
	}
	return driver.FamilyText
}

// --- UPDATE ------------------------------------------------------------------

type assign struct {
	lhs, expr string
	col       string // nombre de la columna sin calificar
}

func (pl *planner) update(ctx context.Context) error {
	ts, p := pl.ts, pl.p
	p.Action = ActionUpdate
	i := pl.skip(pl.main+1, "LOW_PRIORITY", "IGNORE", "ONLY")
	set := pl.find(i, "SET")
	if set < 0 {
		return errors.New("no encontré la cláusula SET")
	}
	targets := ts.Span(i, set)
	r := pl.ref(i, set)
	p.Table = r.name
	c := pl.clauses(set + 1)
	setEnd := pl.next(set, c.marks()...)
	fromList := pl.text(c, c.from, 1)
	where, order, limit := pl.text(c, c.where, 1), pl.text(c, c.order, 2), pl.text(c, c.limit, 1)

	var sets []assign
	rowValue := false
	for _, part := range ts.SplitAt(set+1, setEnd, ",") {
		eq := -1
		for k := part[0]; k < part[1]; k++ {
			if ts.List[k].Depth == pl.depth && ts.Text(k) == "=" {
				eq = k
				break
			}
		}
		if eq < 0 {
			return errors.New("no entendí una asignación de SET")
		}
		a := assign{lhs: ts.Span(part[0], eq), expr: ts.Span(eq+1, part[1])}
		if strings.HasPrefix(a.lhs, "(") {
			rowValue = true
		}
		a.col = lastPart(a.lhs)
		sets = append(sets, a)
	}
	multi := r.multi || fromList != ""
	from := targets
	if fromList != "" {
		from += ", " + fromList
	}
	s := pl.schema(ctx, r.name)

	var cols []string
	exprs := make([]string, len(sets))
	if rowValue {
		cols = []string{r.ref + ".*"}
		p.Notes = append(p.Notes, "Asigna varias columnas a la vez: se muestran las filas que cambian, sin el después.")
	} else {
		if s != nil {
			for _, k := range s.PrimaryKey() {
				kc := s.Columns[k]
				cols = append(cols, r.ref+"."+pl.db.d.QuoteIdent(kc.Name))
				p.Columns = append(p.Columns, PreviewColumn{Name: kc.Name, Role: RoleKey, Family: kc.Family})
			}
		}
		for j, a := range sets {
			lhs := a.lhs
			if multi && !strings.Contains(lhs, ".") {
				lhs = r.ref + "." + lhs
			}
			expr := a.expr
			if pl.db.syn.SequentialSet {
				// MySQL asigna de izquierda a derecha: una expresión que usa
				// una columna ya asignada ve su valor nuevo.
				for k := range j {
					expr = substitute(expr, sets[k].col, r.ref, "("+exprs[k]+")", pl.db.syn)
				}
			}
			exprs[j] = expr
			fam := familyOf(s, a.col)
			cols = append(cols, lhs, "("+expr+")")
			p.Columns = append(p.Columns,
				PreviewColumn{Name: a.col, Role: RoleBefore, Family: fam},
				PreviewColumn{Name: a.col, Role: RoleAfter, Family: fam})
		}
	}
	p.Approx = multi
	pl.whole(where, limit, "cambia")
	if err := pl.count(ctx, from, where, order, limit); err != nil {
		return err
	}
	sel := pl.prefix + "SELECT " + strings.Join(cols, ", ") + " FROM " + from + tail(where, order, limit, true)
	if err := pl.open(ctx, sel); err != nil {
		return err
	}
	if rowValue {
		pl.valueColumns()
	}
	w := &widePlan{
		prefix: pl.prefix, from: from, tail: tail(where, order, limit, true),
		ref: r.ref, qual: r.qual, schema: s, rowValue: rowValue,
	}
	if !rowValue {
		for j, a := range sets {
			w.sets = append(w.sets, assign{lhs: a.lhs, col: a.col, expr: exprs[j]})
		}
	}
	p.wide = w
	return nil
}

// whole marca la sentencia que toca toda la tabla.
func (pl *planner) whole(where, limit, verb string) {
	if where == "" && limit == "" {
		pl.p.Whole, pl.p.Danger = true, true
		pl.p.Notes = append(pl.p.Notes, "No tiene WHERE: "+verb+" todas las filas de "+pl.p.Table+".")
	}
}

// valueColumns toma las columnas del cursor como valores.
func (pl *planner) valueColumns() {
	if pl.p.Cursor == nil {
		return
	}
	pl.p.Columns = pl.p.Columns[:0]
	for _, c := range pl.p.Cursor.Columns {
		pl.p.Columns = append(pl.p.Columns, PreviewColumn{Name: c.Name, Role: RoleValue, Family: c.Family})
	}
}

// substitute reemplaza en expr las menciones a la columna col (sola o como
// ref.col) por repl.
func substitute(expr, col, ref, repl string, syn driver.Syntax) string {
	toks := sqltext.Scan(expr, syn)
	var b strings.Builder
	last := 0
	for i, t := range toks {
		if t.Kind != sqltext.Word && t.Kind != sqltext.QuotedIdent {
			continue
		}
		if !strings.EqualFold(unquote(expr[t.Start:t.End]), col) {
			continue
		}
		start := t.Start
		// ¿Va calificada? ref.col se reemplaza completa; otra.col, no.
		if p := prevSig(toks, i); p >= 0 && expr[toks[p].Start:toks[p].End] == "." {
			q := prevSig(toks, p)
			if q < 0 || !strings.EqualFold(unquote(expr[toks[q].Start:toks[q].End]), unquote(ref)) {
				continue
			}
			start = toks[q].Start
		} else if n := nextSig(toks, i); n >= 0 && expr[toks[n].Start:toks[n].End] == "(" {
			continue // es una función con el mismo nombre
		}
		b.WriteString(expr[last:start])
		b.WriteString(repl)
		last = t.End
	}
	b.WriteString(expr[last:])
	return b.String()
}

func prevSig(toks []sqltext.Token, i int) int {
	for j := i - 1; j >= 0; j-- {
		if toks[j].Significant() {
			return j
		}
	}
	return -1
}

func nextSig(toks []sqltext.Token, i int) int {
	for j := i + 1; j < len(toks); j++ {
		if toks[j].Significant() {
			return j
		}
	}
	return -1
}

// --- DELETE ------------------------------------------------------------------

func (pl *planner) delete(ctx context.Context) error {
	ts, p := pl.ts, pl.p
	p.Action = ActionDelete
	i := pl.skip(pl.main+1, "LOW_PRIORITY", "QUICK", "IGNORE")
	var source string
	var srcFrom, srcTo int
	var targets []string
	if ts.Is(i, "FROM") {
		i++
		using := pl.find(i, "USING")
		c := pl.clauses(i)
		c.from = -1
		end := pl.next(i, c.marks()...)
		if using >= 0 && using < end {
			for _, part := range ts.SplitAt(i, using, ",") {
				targets = append(targets, ts.Span(part[0], part[1]))
			}
			srcFrom, srcTo = using+1, pl.next(using, c.marks()...)
		} else {
			srcFrom, srcTo = i, end
		}
	} else {
		from := pl.find(i, "FROM")
		if from < 0 {
			return errors.New("no encontré la cláusula FROM")
		}
		for _, part := range ts.SplitAt(i, from, ",") {
			targets = append(targets, ts.Span(part[0], part[1]))
		}
		c := pl.clauses(from + 1)
		c.from = -1
		srcFrom, srcTo = from+1, pl.next(from, c.marks()...)
	}
	source = ts.Span(srcFrom, srcTo)
	c := pl.clauses(srcTo)
	c.from = -1
	where, order, limit := pl.text(c, c.where, 1), pl.text(c, c.order, 2), pl.text(c, c.limit, 1)

	cols := "*"
	r := pl.ref(srcFrom, srcTo)
	p.Table = r.name
	if len(targets) > 0 {
		first := strings.TrimSuffix(strings.TrimSpace(targets[0]), ".*")
		cols = first + ".*"
		p.Table = lastPart(first)
		if len(targets) > 1 {
			p.Notes = append(p.Notes, "También borra de: "+strings.Join(targets[1:], ", ")+". Se muestran las filas de "+p.Table+".")
		}
	}
	p.Approx = r.multi
	pl.whole(where, limit, "borra")
	if err := pl.count(ctx, source, where, order, limit); err != nil {
		return err
	}
	if err := pl.open(ctx, pl.prefix+"SELECT "+cols+" FROM "+source+tail(where, order, limit, true)); err != nil {
		return err
	}
	pl.valueColumns()
	// La tabla completa necesita saber cómo se llama de verdad la tabla de
	// la que se borra: con un alias como destino, solo si es la primera.
	w := &widePlan{prefix: pl.prefix, from: source, tail: tail(where, order, limit, true), ref: r.ref, del: true}
	if len(targets) == 0 || strings.TrimSuffix(strings.TrimSpace(targets[0]), ".*") == r.ref {
		w.qual = r.qual
		w.schema = pl.schema(ctx, r.name)
	}
	p.wide = w
	return nil
}

// --- INSERT ------------------------------------------------------------------

var insertStop = map[string]bool{"VALUES": true, "VALUE": true, "SELECT": true, "SET": true, "DEFAULT": true, "WITH": true, "TABLE": true}

func (pl *planner) insert(ctx context.Context) error {
	ts, p := pl.ts, pl.p
	p.Action = ActionInsert
	i := pl.skip(pl.main+1, "LOW_PRIORITY", "DELAYED", "HIGH_PRIORITY", "IGNORE")
	if ts.Is(i, "INTO") {
		i++
	}
	j := i
	for j < ts.Len() && (ts.Text(j) != "(" || ts.List[j].Depth != pl.depth) && !insertStop[ts.Upper(j)] {
		j++
	}
	r := pl.ref(i, j)
	p.Table = r.name
	var names []string
	if ts.Text(j) == "(" && !ts.Is(j+1, "SELECT") && !ts.Is(j+1, "WITH") {
		k := j + 1
		for k < ts.Len() && (ts.Text(k) != ")" || ts.List[k].Depth != pl.depth) {
			k++
		}
		for _, part := range ts.SplitAt(j+1, k, ",") {
			names = append(names, unquote(ts.Span(part[0], part[1])))
		}
		j = k + 1
	}
	if pl.find(j, "ON DUPLICATE", "ON CONFLICT") >= 0 {
		p.Notes = append(p.Notes, "Si alguna fila ya existe, se actualiza en lugar de insertarse.")
	}
	if pl.ts.Upper(pl.main) == "REPLACE" || ts.Is(pl.main+1, "OR") && ts.Is(pl.main+2, "REPLACE") {
		p.Notes = append(p.Notes, "REPLACE borra la fila que tenga la misma llave antes de insertar.")
	}
	s := pl.schema(ctx, r.name)
	if names == nil && s != nil {
		for _, c := range s.Columns {
			names = append(names, c.Name)
		}
	}
	setColumns := func(n int) {
		for k := range n {
			name := "columna " + itoa(k+1)
			if k < len(names) {
				name = names[k]
			}
			p.Columns = append(p.Columns, PreviewColumn{Name: name, Role: RoleValue, Family: familyOf(s, name)})
		}
	}
	switch u := ts.Upper(j); {
	case u == "VALUES" || u == "VALUE":
		end := pl.next(j, pl.find(j, "ON DUPLICATE", "ON CONFLICT", "RETURNING", "AS"))
		tuples := ts.SplitAt(j+1, end, ",")
		p.Count = int64(len(tuples))
		width := 0
		for _, tp := range tuples {
			if len(p.Rows) >= maxStaticRows {
				break
			}
			a, b := tp[0], tp[1]
			if ts.Is(a, "ROW") {
				a++
			}
			if ts.Text(a) != "(" || ts.Text(b-1) != ")" {
				continue
			}
			var row []driver.Value
			for _, v := range ts.SplitAt(a+1, b-1, ",") {
				row = append(row, literalValue(ts.Span(v[0], v[1])))
			}
			width = max(width, len(row))
			p.Rows = append(p.Rows, row)
		}
		setColumns(width)
	case u == "SET":
		p.Count = 1
		var row []driver.Value
		names = nil
		end := pl.next(j, pl.find(j, "ON DUPLICATE", "RETURNING"))
		for _, part := range ts.SplitAt(j+1, end, ",") {
			for k := part[0]; k < part[1]; k++ {
				if ts.Text(k) == "=" {
					names = append(names, unquote(ts.Span(part[0], k)))
					row = append(row, literalValue(ts.Span(k+1, part[1])))
					break
				}
			}
		}
		p.Rows = [][]driver.Value{row}
		setColumns(len(row))
	case u == "DEFAULT":
		p.Count = 1
		p.Notes = append(p.Notes, "Inserta una fila con los valores por omisión.")
	case u == "SELECT" || u == "WITH" || u == "TABLE" || ts.Text(j) == "(":
		end := pl.next(j, pl.find(j, "ON DUPLICATE", "ON CONFLICT", "RETURNING"))
		sel := ts.Span(j, end)
		n, err := pl.db.scalar(ctx, pl.db.stmt(pl.prefix+"SELECT COUNT(*) FROM ("+sel+") AS sqlark_p"))
		if err != nil {
			return err
		}
		p.Count = n
		if err := pl.open(ctx, pl.prefix+sel); err != nil {
			return err
		}
		if pl.p.Cursor != nil {
			setColumns(len(pl.p.Cursor.Columns))
		}
	default:
		return errors.New("no entendí qué se inserta")
	}
	return nil
}

// literalValue muestra una expresión de VALUES: el texto sin comillas si es
// un texto simple, NULL como NULL y lo demás tal cual.
func literalValue(expr string) driver.Value {
	e := strings.TrimSpace(expr)
	switch {
	case strings.EqualFold(e, "NULL"):
		return driver.Value{Null: true}
	case len(e) >= 2 && e[0] == '\'' && e[len(e)-1] == '\'' && !strings.Contains(e[1:len(e)-1], "'"):
		return driver.Value{S: e[1 : len(e)-1]}
	case len(e) >= 2 && e[0] == '\'' && e[len(e)-1] == '\'':
		return driver.Value{S: strings.ReplaceAll(e[1:len(e)-1], "''", "'")}
	}
	return driver.Value{S: e}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

// --- TRUNCATE y DROP ---------------------------------------------------------

func (pl *planner) truncate(ctx context.Context) error {
	p := pl.p
	p.Action, p.Danger, p.Whole = ActionTruncate, true, true
	i := pl.main + 1
	if pl.ts.Is(i, "TABLE") {
		i++
	}
	r := pl.ref(i, pl.ts.Len())
	p.Table = r.name
	p.Tables = []TableCount{pl.tableCount(ctx, r.ref, r.name)}
	p.Count = p.Tables[0].Rows
	p.Notes = append(p.Notes, "Vacía la tabla completa; no se puede deshacer.")
	return nil
}

func (pl *planner) drop(ctx context.Context) error {
	ts, p := pl.ts, pl.p
	p.Action, p.Danger = ActionDrop, true
	i := pl.main + 1
	if ts.Is(i, "TEMPORARY") {
		i++
	}
	if !ts.Is(i, "TABLE") {
		what := strings.ToLower(ts.Text(i))
		p.Action = ActionOther
		p.Notes = append(p.Notes, "Elimina "+what+" "+ts.Span(i+1, ts.Len())+"; no se puede deshacer.")
		return nil
	}
	i++
	if ts.Is(i, "IF") && ts.Is(i+1, "EXISTS") {
		i += 2
	}
	end := ts.Len()
	if k := pl.find(i, "CASCADE", "RESTRICT"); k >= 0 {
		end = k
	}
	var total int64
	for _, part := range ts.SplitAt(i, end, ",") {
		r := pl.ref(part[0], part[1])
		tc := pl.tableCount(ctx, r.ref, r.name)
		p.Tables = append(p.Tables, tc)
		if tc.Rows > 0 {
			total += tc.Rows
		}
	}
	if len(p.Tables) > 0 {
		p.Table = p.Tables[0].Table
	}
	p.Count = total
	p.Notes = append(p.Notes, "Elimina la tabla con sus datos; no se puede deshacer.")
	return nil
}

// tableCount cuenta las filas de una tabla (-1 si no se puede: no existe,
// sin permiso…).
func (pl *planner) tableCount(ctx context.Context, ref, name string) TableCount {
	n, err := pl.db.scalar(ctx, pl.db.stmt("SELECT COUNT(*) FROM "+ref))
	if err != nil {
		n = -1
	}
	return TableCount{Table: name, Rows: n}
}
