// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package dbview

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/Abdiel130/sqlark/internal/tui/fx"
	"github.com/Abdiel130/sqlark/internal/tui/suggest"
)

// La barra de consulta rápida, abajo de los datos: el where, el orden y el
// límite, siempre a la vista. «/» en los datos entra al where; tab completa
// nombres de columna (y valores de un enum) o pasa al siguiente campo;
// ↑↓ recorren los filtros usados.

// barSlot es un campo de la barra: su etiqueta y dónde va (relativo al panel).
type barSlot struct {
	field   int
	label   string
	labelX  int
	x, w    int
	example string
}

func (m *Model) barSlots(w int) []barSlot {
	const limitW = 6
	orderW := min(max(w/6, 12), 22)
	withOrder := w >= 72
	right := w - 1
	var out []barSlot
	limit := barSlot{field: 2, label: "límite", w: limitW, example: itoa(defaultLimit)}
	limit.x = right - limitW
	limit.labelX = limit.x - runeLen(limit.label) - 1
	right = limit.labelX - 3
	var order barSlot
	if withOrder {
		order = barSlot{field: 1, label: "orden", w: orderW, example: "columna desc"}
		order.x = right - orderW
		order.labelX = order.x - runeLen(order.label) - 1
		right = order.labelX - 3
	}
	where := barSlot{field: 0, label: "where", labelX: 1, example: "id = 1  ·  estado = 'activa'  ·  nombre like 'ana%'"}
	where.x = where.labelX + runeLen(where.label) + 1
	where.w = max(right-where.x, 6)
	out = append(out, where)
	if withOrder {
		out = append(out, order)
	}
	return append(out, limit)
}

func (m *Model) barLine(v *tableView, w int) string {
	t := m.th
	p := t.P
	focused := m.focus == focusBar
	var b strings.Builder
	x := 0
	for _, s := range m.barSlots(w) {
		b.WriteString(strings.Repeat(" ", max(s.labelX-x, 0)))
		active := focused && m.barField == s.field
		label := t.Faint
		switch {
		case active:
			label = t.Key
		case s.field == 0 && v.where != "", s.field == 1 && v.order != "":
			label = t.Accent
		}
		b.WriteString(label.Render(s.label) + " ")
		bg := p.Surface
		if active {
			bg = p.Raised
		}
		in := v.field(s.field)
		ph := s.example
		if s.field == 0 && !focused {
			ph = "/ filtrar   " + s.example
		}
		ghost := ""
		if active {
			ghost = m.barGhost()
		}
		b.WriteString(in.view(t, s.w, active, ph, ghost, bg))
		x = s.x + s.w
	}
	return fx.Fill(b.String(), p.Surface, w)
}

func (m *Model) barKey(k tea.KeyPressMsg) tea.Cmd {
	v := m.view()
	if v == nil || m.tab != tabData {
		m.focus = focusMain
		return nil
	}
	fields := []int{}
	g := m.geom()
	for _, s := range m.barSlots(g.main.w) {
		fields = append(fields, s.field)
	}
	next := func(d int) {
		i := 0
		for j, f := range fields {
			if f == m.barField {
				i = j
			}
		}
		m.barField = fields[((i+d)%len(fields)+len(fields))%len(fields)]
		in := v.field(m.barField)
		in.pos = len(in.r)
	}
	in := v.field(m.barField)
	key := k.String()
	if manual(key) {
		return m.barSuggest(true)
	}
	if m.openFor(m.barTarget()) {
		switch m.complete.pop.Key(key) {
		case suggest.Accept:
			return m.barAccept()
		case suggest.Handled, suggest.Dismiss:
			return nil
		}
	}
	switch key {
	case "esc":
		m.ac().close()
		v.whereIn.set(v.where)
		v.orderIn.set(v.order)
		v.limitIn.set(strconv.Itoa(v.limit))
		m.focus = focusMain
	case "enter":
		m.ac().close()
		return m.applyBar(v)
	case "tab":
		// Con la lista cerrada, Tab después de una palabra la completa.
		if m.barField != 2 && in.word() != "" && in.pos == len(in.r) {
			cmd := m.barSuggest(true)
			if m.openFor(m.barTarget()) && m.complete.pop.Ready() {
				if len(m.complete.pop.Result().Items) == 1 {
					return tea.Batch(cmd, m.barAccept())
				}
				return cmd
			}
		}
		m.ac().close()
		next(1)
	case "shift+tab":
		m.ac().close()
		next(-1)
	case "up":
		if m.barField == 0 && len(m.history) > 0 {
			m.histPos = max(m.histPos-1, 0)
			v.whereIn.set(m.history[m.histPos])
		}
	case "down":
		if m.barField == 0 && len(m.history) > 0 {
			m.histPos = min(m.histPos+1, len(m.history))
			if m.histPos == len(m.history) {
				v.whereIn.set("")
			} else {
				v.whereIn.set(m.history[m.histPos])
			}
		}
	default:
		before, pos := in.value(), in.pos
		in.key(k)
		switch {
		case m.barField == 2:
		case in.value() != before && (invites(k) || keeps(k) && m.openFor(m.barTarget())):
			return m.barSuggest(invites(k))
		case in.value() != before, in.pos != pos:
			m.ac().close()
		}
	}
	return nil
}

// applyBar aplica lo escrito en la barra y vuelve a los datos.
func (m *Model) applyBar(v *tableView) tea.Cmd {
	v.where = strings.TrimSpace(v.whereIn.value())
	v.order = strings.TrimSpace(v.orderIn.value())
	if n, err := strconv.Atoi(strings.TrimSpace(v.limitIn.value())); err == nil && n > 0 {
		v.limit = n
	} else {
		m.notify("El límite debe ser un número mayor que cero", toastWarn)
	}
	v.limitIn.set(strconv.Itoa(v.limit))
	v.row, v.rowOff = 0, 0
	m.pushHistory(v.where)
	m.focus = focusMain
	return m.query(v, false)
}

func (m *Model) pushHistory(where string) {
	if where != "" {
		for i, h := range m.history {
			if h == where {
				m.history = append(m.history[:i:i], m.history[i+1:]...)
				break
			}
		}
		m.history = append(m.history, where)
		if len(m.history) > 50 {
			m.history = m.history[len(m.history)-50:]
		}
	}
	m.histPos = len(m.history)
}
