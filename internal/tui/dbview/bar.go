// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package dbview

import (
	"regexp"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/Abdiel130/sqlark/internal/tui/fx"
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
			ghost = m.completion(v, s.field)
		}
		b.WriteString(in.view(t, s.w, active, ph, ghost, bg))
		x = s.x + s.w
	}
	return fx.Fill(b.String(), p.Surface, w)
}

// completion sugiere cómo terminar la palabra del cursor: un nombre de
// columna o, después de «columna = '», un valor del enum.
func (m *Model) completion(v *tableView, field int) string {
	if v.schema == nil || field == 2 {
		return ""
	}
	in := v.field(field)
	if in.pos != len(in.r) {
		return ""
	}
	text := in.value()
	if field == 0 {
		if mm := enumRe.FindStringSubmatch(text); mm != nil {
			if c := v.schema.Col(mm[1]); c >= 0 {
				col := v.schema.Columns[c]
				opts := col.Enum
				if col.Kind == KindBool {
					opts = []string{"1", "0"}
				}
				for _, o := range opts {
					if strings.HasPrefix(strings.ToLower(o), strings.ToLower(mm[2])) && len(o) > len(mm[2]) {
						return o[len(mm[2]):] + "'"
					}
				}
			}
			return ""
		}
	}
	word := in.word()
	if word == "" {
		return ""
	}
	lw := strings.ToLower(word)
	for _, c := range v.schema.Columns {
		if strings.HasPrefix(strings.ToLower(c.Name), lw) && len(c.Name) > len(word) {
			return c.Name[len(word):]
		}
	}
	if field == 0 {
		for _, kw := range []string{"and", "or", "like", "is null", "is not null", "not like", "in ("} {
			if strings.HasPrefix(kw, lw) && len(kw) > len(word) {
				return kw[len(word):]
			}
		}
	}
	return ""
}

var enumRe = regexp.MustCompile(`(\w+)\s*(?:=|!=|<>)\s*'([^']*)$`)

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
	switch k.String() {
	case "esc":
		v.whereIn.set(v.where)
		v.orderIn.set(v.order)
		v.limitIn.set(strconv.Itoa(v.limit))
		m.focus = focusMain
	case "enter":
		return m.applyBar(v)
	case "tab":
		if gh := m.completion(v, m.barField); gh != "" {
			in.insert(gh)
			return nil
		}
		next(1)
	case "shift+tab":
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
		in.key(k)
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
