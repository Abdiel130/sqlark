// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package ddlform

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/Abdiel130/sqlark/internal/theme"
	"github.com/Abdiel130/sqlark/internal/tui/fx"
)

// pickItem es una opción de una lista: value es lo que se guarda, label lo
// que se ve y detail un dato apagado al lado.
type pickItem struct{ value, label, detail string }

// picker elige una opción de una lista larga (cotejamientos, motores,
// reglas): se filtra escribiendo.
type picker struct {
	title  string
	items  []pickItem
	filter input
	cur    int
	done   func(value string)
}

func newPicker(title string, items []pickItem, current string, done func(string)) *picker {
	p := &picker{title: title, items: items, done: done}
	for i, it := range items {
		if it.value == current {
			p.cur = i
		}
	}
	return p
}

func (p *picker) visible() []int {
	q := strings.ToLower(strings.TrimSpace(p.filter.value()))
	var out []int
	for i, it := range p.items {
		if q == "" || strings.Contains(strings.ToLower(it.label+" "+it.detail), q) {
			out = append(out, i)
		}
	}
	return out
}

// key devuelve true cuando la lista se cierra.
func (p *picker) key(k tea.KeyPressMsg) bool {
	vis := p.visible()
	pos := 0
	for i, idx := range vis {
		if idx == p.cur {
			pos = i
		}
	}
	switch k.String() {
	case "esc":
		return true
	case "enter":
		if len(vis) > 0 {
			p.done(p.items[vis[pos]].value)
		}
		return true
	case "up", "ctrl+p":
		if len(vis) > 0 {
			p.cur = vis[max(pos-1, 0)]
		}
	case "down", "ctrl+n":
		if len(vis) > 0 {
			p.cur = vis[min(pos+1, len(vis)-1)]
		}
	case "pgup":
		if len(vis) > 0 {
			p.cur = vis[max(pos-10, 0)]
		}
	case "pgdown":
		if len(vis) > 0 {
			p.cur = vis[min(pos+10, len(vis)-1)]
		}
	default:
		if p.filter.key(k) {
			if v := p.visible(); len(v) > 0 {
				p.cur = v[0]
			}
		}
	}
	return false
}

func (p *picker) view(th theme.Theme, w, h int) []string {
	t := th
	out := []string{
		t.Section.Render(strings.ToUpper(p.title)),
		p.filter.view(th, w, true, "escribe para filtrar", "", th.P.Raised),
	}
	vis := p.visible()
	rows := max(h-3, 3)
	pos := 0
	for i, idx := range vis {
		if idx == p.cur {
			pos = i
		}
	}
	start := max(0, min(pos-rows/2, len(vis)-rows))
	for i := start; i < len(vis) && i < start+rows; i++ {
		it := p.items[vis[i]]
		label := it.label
		line := "  " + t.Text.Render(cut(label, w/2))
		if it.detail != "" {
			line += "  " + t.Faint.Render(cut(it.detail, w/2-4))
		}
		if vis[i] == p.cur {
			line = t.Accent.Render(theme.GlyphCursor+" ") + t.Bright.Render(cut(label, w/2))
			if it.detail != "" {
				line += "  " + t.Muted.Render(cut(it.detail, w/2-4))
			}
			line = fx.Fill(line, th.P.Raised, w)
		}
		out = append(out, line)
	}
	if len(vis) == 0 {
		out = append(out, t.Faint.Render("  nada coincide"))
	}
	return out
}
