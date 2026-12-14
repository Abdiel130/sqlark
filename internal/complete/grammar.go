// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package complete

import (
	"strconv"
	"strings"

	"github.com/Abdiel130/sqlark/internal/data/sqltext"
	"github.com/Abdiel130/sqlark/internal/driver"
)

// clause es la parte de la sentencia donde va el cursor.
type clause int

const (
	cNone clause = iota
	cStart
	cStmt // después de la primera palabra de INSERT, DELETE, CREATE…
	cSelect
	cFrom
	cJoin
	cOn
	cUsing
	cWhere
	cGroup
	cHaving
	cOrder
	cLimit
	cSet
	cUpdate
	cInto
	cInsertCols
	cValues
	cTables // se espera el nombre de una tabla que ya existe
	cCreateTable
	cTableDefs
	cAlterTable
	cColumnsOf // columnas de una tabla: CREATE INDEX … ON t (…), REFERENCES t (…)
	cShow
	cPragma
	cWith
	cReturning
	cExplain
	cUnion
	cOver
)

// clause busca hacia atrás, en el nivel de paréntesis del cursor, la
// palabra que abre la cláusula. Un paréntesis que no cambia de cláusula
// (una función, IN (…)) se cruza y se sigue buscando afuera.
func (a *analysis) clause() (clause, int) {
	depth := 0
	for i := a.n - 1; i >= 0; i-- {
		switch {
		case a.punct(i, ")"):
			depth++
			continue
		case a.punct(i, "("):
			if depth > 0 {
				depth--
				continue
			}
			if c := a.parenClause(i); c != cNone {
				return c, i
			}
			continue
		case depth > 0:
			continue
		}
		if c := a.clauseWord(i); c != cNone {
			return c, i
		}
	}
	return cStart, -1
}

func (a *analysis) clauseWord(i int) clause {
	switch a.up(i) {
	case "SELECT":
		return cSelect
	case "FROM":
		return cFrom
	case "JOIN", "STRAIGHT_JOIN":
		return cJoin
	case "ON":
		if a.isName(i-1) && a.is(i-2, "INDEX") {
			return cTables
		}
		if a.is(i-1, "DELETE", "UPDATE") {
			return cNone // ON DELETE CASCADE
		}
		return cOn
	case "USING":
		return cUsing
	case "WHERE":
		return cWhere
	case "BY":
		switch {
		case a.is(i-1, "GROUP", "PARTITION"):
			return cGroup
		case a.is(i-1, "ORDER"):
			return cOrder
		}
	case "HAVING":
		return cHaving
	case "LIMIT", "OFFSET":
		return cLimit
	case "SET":
		return cSet
	case "UPDATE":
		switch {
		case a.is(i-1, "KEY"), a.is(i-1, "DO"):
			return cSet // ON DUPLICATE KEY UPDATE, ON CONFLICT DO UPDATE
		case a.is(i-1, "FOR", "ON"):
			return cNone
		}
		return cUpdate
	case "INTO":
		return cInto
	case "VALUES", "VALUE":
		return cValues
	case "RETURNING":
		return cReturning
	case "TABLE":
		switch {
		case a.is(i-1, "CREATE") && a.is(i-2, "SHOW"):
			return cTables
		case a.is(i-1, "CREATE", "TEMPORARY", "TEMP"):
			return cCreateTable
		case a.is(i-1, "ALTER"):
			return cAlterTable
		case a.is(i-1, "DROP", "TRUNCATE", "DESCRIBE", "OPTIMIZE", "ANALYZE", "CHECK"):
			return cTables
		}
	case "VIEW":
		if a.is(i-1, "DROP") {
			return cTables
		}
	case "REFERENCES":
		return cTables
	case "UNION", "INTERSECT", "EXCEPT":
		return cUnion
	case "OVER":
		return cOver
	}
	if i != 0 && !a.is(i-1, "EXPLAIN") {
		return cNone
	}
	switch a.up(i) {
	case "TRUNCATE", "DESCRIBE", "DESC":
		return cTables
	case "EXPLAIN":
		return cExplain
	case "SHOW":
		return cShow
	case "PRAGMA":
		return cPragma
	case "WITH":
		return cWith
	case "INSERT", "REPLACE", "DELETE", "CREATE", "DROP", "ALTER":
		return cStmt
	}
	return cNone
}

// parenClause dice qué abre el paréntesis i, si cambia de cláusula.
func (a *analysis) parenClause(i int) clause {
	switch {
	case a.isName(i-1) && a.is(i-2, "INTO"),
		a.isName(i-1) && a.punct(i-2, ".") && a.is(i-4, "INTO"):
		return cInsertCols
	case a.isName(i-1) && (a.is(i-2, "ON") && a.is(i-4, "INDEX") || a.is(i-2, "REFERENCES")):
		return cColumnsOf
	case a.isName(i-1) && a.is(i-2, "TABLE") && a.is(i-3, "CREATE", "TEMPORARY", "TEMP"),
		a.isName(i-1) && a.is(i-2, "EXISTS") && a.is(i-3, "NOT") && a.is(i-5, "TABLE"):
		return cTableDefs
	case a.is(i-1, "VALUES", "VALUE"):
		return cValues
	case a.is(i-1, "USING"):
		return cUsing
	case a.is(i-1, "OVER"):
		return cOver
	case a.isName(i-1) && a.is(i-2, "PRAGMA"):
		return cTables
	}
	return cNone
}

// --- Sugerencias -------------------------------------------------------------

func (a *analysis) suggest() {
	if a.inString {
		a.values(a.n - 1)
		return
	}
	c, at := a.clause()
	if a.hasQual {
		a.qualified(c)
		return
	}
	if a.quote == 0 && a.phrases() {
		return
	}
	p := a.n - 1
	start := p == at || a.punct(p, "(") || a.punct(p, ",") || a.operator(p) ||
		a.is(p, "AND", "OR", "NOT", "WHEN", "THEN", "ELSE", "CASE", "BETWEEN", "LIKE", "IN", "DISTINCT", "EXISTS", "ALL", "ANY", "SOME")

	switch c {
	case cStart:
		for _, s := range a.startWords() {
			a.word(s, prioKeyword)
		}
	case cExplain, cUnion:
		if p == at {
			a.slot = true
			a.word("SELECT", prioExpect)
			if c == cExplain {
				for _, s := range a.startWords() {
					a.word(s, prioKeyword)
				}
			}
		}
	case cSelect:
		if start {
			a.expr(c, p, at)
			return
		}
		if a.is(p, "AS") {
			return
		}
		a.slot = true
		a.words(prioExpect, "FROM", "AS")
		a.words(prioKeyword, "UNION", "UNION ALL")
	case cFrom, cJoin, cUpdate:
		a.tableClause(c, p, at)
	case cOn, cWhere, cHaving:
		if start {
			a.expr(c, p, at)
			if c == cOn && (p == at || a.is(p, "AND")) {
				a.joinConditions(at)
			}
			return
		}
		a.afterOperand(c, p)
	case cGroup, cOrder:
		if start {
			a.expr(c, p, at)
			return
		}
		a.slot = true
		if c == cOrder {
			if !a.is(p, "ASC", "DESC") {
				a.words(prioExpect+50, "ASC", "DESC")
			}
			a.words(prioExpect, "LIMIT")
			return
		}
		a.words(prioExpect, "HAVING", "ORDER BY", "LIMIT")
	case cLimit:
		if a.operand(p) && a.is(at, "LIMIT") {
			a.slot = true
			a.words(prioExpect, "OFFSET")
		}
	case cSet:
		a.setClause(p, at, start)
	case cInto:
		a.intoClause(p, at)
	case cInsertCols:
		if a.punct(p, "(") || a.punct(p, ",") {
			a.insertCols(at)
		}
	case cValues:
		a.valuesClause(p, at, start)
	case cReturning:
		if start {
			a.slot = true
			a.word("*", prioSnippet)
			a.addColumns(a.visible(), prioColumn, nil)
		}
	case cTables:
		if p == at || a.punct(p, ",") || a.is(p, "EXISTS") || a.punct(p, "(") {
			a.slot = true
			a.addTables(prioTable, nil)
		}
	case cColumnsOf:
		if a.punct(p, "(") || a.punct(p, ",") {
			a.slot = true
			a.addColumns([]*ref{{name: a.name(at - 1), open: -1, colsAt: -1}}, prioColumn, nil)
		}
	case cTableDefs:
		a.tableDefs(p, at)
	case cAlterTable:
		a.alterTable(p, at)
	case cShow:
		if p == at {
			a.slot = true
			for _, s := range a.r.Vocab.Show {
				a.word(s, prioExpect)
			}
		}
	case cPragma:
		if p == at {
			a.slot = true
			for _, s := range a.r.Vocab.Pragmas {
				a.add(Item{Label: s, Insert: s, Cursor: -1, Kind: KindKeyword}, prioExpect)
			}
		}
	case cWith:
		switch {
		case a.isName(p) && (a.is(p-1, "WITH", "RECURSIVE") || a.punct(p-1, ",")):
			a.slot = true
			a.word("AS ()", prioNext)
		case a.punct(p, ")"):
			a.slot = true
			a.words(prioExpect, "SELECT", "INSERT INTO", "UPDATE", "DELETE FROM")
		}
	case cOver:
		if a.punct(p, "(") {
			a.slot = true
			a.words(prioExpect, "PARTITION BY", "ORDER BY")
		}
	}
}

// startWords son las frases que abren una sentencia, con las del dialecto.
func (a *analysis) startWords() []string {
	return append(append([]string(nil), starts...), a.r.Vocab.Statements...)
}

// operator indica si la pieza i es un operador (después viene un operando).
func (a *analysis) operator(i int) bool {
	if i < 0 || i >= len(a.toks) || a.toks[i].Kind != sqltext.Punct || a.operand(i) {
		return false
	}
	switch a.text(i) {
	case "=", "<", ">", "<=", ">=", "<>", "!=", "+", "-", "*", "/", "%", "||", "|", "&", "^", "<=>", "==", "->", "->>":
		return true
	}
	return false
}

func (a *analysis) compare(i int) bool {
	switch a.text(i) {
	case "=", "<", ">", "<=", ">=", "<>", "!=", "<=>", "==":
		return a.toks[i].Kind == sqltext.Punct
	}
	return false
}

// expr sugiere el inicio de un operando: columnas, alias, funciones y, si
// se compara con una columna de opciones, sus valores.
func (a *analysis) expr(c clause, p, at int) {
	a.slot = true
	a.values(p)
	refs := a.visibleOrDefault()
	prio := prioColumn
	if len(a.visible()) == 0 {
		prio -= 100
	}
	a.addColumns(refs, prio, nil)
	a.addAliases()
	if c == cSelect && (p == at || a.is(p, "DISTINCT") || a.punct(p, ",")) {
		a.word("*", prioSnippet)
		if p == at {
			a.word("DISTINCT", prioKeyword)
			a.expand()
		}
	}
	if a.is(p, "IN", "EXISTS") || a.punct(p, "(") && a.is(p-1, "IN", "EXISTS") {
		a.word("SELECT", prioExpect)
	}
	if a.punct(p, "(") && a.is(p-1, "COUNT") {
		a.word("*", prioSnippet)
		a.word("DISTINCT", prioExpect)
	}
	a.addFunctions()
	a.words(prioKeyword, operandWords...)
}

// afterOperand sugiere lo que sigue a un operando en una condición.
func (a *analysis) afterOperand(c clause, p int) {
	a.slot = true
	// ¿El operando cierra una comparación (a = b) o es el primero (a)?
	before := p - 1
	switch {
	case a.punct(p, ")"):
		before = a.matching(p) - 1
		if a.isName(before) && !a.is(before, "IN", "EXISTS") {
			before-- // nombre de una función
		}
	case a.isName(p) && a.punct(p-1, "."):
		before = p - 3
	}
	if a.is(before, "BETWEEN") {
		a.word("AND", prioNext)
		return
	}
	done := a.operator(before) || a.is(before, "LIKE", "IN", "IS", "NULL", "AND") && !a.is(before, "AND") ||
		a.punct(p, ")") && a.is(before, "IN", "EXISTS") || a.is(p, "NULL")
	opPrio, logicPrio := prioExpect+50, prioExpect
	if done {
		opPrio, logicPrio = prioKeyword, prioExpect+50
	}
	a.words(logicPrio, "AND", "OR")
	a.words(opPrio, operators...)
	var next []string
	switch c {
	case cOn:
		next = append(append(next, joins...), "WHERE", "GROUP BY", "ORDER BY", "LIMIT")
	case cWhere:
		next = []string{"GROUP BY", "ORDER BY", "LIMIT", "UNION"}
		if a.is(0, "UPDATE", "DELETE") {
			next = []string{"ORDER BY", "LIMIT"}
		}
	case cHaving:
		next = []string{"ORDER BY", "LIMIT"}
	}
	a.words(prioKeyword, next...)
}

// matching es el «(» que corresponde al «)» de la pieza i.
func (a *analysis) matching(i int) int {
	depth := 0
	for j := i; j >= 0; j-- {
		switch {
		case a.punct(j, ")"):
			depth++
		case a.punct(j, "("):
			depth--
			if depth == 0 {
				return j
			}
		}
	}
	return 0
}

// tableClause: FROM, JOIN y UPDATE esperan una tabla; después, un alias o
// lo que sigue.
func (a *analysis) tableClause(c clause, p, at int) {
	a.slot = true
	if p == at || c == cFrom && a.punct(p, ",") {
		related := map[string]string{}
		if c == cJoin {
			related = a.joinTables()
		}
		a.addTables(prioTable, related)
		return
	}
	if a.is(p, "AS") {
		a.slot = false
		return
	}
	alias := a.isName(p) && (a.isName(p-1) || a.is(p-1, "AS") || a.punct(p-1, ")"))
	if !alias && !a.punct(p, ")") {
		a.word("AS", prioKeyword)
	}
	switch c {
	case cUpdate:
		a.word("SET", prioNext)
		return
	case cJoin:
		a.word("ON", prioNext)
		a.word("USING ()", prioExpect)
	}
	if a.is(0, "DELETE") {
		a.words(prioExpect, "WHERE", "ORDER BY", "LIMIT")
		return
	}
	a.word("WHERE", prioExpect+10)
	a.words(prioExpect, joins...)
	a.words(prioKeyword, "GROUP BY", "ORDER BY", "LIMIT", "UNION")
}

// setClause: UPDATE … SET columna = valor, ….
func (a *analysis) setClause(p, at int, start bool) {
	target := a.target()
	switch {
	case p == at || a.punct(p, ","):
		a.slot = true
		used := map[string]bool{}
		for i := at + 1; i < a.n; i++ {
			if a.isName(i) && a.punct(i+1, "=") && a.open[i] == a.open[at] {
				used[key(a.name(i))] = true
			}
		}
		if target != nil {
			a.addColumns([]*ref{target}, prioColumn, used)
		}
	case a.isName(p) && (a.punct(p-1, ",") || p-1 == at):
		a.slot = true
		a.word("=", prioNext)
	case start:
		a.expr(cSet, p, at)
	default:
		a.slot = true
		a.word("WHERE", prioExpect)
	}
}

// target es la tabla en la que escribe la sentencia (UPDATE, INSERT INTO,
// DELETE FROM).
func (a *analysis) target() *ref {
	for _, f := range a.refs {
		if f.open == -1 && (f.verb == "UPDATE" || f.verb == "INTO") {
			return f
		}
	}
	for _, f := range a.refs {
		if f.open == -1 && f.verb == "FROM" && a.is(0, "DELETE") {
			return f
		}
	}
	return nil
}

// intoClause: INSERT INTO tabla [(columnas)] VALUES (…) | SELECT ….
func (a *analysis) intoClause(p, at int) {
	a.slot = true
	switch {
	case p == at:
		a.addTables(prioTable, nil)
	case a.isName(p):
		t := a.target()
		if cols := a.writable(t, nil); len(cols) > 0 {
			list := strings.Join(cols, ", ")
			ins := "(" + list + ") " + a.kw("VALUES") + " ()"
			a.add(Item{Label: "(" + list + ") " + a.kw("VALUES") + " (…)", Insert: ins, Cursor: len(ins) - 1,
				Kind: KindSnippet, Detail: "columnas", Info: "Todas las columnas que se escriben, sin las que pone la base"}, prioSnippet+200)
		}
		a.words(prioExpect, "VALUES ()", "SELECT")
		a.word("()", prioKeyword)
	case a.punct(p, ")"):
		a.words(prioNext, "VALUES ()", "SELECT")
	}
}

// writable son las columnas que se escriben al insertar (sin las que pone
// la base ni las de skip).
func (a *analysis) writable(t *ref, skip map[string]bool) []string {
	var out []string
	for _, c := range a.columns(t) {
		if !c.Auto && !skip[key(c.Name)] {
			out = append(out, a.r.Quote(c.Name))
		}
	}
	return out
}

// insertCols: las columnas de INSERT INTO tabla (…), sin las ya puestas.
func (a *analysis) insertCols(at int) {
	a.slot = true
	t := a.target()
	used := map[string]bool{}
	for i := at + 1; i < len(a.toks) && a.open[i] == at; i++ {
		if a.isName(i) {
			used[key(a.name(i))] = true
		}
	}
	if a.punct(a.n-1, "(") {
		if cols := a.writable(t, used); len(cols) > 1 {
			a.add(Item{Label: strings.Join(cols, ", "), Insert: strings.Join(cols, ", "), Cursor: -1,
				Kind: KindSnippet, Detail: "todas", Info: "Todas las columnas que se escriben, sin las que pone la base"}, prioSnippet+200)
		}
	}
	if t != nil {
		a.addColumns([]*ref{t}, prioColumn, used)
	}
}

// valuesClause: dentro de VALUES (…) sugiere valores para la columna que
// corresponde a la posición.
func (a *analysis) valuesClause(p, at int, start bool) {
	if p == at {
		a.slot = true
		a.word("()", prioNext)
		return
	}
	if !start {
		if a.punct(p, ")") {
			a.slot = true
			a.word(",", prioExpect)
			for _, k := range a.r.Vocab.Keywords {
				if strings.HasPrefix(k, "ON ") {
					a.word(k, prioExpect)
				}
			}
			a.word("RETURNING", prioKeyword)
		}
		return
	}
	if col := a.valueColumn(); col != nil {
		a.enumItems(col, false)
	}
	a.words(prioExpect, "NULL", "DEFAULT")
	a.addFunctions()
}

// valueColumn es la columna que corresponde a la posición del cursor en
// VALUES (…), según la lista de INSERT INTO t (…) o el orden de la tabla.
func (a *analysis) valueColumn() *Column {
	grp := -1
	for o := range a.chain {
		grp = max(grp, o)
	}
	t := a.target()
	if grp < 0 || t == nil {
		return nil
	}
	k := 0
	for i := grp + 1; i < a.n; i++ {
		if a.open[i] == grp && a.punct(i, ",") {
			k++
		}
	}
	var names []string
	if a.punct(t.pos+1, "(") {
		for i := t.pos + 2; i < len(a.toks) && a.open[i] == t.pos+1; i++ {
			if a.isName(i) {
				names = append(names, a.name(i))
			}
		}
	} else {
		names = a.refCols(t)
	}
	if k >= len(names) {
		return nil
	}
	for _, c := range a.columns(t) {
		if strings.EqualFold(c.Name, names[k]) {
			return &c
		}
	}
	return nil
}

// tableDefs: las columnas de CREATE TABLE t (…).
func (a *analysis) tableDefs(p, at int) {
	// Cuántas piezas lleva la definición actual (desde la coma o el paréntesis).
	k := 0
	for i := p; i > at; i-- {
		if a.open[i] == at && a.punct(i, ",") {
			break
		}
		if a.open[i] == at {
			k++
		}
	}
	switch {
	case k == 0:
		a.words(prioKeyword, "PRIMARY KEY ()", "FOREIGN KEY ()", "UNIQUE ()", "INDEX ()", "CONSTRAINT", "CHECK ()")
	case k == 1:
		a.slot = true
		a.addTypes()
	case a.is(p, "DEFAULT", "COMMENT", "CHECK", "AS"):
	default:
		a.slot = true
		a.constraints()
	}
}

// constraints son las palabras que siguen al tipo de una columna.
func (a *analysis) constraints() {
	a.words(prioExpect, "NOT NULL", "NULL", "DEFAULT", "PRIMARY KEY", "UNIQUE", "REFERENCES", "CHECK ()", "COMMENT")
	for _, k := range a.r.Vocab.Keywords {
		switch k {
		case "AUTO_INCREMENT", "AUTOINCREMENT", "UNSIGNED", "ZEROFILL", "COLLATE":
			a.word(k, prioExpect)
		}
	}
	a.word("GENERATED ALWAYS AS ()", prioKeyword)
}

var alterActions = []string{
	"ADD COLUMN", "DROP COLUMN", "MODIFY COLUMN", "CHANGE COLUMN", "RENAME COLUMN", "RENAME TO",
	"ALTER COLUMN", "ADD INDEX", "DROP INDEX", "ADD CONSTRAINT", "ADD PRIMARY KEY ()", "ADD FOREIGN KEY ()",
	"ADD UNIQUE ()",
}

// alterTable: ALTER TABLE t ADD COLUMN … | DROP COLUMN … | ….
func (a *analysis) alterTable(p, at int) {
	a.slot = true
	t := &ref{name: a.name(at + 1), open: -1, colsAt: -1}
	switch {
	case p == at:
		a.addTables(prioTable, nil)
	case p == at+1 || a.punct(p, ","):
		a.words(prioExpect, alterActions...)
	case a.is(p, "COLUMN") && a.is(p-1, "DROP", "MODIFY", "CHANGE", "RENAME", "ALTER"),
		a.is(p, "DROP", "MODIFY", "CHANGE", "AFTER"):
		a.addColumns([]*ref{t}, prioColumn, nil)
	case a.isName(p) && (a.is(p-1, "COLUMN") || a.is(p-1, "ADD", "MODIFY")) && !a.is(p-2, "RENAME", "DROP", "ALTER"),
		a.isName(p) && a.isName(p-1) && a.is(p-2, "CHANGE") || a.isName(p) && a.isName(p-1) && a.is(p-2, "COLUMN") && a.is(p-3, "CHANGE"):
		a.addTypes()
	case a.is(p, "TO", "AS", "DEFAULT", "COMMENT"):
		a.slot = false
	default:
		a.constraints()
		a.words(prioKeyword, "AFTER", "FIRST")
	}
}

// qualified: después de «alias.» van las columnas de esa tabla.
func (a *analysis) qualified(c clause) {
	f := a.findRef(a.qual, -2)
	if f == nil {
		return
	}
	a.slot = true
	if c == cSelect || c == cReturning {
		a.word("*", prioSnippet)
	}
	a.addColumns([]*ref{f}, prioColumn, nil)
}

// --- Frases ------------------------------------------------------------------

// alone son las palabras que no se usan solas: después de ellas solo se
// sugiere cómo sigue la frase.
var alone = map[string]bool{
	"ORDER": false, "GROUP": false, "PARTITION": false, "LEFT": false, "RIGHT": false, "INNER": false,
	"CROSS": false, "OUTER": false, "NATURAL": false, "FULL": false, "INSERT": false, "DELETE": false,
	"CREATE": false, "DROP": false, "ALTER": false, "PRIMARY": false, "FOREIGN": false, "DUPLICATE": false,
	"IS": false, "RENAME": false, "MODIFY": false, "CHANGE": false, "NULLS": false, "IF": false,
	"TRUNCATE": false, "REPLACE": false, "UNION": true,
}

var phraseList = []string{
	"GROUP BY", "ORDER BY", "PARTITION BY", "UNION ALL", "IS NULL", "IS NOT NULL", "NOT LIKE", "NOT IN ()",
	"NOT EXISTS ()", "NOT BETWEEN", "NOT NULL", "PRIMARY KEY", "FOREIGN KEY ()", "NULLS FIRST", "NULLS LAST",
	"IF EXISTS", "IF NOT EXISTS", "ON DELETE CASCADE", "ON DELETE SET NULL", "ON UPDATE CASCADE",
	"DEFAULT VALUES", "WITH RECURSIVE", "SELECT DISTINCT",
	"LEFT JOIN", "LEFT OUTER JOIN", "RIGHT JOIN", "RIGHT OUTER JOIN", "INNER JOIN", "CROSS JOIN",
	"NATURAL JOIN", "FULL OUTER JOIN",
}

var startPhrases = []string{
	"INSERT INTO", "DELETE FROM", "CREATE TABLE", "CREATE TABLE IF NOT EXISTS", "CREATE TEMPORARY TABLE",
	"CREATE VIEW", "CREATE OR REPLACE VIEW", "CREATE INDEX", "CREATE UNIQUE INDEX", "CREATE DATABASE",
	"CREATE TRIGGER", "DROP TABLE", "DROP TABLE IF EXISTS", "DROP VIEW", "DROP INDEX", "DROP DATABASE",
	"ALTER TABLE", "TRUNCATE TABLE", "REPLACE INTO",
}

// phrases sugiere cómo sigue la frase de las últimas palabras escritas
// («ORDER» → BY, «LEFT» → JOIN). Devuelve true si no hay nada más que
// sugerir.
func (a *analysis) phrases() bool {
	var words []string
	first := a.n
	for i := a.n - 1; i >= 0 && len(words) < 4 && a.toks[i].Kind == sqltext.Word; i-- {
		words = append([]string{a.up(i)}, words...)
		first = i
	}
	if len(words) == 0 {
		return false
	}
	var list []string
	if first == 0 || a.is(first-1, "EXPLAIN") {
		list = append(list, startPhrases...)
		list = append(list, a.r.Vocab.Statements...)
		for _, s := range a.r.Vocab.Show {
			list = append(list, "SHOW "+s)
		}
	}
	if c, _ := a.clause(); c == cAlterTable {
		list = append(list, alterActions...)
	}
	list = append(list, phraseList...)
	list = append(list, a.r.Vocab.Keywords...)
	last := words[len(words)-1]
	exclusive, known := alone[last]
	exclusive = known && !exclusive
	found := false
	for n := len(words); n >= 1; n-- {
		tail := words[len(words)-n:]
		for _, ph := range list {
			pw := strings.Fields(ph)
			if len(pw) <= n || !equalWords(pw[:n], tail) {
				continue
			}
			prio := prioNext + n*10
			if !exclusive {
				prio = prioExpect + n*10
			}
			a.word(strings.Join(pw[n:], " "), prio)
			found = true
		}
	}
	if found {
		a.slot = true
	}
	return found && exclusive
}

func equalWords(a, b []string) bool {
	for i := range a {
		if !strings.EqualFold(a[i], b[i]) {
			return false
		}
	}
	return true
}

// --- Elementos ---------------------------------------------------------------

// add agrega una sugerencia si coincide con lo escrito.
func (a *analysis) add(it Item, prio int) {
	if a.quote != 0 {
		switch it.Kind {
		case KindTable, KindView, KindColumn:
		case KindValue:
			if !a.inString {
				return
			}
		default:
			return
		}
	}
	k := strconv.Itoa(int(it.Kind)) + "\x00" + it.Label + "\x00" + it.Insert
	if a.seen[k] {
		return
	}
	sc, pos := Match(a.prefix, it.Label)
	if sc == 0 {
		return
	}
	a.seen[k] = true
	it.Score, it.Match, it.seq = sc+prio, pos, len(a.items)
	a.items = append(a.items, it)
}

// kw escribe una palabra clave en mayúsculas o minúsculas, como se escribe
// la sentencia.
func (a *analysis) kw(s string) string {
	if a.upper {
		return strings.ToUpper(s)
	}
	return strings.ToLower(s)
}

// ident escribe un nombre: con comillas si hacen falta o, si ya se abrieron,
// cerrándolas.
func (a *analysis) ident(name string) string {
	if a.quote == 0 {
		return a.r.Quote(name)
	}
	q := string(a.quote)
	s := name
	if a.quote != ']' {
		s = strings.ReplaceAll(name, q, q+q)
	}
	if a.closeQuote {
		s += q
	}
	return s
}

// next es el carácter que sigue a lo que se reemplaza (0 al final).
func (a *analysis) next() byte {
	if a.to < len(a.src) {
		return a.src[a.to]
	}
	return 0
}

// word agrega una palabra clave o frase. «()» al final deja el cursor dentro
// de los paréntesis; detrás de las palabras que siempre llevan algo después
// se agrega un espacio.
func (a *analysis) word(phrase string, prio int) {
	text := phrase
	if phrase != "*" && phrase != "," {
		text = a.kw(phrase)
	}
	it := Item{Label: text, Insert: text, Cursor: -1, Kind: KindKeyword}
	switch {
	case strings.HasSuffix(text, "()"):
		it.Label = strings.TrimSpace(strings.TrimSuffix(text, "()")) + " (…)"
		if text == "()" {
			it.Label = "(…)"
		}
		it.Cursor = len(text) - 1
	default:
		fs := strings.Fields(phrase)
		if len(fs) > 0 && spaced[strings.ToUpper(fs[len(fs)-1])] && a.next() != ' ' && a.next() != '\n' {
			it.Insert += " "
		}
	}
	if phrase == "," {
		it.Insert = ", "
	}
	a.add(it, prio)
}

func (a *analysis) words(prio int, list ...string) {
	for _, w := range list {
		a.word(w, prio)
	}
}

// addTables agrega las tablas del catálogo y las del WITH. related son las
// que se unen por llave foránea con las de la sentencia (y cómo).
func (a *analysis) addTables(prio int, related map[string]string) {
	for _, c := range a.ctes {
		a.add(Item{Label: c.name, Insert: a.ident(c.name), Cursor: -1, Kind: KindTable, Detail: "WITH",
			Info: "Consulta con nombre de esta sentencia"}, prio+100)
	}
	for _, t := range a.r.Catalog.Tables() {
		kind, detail := KindTable, t.Detail
		if t.View {
			kind = KindView
			if detail == "" {
				detail = "vista"
			}
		}
		p := prio + min(max(t.Weight, 0), 100)
		info := t.Comment
		if rel, ok := related[key(t.Name)]; ok {
			p += 150
			detail = rel
			info = "Se une por llave foránea: " + rel
		}
		a.add(Item{Label: t.Name, Insert: a.ident(t.Name), Cursor: -1, Kind: kind, Detail: detail, Info: info}, p)
	}
}

// addColumns agrega las columnas de refs (sin las de skip). Si un nombre
// se repite entre tablas, se califica con su alias.
func (a *analysis) addColumns(refs []*ref, prio int, skip map[string]bool) {
	count := map[string]int{}
	cols := make([][]Column, len(refs))
	for i, f := range refs {
		cols[i] = a.columns(f)
		for _, c := range cols[i] {
			count[key(c.Name)]++
		}
	}
	for i, f := range refs {
		table := f.name
		if f.alias != "" {
			table = f.alias
			if f.name != "" {
				table = f.name + " " + f.alias
			}
		}
		for _, c := range cols[i] {
			if skip[key(c.Name)] {
				continue
			}
			label, ins := c.Name, a.ident(c.Name)
			if count[key(c.Name)] > 1 && a.quote == 0 && !a.hasQual {
				q := f.label(a)
				label, ins = q+"."+c.Name, q+"."+ins
			}
			a.add(Item{Label: label, Insert: ins, Cursor: -1, Kind: KindColumn, Detail: colDetail(c),
				Info: colInfo(table, c)}, prio)
		}
	}
}

func colDetail(c Column) string {
	d := c.Type
	if c.Primary {
		d = strings.TrimSpace(d + " · llave")
	}
	return d
}

func colInfo(table string, c Column) string {
	parts := []string{c.Name}
	if table != "" {
		parts[0] = table + " › " + c.Name
	}
	if c.Type != "" {
		parts = append(parts, c.Type)
	}
	switch {
	case c.Primary:
		parts = append(parts, "llave primaria")
	case c.Nullable:
		parts = append(parts, "admite nulos")
	case c.Type != "":
		parts = append(parts, "obligatoria")
	}
	if len(c.Enum) > 0 {
		parts = append(parts, "opciones: "+strings.Join(c.Enum, ", "))
	}
	if c.Comment != "" {
		parts = append(parts, c.Comment)
	}
	return strings.Join(parts, " · ")
}

// addAliases agrega los alias de las tablas a la vista; al elegir uno se
// escribe con el punto para seguir con sus columnas.
func (a *analysis) addAliases() {
	for _, f := range a.visible() {
		if f.alias == "" {
			continue
		}
		a.add(Item{Label: f.alias, Insert: f.alias + ".", Cursor: -1, Kind: KindAlias, Detail: f.name,
			Info: "Alias de " + f.name}, prioAlias)
	}
}

// expand agrega la lista de todas las columnas en lugar de «*».
func (a *analysis) expand() {
	if a.prefix != "" {
		return
	}
	refs := a.visible()
	var names []string
	for _, f := range refs {
		for _, c := range a.columns(f) {
			n := a.r.Quote(c.Name)
			if len(refs) > 1 {
				n = f.label(a) + "." + n
			}
			names = append(names, n)
		}
	}
	if len(names) < 2 {
		return
	}
	list := strings.Join(names, ", ")
	a.add(Item{Label: list, Insert: list, Cursor: -1, Kind: KindSnippet, Detail: "todas",
		Info: "Escribe todas las columnas en lugar de *"}, prioSnippet-10)
}

// addFunctions agrega las funciones comunes y las del dialecto.
func (a *analysis) addFunctions() {
	for _, list := range [][]driver.Function{a.r.Vocab.Functions, commonFunctions} {
		for _, f := range list {
			a.function(f)
		}
	}
}

func (a *analysis) function(f driver.Function) {
	name := a.kw(f.Name)
	it := Item{Label: name, Insert: name, Cursor: -1, Kind: KindFunction, Info: f.Name}
	if !f.NoParens {
		it.Detail = "(" + f.Args + ")"
		it.Info = f.Name + "(" + f.Args + ")"
		if a.next() != '(' {
			it.Insert += "()"
			if f.Args != "" {
				it.Cursor = len(it.Insert) - 1
			}
		}
	}
	if f.Aggregate {
		it.Info += " · resume varias filas"
	}
	// Las del dialecto van primero: si se repite el nombre, gana la suya.
	for _, x := range a.items {
		if x.Kind == KindFunction && strings.EqualFold(x.Label, name) {
			return
		}
	}
	a.add(it, prioFunc)
}

// sized son los tipos que casi siempre llevan tamaño.
var sized = map[string]bool{"varchar": true, "char": true, "varbinary": true, "binary": true, "decimal": true, "numeric": true}

// addTypes agrega los tipos de columna.
func (a *analysis) addTypes() {
	seen := map[string]bool{}
	for _, list := range [][]string{commonTypes, a.r.Vocab.Types} {
		for _, t := range list {
			if seen[t] {
				continue
			}
			seen[t] = true
			name := a.kw(t)
			it := Item{Label: name, Insert: name, Cursor: -1, Kind: KindType}
			if sized[t] {
				it.Insert += "()"
				it.Cursor = len(it.Insert) - 1
			}
			a.add(it, prioType)
		}
	}
}

// --- Valores -----------------------------------------------------------------

// values sugiere los valores de la columna con la que se compara en la
// pieza p (col = …, col IN (…, …), SET col = …).
func (a *analysis) values(p int) {
	var col *Column
	switch {
	case p >= 0 && a.compare(p):
		_, col = a.column(p - 1)
	case a.is(p, "LIKE"):
		_, col = a.column(p - 1)
		if col == nil {
			_, col = a.column(p - 2)
		}
	case a.punct(p, "(") && a.is(p-1, "IN"), a.punct(p, ",") && a.is(a.open[p]-1, "IN"):
		o := p
		if a.punct(p, ",") {
			o = a.open[p]
		}
		_, col = a.column(o - 2)
		if col == nil && a.is(o-2, "NOT") {
			_, col = a.column(o - 3)
		}
	}
	if col == nil && a.inString {
		if c, _ := a.clause(); c == cValues {
			col = a.valueColumn()
		}
	}
	if col != nil {
		a.enumItems(col, a.inString)
	}
}

// enumItems agrega las opciones de una columna enum o booleana. Dentro de
// un texto se escribe solo el valor (y la comilla que lo cierra).
func (a *analysis) enumItems(col *Column, inString bool) {
	a.slot = true
	if col.Bool && !inString {
		for _, v := range []string{"1", "0"} {
			a.add(Item{Label: v, Insert: v, Cursor: -1, Kind: KindValue, Detail: col.Name, Info: "Valor de " + col.Name}, prioValue)
		}
	}
	for _, v := range col.Enum {
		ins := strings.ReplaceAll(v, "'", "''")
		if inString {
			if a.closeQuote {
				ins += "'"
			}
		} else {
			ins = "'" + ins + "'"
		}
		a.add(Item{Label: v, Insert: ins, Cursor: -1, Kind: KindValue, Detail: col.Name, Info: "Opción de " + col.Name}, prioValue)
	}
}

// --- Uniones por llave foránea -----------------------------------------------

// joinTables son las tablas que se unen por llave foránea con las de la
// sentencia: para cada una, con cuál. Además agrega la unión completa
// («orders o ON o.user_id = u.id»).
func (a *analysis) joinTables() map[string]string {
	out := map[string]string{}
	for _, s := range a.visible() {
		if s.derived || s.name == "" {
			continue
		}
		sch := a.schema(s.name)
		if sch == nil {
			continue
		}
		sl := s.label(a)
		for _, l := range sch.Links {
			if _, ok := a.r.Catalog.Lookup(l.Table); !ok {
				continue
			}
			alias := a.newAlias(l.Table)
			c1, c2 := l.RefColumn, l.Column
			if l.Incoming {
				c1, c2 = l.Column, l.RefColumn
			}
			cond := alias + "." + a.r.Quote(c1) + " = " + sl + "." + a.r.Quote(c2)
			text := a.r.Quote(l.Table) + " " + alias + " " + a.kw("ON") + " " + cond
			dir := "→ "
			if l.Incoming {
				dir = "← "
			}
			a.add(Item{Label: text, Insert: text, Cursor: -1, Kind: KindJoin, Detail: "llave foránea",
				Info: "Une " + l.Table + " con " + s.name + " por " + l.Table + "." + c1 + " = " + s.name + "." + c2}, prioJoin)
			if _, ok := out[key(l.Table)]; !ok {
				out[key(l.Table)] = dir + s.name
			}
		}
	}
	return out
}

// joinConditions sugiere, después del ON, la condición por llave foránea
// entre la tabla que se une y las anteriores.
func (a *analysis) joinConditions(on int) {
	var j *ref
	for _, f := range a.refs {
		if f.verb == "JOIN" && f.pos < on && a.chain[f.open] {
			j = f
		}
	}
	if j == nil || j.name == "" {
		return
	}
	jl := j.label(a)
	for _, s := range a.visible() {
		if s == j || s.name == "" || s.derived {
			continue
		}
		sl := s.label(a)
		add := func(c1, c2 string) {
			cond := jl + "." + a.r.Quote(c1) + " = " + sl + "." + a.r.Quote(c2)
			a.add(Item{Label: cond, Insert: cond, Cursor: -1, Kind: KindJoin, Detail: "llave foránea",
				Info: "Condición por la llave foránea entre " + j.name + " y " + s.name}, prioJoin)
		}
		if sch := a.schema(j.name); sch != nil {
			for _, l := range sch.Links {
				if strings.EqualFold(l.Table, s.name) {
					if l.Incoming {
						add(l.RefColumn, l.Column)
					} else {
						add(l.Column, l.RefColumn)
					}
				}
			}
		}
		if sch := a.schema(s.name); sch != nil {
			for _, l := range sch.Links {
				if strings.EqualFold(l.Table, j.name) {
					if l.Incoming {
						add(l.Column, l.RefColumn)
					} else {
						add(l.RefColumn, l.Column)
					}
				}
			}
		}
	}
}

// newAlias inventa un alias corto para una tabla (sus iniciales) que no
// choque con los de la sentencia.
func (a *analysis) newAlias(table string) string {
	var b strings.Builder
	for _, part := range strings.FieldsFunc(strings.ToLower(table), func(r rune) bool {
		return r == '_' || r == '-' || r == ' ' || r == '.'
	}) {
		for _, r := range part {
			if isLetter(r) {
				b.WriteRune(r)
				break
			}
		}
	}
	base := b.String()
	if base == "" {
		base = "t"
	}
	taken := func(s string) bool {
		if sqltext.IsKeyword(s) {
			return true
		}
		for _, f := range a.refs {
			if strings.EqualFold(f.alias, s) || strings.EqualFold(f.name, s) {
				return true
			}
		}
		return false
	}
	alias := base
	for n := 2; taken(alias); n++ {
		alias = base + strconv.Itoa(n)
	}
	return alias
}
