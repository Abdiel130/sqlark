// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package home

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/Abdiel130/sqlark/internal/theme"
	"github.com/Abdiel130/sqlark/internal/tui/fx"
)

// Composición de la pantalla (de arriba abajo):
//
//	0      encabezado: marca, ubicación, totales y versión
//	1      horizonte de marca (donde termina el splash)
//	2      aire
//	3..h-3 cuerpo: árbol a la izquierda, detalle a la derecha
//	h-2    aire
//	h-1    pistas de teclado según lo seleccionado, y avisos

// Lines dibuja la pantalla completa: exactamente h líneas de w columnas.
func (m *Model) Lines() []string {
	if m.w <= 0 || m.h <= 0 {
		return nil
	}
	out := make([]string, 0, m.h)
	out = append(out, m.header(), fx.HeaderHorizon.Line(m.w, m.th.P), "")
	out = append(out, m.body()...)
	out = append(out, "", m.footer())
	lines := fx.Fit(strings.Join(out, "\n"), m.w, m.h)
	if m.modal != nil {
		lines = m.overlay(lines)
	}
	return lines
}

func (m *Model) header() string {
	t := m.th
	left := " " + t.Accent.Render(theme.GlyphMark) + " " + t.Wordmark() +
		t.Faint.Render("  "+theme.GlyphArrow+"  ") + t.Muted.Render("conexiones")
	n := m.ws.Conns()
	label := "conexiones"
	if n == 1 {
		label = "conexión"
	}
	right := t.Muted.Render(strconv.Itoa(n)+" "+label) + t.Faint.Render("  "+theme.GlyphDot+"  v"+m.version) + " "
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

// --- Cuerpo ------------------------------------------------------------------

// layout calcula el ancho del árbol y del detalle. En terminales angostas el
// detalle se oculta y el árbol ocupa todo.
func (m *Model) layout() (treeW, detailW int) {
	if m.w < 76 {
		return m.w - 2, 0
	}
	treeW = min(max(m.w*42/100, 36), 60)
	return treeW, m.w - treeW - 6
}

func (m *Model) body() []string {
	bh := m.bodyHeight()
	if m.loadErr != nil {
		return fx.Fit(m.brokenFile(), m.w, bh)
	}
	if m.ws.Empty() {
		return fx.Fit(m.welcome(), m.w, bh)
	}
	treeW, detailW := m.layout()
	tree := m.tree(treeW, bh)
	if detailW == 0 {
		out := make([]string, bh)
		for i := range out {
			out[i] = " " + tree[i]
		}
		return out
	}
	detail := fx.Fit(m.detail(detailW), detailW, bh)
	sep := theme.Fg(m.th.P.Line).Render(theme.GlyphGuide)
	out := make([]string, bh)
	for i := range out {
		out[i] = " " + tree[i] + "  " + sep + "  " + detail[i]
	}
	return out
}

func (m *Model) tree(w, h int) []string {
	t := m.th
	out := make([]string, 0, h)
	switch {
	case m.searching:
		out = append(out, t.Accent.Render("/ ")+t.Bright.Render(m.query)+t.Accent.Render(theme.GlyphCaret))
	case m.query != "":
		out = append(out, t.Accent.Render("/ ")+t.Text.Render(m.query)+t.Faint.Render("   esc limpia"))
	default:
		out = append(out, t.Faint.Render("/ buscar"))
	}
	out = append(out, "")
	th := h - 2
	if len(m.rows) == 0 {
		out = append(out, t.Muted.Render("Nada coincide con «"+m.query+"»"))
	}
	end := min(m.off+th, len(m.rows))
	for i := m.off; i < end; i++ {
		out = append(out, m.treeRow(m.rows[i], i == m.cur, w))
	}
	lines := fx.Fit(strings.Join(out, "\n"), w, h)
	// Indicadores de desplazamiento en la orilla derecha.
	if m.off > 0 {
		lines[2] = fx.PadRight(ansi.Truncate(lines[2], w-1, ""), w-1) + t.Faint.Render("↑")
	}
	if end < len(m.rows) {
		lines[h-1] = fx.PadRight(ansi.Truncate(lines[h-1], w-1, ""), w-1) + t.Faint.Render("↓")
	}
	return lines
}

func (m *Model) treeRow(r row, selected bool, w int) string {
	t := m.th
	p := t.P
	switch r.kind {
	case rowSpacer:
		return ""
	case rowSection:
		return spread(" "+t.Section.Render(r.title), t.Faint.Render(strconv.Itoa(r.count))+" ", w)
	}
	n := r.node

	var b strings.Builder
	if selected {
		b.WriteString(t.Accent.Render(theme.GlyphCursor))
	} else {
		b.WriteByte(' ')
	}
	guide := theme.Fg(p.Line).Render(theme.GlyphGuide + " ")
	for range r.depth {
		b.WriteString(guide)
	}

	nameCol := p.Text
	if selected {
		nameCol = p.Bright
	}
	if g := m.glowLevel(n); g > 0 {
		nameCol = nameCol.Mix(p.Amber, g)
	}

	switch n.Kind {
	case KindConn:
		b.WriteString(m.connGlyph(n))
	case KindTable:
		g := theme.GlyphTable
		if n.View {
			g = theme.GlyphView
		}
		b.WriteString(theme.Fg(p.Faint).Render(g))
	default:
		arrow := theme.GlyphClosed
		if n.Open || m.query != "" {
			arrow = theme.GlyphOpen
		}
		col := p.Faint
		if selected {
			col = p.Amber
		}
		b.WriteString(theme.Fg(col).Render(arrow))
	}
	b.WriteByte(' ')
	b.WriteString(highlight(n.Name, r.match, nameCol, p.Amber, selected || n.Kind == KindFolder))
	if n.Kind == KindDatabase && m.favs.IsFavorite(n.ConnName, n.Database) {
		b.WriteString(" " + theme.Fg(p.Amber.Mix(p.Ink, 0.35)).Render(theme.GlyphPin))
	}

	left := b.String()
	right := m.rowMeta(n)
	line := spread(left, right+" ", w)
	if selected {
		return fx.Fill(line, p.Surface, w)
	}
	return line
}

// connGlyph muestra el estado de la conexión en el color de su motor:
// ○ sin conectar, ● conectada, el sol girando mientras conecta y × si falló.
func (m *Model) connGlyph(n *Node) string {
	p := m.th.P
	col := p.Engine(n.Conn.Driver)
	st, ok := m.conns[n.Name]
	switch {
	case ok && st.status == statusConnecting:
		return theme.Fg(p.Amber).Render(theme.Spin(m.now.Sub(st.since)))
	case ok && st.status == statusConnected:
		return theme.Fg(col).Bold(true).Render(theme.GlyphConn)
	case ok && st.status == statusFailed, n.Conn.Err != nil:
		return theme.Fg(p.Red).Render(theme.GlyphError)
	}
	return theme.Fg(col).Render(theme.GlyphConnOff)
}

// rowMeta es el dato breve a la derecha de cada fila.
func (m *Model) rowMeta(n *Node) string {
	t := m.th
	switch n.Kind {
	case KindDatabase:
		st := m.state(n.ConnName)
		switch {
		case st.loading[n.Database]:
			return t.Accent.Render(theme.Spin(m.now.Sub(st.since)))
		case st.tableErr[n.Database] != nil:
			return t.Danger.Render("error")
		case st.tables[n.Database] != nil:
			return t.Faint.Render(strconv.Itoa(len(st.tables[n.Database])))
		}
		return ""
	case KindTable:
		if n.View {
			return t.Faint.Render("vista")
		}
		return ""
	case KindFolder:
		return t.Faint.Render(plural(len(n.Children), "proyecto", "proyectos"))
	case KindProject:
		return t.Faint.Render(".env")
	case KindGroup:
		return t.Faint.Render(strconv.Itoa(n.Conns()))
	case KindConn:
		s := theme.Fg(t.P.Engine(n.Conn.Driver).Mix(t.P.Ink, 0.25)).Render(n.Conn.Driver)
		if n.Conn.SSH != "" {
			s = t.Info.Render(theme.GlyphTunnel) + " " + s
		}
		if st, ok := m.conns[n.Name]; ok && st.listing {
			s = t.Accent.Render(theme.Spin(m.now.Sub(st.since))) + " " + s
		}
		switch {
		case n.Conn.ReadOnly:
			s = t.Warn.Render("lectura") + t.Faint.Render(" "+theme.GlyphDot+" ") + s
		case n.Conn.Production:
			s = t.Danger.Render("producción") + t.Faint.Render(" "+theme.GlyphDot+" ") + s
		}
		return s
	}
	return ""
}

// highlight pinta un nombre con las letras de la búsqueda en ámbar.
func highlight(s string, match []int, col, hi theme.RGB, bold bool) string {
	base := theme.Fg(col).Bold(bold)
	if len(match) == 0 {
		return base.Render(s)
	}
	hit := theme.Fg(hi).Bold(true).Underline(true)
	set := map[int]bool{}
	for _, i := range match {
		set[i] = true
	}
	var b strings.Builder
	for i, r := range []rune(s) {
		if set[i] {
			b.WriteString(hit.Render(string(r)))
		} else {
			b.WriteString(base.Render(string(r)))
		}
	}
	return b.String()
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

// --- Pie ---------------------------------------------------------------------

// footer muestra solo las acciones que sirven para lo seleccionado: así la
// pantalla enseña a usarse sola.
func (m *Model) footer() string {
	t := m.th
	hk := func(p ...string) string {
		for i := 0; i < len(p); i += 2 {
			p[i] = m.o.Keys.Expand(p[i])
		}
		return t.Hints(p...)
	}
	var hints string
	switch n := m.Selected(); {
	case m.searching:
		hints = hk("↑↓", "mover", "enter", "listo", "esc", "cancelar")
	case m.ws.Empty():
		hints = hk("@conexiones.scan", "carpeta de proyectos", "@conexiones.new_connection", "conexión", "@conexiones.new_group", "grupo")
	case n == nil:
		hints = hk("@conexiones.add", "agregar", "@conexiones.search", "buscar")
	case n.Kind == KindConn && m.state(n.Name).status == statusConnected:
		hints = hk(theme.GlyphEnter, "abrir base", "→←", "abrir/cerrar", "@conexiones.create_here", "crear", "@conexiones.import", "importar", "@conexiones.reload", "recargar", "@conexiones.disconnect", "desconectar", "@conexiones.edit", "editar")
	case n.Kind == KindConn:
		hints = hk(theme.GlyphEnter, "conectar y abrir", "→", "solo conectar", "@conexiones.edit", "editar", "@conexiones.move", "mover", "@conexiones.delete", "quitar", "@conexiones.add", "agregar", "@conexiones.search", "buscar")
	case n.Kind == KindDatabase && m.manages(n):
		hints = hk(theme.GlyphEnter, "abrir", "→←", "tablas", "@conexiones.favorite", "favorita", "@conexiones.create_here", "tabla nueva", "@conexiones.edit", "editar", "@conexiones.delete", "eliminar", "@conexiones.import", "importar", "@conexiones.export", "exportar")
	case n.Kind == KindDatabase:
		hints = hk(theme.GlyphEnter, "abrir", "→←", "tablas", "@conexiones.favorite", "favorita", "@conexiones.create_here", "tabla nueva", "@conexiones.import", "importar", "@conexiones.export", "exportar", "@conexiones.reload", "recargar")
	case n.Kind == KindTable:
		hints = hk(theme.GlyphEnter, "abrir", "@conexiones.create_here", "tabla nueva", "@conexiones.edit", "editar", "@conexiones.delete", "eliminar", "@conexiones.import", "importar CSV", "@conexiones.export", "exportar")
	case n.Kind == KindFolder:
		hints = hk("→←", "abrir/cerrar", "@conexiones.reload", "revisar de nuevo", "@conexiones.delete", "quitar", "@conexiones.add", "agregar", "@conexiones.search", "buscar")
	default:
		hints = hk("→←", "abrir/cerrar", "@conexiones.delete", "quitar", "@conexiones.add", "agregar", "@conexiones.search", "buscar")
	}
	right := hk("@conexiones.help", "ayuda", "@conexiones.quit", "salir")
	if s := m.toastView(); s != "" {
		right = s
	}
	return spread(" "+hints, right+" ", m.w)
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
	// Entra y sale con un fundido desde el fondo. Un aviso largo se corta
	// para no tapar las pistas.
	text := m.toast.text
	if maxW := max(m.w*3/5, 20); ansi.StringWidth(text) > maxW {
		text = ansi.Truncate(text, maxW, "…")
	}
	k := fx.Progress(age, 0, fx.Dur(fadeDur)) * (1 - fx.Progress(age, dur-fx.Dur(fadeDur)*2, fx.Dur(fadeDur)*2))
	return theme.Fg(p.Ink.Mix(col, k)).Bold(true).Render(icon) + " " + theme.Fg(p.Ink.Mix(p.Text, k)).Render(text)
}

// brokenFile explica que connections.toml tiene un error: sqlark no lo
// sobrescribe hasta que se corrija.
func (m *Model) brokenFile() string {
	t := m.th
	w := min(m.w-8, 76)
	lines := []string{
		t.Danger.Render(theme.GlyphError),
		"",
		t.Title.Render("No se pudo leer connections.toml"),
		"",
	}
	lines = append(lines, wrap(t.Muted.Render, m.loadErr.Error(), w)...)
	lines = append(lines, "")
	lines = append(lines, wrap(t.Faint.Render, "Corrígelo y vuelve a abrir sqlark. Mientras tanto no se guarda nada, para no perder lo que ya tiene.", w)...)
	if p := m.store.Path(); p != "" {
		lines = append(lines, "", t.Info.Render(display(p)))
	}
	pad := strings.Repeat(" ", max((m.w-w)/2, 0))
	top := max((m.bodyHeight()-len(lines))/2-1, 0)
	out := make([]string, top, top+len(lines))
	for _, l := range lines {
		out = append(out, pad+l)
	}
	return strings.Join(out, "\n")
}

// --- Bienvenida --------------------------------------------------------------

// welcome es el primer arranque: sin conexiones, la pantalla explica las tres
// formas de empezar y con qué tecla.
func (m *Model) welcome() string {
	t := m.th
	opts := []struct{ key, title, desc string }{
		{"p", "Carpeta de proyectos", "revisa cada subcarpeta y agrega las conexiones de sus .env"},
		{"n", "Conexión manual", "eliges el motor y llenas servidor, usuario y base"},
		{"g", "Grupo", "para ordenar conexiones a tu manera"},
	}
	var lines []string
	lines = append(lines,
		t.Accent.Render(theme.GlyphMark),
		"",
		t.Title.Render("Aún no hay conexiones"),
		t.Muted.Render("Elige cómo empezar; todo se puede cambiar después."),
		"", "")
	for _, o := range opts {
		lines = append(lines,
			t.Pill(o.key, t.P.Amber)+"  "+t.Bright.Render(o.title),
			"     "+t.Muted.Render(o.desc),
			"")
	}
	// Centrado como bloque: alineado a la izquierda dentro del bloque.
	bw := 0
	for _, l := range lines {
		bw = max(bw, ansi.StringWidth(l))
	}
	pad := strings.Repeat(" ", max((m.w-bw)/2, 0))
	top := max((m.bodyHeight()-len(lines))/2-1, 0)
	out := make([]string, top, top+len(lines))
	for _, l := range lines {
		out = append(out, pad+l)
	}
	return strings.Join(out, "\n")
}
