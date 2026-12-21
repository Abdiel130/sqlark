// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package dbview

import (
	"context"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/Abdiel130/sqlark/internal/data"
	"github.com/Abdiel130/sqlark/internal/theme"
)

// --- Vista previa de escrituras ----------------------------------------------

// sqlPreview muestra qué haría el SQL antes de ejecutarlo: cuántas filas
// tocaría y cuáles (en un UPDATE, cada columna antes y después; en un
// DELETE, las filas que se irían). Nada se escribe hasta confirmar con ⏎.
// Lo que toca una tabla entera, la vacía o la elimina pide además escribir
// su nombre. Con v se cambia a las vistas completas: las filas afectadas
// con todas sus columnas, o la tabla entera con las afectadas marcadas.
type sqlPreview struct {
	stmts []data.Statement // todo lo que se ejecutará, en orden
	items []*previewItem   // una por cada sentencia que escribe
	cur   int
	// confirm es lo que se escribe para confirmar lo peligroso.
	confirm input
	// closed: se ejecutó o se canceló (lo que llegue después se suelta).
	closed bool
}

type previewItem struct {
	index int // en stmts
	p     *data.Preview
	sheet *sheet
	// scopes son las vistas que admite; scope, la que se ve.
	scopes []data.Scope
	scope  int
	// wide son las vistas completas ya pedidas.
	wide map[data.Scope]*wideView
}

// wideView es una vista completa: otra consulta, con su propio cursor.
// Mientras llega solo tiene cancel.
type wideView struct {
	p      *data.Preview
	sheet  *sheet
	err    error
	cancel context.CancelFunc
}

// drop suelta la vista: corta la consulta si sigue en camino.
func (w *wideView) drop() {
	if w.sheet != nil {
		w.sheet.release()
	}
	if w.p != nil {
		w.p.Close()
	}
	if w.cancel != nil {
		w.cancel()
	}
}

// current es la rejilla de la vista que se ve (nil mientras llega).
func (it *previewItem) current() *sheet {
	sc := it.scopes[it.scope]
	if sc == data.ScopeChanges {
		return it.sheet
	}
	if w := it.wide[sc]; w != nil {
		return w.sheet
	}
	return nil // no se ha pedido
}

// wideMsg trae una vista completa.
type wideMsg struct {
	pv    *sqlPreview
	it    *previewItem
	scope data.Scope
	p     *data.Preview
	rows  [][]Value
	err   error
	stop  func()
}

// sqlPreviewMsg trae las vistas previas calculadas.
type sqlPreviewMsg struct {
	gen   int
	stmts []data.Statement
	items []*previewItem
	rows  [][][]Value // primeras filas de cada una
	stop  func()
}

// previewEager son las filas que se leen de cada vista previa cuando hay
// varias sentencias (sus cursores no pueden quedarse abiertos a la vez).
const previewEager = 1000

// startPreview calcula, en segundo plano, la vista previa de cada sentencia
// que escribe.
func (m *Model) startPreview(stmts []data.Statement) tea.Cmd {
	r := m.runner()
	ctx, gen := m.begin("previsualizando", m.st().Data.PreviewTimeout.D())
	cancel := m.console.cancel
	var writes []int
	for i, st := range stmts {
		if st.Writes() {
			writes = append(writes, i)
		}
	}
	return func() tea.Msg {
		msg := sqlPreviewMsg{gen: gen, stmts: stmts}
		single := len(writes) == 1
		for _, i := range writes {
			p := r.Preview(ctx, stmts[i])
			var rows [][]Value
			if p.Cursor != nil {
				n := sheetPage
				if !single {
					n = previewEager
				}
				var err error
				if rows, err = p.Cursor.Fetch(n); err != nil && p.Err == nil {
					p.Err = err
				}
				if !single || p.Cursor.Done() || err != nil {
					p.Close()
				}
			} else {
				rows = p.Rows
			}
			msg.items = append(msg.items, &previewItem{index: i, p: p})
			msg.rows = append(msg.rows, rows)
		}
		// El contexto vive mientras quede un cursor abierto.
		open := false
		for _, it := range msg.items {
			open = open || it.p.Cursor != nil && !it.p.Cursor.Done()
		}
		if open {
			msg.stop = cancel
		} else {
			cancel()
		}
		return msg
	}
}

// onPreview abre la ventana con las vistas previas que llegaron.
func (m *Model) onPreview(msg sqlPreviewMsg) tea.Cmd {
	c := m.console
	pv := &sqlPreview{stmts: msg.stmts, items: msg.items}
	for i, it := range msg.items {
		var stop func()
		if it.p.Cursor != nil && !it.p.Cursor.Done() {
			stop = msg.stop
		}
		it.sheet = m.previewSheet(it.p, msg.rows[i], stop)
		it.scopes = it.p.Scopes()
		if it.p.Cursor == nil && len(msg.items) > 1 && len(msg.rows[i]) >= previewEager {
			it.sheet.stopped = true
		}
	}
	if c == nil || msg.gen != c.gen {
		pv.release()
		return nil
	}
	c.running = false
	if len(pv.items) == 0 {
		return m.execConsole(msg.stmts, nil)
	}
	m.modal = pv
	return nil
}

// release cierra los cursores de las vistas previas.
func (pv *sqlPreview) release() {
	pv.closed = true
	for _, it := range pv.items {
		it.sheet.release()
		it.p.Close()
		for _, w := range it.wide {
			w.drop()
		}
	}
}

// pause suelta los cursores abiertos (lo leído se queda): la conexión lee
// una consulta a la vez.
func (pv *sqlPreview) pause() {
	for _, it := range pv.items {
		it.sheet.release()
		for _, w := range it.wide {
			if w.sheet != nil {
				w.sheet.release()
			}
		}
	}
}

// nextScope pasa a la siguiente vista de la sentencia; la pide si no ha
// llegado.
func (m *Model) nextScope(pv *sqlPreview, it *previewItem) tea.Cmd {
	if len(it.scopes) < 2 {
		m.notify("Esta sentencia no tiene vista completa", toastInfo)
		return nil
	}
	for _, other := range pv.items {
		for _, w := range other.wide {
			if w.cancel != nil { // en camino
				m.notify("Espera a que llegue la vista completa", toastInfo)
				return nil
			}
		}
	}
	it.scope = (it.scope + 1) % len(it.scopes)
	sc := it.scopes[it.scope]
	if _, ok := it.wide[sc]; ok || sc == data.ScopeChanges {
		return nil
	}
	r := m.runner()
	if r == nil {
		return nil
	}
	if it.wide == nil {
		it.wide = map[data.Scope]*wideView{}
	}
	ctx, cancel := context.WithCancel(context.Background())
	it.wide[sc] = &wideView{cancel: cancel}
	pv.pause()
	p := it.p
	return func() tea.Msg {
		msg := wideMsg{pv: pv, it: it, scope: sc}
		msg.p, msg.err = r.Widen(ctx, p, sc)
		if msg.err == nil {
			msg.rows, msg.err = msg.p.Cursor.Fetch(sheetPage)
		}
		if msg.err != nil || msg.p.Cursor.Done() {
			if msg.p != nil {
				msg.p.Close()
			}
			cancel()
		} else {
			msg.stop = cancel
		}
		return msg
	}
}

// onWide guarda la vista completa que llegó.
func (m *Model) onWide(msg wideMsg) {
	w := &wideView{p: msg.p, err: msg.err}
	if msg.err == nil {
		w.sheet = m.previewSheet(msg.p, msg.rows, msg.stop)
	}
	if msg.pv.closed {
		w.drop()
		return
	}
	msg.it.wide[msg.scope] = w
	if msg.err != nil {
		m.notify("No se pudo abrir la vista completa: "+oneLine(msg.err.Error()), toastWarn)
	}
}

// nextHit lleva el cursor a la siguiente fila marcada de la tabla completa
// (entre las leídas; si no hay, pide más).
func (m *Model) nextHit(s *sheet) tea.Cmd {
	v := s.v
	rows := v.res.Rows
	for i := v.row + 1; i < len(rows); i++ {
		if len(rows[i]) > 0 && rows[i][0].S != "" {
			v.row = i
			return nil
		}
	}
	if v.res.More {
		m.notify("Se leen más filas: vuelve a presionar n", toastInfo)
		return s.more()
	}
	m.notify("No hay más filas que cambien", toastInfo)
	return nil
}

// needs devuelve lo que hay que escribir para confirmar ("" si basta ⏎).
func (pv *sqlPreview) needs() string {
	for _, it := range pv.items {
		if !it.p.Danger {
			continue
		}
		switch {
		case it.p.Table != "":
			return it.p.Table
		case len(it.p.Tables) > 0:
			return it.p.Tables[0].Table
		}
		return "ejecutar"
	}
	return ""
}

func (pv *sqlPreview) update(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	it := pv.items[pv.cur]
	key := k.String()
	need := pv.needs()
	switch key {
	case "esc":
		pv.release()
		m.notify("No se ejecutó nada", toastInfo)
		return true, nil
	case "enter":
		if need != "" && strings.TrimSpace(pv.confirm.value()) != need {
			m.notify("Escribe «"+need+"» para confirmar", toastWarn)
			return false, nil
		}
		pv.release()
		expected := map[int]int64{}
		for _, it := range pv.items {
			if it.p.Err == nil && !it.p.Approx && it.p.Action != data.ActionDrop && it.p.Action != data.ActionOther {
				expected[it.index] = it.p.Count
			}
		}
		return true, m.execConsole(pv.stmts, expected)
	case "tab":
		pv.cur = (pv.cur + 1) % len(pv.items)
		return false, nil
	case "shift+tab":
		pv.cur = (pv.cur + len(pv.items) - 1) % len(pv.items)
		return false, nil
	case "ctrl+t":
		return false, m.nextScope(pv, it)
	}
	if need == "" {
		switch key {
		case "v":
			return false, m.nextScope(pv, it)
		case "n":
			if s := it.current(); s != nil && it.scopes[it.scope] == data.ScopeTable {
				return false, m.nextHit(s)
			}
		}
	}
	// Con un nombre por escribir, las letras van al campo; las flechas
	// siguen moviendo la rejilla.
	if need != "" && pv.confirm.key(k) {
		return false, nil
	}
	if need != "" && len(key) == 1 {
		return false, nil
	}
	s := it.current()
	if s == nil {
		return false, nil
	}
	cmd, _ := m.sheetKey(s, key, max(pv.gridHeight(m)-3, 1))
	return false, cmd
}

// head son las líneas de arriba: qué se hará y a cuántas filas.
func (pv *sqlPreview) head(m *Model, w int) []string {
	t := m.th
	it := pv.items[pv.cur]
	p := it.p
	var out []string
	if len(pv.items) > 1 {
		out = append(out, t.Faint.Render("Sentencia "+itoa(it.index+1)+" de "+itoa(len(pv.stmts))+
			" · vista previa "+itoa(pv.cur+1)+" de "+itoa(len(pv.items))+" (tab: siguiente) · todo corre en una transacción"))
	}
	verb := t.Warn
	if p.Action == data.ActionDelete || p.Action == data.ActionDrop || p.Action == data.ActionTruncate {
		verb = t.Danger
	}
	line := verb.Bold(true).Render(p.Stmt.Verb)
	if p.Table != "" {
		line += t.Muted.Render(" en ") + t.Bright.Render(p.Table)
	}
	if s := effect(p); s != "" {
		line += t.Faint.Render("  ·  ") + verb.Render(s)
	}
	out = append(out, line)
	if len(it.scopes) > 1 {
		out = append(out, pv.scopeLine(m))
	}
	if p.Err != nil {
		out = append(out, t.Warn.Render("! No se pudo previsualizar: ")+t.Muted.Render(cut(oneLine(p.Err.Error()), w-30)))
		out = append(out, t.Faint.Render("Se puede ejecutar igual, a ciegas."))
	}
	// Las notas avisan de lo que conviene saber; la de no tener WHERE va
	// en rojo.
	for _, n := range p.Notes {
		if p.Whole && strings.HasPrefix(n, "No tiene WHERE") {
			out = append(out, t.Danger.Render(theme.GlyphError+" "+cut(n, w-2)))
			continue
		}
		out = append(out, t.Faint.Render(theme.GlyphDot+" "+cut(n, w-2)))
	}
	out = append(out, "")
	sql := strings.Split(strings.TrimSpace(p.Stmt.Text), "\n")
	for i, l := range sql {
		if i == 3 {
			out = append(out, t.Faint.Render(theme.GlyphMore+" "+plural(len(sql)-3, "línea más", "líneas más")))
			break
		}
		out = append(out, m.highlightLine(cut(l, w)))
	}
	return append(out, "")
}

// scopeNames son los nombres de las vistas.
var scopeNames = map[data.Scope]string{
	data.ScopeChanges: "lo que cambia",
	data.ScopeRows:    "filas completas",
	data.ScopeTable:   "tabla completa",
}

// scopeLine dice qué vistas hay y cuál se ve.
func (pv *sqlPreview) scopeLine(m *Model) string {
	t := m.th
	it := pv.items[pv.cur]
	parts := make([]string, len(it.scopes))
	for i, sc := range it.scopes {
		if i == it.scope {
			parts[i] = t.Bright.Bold(true).Render(scopeNames[sc])
		} else {
			parts[i] = t.Faint.Render(scopeNames[sc])
		}
	}
	return t.Muted.Render("Vista: ") + strings.Join(parts, t.Faint.Render(" · "))
}

// effect dice en palabras a cuántas filas llega.
func effect(p *data.Preview) string {
	if p.Count < 0 {
		return ""
	}
	n := grouped(int(p.Count))
	if p.Approx {
		n = "hasta " + n
	}
	one := p.Count == 1 && !p.Approx
	switch p.Action {
	case data.ActionUpdate:
		if one {
			return "1 fila cambiaría"
		}
		return n + " filas cambiarían"
	case data.ActionDelete:
		if one {
			return "1 fila se eliminaría"
		}
		return n + " filas se eliminarían"
	case data.ActionInsert:
		if one {
			return "se insertaría 1 fila"
		}
		return "se insertarían " + n + " filas"
	case data.ActionTruncate:
		return "se vaciaría: " + n + " filas"
	}
	return ""
}

// gridHeight son las líneas que quedan para la rejilla.
func (pv *sqlPreview) gridHeight(m *Model) int {
	w := pv.width(m) - 4
	extra := 0
	if pv.needs() != "" {
		extra = 2
	}
	// Tarjeta: horizonte, título, pistas y márgenes (8 líneas).
	return max(m.h-2-8-len(pv.head(m, w))-extra, 4)
}

func (pv *sqlPreview) width(m *Model) int { return min(m.w-4, 140) }

func (pv *sqlPreview) view(m *Model) (string, []string, int) {
	t := m.th
	cw := pv.width(m)
	w := cw - 4
	it := pv.items[pv.cur]
	body := pv.head(m, w)
	gh := pv.gridHeight(m)
	switch {
	case it.p.Action == data.ActionDrop || len(it.p.Tables) > 0:
		lines := []string{t.Muted.Render("Se eliminarían, con todas sus filas:")}
		for _, tc := range it.p.Tables {
			rows := t.Faint.Render("no existe")
			if tc.Rows >= 0 {
				rows = t.Danger.Render(plural(int(tc.Rows), "fila", "filas"))
			}
			lines = append(lines, "  "+t.Bright.Render(tc.Table)+"  "+rows)
		}
		body = append(body, lines...)
	case it.scopes[it.scope] != data.ScopeChanges && it.current() == nil:
		if wv := it.wide[it.scopes[it.scope]]; wv != nil && wv.err != nil {
			body = append(body, t.Warn.Render("! No se pudo abrir: ")+t.Muted.Render(cut(oneLine(wv.err.Error()), w-20)))
		} else {
			body = append(body, t.Faint.Render("Leyendo la vista completa"+theme.GlyphMore))
		}
	case len(it.p.Columns) > 0:
		s := it.current()
		s.v.focused = true
		m.keepSheet(s, rect{0, 0, w, gh})
		body = append(body, m.gridLines(s.v, rect{0, 0, w, gh})...)
		status := s.countText()
		if s.v.res.More || s.stopped {
			status += " · se ven por partes; el conteo de arriba es el total"
		}
		if it.scopes[it.scope] == data.ScopeTable {
			status += " · marcadas: las que " + map[bool]string{true: "se borran", false: "cambian"}[it.p.Action == data.ActionDelete]
		}
		body = append(body, t.Faint.Render(status))
	}
	if need := pv.needs(); need != "" {
		body = append(body, "", t.Danger.Render("Para ejecutar escribe «"+need+"»: ")+
			pv.confirm.view(t, min(w/3, 40), true, need, "", t.P.Raised))
	}
	title := "Vista previa"
	if m.o.Production {
		title += " · producción"
	}
	return title, body, cw
}

func (pv *sqlPreview) hints(m *Model) string {
	h := []string{theme.GlyphEnter, "ejecutar", "esc", "cancelar", "↑↓←→", "filas", "c", "copiar"}
	if pv.needs() != "" {
		h = []string{theme.GlyphEnter, "ejecutar", "esc", "cancelar", "↑↓←→", "filas"}
	}
	it := pv.items[pv.cur]
	if len(it.scopes) > 1 {
		if pv.needs() != "" {
			h = append(h, "ctrl+t", "vista")
		} else {
			h = append(h, "v", "vista")
			if it.scopes[it.scope] == data.ScopeTable {
				h = append(h, "n", "siguiente que cambia")
			}
		}
	}
	if len(pv.items) > 1 {
		h = append(h, "tab", "siguiente")
	}
	return m.th.Hints(h...)
}

// highlightLine colorea una línea suelta de SQL con las reglas del motor.
func (m *Model) highlightLine(line string) string {
	c := &console{ta: newTextArea(line)}
	m.analyze(c)
	l := c.ta.lines[0]
	return jsonPaint(m.th, l, c.colors[0], 0, len(l), -1, m.th.P.Surface)
}
