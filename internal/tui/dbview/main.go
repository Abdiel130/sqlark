// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package dbview

import (
	"strings"

	"github.com/Abdiel130/sqlark/internal/theme"
	"github.com/Abdiel130/sqlark/internal/tui/fx"
)

// mainLines dibuja el panel de la tabla: título, pestañas, contenido y, en
// Datos, los cambios pendientes y la barra de consulta.
func (m *Model) mainLines(g geom) []string {
	w, h := g.main.w, g.main.h
	if m.consoleOn {
		return m.consoleLines(g.main)
	}
	out := make([]string, h)
	v := m.view()
	put := func(y int, s string) {
		if i := y - g.main.y; i >= 0 && i < h {
			out[i] = s
		}
	}
	putBlock := func(r rect, lines []string) {
		for i, l := range lines {
			if i < r.h {
				put(r.y+i, l)
			}
		}
	}
	put(g.titleY, m.titleLine(v, w))
	put(g.tabsY, m.tabsLine(v, w))
	put(g.lineY, m.tabRule(g, w))

	switch {
	case v == nil:
		putBlock(g.content, m.centered(g.content, []string{
			m.th.Muted.Render("Elige una tabla a la izquierda"),
		}))
	case m.tab == tabData:
		var grid, rec []string
		if g.grid.w > 0 {
			grid = m.gridLines(v, g.grid)
		}
		if g.rec.w > 0 {
			rec = m.recordLines(v, g.rec, g.grid.w == 0)
		}
		sep := theme.Fg(m.th.P.Line).Render(theme.GlyphGuide)
		for i := range g.content.h {
			var l string
			switch {
			case grid != nil && rec != nil:
				l = grid[i] + " " + sep + " " + rec[i]
			case grid != nil:
				l = grid[i]
			case rec != nil:
				l = rec[i]
			}
			put(g.content.y+i, l)
		}
		put(g.stripY, m.stripLine(v, w))
		put(g.barY, m.barLine(v, w))
	default:
		putBlock(g.content, m.listLines(v, m.tab, g.content))
	}
	for i := range out {
		out[i] = fx.PadRight(out[i], w)
	}
	return out
}

// centered pone unas líneas al centro de un rectángulo.
func (m *Model) centered(r rect, lines []string) []string {
	out := make([]string, 0, r.h)
	top := max((r.h-len(lines))/2-1, 0)
	for range top {
		out = append(out, "")
	}
	for _, l := range lines {
		pad := max((r.w-ansiWidth(l))/2, 0)
		out = append(out, strings.Repeat(" ", pad)+l)
	}
	return out
}

// titleLine: la tabla, su comentario y los números que importan.
func (m *Model) titleLine(v *tableView, w int) string {
	t := m.th
	if v == nil {
		return t.Faint.Render("ninguna tabla")
	}
	glyph := theme.GlyphTable
	info := m.tableInfo(v.name)
	if info != nil && info.View {
		glyph = theme.GlyphView
	}
	left := t.Faint.Render(glyph) + " " + t.Title.Render(v.name)
	var stats []string
	switch {
	case v.schema == nil && v.schemaErr == nil:
		stats = append(stats, t.Accent.Render(theme.Spin(m.now.Sub(v.since)))+" "+t.Muted.Render("abriendo"))
	case v.res != nil:
		rows := v.totalText() + " filas"
		if v.res.Total == 1 && !v.res.More {
			rows = "1 fila"
		}
		if v.where != "" && info != nil && info.Rows >= 0 {
			rows = v.totalText() + " de " + grouped(info.Rows) + " filas"
		}
		if v.loading {
			rows = t.Accent.Render(theme.Spin(m.now.Sub(v.since))) + " " + t.Muted.Render(rows)
		} else {
			rows = t.Muted.Render(rows)
		}
		stats = append(stats, rows, t.Faint.Render(itoa(len(v.schema.Columns))+" columnas"))
		if ms := v.res.Elapsed.Milliseconds(); ms > 0 {
			stats = append(stats, t.Faint.Render(itoa(int(ms))+" ms"))
		} else {
			stats = append(stats, t.Faint.Render("<1 ms"))
		}
	}
	if v.schema != nil && !m.o.ReadOnly {
		if why := v.readOnly(); why != "" {
			stats = append([]string{t.Warn.Render(why)}, stats...)
		}
	}
	right := strings.Join(stats, t.Faint.Render("  "+theme.GlyphDot+"  "))
	// El comentario de la tabla, si cabe.
	if v.schema != nil && v.schema.Table.Comment != "" {
		room := w - ansiWidth(left) - ansiWidth(right) - 6
		if room > 12 {
			left += t.Faint.Render("  " + cut(v.schema.Table.Comment, room))
		}
	}
	for ansiWidth(left)+ansiWidth(right)+2 > w && len(stats) > 1 {
		stats = stats[:len(stats)-1]
		right = strings.Join(stats, t.Faint.Render("  "+theme.GlyphDot+"  "))
	}
	return spread(left, right, w)
}

// tabLabel es el texto de una pestaña: número, nombre y cuántos elementos tiene.
func (m *Model) tabLabel(v *tableView, i tab, w int) (num, name, count string) {
	if w >= 72 {
		num = itoa(int(i)+1) + " "
	}
	name = tabNames[i]
	if w >= 96 && v != nil && v.schema != nil {
		switch i {
		case tabColumns:
			count = " " + itoa(len(v.schema.Columns))
		case tabIndexes:
			count = " " + itoa(len(v.schema.Indexes))
		case tabRelations:
			count = " " + itoa(len(v.schema.Relations))
		}
	}
	return num, name, count
}

// tabSlot devuelve dónde empieza (relativo al panel) y cuánto mide una pestaña.
func (m *Model) tabSlot(g geom, i tab) (x, w int) {
	v := m.view()
	for j := range tabCount {
		num, name, count := m.tabLabel(v, j, g.main.w)
		lw := runeLen(num + name + count)
		if j == i {
			return x, lw
		}
		x += lw + 3
	}
	return 0, 0
}

func (m *Model) tabsLine(v *tableView, w int) string {
	t := m.th
	var b strings.Builder
	for i := range tabCount {
		num, name, count := m.tabLabel(v, i, w)
		if i > 0 {
			b.WriteString("   ")
		}
		b.WriteString(t.Faint.Render(num))
		if i == m.tab {
			b.WriteString(t.Bright.Render(name))
		} else {
			b.WriteString(t.Muted.Render(name))
		}
		b.WriteString(t.Faint.Render(count))
	}
	return fx.PadRight(b.String(), w)
}

// underline es la posición del subrayado ámbar: se desliza de la pestaña
// anterior a la nueva.
func (m *Model) underline(g geom) (x, w int) {
	x, w = m.tabSlot(g, m.tab)
	if age := m.now.Sub(m.tabAt); age < fx.Dur(tabDur) && m.tabX0[1] > 0 {
		k := fx.OutCubic(fx.Progress(age, 0, fx.Dur(tabDur)))
		x = int(fx.Lerp(float64(m.tabX0[0]), float64(x), k) + 0.5)
		w = int(fx.Lerp(float64(m.tabX0[1]), float64(w), k) + 0.5)
	}
	return x, w
}

func (m *Model) tabRule(g geom, w int) string {
	p := m.th.P
	x, uw := m.underline(g)
	hi := p.Amber
	if m.focus == focusTables {
		hi = p.Amber.Mix(p.Line, 0.55)
	}
	x = min(max(x, 0), w)
	uw = min(uw, w-x)
	return theme.Fg(p.Line).Render(strings.Repeat(theme.GlyphHorizon, x)) +
		theme.Fg(hi).Render(strings.Repeat(theme.GlyphHorizonHi, uw)) +
		theme.Fg(p.Line).Render(strings.Repeat(theme.GlyphHorizon, max(w-x-uw, 0)))
}

// stripLine es el renglón sobre la barra: cambios sin guardar o el error de
// la consulta.
func (m *Model) stripLine(v *tableView, w int) string {
	t := m.th
	switch {
	case v.resErr != nil:
		return t.Danger.Render(theme.GlyphError+" ") + t.Text.Render(cut(v.resErr.Error(), w-24)) + t.Faint.Render("   / corregir")
	case v.applying:
		return t.Accent.Render(theme.Spin(m.now.Sub(v.since))) + " " + t.Muted.Render("guardando cambios…")
	case v.pend.count() > 0:
		n := v.pend.count()
		save := "guardar"
		if m.o.Production {
			save = "revisar y guardar"
		}
		return t.Warn.Render(theme.GlyphEdited+" "+plural(n, "cambio sin guardar", "cambios sin guardar")) +
			"   " + m.hints("@base.save", save, "@datos.undo", "deshacer")
	}
	return ""
}
