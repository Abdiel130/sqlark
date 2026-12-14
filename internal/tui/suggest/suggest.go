// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

// Package suggest es la lista flotante del autocompletado: muestra las
// sugerencias de internal/complete junto al cursor y se maneja con teclas,
// ratón y Tab. No sabe de dónde salen ni dónde se escriben: el campo que la
// usa le pasa el resultado, la posición del cursor y aplica lo elegido con
// Apply.
package suggest

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"

	"github.com/Abdiel130/sqlark/internal/complete"
	"github.com/Abdiel130/sqlark/internal/theme"
	"github.com/Abdiel130/sqlark/internal/tui/fx"
)

// Rows es lo más de sugerencias que se ven a la vez.
const Rows = 8

const (
	minWidth = 22
	maxWidth = 72
)

// Action es lo que pide hacer una tecla o un clic sobre la lista.
type Action int

const (
	// Pass: la lista no usa la tecla; la maneja el campo.
	Pass Action = iota
	// Handled: la lista usó la tecla (moverse); no hay nada más que hacer.
	Handled
	// Accept: escribir la sugerencia elegida (Selected).
	Accept
	// Dismiss: se cerró la lista; la tecla no hace nada más.
	Dismiss
)

// Popup es la lista. El valor cero está cerrado.
type Popup struct {
	res   complete.Result
	open  bool
	sel   int
	top   int
	moved bool // se eligió con flechas, ratón o rueda (Enter acepta)

	// Lo último que se dibujó, para el ratón.
	x, y, w, h int
	rows       int
}

// Open indica si la lista se ve.
func (p *Popup) Open() bool { return p.open && len(p.res.Items) > 0 }

// Moved indica que se eligió una sugerencia a propósito (con flechas, la
// rueda o el ratón): entonces Enter acepta en lugar de hacer lo suyo.
func (p *Popup) Moved() bool { return p.moved }

// Result es lo que muestra la lista.
func (p *Popup) Result() complete.Result { return p.res }

// Show abre la lista con r. Si la sugerencia elegida sigue en la lista, se
// queda elegida.
func (p *Popup) Show(r complete.Result) {
	keep := ""
	if p.open && p.sel < len(p.res.Items) {
		keep = p.res.Items[p.sel].Label
	}
	p.res, p.open = r, len(r.Items) > 0
	p.sel, p.top = 0, 0
	if keep != "" && p.moved {
		for i, it := range r.Items {
			if it.Label == keep {
				p.sel = i
				break
			}
		}
	}
	if p.sel == 0 {
		p.moved = false
	}
	p.scroll()
}

// Update cambia lo que muestra sin abrir la lista si está cerrada.
func (p *Popup) Update(r complete.Result) {
	if p.open {
		p.Show(r)
		return
	}
	p.res = r
}

// Close cierra la lista.
func (p *Popup) Close() {
	*p = Popup{}
}

// Ready indica que Tab tiene algo que escribir: la lista está abierta y lo
// escrito todavía no es la sugerencia elegida.
func (p *Popup) Ready() bool {
	it, ok := p.Selected()
	return ok && (p.moved || !Written(p.res, it))
}

// Selected es la sugerencia elegida.
func (p *Popup) Selected() (complete.Item, bool) {
	if !p.Open() || p.sel >= len(p.res.Items) {
		return complete.Item{}, false
	}
	return p.res.Items[p.sel], true
}

// Move mueve la elección d lugares, dando la vuelta en los extremos.
func (p *Popup) Move(d int) {
	n := len(p.res.Items)
	if n == 0 {
		return
	}
	p.sel = ((p.sel+d)%n + n) % n
	p.moved = true
	p.scroll()
}

func (p *Popup) page(d int) {
	n := len(p.res.Items)
	if n == 0 {
		return
	}
	p.sel = min(max(p.sel+d, 0), n-1)
	p.moved = true
	p.scroll()
}

func (p *Popup) scroll() {
	rows := min(Rows, len(p.res.Items))
	if p.sel < p.top {
		p.top = p.sel
	}
	if p.sel >= p.top+rows {
		p.top = p.sel - rows + 1
	}
	p.top = max(0, min(p.top, len(p.res.Items)-rows))
}

// Key maneja una tecla con la lista abierta. Tab acepta siempre; Enter, solo
// si se eligió con flechas o el ratón (si no, el campo hace lo suyo y la
// lista se cierra).
func (p *Popup) Key(k string) Action {
	if !p.Open() {
		return Pass
	}
	switch k {
	case "up":
		p.Move(-1)
	case "down":
		p.Move(1)
	case "pgup":
		p.page(-Rows)
	case "pgdown":
		p.page(Rows)
	case "tab":
		// Si lo escrito ya es la sugerencia, Tab hace lo suyo (pasar al
		// siguiente campo, sangrar).
		if it, ok := p.Selected(); ok && !p.moved && Written(p.res, it) {
			p.Close()
			return Pass
		}
		return Accept
	case "enter":
		if p.moved {
			return Accept
		}
		p.Close()
		return Pass
	case "esc":
		p.Close()
		return Dismiss
	default:
		return Pass
	}
	return Handled
}

// Written indica que lo escrito ya es la sugerencia completa.
func Written(r complete.Result, it complete.Item) bool {
	return r.Prefix != "" && strings.EqualFold(strings.TrimRight(it.Insert, " "), r.Prefix)
}

// Wheel mueve la elección con la rueda del ratón si (x, y) está sobre la
// lista.
func (p *Popup) Wheel(x, y, d int) bool {
	if _, in := p.Hit(x, y); !in {
		return false
	}
	p.Move(d)
	return true
}

// Hit dice qué sugerencia está en (x, y) de la pantalla (-1 si es el pie)
// y si el punto cae dentro de la lista.
func (p *Popup) Hit(x, y int) (int, bool) {
	if !p.Open() || x < p.x || x >= p.x+p.w || y < p.y || y >= p.y+p.h {
		return -1, false
	}
	row := y - p.y
	if row >= p.rows {
		return -1, true
	}
	return p.top + row, true
}

// Click maneja un clic: sobre una sugerencia, la elige y pide escribirla;
// fuera de la lista, la cierra y deja que el campo maneje el clic.
func (p *Popup) Click(x, y int) Action {
	i, in := p.Hit(x, y)
	if !in {
		if p.Open() {
			p.Close()
		}
		return Pass
	}
	if i >= 0 && i < len(p.res.Items) {
		p.sel, p.moved = i, true
		return Accept
	}
	return Handled
}

// --- Dibujo ------------------------------------------------------------------

// Overlay dibuja la lista sobre bg junto al cursor, que está en la columna
// cx y la fila cy de bg: debajo si cabe y si no arriba. Las filas entre top
// y bottom (sin incluir bottom) son las que puede ocupar.
func (p *Popup) Overlay(th theme.Theme, bg []string, cx, cy, top, bottom int) []string {
	if !p.Open() || len(bg) == 0 {
		return bg
	}
	screenW := ansi.StringWidth(bg[0])
	lines := p.render(th, min(maxWidth, screenW))
	h := len(lines)
	w := ansi.StringWidth(lines[0])
	y := cy + 1
	if y+h > bottom && cy-h >= top {
		y = cy - h
	}
	if y+h > bottom {
		// No cabe completa ni arriba ni abajo: se recorta en el lado más amplio.
		if cy-top > bottom-cy-1 {
			lines = lines[max(0, h-(cy-top)):]
			y = cy - len(lines)
		} else {
			lines = lines[:max(0, bottom-cy-1)]
		}
		h = len(lines)
	}
	// El texto de la lista empieza alineado con lo que se completa.
	x := cx - 3 - utf8.RuneCountInString(p.res.Prefix)
	x = max(0, min(x, screenW-w))
	p.x, p.y, p.w, p.h = x, y, w, h
	if h == 0 {
		return bg
	}
	return fx.Overlay(bg, strings.Join(lines, "\n"), x, y)
}

// render arma las líneas de la lista, todas del mismo ancho.
func (p *Popup) render(th theme.Theme, maxW int) []string {
	items := p.res.Items
	rows := min(Rows, len(items))
	p.rows = rows
	// Ancho: el de la etiqueta más larga a la vista más el detalle.
	lw, dw := 0, 0
	for _, it := range items[p.top : p.top+rows] {
		lw = max(lw, ansi.StringWidth(it.Label))
		dw = max(dw, ansi.StringWidth(it.Detail))
	}
	dw = min(dw, 24)
	w := 2 + 2 + lw + 2 + dw + 1
	if dw == 0 {
		w -= 2
	}
	w = max(minWidth, min(w, maxW))
	pal := th.P
	out := make([]string, 0, rows+1)
	for i := range rows {
		idx := p.top + i
		out = append(out, p.row(th, items[idx], idx == p.sel, w))
	}
	// Pie: la explicación de la elegida y cuántas hay.
	info := ""
	if it, ok := p.Selected(); ok {
		info = it.Info
	}
	count := strconv.Itoa(p.sel+1) + "/" + strconv.Itoa(len(items))
	room := w - 2 - ansi.StringWidth(count) - 2
	if ansi.StringWidth(info) > room {
		info = ansi.Truncate(info, max(room, 0), theme.GlyphMore)
	}
	foot := " " + theme.Fg(pal.Muted).Render(info)
	foot = fx.PadRight(foot, w-ansi.StringWidth(count)-1) + theme.Fg(pal.Faint).Render(count) + " "
	out = append(out, fx.Fill(foot, pal.Line, w))
	return out
}

// row dibuja una sugerencia: su glifo, la etiqueta con las letras que
// coinciden resaltadas y el detalle a la derecha.
func (p *Popup) row(th theme.Theme, it complete.Item, sel bool, w int) string {
	pal := th.P
	glyph, color := kindLook(pal, it.Kind)
	bg := pal.Surface
	mark := " "
	if sel {
		bg = pal.Raised
		mark = theme.Fg(pal.Amber).Render(theme.GlyphCursor)
	}
	detail := it.Detail
	labelRoom := w - 4 - 1
	if detail != "" {
		dmax := max(0, min(ansi.StringWidth(detail), 24, w-4-8-2))
		detail = ansi.Truncate(detail, dmax, theme.GlyphMore)
		labelRoom -= ansi.StringWidth(detail) + 2
	}
	label := highlight(pal, it, sel, max(labelRoom, 1))
	s := mark + theme.Fg(color).Render(glyph) + " " + label
	if detail != "" {
		s = fx.PadRight(s, w-ansi.StringWidth(detail)-1) + theme.Fg(pal.Faint).Render(detail)
	}
	return fx.Fill(s, bg, w)
}

// highlight pinta la etiqueta con las letras que coinciden en ámbar.
func highlight(pal theme.Palette, it complete.Item, sel bool, room int) string {
	base := theme.Fg(pal.Text)
	if sel {
		base = theme.Fg(pal.Bright)
	}
	hi := theme.Fg(pal.Amber).Bold(true)
	runes := []rune(it.Label)
	cut := false
	if len(runes) > room {
		runes, cut = runes[:max(room-1, 0)], true
	}
	var b strings.Builder
	m := 0
	run := []rune{}
	flush := func(on bool) {
		if len(run) == 0 {
			return
		}
		if on {
			b.WriteString(hi.Render(string(run)))
		} else {
			b.WriteString(base.Render(string(run)))
		}
		run = run[:0]
	}
	prev := false
	for i, r := range runes {
		for m < len(it.Match) && it.Match[m] < i {
			m++
		}
		on := m < len(it.Match) && it.Match[m] == i
		if on != prev {
			flush(prev)
			prev = on
		}
		run = append(run, r)
	}
	flush(prev)
	if cut {
		b.WriteString(theme.Fg(pal.Faint).Render(theme.GlyphMore))
	}
	return b.String()
}

// kindLook es el glifo y el color de cada tipo de sugerencia.
func kindLook(p theme.Palette, k complete.Kind) (string, theme.RGB) {
	switch k {
	case complete.KindTable:
		return theme.GlyphTable, p.Coral
	case complete.KindView:
		return theme.GlyphView, p.Coral
	case complete.KindColumn:
		return theme.GlyphColumn, p.Sky
	case complete.KindAlias:
		return theme.GlyphAlias, p.Amber
	case complete.KindFunction:
		return theme.GlyphFunction, p.Gold
	case complete.KindType:
		return theme.GlyphType, p.Sky
	case complete.KindValue:
		return theme.GlyphValue, p.Sage
	case complete.KindJoin:
		return theme.GlyphLink, p.Coral
	case complete.KindSnippet:
		return theme.GlyphSnippet, p.Muted
	}
	return theme.GlyphKeyword, p.Plum
}

// --- Aplicar -----------------------------------------------------------------

// Apply escribe it en text en lugar de text[from:to] y devuelve el texto
// nuevo y dónde queda el cursor, en bytes.
func Apply(text string, from, to int, it complete.Item) (string, int) {
	from = min(max(from, 0), len(text))
	to = min(max(to, from), len(text))
	out := text[:from] + it.Insert + text[to:]
	cur := from + len(it.Insert)
	if it.Cursor >= 0 && it.Cursor <= len(it.Insert) {
		cur = from + it.Cursor
	}
	return out, cur
}

// Ghost es lo que falta escribir de la sugerencia elegida para mostrarlo
// apagado después del cursor ("" si no empieza con lo escrito).
func Ghost(r complete.Result, it complete.Item) string {
	if r.Prefix == "" || len(it.Insert) < len(r.Prefix) || !strings.EqualFold(it.Insert[:len(r.Prefix)], r.Prefix) {
		return ""
	}
	g := it.Insert[len(r.Prefix):]
	if i := strings.IndexByte(g, '\n'); i >= 0 {
		g = g[:i]
	}
	return g
}
