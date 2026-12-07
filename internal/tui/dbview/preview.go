// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package dbview

import (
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
// su nombre.
type sqlPreview struct {
	stmts []data.Statement // todo lo que se ejecutará, en orden
	items []*previewItem   // una por cada sentencia que escribe
	cur   int
	// confirm es lo que se escribe para confirmar lo peligroso.
	confirm input
}

type previewItem struct {
	index int // en stmts
	p     *data.Preview
	sheet *sheet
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
	ctx, gen := m.begin("previsualizando", previewTimeout)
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
	for _, it := range pv.items {
		it.sheet.release()
		it.p.Close()
	}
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
	}
	// Con un nombre por escribir, las letras van al campo; las flechas
	// siguen moviendo la rejilla.
	if need != "" && pv.confirm.key(k) {
		return false, nil
	}
	if need != "" && len(key) == 1 {
		return false, nil
	}
	cmd, _ := m.sheetKey(it.sheet, key, max(pv.gridHeight(m)-3, 1))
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
	case len(it.p.Columns) > 0:
		s := it.sheet
		s.v.focused = true
		m.keepSheet(s, rect{0, 0, w, gh})
		body = append(body, m.gridLines(s.v, rect{0, 0, w, gh})...)
		status := s.countText()
		if s.v.res.More || s.stopped {
			status += " · se ven por partes; el conteo de arriba es el total"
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
