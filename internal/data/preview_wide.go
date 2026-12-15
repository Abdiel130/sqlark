// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package data

import (
	"context"
	"errors"
	"strings"

	"github.com/Abdiel130/sqlark/internal/driver"
)

// --- Vistas completas de una vista previa ------------------------------------
//
// La vista previa de un UPDATE muestra solo la llave y las columnas que
// cambian. Para revisar con más contexto, una consulta aparte trae las filas
// afectadas con todas sus columnas, o la tabla entera con las afectadas
// marcadas. Igual que la vista previa, solo lee.

// Scope es cuánto muestra una vista previa.
type Scope int

// Alcances.
const (
	ScopeChanges Scope = iota // lo que cambia (la vista previa de siempre)
	ScopeRows                 // las filas afectadas, con todas sus columnas
	ScopeTable                // la tabla entera, con las filas afectadas marcadas
)

// widePlan es lo que hace falta de la sentencia para las vistas completas.
type widePlan struct {
	prefix string // WITH … de la sentencia
	from   string // las tablas, como venían
	tail   string // WHERE, ORDER BY y LIMIT, como venían
	ref    string // cómo se nombra la tabla que cambia dentro de from
	qual   string // su nombre escrito, sin alias ("": no se sabe)
	schema *driver.TableSchema
	sets   []assign // las asignaciones de un UPDATE, ya sustituidas
	// rowValue: SET (a, b) = …, sin el después de cada columna.
	rowValue bool
	del      bool
}

// Scopes son los alcances que se pueden pedir de la vista previa, empezando
// por ScopeChanges. Una sola entrada: no hay vistas completas.
func (p *Preview) Scopes() []Scope {
	out := []Scope{ScopeChanges}
	if p == nil || p.wide == nil || p.Err != nil || p.wide.schema == nil {
		return out
	}
	w := p.wide
	if !w.del && !w.rowValue {
		out = append(out, ScopeRows)
	}
	if w.qual != "" && len(w.schema.PrimaryKey()) > 0 {
		out = append(out, ScopeTable)
	}
	return out
}

// Widen abre la vista completa de la vista previa p. Devuelve otra vista
// previa con su propio cursor (hay que cerrarla); ctx debe vivir hasta
// entonces.
func (db *DB) Widen(ctx context.Context, p *Preview, scope Scope) (*Preview, error) {
	ok := false
	for _, s := range p.Scopes() {
		ok = ok || s == scope && s != ScopeChanges
	}
	if !ok {
		return nil, errors.New("esta vista no está disponible para la sentencia")
	}
	w := p.wide
	out := &Preview{
		Stmt: p.Stmt, Action: p.Action, Table: p.Table, Count: p.Count,
		Approx: p.Approx, Whole: p.Whole, Danger: p.Danger, Notes: p.Notes,
	}
	var sel string
	if scope == ScopeRows {
		sel, out.Columns = db.wideRows(w)
	} else {
		sel, out.Columns = db.wideTable(w)
	}
	rows, err := db.q.Query(ctx, db.stmt(sel))
	if err != nil {
		return nil, err
	}
	out.Cursor = newCursor(rows)
	return out, nil
}

// setFor es la asignación de la columna col de la tabla que cambia (la
// última, si se asigna dos veces), o -1.
func (w *widePlan) setFor(col string) int {
	found := -1
	for j, a := range w.sets {
		if strings.EqualFold(a.col, col) && w.mine(a) {
			found = j
		}
	}
	return found
}

// mine dice si la asignación es de la tabla que cambia: sin calificar, o
// calificada con su nombre o su alias.
func (w *widePlan) mine(a assign) bool {
	k := strings.LastIndex(a.lhs, ".")
	if k < 0 {
		return true
	}
	return strings.EqualFold(lastPart(a.lhs[:k]), lastPart(w.ref))
}

// column es una columna de la tabla con su papel en la vista completa.
func column(c driver.Column, role Role) PreviewColumn {
	if role == RoleValue && c.Primary {
		role = RoleKey
	}
	return PreviewColumn{Name: c.Name, Role: role, Family: c.Family}
}

// wideRows: las filas afectadas con todas las columnas de la tabla; las que
// cambian salen antes y después en su lugar. Las asignaciones a otras tablas
// (un UPDATE con JOIN) van al final.
func (db *DB) wideRows(w *widePlan) (string, []PreviewColumn) {
	var sel []string
	var cols []PreviewColumn
	for _, c := range w.schema.Columns {
		sel = append(sel, w.ref+"."+db.d.QuoteIdent(c.Name))
		j := w.setFor(c.Name)
		if j < 0 {
			cols = append(cols, column(c, RoleValue))
			continue
		}
		sel = append(sel, "("+w.sets[j].expr+")")
		cols = append(cols, column(c, RoleBefore), column(c, RoleAfter))
	}
	for _, a := range w.sets {
		if !w.mine(a) {
			sel = append(sel, a.lhs, "("+a.expr+")")
			cols = append(cols,
				PreviewColumn{Name: a.lhs, Role: RoleBefore, Family: driver.FamilyText},
				PreviewColumn{Name: a.lhs, Role: RoleAfter, Family: driver.FamilyText})
		}
	}
	return w.prefix + "SELECT " + strings.Join(sel, ", ") + " FROM " + w.from + w.tail, cols
}

// Alias de la vista de la tabla entera; nadie los escribe en su SQL.
const (
	aliasTable = "sqlark_t"
	aliasHits  = "sqlark_a"
)

// wideTable: la tabla entera en el orden de su llave primaria, unida a las
// filas afectadas por esa llave. La primera columna marca las que cambian o
// se borran; las que cambian traen además el después.
func (db *DB) wideTable(w *widePlan) (string, []PreviewColumn) {
	q := db.d.QuoteIdent
	pk := w.schema.PrimaryKey()
	mark := "cambia"
	if w.del {
		mark = "se borra"
	}
	sel := []string{"CASE WHEN " + aliasHits + ".sqlark_hit IS NULL THEN '' ELSE '" + mark + "' END"}
	cols := []PreviewColumn{{Name: "", Role: RoleMark, Family: driver.FamilyText}}
	inner := make([]string, 0, len(pk)+len(w.sets)+1)
	on := make([]string, 0, len(pk))
	order := make([]string, 0, len(pk))
	for n, k := range pk {
		name := q(w.schema.Columns[k].Name)
		key := "sqlark_k" + itoa(n)
		inner = append(inner, w.ref+"."+name+" AS "+key)
		on = append(on, aliasTable+"."+name+" = "+aliasHits+"."+key)
		order = append(order, aliasTable+"."+name)
	}
	inner = append(inner, "1 AS sqlark_hit")
	for _, c := range w.schema.Columns {
		sel = append(sel, aliasTable+"."+q(c.Name))
		j := w.setFor(c.Name)
		if j < 0 {
			cols = append(cols, column(c, RoleValue))
			continue
		}
		v := "sqlark_v" + itoa(j)
		inner = append(inner, "("+w.sets[j].expr+") AS "+v)
		sel = append(sel, aliasHits+"."+v)
		cols = append(cols, column(c, RoleBefore), column(c, RoleAfter))
	}
	return w.prefix + "SELECT " + strings.Join(sel, ", ") +
		" FROM " + w.qual + " AS " + aliasTable +
		" LEFT JOIN (SELECT " + strings.Join(inner, ", ") + " FROM " + w.from + w.tail + ") AS " + aliasHits +
		" ON " + strings.Join(on, " AND ") +
		" ORDER BY " + strings.Join(order, ", "), cols
}
