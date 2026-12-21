// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package dbview

import (
	"errors"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Abdiel130/sqlark/internal/config"
	"github.com/Abdiel130/sqlark/internal/data"
	"github.com/Abdiel130/sqlark/internal/theme"
)

// --- Registro ----------------------------------------------------------------

// recordQueries guarda en el historial lo que se ejecutó en la consola: una
// entrada por sentencia, o una sola por guion (todas sus sentencias juntas).
// Lo que lleva una contraseña no se guarda.
func (m *Model) recordQueries(msg consoleMsg, canceled bool) {
	if !m.st().History.Enabled || m.o.Queries == nil || len(msg.out) == 0 {
		return
	}
	entry := func(sql string, took time.Duration, rows int64, err error) {
		if !config.Storable(sql) {
			return
		}
		e := config.QueryEntry{Conn: m.o.Conn, DB: m.o.Database, SQL: sql, At: m.now.UTC(),
			Took: took, Rows: rows, Count: 1}
		switch {
		case canceled:
			e.Err = "cancelada"
		case err != nil:
			e.Err = firstLine(err.Error())
		}
		if err := m.o.Queries.Add(e); err != nil {
			m.notify("No se pudo guardar el historial: "+err.Error(), toastWarn)
		}
	}
	if msg.script {
		parts := make([]string, 0, len(msg.stmts))
		for _, st := range msg.stmts {
			parts = append(parts, strings.TrimSuffix(strings.TrimSpace(st.Text), ";"))
		}
		var took time.Duration
		var rows int64
		for _, o := range msg.out {
			took += o.elapsed
			rows += outRows(o)
		}
		err := msg.err
		var se *data.ScriptError
		if errors.As(err, &se) {
			err = se.Err
		}
		entry(strings.Join(parts, ";\n")+";", took, rows, err)
		return
	}
	for _, o := range msg.out {
		err := o.err
		if err == nil {
			err = msg.err
		}
		entry(strings.TrimSpace(o.stmt.Text), o.elapsed, outRows(o), err)
	}
}

// outRows son las filas de un resultado: las leídas o las afectadas.
func outRows(o *consoleOut) int64 {
	if o.sheet != nil && o.sheet.v != nil && o.sheet.v.res != nil {
		return int64(len(o.sheet.v.res.Rows))
	}
	return o.affected
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// queriesHere son las entradas del historial de esta base (o de todas).
func (m *Model) queriesHere(all bool) []config.QueryEntry {
	if m.o.Queries == nil {
		return nil
	}
	list, err := m.o.Queries.List()
	if err != nil {
		m.notify("No se pudo leer el historial: "+err.Error(), toastWarn)
	}
	if all {
		return list
	}
	out := list[:0:0]
	for _, e := range list {
		if e.Conn == m.o.Conn && e.DB == m.o.Database {
			out = append(out, e)
		}
	}
	return out
}

// --- Alt+↑↓ en el editor ------------------------------------------------------

// historyStep recorre el historial de la base en el editor: d=1 va a la
// anterior (más vieja), d=-1 a la siguiente. Al volver al final regresa el
// borrador que se escribía.
func (m *Model) historyStep(d int) {
	c := m.console
	if c == nil {
		return
	}
	if c.histPos < 0 {
		if d < 0 {
			return
		}
		c.histList = m.queriesHere(false)
		if len(c.histList) == 0 {
			m.notify("Aún no hay consultas en el historial de esta base", toastInfo)
			return
		}
		c.histDraft = c.ta.value()
	}
	pos := c.histPos + d
	switch {
	case pos >= len(c.histList):
		m.notify("Es la consulta más vieja del historial", toastInfo)
		return
	case pos < 0:
		c.histPos = -1
		m.setEditor(c.histDraft)
		return
	}
	c.histPos = pos
	m.setEditor(c.histList[pos].SQL)
}

// setEditor cambia el texto del editor y deja el cursor al final.
func (m *Model) setEditor(s string) {
	c := m.console
	c.ta.set(s)
	c.ta.row = len(c.ta.lines) - 1
	c.ta.col = len(c.ta.lines[c.ta.row])
	c.onResults = false
}

// --- Ventana del historial ----------------------------------------------------

// openHistory abre el historial de consultas (abre la consola si hace falta).
func (m *Model) openHistory() tea.Cmd {
	if m.o.Queries == nil || !m.st().History.Enabled {
		m.notify("El historial está apagado (F1 › Historial)", toastInfo)
		return nil
	}
	var cmd tea.Cmd
	if !m.consoleOn {
		cmd = m.toggleConsole()
		if !m.consoleOn {
			return cmd
		}
	}
	h := &historyModal{}
	h.load(m)
	m.modal = h
	return cmd
}

// historyModal busca en el historial: abre filtrado a la base y tab cambia
// a todas las bases.
type historyModal struct {
	all   bool
	query input
	list  []config.QueryEntry
	shown []int // índices de list que pasan la búsqueda
	cur   int
	top   int
}

func (h *historyModal) load(m *Model) {
	h.list = m.queriesHere(h.all)
	h.filter()
}

func (h *historyModal) filter() {
	q := strings.ToLower(strings.TrimSpace(h.query.value()))
	h.shown = h.shown[:0]
	for i, e := range h.list {
		if q == "" || matchWords(q, strings.ToLower(e.SQL+" "+e.DB)) {
			h.shown = append(h.shown, i)
		}
	}
	h.cur = min(h.cur, max(len(h.shown)-1, 0))
}

// matchWords: cada palabra de la búsqueda aparece en el texto.
func matchWords(q, s string) bool {
	for _, w := range strings.Fields(q) {
		if !strings.Contains(s, w) {
			return false
		}
	}
	return true
}

func (h *historyModal) current() *config.QueryEntry {
	if h.cur < 0 || h.cur >= len(h.shown) {
		return nil
	}
	return &h.list[h.shown[h.cur]]
}

func (h *historyModal) update(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	switch k.String() {
	case "esc":
		return true, nil
	case "enter":
		if e := h.current(); e != nil {
			c := m.console
			c.histPos = -1
			m.setEditor(e.SQL)
			m.focus = focusMain
		}
		return true, nil
	case "tab":
		h.all = !h.all
		h.cur, h.top = 0, 0
		h.load(m)
	case "up", "ctrl+p":
		h.cur = max(h.cur-1, 0)
	case "down", "ctrl+n":
		h.cur = min(h.cur+1, max(len(h.shown)-1, 0))
	case "pgup":
		h.cur = max(h.cur-10, 0)
	case "pgdown":
		h.cur = min(h.cur+10, max(len(h.shown)-1, 0))
	case "delete":
		if e := h.current(); e != nil {
			if err := m.o.Queries.Delete(e.Key()); err != nil {
				m.notify("No se pudo borrar: "+err.Error(), toastErr)
				return false, nil
			}
			h.load(m)
		}
	default:
		if h.query.key(k) {
			h.cur, h.top = 0, 0
			h.filter()
		}
	}
	return false, nil
}

const historyRows = 12

func (h *historyModal) view(m *Model) (string, []string, int) {
	t := m.th
	cw := min(m.w-4, 110)
	inner := cw - 6
	title := "Historial de " + m.o.Database
	if h.all {
		title = "Historial de todas las bases"
	}
	body := []string{h.query.view(t, inner, true, "buscar en las consultas", "", t.P.Raised), ""}
	if len(h.shown) == 0 {
		msg := "Aún no hay consultas guardadas."
		if h.query.value() != "" {
			msg = "Ninguna consulta tiene eso."
		}
		body = append(body, t.Faint.Render(msg))
		return title, body, cw
	}
	if h.cur < h.top {
		h.top = h.cur
	}
	if h.cur >= h.top+historyRows {
		h.top = h.cur - historyRows + 1
	}
	for i := h.top; i < min(h.top+historyRows, len(h.shown)); i++ {
		e := h.list[h.shown[i]]
		body = append(body, h.row(m, e, i == h.cur, inner))
	}
	if n := len(h.shown); n > historyRows {
		body = append(body, t.Faint.Render(itoa(h.cur+1)+" de "+itoa(n)))
	}
	// La consulta completa de la elegida.
	if e := h.current(); e != nil {
		body = append(body, "", t.Section.Render("Consulta"))
		lines := strings.Split(e.SQL, "\n")
		for i, l := range lines {
			if i == 6 {
				body = append(body, t.Faint.Render(theme.GlyphMore+" "+plural(len(lines)-6, "línea más", "líneas más")))
				break
			}
			body = append(body, t.Text.Render(cut(strings.ReplaceAll(l, "\t", "  "), inner)))
		}
	}
	return title, body, cw
}

// row es una línea de la lista: estado, consulta en una línea, base, cuándo
// y cuántas veces.
func (h *historyModal) row(m *Model, e config.QueryEntry, sel bool, w int) string {
	t := m.th
	mark := t.Success.Render(theme.GlyphCheck)
	if e.Err != "" {
		mark = t.Danger.Render(theme.GlyphError)
	}
	meta := ago(m.now.Sub(e.At))
	if e.Err == "" {
		meta = plural(int(e.Rows), "fila", "filas") + "  " + meta
	}
	if e.Count > 1 {
		meta += "  ×" + itoa(e.Count)
	}
	if h.all {
		meta = e.DB + "  " + meta
	}
	sql := strings.Join(strings.Fields(e.SQL), " ")
	room := max(w-4-runeLen(meta), 8)
	text := cut(sql, room)
	pad := strings.Repeat(" ", max(w-4-runeLen(text)-runeLen(meta), 1))
	line := text + pad + meta
	if sel {
		return mark + " " + t.Selected.Render(" "+line+" ")
	}
	return mark + "  " + t.Text.Render(text) + pad + t.Faint.Render(meta)
}

func (h *historyModal) hints(m *Model) string {
	scope := "todas las bases"
	if h.all {
		scope = "solo esta base"
	}
	return m.th.Hints(theme.GlyphEnter, "al editor", "tab", scope, "supr", "borrar", "esc", "cerrar")
}
