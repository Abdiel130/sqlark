// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package dbview

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/Abdiel130/sqlark/internal/complete"
	"github.com/Abdiel130/sqlark/internal/driver"
	"github.com/Abdiel130/sqlark/internal/tui/suggest"
)

// --- Autocompletado ----------------------------------------------------------
//
// La consola y la barra de filtro comparten un catálogo con las tablas de la
// base y la estructura de las que ya se leyeron. Cuando una sugerencia
// necesita una tabla que todavía no se conoce, se pide en segundo plano y la
// lista se vuelve a calcular al llegar.

// acTarget es el campo al que pertenece la lista abierta.
type acTarget int

const (
	acNone acTarget = iota
	acConsole
	acWhere
	acOrder
)

// autoComplete es el estado del autocompletado de la vista.
type autoComplete struct {
	cat    *complete.MemCatalog
	pop    suggest.Popup
	target acTarget
}

// describedMsg trae la estructura de una tabla pedida para completar.
type describedMsg struct {
	table  string
	schema *Schema
	err    error
}

func (m *Model) ac() *autoComplete {
	if m.complete == nil {
		m.complete = &autoComplete{cat: complete.NewMemCatalog()}
		m.syncCatalog()
	}
	return m.complete
}

// syncCatalog pasa la lista de tablas al catálogo, con lo que se usan para
// ordenarlas.
func (m *Model) syncCatalog() {
	if m.complete == nil {
		return
	}
	ts := make([]complete.Table, len(m.tables))
	for i, t := range m.tables {
		ts[i] = complete.Table{Name: t.Name, View: t.View, Comment: t.Comment}
		if m.base != nil {
			if u := m.base.Usage[t.Name]; u.Count > 0 {
				ts[i].Weight = min(20+u.Count*5, 100)
			}
		}
		if t.Rows >= 0 && !t.View {
			ts[i].Detail = compact(t.Rows) + " filas"
		}
	}
	m.complete.cat.SetTables(ts)
}

// forgetSchemas olvida la estructura conocida: cambió la base (f5, se creó o
// editó una tabla).
func (m *Model) forgetSchemas() {
	if m.complete != nil {
		m.complete.cat.Forget()
	}
}

// learnSchema guarda en el catálogo la estructura de una tabla que se leyó.
func (m *Model) learnSchema(s *Schema) {
	if m.complete == nil || s == nil || s.Table.Name == "" {
		return
	}
	m.complete.cat.SetSchema(s.Table.Name, catalogSchema(s))
}

// catalogSchema traduce la estructura de la vista a la del autocompletado.
func catalogSchema(s *Schema) *complete.Schema {
	out := &complete.Schema{Columns: make([]complete.Column, len(s.Columns))}
	for i, c := range s.Columns {
		out.Columns[i] = complete.Column{
			Name: c.Name, Type: c.Type, Primary: c.Primary, Nullable: c.Nullable,
			Auto: c.auto(), Enum: c.Enum, Bool: c.Kind == KindBool, Comment: c.Comment,
		}
	}
	for _, r := range s.Relations {
		out.Links = append(out.Links, complete.Link{Column: r.Column, Table: r.Table, RefColumn: r.RefCol, Incoming: r.Incoming})
	}
	return out
}

// describe pide la estructura de las tablas que faltan (una sola vez cada
// una, aunque se pidan mientras llega).
func (m *Model) describe(names []string) tea.Cmd {
	src := m.o.Source
	timeout := m.queryTimeout()
	var cmds []tea.Cmd
	for _, name := range m.ac().cat.Claim(names) {
		cmds = append(cmds, func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), timeout)
			defer cancel()
			s, err := src.Describe(ctx, name)
			return describedMsg{table: name, schema: s, err: err}
		})
	}
	return tea.Batch(cmds...)
}

func (m *Model) onDescribed(msg describedMsg) tea.Cmd {
	a := m.ac()
	if msg.err != nil || msg.schema == nil {
		a.cat.Release(msg.table)
		return nil
	}
	a.cat.SetSchema(msg.table, catalogSchema(msg.schema))
	// La lista abierta (o la que esperaba esta tabla) se vuelve a calcular.
	switch a.target {
	case acConsole:
		if m.consoleOn && m.console != nil {
			return m.consoleSuggest(a.pop.Open())
		}
	case acWhere, acOrder:
		if a.pop.Open() {
			return m.barSuggest(true)
		}
	}
	return nil
}

// request arma lo común de una petición: sintaxis y palabras del motor,
// catálogo y cómo se escriben los nombres.
func (m *Model) request() complete.Request {
	r := complete.Request{Catalog: m.ac().cat, Quote: m.o.Source.Ident}
	if run := m.runner(); run != nil {
		r.Syntax, r.Vocab = run.Syntax(), run.Vocabulary()
	} else {
		r.Syntax = driver.Syntax{}
	}
	return r
}

// show decide si la lista se abre con el resultado: open pide abrirla (se
// escribió algo que la invita); si ya está abierta solo se actualiza.
func (a *autoComplete) show(t acTarget, r complete.Result, open bool) {
	if a.target != t {
		a.pop.Close()
	}
	a.target = t
	worth := len(r.Items) > 0 && (r.Prefix != "" || r.Slot)
	switch {
	case !worth:
		a.pop.Close()
		a.target = t
	case open || a.pop.Open():
		a.pop.Show(r)
	}
}

// close cierra la lista.
func (a *autoComplete) close() {
	a.pop.Close()
	a.target = acNone
}

// openFor indica si la lista está abierta para el campo t.
func (m *Model) openFor(t acTarget) bool {
	return m.complete != nil && m.complete.target == t && m.complete.pop.Open()
}

// invites indica si la tecla escrita invita a sugerir: una letra o lo que
// suele ir antes de un nombre (punto, paréntesis, coma, igual, espacio).
func invites(k tea.KeyPressMsg) bool {
	t := k.Text
	if t == "" {
		return k.String() == "space"
	}
	r, _ := utf8.DecodeRuneInString(t)
	if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
		return true
	}
	return strings.ContainsRune(".(,= `", r)
}

// keeps indica que, con la lista abierta, la tecla la deja abierta para
// seguir afinando: invita a sugerir o borra. Lo demás que se escribe (una
// comilla que cierra, un paréntesis que cierra) la cierra.
func keeps(k tea.KeyPressMsg) bool {
	if invites(k) {
		return true
	}
	switch k.String() {
	case "backspace", "delete", "ctrl+h", "ctrl+w", "alt+backspace", "ctrl+backspace":
		return true
	}
	return false
}

// reopens indica si después de escribir una sugerencia conviene volver a
// abrir la lista: termina en espacio, punto o deja el cursor en paréntesis.
func reopens(it complete.Item) bool {
	if it.Cursor >= 0 && it.Cursor < len(it.Insert) {
		return true
	}
	return strings.HasSuffix(it.Insert, " ") || strings.HasSuffix(it.Insert, ".")
}

// manual son las teclas que abren la lista a mano.
func manual(key string) bool {
	return key == "ctrl+space" || key == "ctrl+@"
}

// --- Consola -----------------------------------------------------------------

// consoleSuggest calcula las sugerencias del cursor de la consola; open
// pide abrir la lista si hay algo que sugerir.
func (m *Model) consoleSuggest(open bool) tea.Cmd {
	c := m.console
	a := m.ac()
	r := m.request()
	r.Text, r.Cursor = c.ta.value(), c.offset()
	if v := m.view(); v != nil {
		r.Table = v.name
	}
	res := complete.Complete(r)
	a.show(acConsole, res, open)
	if !open && !a.pop.Open() {
		a.target = acConsole
	}
	return m.describe(res.Missing)
}

// consoleAccept escribe la sugerencia elegida en la consola.
func (m *Model) consoleAccept() tea.Cmd {
	c := m.console
	a := m.ac()
	it, ok := a.pop.Selected()
	res := a.pop.Result()
	a.close()
	if !ok {
		return nil
	}
	top := c.ta.top
	text, cur := suggest.Apply(c.ta.value(), res.From, res.To, it)
	c.ta.set(text)
	c.ta.setOffset(cur)
	c.ta.top = top
	c.ta.scroll(consoleLayout(m.geom().main).editor.h)
	if reopens(it) {
		return m.consoleSuggest(true)
	}
	return nil
}

// consoleComplete maneja una tecla de la consola para el autocompletado.
// done indica que la tecla ya se usó.
func (m *Model) consoleComplete(k tea.KeyPressMsg) (cmd tea.Cmd, done bool) {
	a := m.ac()
	key := k.String()
	if manual(key) {
		return m.consoleSuggest(true), true
	}
	if !m.openFor(acConsole) {
		if key == "tab" && m.console.wordBefore() {
			// Tab después de una palabra completa como la lista.
			// Con una sola sugerencia se escribe de una vez.
			cmd := m.consoleSuggest(true)
			if !a.pop.Ready() {
				// La palabra ya está completa: Tab sangra como siempre.
				a.close()
				m.console.ta.insert(jsonIndent)
				return cmd, true
			}
			if len(a.pop.Result().Items) == 1 {
				return tea.Batch(cmd, m.consoleAccept()), true
			}
			return cmd, true
		}
		return nil, false
	}
	switch a.pop.Key(key) {
	case suggest.Accept:
		return m.consoleAccept(), true
	case suggest.Handled, suggest.Dismiss:
		return nil, true
	}
	return nil, false
}

// consoleTyped vuelve a calcular la lista después de una tecla que cambió
// el texto o movió el cursor.
func (m *Model) consoleTyped(k tea.KeyPressMsg, before string) tea.Cmd {
	c := m.console
	if c.ta.value() == before {
		// Solo se movió el cursor: la lista se cierra.
		if m.complete != nil && m.complete.target == acConsole {
			m.complete.close()
		}
		return nil
	}
	if !keeps(k) || !invites(k) && !m.openFor(acConsole) {
		if m.complete != nil && m.complete.target == acConsole {
			m.complete.close()
		}
		return nil
	}
	return m.consoleSuggest(invites(k))
}

// wordBefore indica si antes del cursor hay una letra (Tab completa en
// lugar de sangrar).
func (c *console) wordBefore() bool {
	l := c.ta.cur()
	if c.ta.col == 0 || c.ta.col > len(l) {
		return false
	}
	r := l[c.ta.col-1]
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '.'
}

// consoleCaret es la posición en pantalla del cursor de la consola.
func (m *Model) consoleCaret(g geom) (x, y int, ok bool) {
	c := m.console
	cg := consoleLayout(g.main)
	row := c.ta.row - c.ta.top
	if row < 0 || row >= cg.editor.h {
		return 0, 0, false
	}
	nw := len(itoa(len(c.ta.lines))) + 2
	// Como al dibujar y al hacer clic, cada letra ocupa una columna.
	col := max(c.ta.col-c.xoff, 0)
	return cg.editor.x + nw + col, cg.editor.y + row, true
}

// --- Barra de filtro ---------------------------------------------------------

// barSuggest calcula las sugerencias del campo where u orden de la barra.
func (m *Model) barSuggest(open bool) tea.Cmd {
	v := m.view()
	a := m.ac()
	if v == nil || m.barField == 2 {
		a.close()
		return nil
	}
	if v.schema != nil {
		m.learnSchema(v.schema)
	}
	in := v.field(m.barField)
	r := m.request()
	r.Text = in.value()
	r.Cursor = len(string(in.r[:in.pos]))
	r.Table = v.name
	t := acWhere
	r.Prefix = "SELECT * FROM " + m.o.Source.Ident(v.name) + " WHERE "
	if m.barField == 1 {
		t = acOrder
		r.Prefix = "SELECT * FROM " + m.o.Source.Ident(v.name) + " ORDER BY "
	}
	res := complete.Complete(r)
	a.show(t, res, open)
	return m.describe(res.Missing)
}

func (m *Model) barTarget() acTarget {
	if m.barField == 1 {
		return acOrder
	}
	return acWhere
}

// barAccept escribe la sugerencia elegida en el campo de la barra.
func (m *Model) barAccept() tea.Cmd {
	v := m.view()
	a := m.ac()
	it, ok := a.pop.Selected()
	res := a.pop.Result()
	a.close()
	if v == nil || !ok {
		return nil
	}
	in := v.field(m.barField)
	text, cur := suggest.Apply(in.value(), res.From, res.To, it)
	in.set(text)
	in.pos = utf8.RuneCountInString(text[:cur])
	if reopens(it) {
		return m.barSuggest(true)
	}
	return nil
}

// barGhost es lo que falta de la sugerencia elegida, para verlo apagado.
func (m *Model) barGhost() string {
	if !m.openFor(m.barTarget()) {
		return ""
	}
	a := m.complete
	it, ok := a.pop.Selected()
	if !ok {
		return ""
	}
	return suggest.Ghost(a.pop.Result(), it)
}

// barCaret es la posición en pantalla del cursor del campo activo.
func (m *Model) barCaret(g geom) (x, y int, ok bool) {
	v := m.view()
	if v == nil || g.barY < 0 {
		return 0, 0, false
	}
	for _, s := range m.barSlots(g.main.w) {
		if s.field != m.barField {
			continue
		}
		in := v.field(s.field)
		col := in.pos - max(in.pos-(s.w-1), 0)
		return g.main.x + s.x + col, g.barY, true
	}
	return 0, 0, false
}

// --- Dibujo y ratón ----------------------------------------------------------

// completeOverlay dibuja la lista junto al cursor del campo al que
// pertenece.
func (m *Model) completeOverlay(g geom, lines []string) []string {
	x, y, ok := m.completeAnchor(g)
	if !ok {
		return lines
	}
	return m.complete.pop.Overlay(m.th, lines, x, y, g.main.y, g.main.y+g.main.h)
}

// completeAnchor es dónde se ve la lista: el cursor del campo al que
// pertenece, si la lista está abierta y ese campo tiene el foco.
func (m *Model) completeAnchor(g geom) (x, y int, ok bool) {
	if m.complete == nil || !m.complete.pop.Open() || m.modal != nil || m.edit != nil {
		return 0, 0, false
	}
	switch m.complete.target {
	case acConsole:
		if m.consoleOn && m.console != nil && m.focus == focusMain && !m.console.onResults {
			return m.consoleCaret(g)
		}
	case acWhere, acOrder:
		if !m.consoleOn && m.focus == focusBar && m.barTarget() == m.complete.target {
			return m.barCaret(g)
		}
	}
	return 0, 0, false
}

// completeClick maneja un clic con la lista abierta: sobre una sugerencia
// la escribe; fuera, cierra la lista y el clic sigue su camino.
func (m *Model) completeClick(x, y int) (tea.Cmd, bool) {
	if _, _, ok := m.completeAnchor(m.geom()); !ok {
		if m.complete != nil {
			m.complete.close()
		}
		return nil, false
	}
	a := m.complete
	switch a.pop.Click(x, y) {
	case suggest.Accept:
		if a.target == acConsole {
			return m.consoleAccept(), true
		}
		return m.barAccept(), true
	case suggest.Handled:
		return nil, true
	}
	a.target = acNone
	return nil, false
}

// completeWheel mueve la elección con la rueda si el ratón está sobre la
// lista.
func (m *Model) completeWheel(x, y, d int) bool {
	if _, _, ok := m.completeAnchor(m.geom()); !ok {
		return false
	}
	return m.complete.pop.Wheel(x, y, d)
}
