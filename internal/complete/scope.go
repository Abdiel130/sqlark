// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package complete

import (
	"strings"

	"github.com/Abdiel130/sqlark/internal/data/sqltext"
)

// analysis es lo que se entendió de la sentencia del cursor.
type analysis struct {
	r   Request
	src string
	cur int

	// toks son las piezas con sentido de la sentencia, sin la palabra que se
	// completa; n es cuántas van antes del cursor.
	toks []sqltext.Token
	n    int
	// open[i] es la pieza «(» que encierra a la pieza i (-1: ninguna);
	// closeAt[i], para cada «(», dónde se cierra (len(toks) si no se cierra).
	open    []int
	closeAt map[int]int
	// chain son los paréntesis que encierran al cursor (y -1, el nivel de
	// la sentencia).
	chain map[int]bool

	// Lo que se completa: src[from:to], escrito hasta el cursor (prefix).
	from, to int
	prefix   string
	// quote es la comilla que cierra el nombre que se escribe entre comillas
	// (0 si no); closeQuote, que todavía hay que cerrarla.
	quote      byte
	closeQuote bool
	// inString: se escribe dentro de un texto ('…').
	inString bool
	// qual es lo que va antes del punto («u» en «u.nom»); hasQual, que hay.
	qual    string
	hasQual bool

	refs []*ref
	ctes map[string]*ref

	upper   bool
	slot    bool
	items   []Item
	seen    map[string]bool
	missing []string
	asked   map[string]bool
}

// ref es una tabla nombrada en la sentencia (FROM, JOIN, UPDATE, INTO…).
type ref struct {
	name  string // como está en el catálogo o en el WITH ("" si es derivada)
	alias string
	open  int    // paréntesis donde se nombra (-1: nivel de la sentencia)
	pos   int    // pieza del nombre
	verb  string // palabra que la introduce: FROM, JOIN, UPDATE, INTO, TABLE…
	// cols son las columnas que se conocen por el texto (derivadas y WITH).
	cols    []string
	derived bool
	// colsAt es dónde empieza la lista de columnas de una derivada o WITH,
	// para calcularla cuando ya se conocen todas las tablas.
	colsAt int
}

// label es como se nombra la tabla en una columna calificada.
func (f *ref) label(a *analysis) string {
	if f.alias != "" {
		return f.alias
	}
	return a.r.Quote(f.name)
}

func analyze(src string, cur int, r Request) *analysis {
	all := sqltext.Scan(src, r.Syntax)
	a := &analysis{r: r, src: src, cur: cur, from: cur, to: cur, closeAt: map[int]int{},
		chain: map[int]bool{-1: true}, ctes: map[string]*ref{}, seen: map[string]bool{}, asked: map[string]bool{}}

	// La sentencia del cursor: entre los puntos y coma que lo rodean.
	lo, hi := 0, len(all)
	for i, t := range all {
		if t.Kind != sqltext.Semicolon {
			continue
		}
		if t.End <= cur {
			lo = i + 1
		} else if t.Start >= cur {
			hi = i
			break
		}
	}

	// La pieza que se está escribiendo.
	skip := -1
	start := cur
	for i := lo; i < hi; i++ {
		t := all[i]
		if t.Start >= cur || t.End < cur || (t.End == cur && t.Kind == sqltext.Space) {
			continue
		}
		if t.Start == cur {
			continue
		}
		switch t.Kind {
		case sqltext.Comment, sqltext.Number, sqltext.Param:
			return nil
		case sqltext.Word:
			skip, start = i, t.Start
			a.from, a.to = t.Start, t.End
		case sqltext.QuotedIdent, sqltext.String:
			q := src[t.Start]
			closer := q
			if q == '[' {
				closer = ']'
			}
			done := t.End-t.Start > 1 && src[t.End-1] == closer
			if done && cur == t.End {
				continue // el cursor ya salió del nombre o del texto
			}
			skip, start = i, t.Start
			a.from = t.Start + 1
			a.to = t.End
			if done {
				a.to = t.End - 1
			}
			a.closeQuote = !done
			if t.Kind == sqltext.String {
				a.inString = true
				a.quote = '\''
			} else {
				a.quote = closer
			}
		}
	}
	a.prefix = src[a.from:cur]

	// Lo que va antes del punto: «alias.» pegado a lo que se escribe.
	for i := hi - 1; i > lo; i-- {
		t := all[i]
		if i == skip || t.End != start {
			continue
		}
		prev := all[i-1]
		if t.Kind == sqltext.Punct && src[t.Start:t.End] == "." && prev.End == t.Start &&
			(prev.Kind == sqltext.Word || prev.Kind == sqltext.QuotedIdent) {
			a.qual, a.hasQual = unquote(src[prev.Start:prev.End]), true
			start = prev.Start
		}
		break
	}

	for i := lo; i < hi; i++ {
		t := all[i]
		if i == skip || !t.Significant() {
			continue
		}
		if t.End <= start {
			a.n++
		}
		a.toks = append(a.toks, t)
	}

	// Paréntesis.
	a.open = make([]int, len(a.toks))
	var stack []int
	for i := range a.toks {
		top := -1
		if len(stack) > 0 {
			top = stack[len(stack)-1]
		}
		a.open[i] = top
		switch a.text(i) {
		case "(":
			stack = append(stack, i)
			a.closeAt[i] = len(a.toks)
		case ")":
			// El paréntesis que cierra va al nivel del que abre.
			if len(stack) > 0 {
				a.closeAt[top] = i
				a.open[i] = a.open[top]
				stack = stack[:len(stack)-1]
			}
		}
		if i == a.n-1 {
			for _, o := range stack {
				a.chain[o] = true
			}
		}
	}
	if a.n == 0 {
		a.chain = map[int]bool{-1: true}
	}

	a.upper = a.caseStyle()
	a.scope()
	return a
}

// --- Piezas ------------------------------------------------------------------

func (a *analysis) text(i int) string {
	if i < 0 || i >= len(a.toks) {
		return ""
	}
	t := a.toks[i]
	return a.src[t.Start:t.End]
}

// up es la palabra i en mayúsculas ("" si no es una palabra sin comillas).
func (a *analysis) up(i int) string {
	if i < 0 || i >= len(a.toks) || a.toks[i].Kind != sqltext.Word {
		return ""
	}
	return strings.ToUpper(a.text(i))
}

func (a *analysis) is(i int, words ...string) bool {
	u := a.up(i)
	for _, w := range words {
		if u == w {
			return true
		}
	}
	return false
}

func (a *analysis) punct(i int, p string) bool {
	return i >= 0 && i < len(a.toks) && a.toks[i].Kind == sqltext.Punct && a.text(i) == p
}

// isName indica si la pieza i es un nombre (no una palabra clave).
func (a *analysis) isName(i int) bool {
	if i < 0 || i >= len(a.toks) {
		return false
	}
	switch a.toks[i].Kind {
	case sqltext.QuotedIdent:
		return true
	case sqltext.Word:
		return !sqltext.IsKeyword(a.text(i))
	}
	return false
}

func (a *analysis) name(i int) string { return unquote(a.text(i)) }

// unquote quita las comillas de un nombre: `x`, "x" o [x].
func unquote(s string) string {
	if len(s) < 2 {
		return s
	}
	switch s[0] {
	case '`', '"':
		q := s[:1]
		return strings.ReplaceAll(strings.TrimSuffix(s[1:], q), q+q, q)
	case '[':
		return strings.TrimSuffix(s[1:], "]")
	}
	return s
}

// operand indica si la pieza i termina un operando: un nombre, un valor o
// un paréntesis que se cierra.
func (a *analysis) operand(i int) bool {
	if i < 0 || i >= len(a.toks) {
		return false
	}
	switch a.toks[i].Kind {
	case sqltext.QuotedIdent, sqltext.String, sqltext.Number, sqltext.Param:
		return true
	case sqltext.Word:
		return a.isName(i) || a.is(i, "NULL", "TRUE", "FALSE", "END", "CURRENT_TIMESTAMP", "CURRENT_DATE", "CURRENT_TIME")
	case sqltext.Punct:
		t := a.text(i)
		return t == ")" || (t == "*" && (a.is(i-1, "SELECT", "DISTINCT") || a.punct(i-1, ",") || a.punct(i-1, ".") || a.punct(i-1, "(")))
	}
	return false
}

// caseStyle decide si las palabras clave se escriben en mayúsculas: si lo
// escrito lleva mayúsculas, sí; si no, como la primera palabra clave de la
// sentencia y, sin ninguna, como lo escrito (mayúsculas si no hay nada).
func (a *analysis) caseStyle() bool {
	p := strings.TrimFunc(a.prefix, func(r rune) bool { return !isLetter(r) })
	if strings.ToLower(p) != p {
		return true
	}
	for i := range a.toks {
		if a.toks[i].Kind == sqltext.Word && sqltext.IsKeyword(a.text(i)) {
			t := a.text(i)
			return strings.ToLower(t) != t
		}
	}
	return p == ""
}

func isLetter(r rune) bool { return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') }

// --- Tablas a la vista -------------------------------------------------------

// scope lee las tablas que nombra la sentencia y las del WITH.
func (a *analysis) scope() {
	if a.is(0, "WITH") {
		a.parseWith()
	}
	for i := 0; i < len(a.toks); i++ {
		switch u := a.up(i); u {
		case "FROM", "JOIN", "STRAIGHT_JOIN":
			// Sin saltar lo leído: una derivada tiene sus propias tablas.
			a.parseRefs(i+1, u, u == "FROM")
		case "UPDATE":
			if !a.is(i-1, "KEY", "FOR") {
				i = a.parseRefs(i+1, u, false)
			}
		case "INTO":
			i = a.parseRefs(i+1, u, false)
		case "TABLE":
			if a.is(i-1, "ALTER", "TRUNCATE", "DROP") || (a.is(i-1, "CREATE") && a.is(i-2, "SHOW")) {
				i = a.parseRefs(i+1, u, false)
			}
		case "ON":
			// CREATE INDEX nombre ON tabla (columnas).
			if a.isName(i-1) && a.is(i-2, "INDEX") {
				i = a.parseRefs(i+1, u, false)
			}
		case "REFERENCES":
			i = a.parseRefs(i+1, u, false)
		}
	}
	// Las columnas de derivadas y WITH, ya con todas las tablas leídas.
	for _, f := range a.refs {
		if f.derived && f.colsAt >= 0 {
			f.cols = a.selectCols(f.colsAt)
		}
	}
	for _, f := range a.ctes {
		if f.colsAt >= 0 {
			f.cols = a.selectCols(f.colsAt)
		}
	}
}

// parseRefs lee «tabla [AS] alias» desde la pieza j; en un FROM (list), una
// lista separada por comas. Devuelve la última pieza leída.
func (a *analysis) parseRefs(j int, verb string, list bool) int {
	for j < len(a.toks) {
		f := &ref{open: a.open[j], pos: j, verb: verb, colsAt: -1}
		switch {
		case a.punct(j, "("):
			end := a.closeAt[j]
			if a.is(j+1, "SELECT", "WITH") {
				f.derived, f.colsAt = true, j+1
			}
			j = end + 1
		case a.isName(j):
			f.name = a.name(j)
			j++
			if a.punct(j, ".") && a.isName(j+1) {
				f.name = a.name(j + 1)
				f.pos = j + 1
				j += 2
			}
		default:
			return j - 1
		}
		if a.is(j, "AS") && a.isName(j+1) {
			f.alias = a.name(j + 1)
			j += 2
		} else if a.isName(j) && verb != "INTO" && verb != "TABLE" && verb != "REFERENCES" {
			f.alias = a.name(j)
			j++
		}
		if f.name != "" || f.derived {
			a.refs = append(a.refs, f)
		}
		if list && a.punct(j, ",") {
			j++
			continue
		}
		return j - 1
	}
	return j
}

// parseWith lee WITH [RECURSIVE] nombre [(columnas)] AS (SELECT …), ….
func (a *analysis) parseWith() {
	j := 1
	if a.is(j, "RECURSIVE") {
		j++
	}
	for j < len(a.toks) && a.isName(j) {
		f := &ref{name: a.name(j), open: -1, pos: j, verb: "WITH", derived: true, colsAt: -1}
		j++
		if a.punct(j, "(") {
			end := a.closeAt[j]
			for k := j + 1; k < end; k++ {
				if a.isName(k) {
					f.cols = append(f.cols, a.name(k))
				}
			}
			j = end + 1
		}
		if !a.is(j, "AS") || !a.punct(j+1, "(") {
			a.ctes[key(f.name)] = f
			return
		}
		if f.cols == nil {
			f.colsAt = j + 2
		}
		a.ctes[key(f.name)] = f
		j = a.closeAt[j+1] + 1
		if !a.punct(j, ",") {
			return
		}
		j++
	}
}

// selectCols son los nombres de las columnas que devuelve el SELECT que
// empieza en la pieza at: sus alias, sus columnas sueltas y, con «*», las
// de sus tablas.
func (a *analysis) selectCols(at int) []string {
	if a.is(at, "WITH") {
		return nil
	}
	if !a.is(at, "SELECT") {
		return nil
	}
	grp := a.open[at]
	end := len(a.toks)
	if grp >= 0 {
		end = a.closeAt[grp]
	}
	i := at + 1
	if a.is(i, "DISTINCT", "ALL") {
		i++
	}
	var out []string
	s := i
	flush := func(e int) {
		if e <= s {
			return
		}
		last := e - 1
		switch {
		case a.punct(last, "*"):
			if a.punct(last-1, ".") {
				out = append(out, a.refCols(a.findRef(a.name(last-2), grp))...)
			} else {
				for _, f := range a.refs {
					if f.open == grp {
						out = append(out, a.refCols(f)...)
					}
				}
			}
		case a.isName(last):
			out = append(out, a.name(last))
		}
	}
	for ; i < end; i++ {
		if a.open[i] != grp {
			continue
		}
		if a.punct(i, ",") {
			flush(i)
			s = i + 1
			continue
		}
		if a.is(i, "FROM", "WHERE", "GROUP", "ORDER", "LIMIT", "UNION", "HAVING") {
			break
		}
	}
	flush(i)
	return out
}

// findRef busca entre las tablas del paréntesis grp (o a la vista del
// cursor, grp = -2) la que se llama o tiene el alias name.
func (a *analysis) findRef(name string, grp int) *ref {
	var best *ref
	for _, f := range a.refs {
		if (grp == -2 && !a.chain[f.open]) || (grp != -2 && f.open != grp) {
			continue
		}
		if strings.EqualFold(f.alias, name) {
			return f
		}
		if best == nil && strings.EqualFold(f.name, name) {
			best = f
		}
	}
	if best == nil && grp == -2 {
		if c := a.ctes[key(name)]; c != nil {
			return c
		}
		// Una tabla sin nombrar en la sentencia («users.» sin FROM todavía).
		if _, ok := a.r.Catalog.Lookup(name); ok {
			return &ref{name: name, open: -1, colsAt: -1}
		}
	}
	return best
}

// visible son las tablas que el cursor puede usar: las de su SELECT y las
// de los que lo encierran.
func (a *analysis) visible() []*ref {
	var out []*ref
	for _, f := range a.refs {
		if a.chain[f.open] {
			out = append(out, f)
		}
	}
	return out
}

// schema es la estructura de una tabla del catálogo; si no se tiene, la
// anota en Missing.
func (a *analysis) schema(name string) *Schema {
	if name == "" {
		return nil
	}
	if s, ok := a.r.Catalog.Schema(name); ok {
		return s
	}
	if t, ok := a.r.Catalog.Lookup(name); ok && !a.asked[key(t.Name)] {
		a.asked[key(t.Name)] = true
		a.missing = append(a.missing, t.Name)
	}
	return nil
}

// refCols son los nombres de las columnas de una tabla de la sentencia.
func (a *analysis) refCols(f *ref) []string {
	if f == nil {
		return nil
	}
	if f.derived {
		return f.cols
	}
	if c := a.ctes[key(f.name)]; c != nil {
		return c.cols
	}
	s := a.schema(f.name)
	if s == nil {
		return nil
	}
	out := make([]string, len(s.Columns))
	for i, c := range s.Columns {
		out[i] = c.Name
	}
	return out
}

// columns son las columnas de una tabla de la sentencia, con su detalle si
// es del catálogo.
func (a *analysis) columns(f *ref) []Column {
	if f == nil {
		return nil
	}
	if !f.derived && a.ctes[key(f.name)] == nil {
		if s := a.schema(f.name); s != nil {
			return s.Columns
		}
		return nil
	}
	names := a.refCols(f)
	out := make([]Column, len(names))
	for i, n := range names {
		out[i] = Column{Name: n}
	}
	return out
}

// column resuelve la columna de la pieza i (calificada o no) entre las
// tablas a la vista.
func (a *analysis) column(i int) (*ref, *Column) {
	if !a.isName(i) {
		return nil, nil
	}
	name := a.name(i)
	if a.punct(i-1, ".") && a.isName(i-2) {
		f := a.findRef(a.name(i-2), -2)
		for _, c := range a.columns(f) {
			if strings.EqualFold(c.Name, name) {
				return f, &c
			}
		}
		return nil, nil
	}
	for _, f := range a.visibleOrDefault() {
		for _, c := range a.columns(f) {
			if strings.EqualFold(c.Name, name) {
				return f, &c
			}
		}
	}
	return nil, nil
}

// visibleOrDefault son las tablas a la vista o, si la sentencia no nombra
// ninguna, la tabla por omisión.
func (a *analysis) visibleOrDefault() []*ref {
	v := a.visible()
	if len(v) == 0 && a.r.Table != "" {
		v = []*ref{{name: a.r.Table, open: -1, colsAt: -1}}
	}
	return v
}
