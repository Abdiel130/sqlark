// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package dbview

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/Abdiel130/sqlark/internal/theme"
	"github.com/Abdiel130/sqlark/internal/tui/fx"
)

// Composición (de arriba abajo):
//
//	0       encabezado: marca › conexión › base, motor y avisos
//	1       horizonte de marca
//	2       pestañas de trabajo (sobre el panel de la tabla)
//	3..h-3  cuerpo: tablas │ tabla elegida (título, pestañas internas,
//	        contenido, cambios pendientes y barra de consulta)
//	h-2     aire
//	h-1     teclas que sirven ahora, y avisos
//
// En terminales angostas se ve un solo panel a la vez y tab cambia entre ellos.

const (
	bodyTop = 3
	narrowW = 84 // por debajo, un solo panel
)

type rect struct{ x, y, w, h int }

func (r rect) has(x, y int) bool { return x >= r.x && x < r.x+r.w && y >= r.y && y < r.y+r.h }

// geom es la geometría de la pantalla: la usan el dibujo y el ratón.
type geom struct {
	single  bool
	strip   rect // franja de pestañas de trabajo
	side    rect // w=0: oculto
	sep     int  // columna del separador (-1: no hay)
	main    rect
	titleY  int
	tabsY   int
	lineY   int
	content rect // contenido de la pestaña
	grid    rect // rejilla de datos (w=0: la ficha ocupa todo)
	rec     rect // ficha del registro (w=0: cerrada)
	stripY  int  // cambios pendientes o error (-1: no hay)
	barY    int  // barra de consulta (-1: no hay)
}

func (m *Model) sideWidth() int {
	w := m.st().Appearance.SidebarWidth
	if w <= 0 {
		w = min(max(m.w*22/100, 24), 34)
	}
	if m.w < 110 {
		w = min(w, 26)
	}
	return min(max(w, 18), max(m.w/2, 18))
}

func (m *Model) geom() geom {
	g := geom{sep: -1, stripY: -1, barY: -1}
	bodyH := max(m.h-bodyTop-2, 1)
	if m.w < narrowW {
		g.single = true
		full := rect{1, bodyTop, max(m.w-2, 1), bodyH}
		if m.focus == focusTables {
			g.side = full
		} else {
			g.main = full
		}
	} else {
		sw := m.sideWidth()
		g.side = rect{1, bodyTop, sw, bodyH}
		g.sep = 1 + sw + 1
		g.main = rect{g.sep + 2, bodyTop, max(m.w-g.sep-3, 1), bodyH}
	}
	g.strip = rect{1, bodyTop - 1, max(m.w-2, 1), 1}
	if !g.single {
		g.strip = rect{g.main.x, bodyTop - 1, g.main.w, 1}
	}
	if g.main.w == 0 {
		return g
	}
	mr := g.main
	g.titleY, g.tabsY, g.lineY = mr.y, mr.y+1, mr.y+2
	top := mr.y + 4
	if mr.h < 16 {
		top = mr.y + 3
	}
	bottom := mr.y + mr.h
	if m.tab == tabData {
		g.barY = bottom - 1
		g.stripY = bottom - 2
		bottom = g.stripY
	}
	g.content = rect{mr.x, top, mr.w, max(bottom-top, 1)}
	g.grid = g.content
	if v := m.view(); v != nil && v.vertical && m.tab == tabData {
		g.rec, g.grid = g.content, rect{}
	} else if m.record && m.tab == tabData {
		if g.content.w >= 100 {
			rw := min(max(g.content.w*38/100, 34), 56)
			g.rec = rect{g.content.x + g.content.w - rw, g.content.y, rw, g.content.h}
			g.grid = rect{g.content.x, g.content.y, g.content.w - rw - 3, g.content.h}
		} else {
			g.rec = g.content
			g.grid = rect{}
		}
	}
	return g
}

// clamp mantiene los cursores visibles después de cada cambio.
func (m *Model) clamp() {
	if m.w <= 0 || m.h <= 0 {
		return
	}
	g := m.geom()
	// Lista de tablas.
	lh := max(g.side.h-3, 1)
	if g.side.w == 0 {
		lh = max(m.h-bodyTop-5, 1)
	}
	s := &m.side
	const margin = 2
	if s.cur-margin < s.off {
		s.off = max(s.cur-margin, 0)
	}
	if s.cur+margin >= s.off+lh {
		s.off = s.cur + margin - lh + 1
	}
	s.off = max(min(s.off, len(s.rows)-lh), 0)

	if m.consoleOn && g.main.w > 0 {
		m.clampConsole(g)
		return
	}
	v := m.view()
	if v == nil || v.schema == nil {
		return
	}
	n := v.rowCount()
	v.row = min(max(v.row, 0), max(n-1, 0))
	v.col = min(max(v.col, 0), max(len(v.schema.Columns)-1, 0))
	if g.grid.w > 0 {
		rh := max(g.grid.h-2, 1)
		if v.row < v.rowOff {
			v.rowOff = v.row
		}
		if v.row >= v.rowOff+rh {
			v.rowOff = v.row - rh + 1
		}
		v.rowOff = max(min(v.rowOff, n-rh), 0)
		m.fitCols(v, g.grid.w)
	}
	for t := tabColumns; t < tabCount; t++ {
		total := m.listLen(v, t)
		v.lcur[t] = min(max(v.lcur[t], 0), max(total-1, 0))
		h := max(g.content.h-2, 1)
		if t == tabDDL {
			h = g.content.h
			v.loff[t] = min(max(v.loff[t], 0), max(total-h, 0))
			continue
		}
		if v.lcur[t] < v.loff[t] {
			v.loff[t] = v.lcur[t]
		}
		if v.lcur[t] >= v.loff[t]+h {
			v.loff[t] = v.lcur[t] - h + 1
		}
		v.loff[t] = max(min(v.loff[t], total-h), 0)
	}
}

// Lines dibuja la vista completa: exactamente h líneas de w columnas.
func (m *Model) Lines() []string {
	if m.w <= 0 || m.h <= 0 {
		return nil
	}
	g := m.geom()
	out := make([]string, 0, m.h)
	out = append(out, m.header(), fx.HeaderHorizon.Line(m.w, m.th.P),
		strings.Repeat(" ", g.strip.x)+m.tabStrip(g.strip.w))
	bodyH := max(m.h-bodyTop-2, 1)
	var side, main []string
	if g.side.w > 0 {
		side = m.sideLines(g.side)
	}
	if g.main.w > 0 {
		main = m.mainLines(g)
	}
	sepCol := m.th.P.Line
	if m.drag.kind == dragResize {
		sepCol = m.th.P.Amber
	}
	sep := theme.Fg(sepCol).Render(theme.GlyphGuide)
	for i := range bodyH {
		switch {
		case g.single && g.side.w > 0:
			out = append(out, " "+side[i])
		case g.single:
			out = append(out, " "+main[i])
		default:
			out = append(out, " "+side[i]+" "+sep+" "+main[i])
		}
	}
	out = append(out, "", m.footer())
	lines := fx.Fit(strings.Join(out, "\n"), m.w, m.h)
	lines = m.completeOverlay(g, lines)
	if m.edit != nil {
		lines = m.edit.overlay(m, g, lines)
	}
	if m.modal != nil {
		lines = m.overlay(lines)
	}
	return lines
}

func (m *Model) header() string {
	t := m.th
	p := t.P
	sep := t.Faint.Render("  " + theme.GlyphArrow + "  ")
	left := " " + t.Accent.Render(theme.GlyphMark) + " " + t.Wordmark() + sep +
		t.Muted.Render(m.o.Conn)
	if m.o.Database != "" {
		left += sep + t.Bright.Render(m.o.Database)
	}
	var parts []string
	if m.o.Server != "" || m.o.Engine != "" {
		srv := m.o.Server
		if srv == "" {
			srv = m.o.Engine
		}
		parts = append(parts, theme.Fg(p.Engine(m.o.Engine)).Bold(true).Render(theme.GlyphConn)+" "+t.Muted.Render(srv))
	}
	switch {
	case m.o.ReadOnly:
		parts = append(parts, t.Warn.Render("solo lectura"))
	case m.o.Production:
		parts = append(parts, t.Danger.Render("producción"))
	}
	if m.o.Demo {
		parts = append(parts, t.Warn.Render("datos de ejemplo"))
	}
	right := strings.Join(parts, t.Faint.Render("  "+theme.GlyphDot+"  ")) + " "
	for len(parts) > 0 && ansi.StringWidth(left)+ansi.StringWidth(right)+2 > m.w {
		parts = parts[:len(parts)-1]
		right = strings.Join(parts, t.Faint.Render("  "+theme.GlyphDot+"  ")) + " "
	}
	return spread(left, right, m.w)
}

// spread pone left a la izquierda y right a la derecha en w columnas.
func spread(left, right string, w int) string {
	gap := w - ansi.StringWidth(left) - ansi.StringWidth(right)
	if gap < 1 {
		return fx.PadRight(left, w)
	}
	return left + strings.Repeat(" ", gap) + right
}

func cutANSI(s string, w int) string { return ansi.Truncate(s, max(w, 0), "") }

func ansiWidth(s string) int { return ansi.StringWidth(s) }

// --- Pie ---------------------------------------------------------------------

// footer muestra las teclas que sirven ahora mismo, de la más útil a la
// menos: las que no caben se omiten. A la derecha, los avisos.
func (m *Model) footer() string {
	t := m.th
	pairs := m.footerHints()
	right := m.hints("@base.help", "ayuda", "@base.leave", "volver")
	if s := m.toastView(); s != "" {
		right = s
	}
	room := m.w - ansi.StringWidth(right) - 4
	var parts []string
	used := 0
	for i := 0; i+1 < len(pairs); i += 2 {
		h := t.Hint(m.keys().Expand(pairs[i]), pairs[i+1])
		w := ansi.StringWidth(h)
		if used > 0 {
			w += 3
		}
		if used+w > room {
			break
		}
		parts = append(parts, h)
		used += w
	}
	return spread(" "+strings.Join(parts, "   "), right+" ", m.w)
}

func (m *Model) footerHints() []string {
	v := m.view()
	switch {
	case m.edit != nil && m.edit.readOnly:
		return []string{"↑↓", "recorrer", "esc", "cerrar"}
	case m.edit != nil && m.edit.area != nil:
		h := []string{"ctrl+s", "listo", "esc", "cancelar", "ctrl+f", "formatear"}
		if m.edit.nullable {
			h = append(h, "ctrl+n", "NULL")
		}
		return h
	case m.edit != nil:
		h := []string{theme.GlyphEnter, "listo", "tab", "siguiente", "esc", "cancelar"}
		if len(m.edit.opts) > 0 {
			h = append(h, "↑↓", "opciones")
		}
		if m.edit.nullable {
			h = append(h, "ctrl+n", "NULL")
		}
		return h
	case m.modal != nil:
		return nil
	case m.consoleOn && m.focus == focusMain && m.console.onResults:
		return []string{"↑↓←→", "mover", "c", "copiar", "C", "fila", "@resultados.prev @resultados.next", "otro resultado", "esc", "editor", "@base.console", "cerrar consola"}
	case m.consoleOn && m.focus == focusMain:
		h := []string{"@consola.run", "ejecutar", "@consola.run_all", "todo", "@consola.preview", "vista previa", "@base.history", "historial"}
		if len(m.console.out) > 0 {
			h = append(h, "esc", "resultados")
		}
		return append(h, "shift+tab", "tablas", "@base.console", "cerrar consola")
	case m.focus == focusBar:
		return []string{theme.GlyphEnter, "aplicar", "tab", "completar/siguiente", "↑↓", "historial", "esc", "cancelar"}
	case m.focus == focusTables && m.side.searching:
		return []string{"↑↓", "elegir", theme.GlyphEnter, "abrir", "ctrl+" + theme.GlyphEnter, "en otra pestaña", "esc", "cancelar"}
	case m.focus == focusTables:
		return []string{theme.GlyphEnter, "abrir", "@tablas.open_tab", "en otra pestaña", "@tablas.search", "buscar", "@tablas.sort_next", "orden", "@tablas.pin", "fijar", "@tablas.move_up @tablas.move_down", "mover", "tab", "datos", "@base.new_tab", "pestaña nueva"}
	case v == nil:
		return []string{"tab", "tablas", "@base.new_tab", "pestaña nueva", "@base.console", "consola SQL"}
	case m.tab == tabData:
		var h []string
		if v.pend.count() > 0 {
			h = append(h, "@base.save", "guardar", "@datos.undo", "deshacer")
		}
		if n := len(v.sel); n > 0 {
			h = append(h, "@datos.copy", "copiar "+plural(n, "columna", "columnas"), "@datos.copy_row", "copiar fila", "esc", "quitar selección")
		}
		if v.vertical {
			h = append(h, "←→", "fila", "↑↓", "columna")
		}
		if c := m.curColumn(v); c != nil && c.Ref != nil {
			h = append(h, "@datos.follow", "abrir "+c.Ref.Table)
		}
		if v.vertical {
			h = append(h, theme.GlyphEnter, "editar", "@datos.vertical", "ver tabla", "@datos.filter", "filtrar", "@datos.filter_value", "este valor", "@datos.copy", "copiar")
		} else {
			h = append(h, theme.GlyphEnter, "editar", "@datos.filter", "filtrar", "@datos.filter_value", "este valor", "@datos.copy", "copiar", "shift+←→", "elegir columnas")
		}
		if v.where != "" {
			h = append(h, "@datos.clear_filter", "quitar filtro")
		}
		h = append(h, m.backHint()...)
		h = append(h, "@datos.new_row", "nueva", "@datos.delete_row", "borrar", "@datos.sort", "ordenar")
		if !v.vertical {
			h = append(h, "@datos.vertical", "registro", "@datos.record", "ficha")
		}
		return h
	case m.tab == tabColumns:
		return append([]string{theme.GlyphEnter, "ver en datos", "↑↓", "mover", "@estructura.copy", "copiar"}, append(m.backHint(), "tab", "tablas")...)
	case m.tab == tabRelations:
		return append([]string{theme.GlyphEnter, "abrir en pestaña", "↑↓", "mover"}, append(m.backHint(), "tab", "tablas")...)
	case m.tab == tabDDL:
		return []string{"↑↓", "desplazar", "@estructura.copy", "copiar DDL", "tab", "tablas"}
	}
	return []string{"↑↓", "mover", "@estructura.copy", "copiar", "tab", "tablas"}
}

// backHint es «< volver a …» si la pestaña se abrió desde otra.
func (m *Model) backHint() []string {
	if i := m.tabIndex(m.opener); i >= 0 {
		name := m.tabs[i].table
		if name == "" {
			name = "la anterior"
		}
		back := "@datos.back"
		if m.tab != tabData {
			back = "@estructura.back"
		}
		return []string{back, "volver a " + name}
	}
	return nil
}

// hints es t.Hints con las teclas «@pantalla.acción» cambiadas por las
// que están en uso, así la ayuda sigue a los atajos del usuario.
func (m *Model) hints(pairs ...string) string {
	for i := 0; i < len(pairs); i += 2 {
		pairs[i] = m.keys().Expand(pairs[i])
	}
	return m.th.Hints(pairs...)
}

func (m *Model) toastView() string {
	if m.toast.text == "" {
		return ""
	}
	age := m.now.Sub(m.toast.at)
	dur := m.toast.dur()
	if age >= dur {
		return ""
	}
	p := m.th.P
	icon, col := theme.GlyphDot, p.Sky
	switch m.toast.kind {
	case toastOK:
		icon, col = theme.GlyphCheck, p.Sage
	case toastWarn:
		icon, col = "!", p.Gold
	case toastErr:
		icon, col = theme.GlyphError, p.Red
	}
	text := m.toast.text
	if maxW := max(m.w*3/5, 20); ansi.StringWidth(text) > maxW {
		text = ansi.Truncate(text, maxW, theme.GlyphMore)
	}
	k := fx.Progress(age, 0, fx.Dur(fadeDur)) * (1 - fx.Progress(age, dur-fx.Dur(fadeDur)*2, fx.Dur(fadeDur)*2))
	return theme.Fg(p.Ink.Mix(col, k)).Bold(true).Render(icon) + " " + theme.Fg(p.Ink.Mix(p.Text, k)).Render(text)
}
