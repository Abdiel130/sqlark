// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package dbview

import (
	"math"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/Abdiel130/sqlark/internal/theme"
	"github.com/Abdiel130/sqlark/internal/tui/fx"
)

// La rejilla de datos. La primera columna (casi siempre la llave) se queda
// fija al desplazarse a la derecha; la fila del cursor se resalta completa y
// la celda del cursor con el fondo elevado. Los cambios sin guardar se ven en
// su color: editado en dorado, nuevo en verde y por borrar tachado.

// slot es una columna visible: cuál es, dónde empieza y cuánto mide.
type slot struct {
	c, x, w int
	frozen  bool
}

func (m *Model) gutterW(v *tableView) int {
	n := v.rowCount()
	if v.res != nil {
		n = max(n, v.res.Total)
	}
	return len(strconv.Itoa(max(n, 9))) + 2
}

// slots calcula las columnas que caben en w. colOff cuenta las columnas
// escondidas después de la primera, que se queda fija.
func (m *Model) slots(v *tableView, w int) []slot {
	cols := len(v.schema.Columns)
	x := m.gutterW(v)
	var out []slot
	start := 0
	if v.colOff > 0 && cols > 1 {
		cw := min(v.width(0), max(w-x, 0))
		out = append(out, slot{c: 0, x: x, w: cw, frozen: true})
		x += cw + 3
		start = v.colOff + 1
	}
	for c := start; c < cols; c++ {
		cw := v.width(c)
		if x+cw > w {
			if w-x >= 4 {
				out = append(out, slot{c: c, x: x, w: w - x})
			}
			break
		}
		out = append(out, slot{c: c, x: x, w: cw})
		x += cw + 2
	}
	return out
}

// fitCols desplaza las columnas para que la del cursor se vea completa.
func (m *Model) fitCols(v *tableView, w int) {
	cols := len(v.schema.Columns)
	v.colOff = min(max(v.colOff, 0), max(cols-2, 0))
	if v.col == 0 {
		return
	}
	if v.col <= v.colOff {
		v.colOff = v.col - 1
	}
	for v.colOff < cols-1 {
		full := false
		for _, s := range m.slots(v, w) {
			if s.c == v.col && s.w == v.width(v.col) {
				full = true
			}
		}
		if full {
			return
		}
		v.colOff++
	}
}

func (m *Model) curColumn(v *tableView) *Column {
	if v == nil || v.schema == nil || v.col < 0 || v.col >= len(v.schema.Columns) {
		return nil
	}
	return &v.schema.Columns[v.col]
}

// sortState lee el primer criterio de orden aplicado.
func (v *tableView) sortState() (col int, desc bool) {
	f := strings.Fields(strings.Split(v.order, ",")[0])
	if len(f) == 0 || v.schema == nil {
		return -1, false
	}
	return v.schema.Col(strings.Trim(f[0], "`\"[]")), len(f) > 1 && strings.EqualFold(f[1], "desc")
}

// --- Dibujo ------------------------------------------------------------------

func (m *Model) gridLines(v *tableView, r rect) []string {
	t := m.th
	switch {
	case v.schemaErr != nil:
		return fx.Fit(strings.Join(m.centered(r, []string{
			t.Danger.Render(theme.GlyphError + " No se pudo abrir " + v.name),
			t.Muted.Render(cut(v.schemaErr.Error(), r.w-4)),
			"", t.Hints("r", "reintentar"),
		}), "\n"), r.w, r.h)
	case v.schema == nil:
		return m.skeleton(v, r)
	}
	slots := m.slots(v, r.w)
	gw := m.gutterW(v)
	lines := []string{m.gridHead(v, slots, gw, r.w, false), m.gridHead(v, slots, gw, r.w, true)}
	n := v.rowCount()
	body := r.h - 2
	if n == 0 {
		var msg []string
		switch {
		case v.sheet:
			msg = []string{t.Muted.Render(v.empty)}
		case v.res == nil && v.resErr != nil:
			msg = []string{t.Muted.Render("No se pudo consultar"), t.Faint.Render("revisa el filtro abajo")}
		case v.res == nil:
			return append(lines, m.skeleton(v, rect{r.x, r.y + 2, r.w, body})...)
		case v.where != "":
			msg = []string{t.Muted.Render("Ninguna fila cumple el filtro"), t.Faint.Render(cut(v.where, r.w-8)), "",
				m.hints("@datos.clear_filter", "quitar filtro", "@datos.filter", "cambiarlo")}
		default:
			msg = []string{t.Muted.Render("La tabla está vacía"), "", m.hints("@datos.new_row", "agregar la primera fila")}
		}
		lines = append(lines, m.centered(rect{r.x, r.y, r.w, body}, msg)...)
		return fx.Fit(strings.Join(lines, "\n"), r.w, r.h)
	}
	end := min(n, v.rowOff+body)
	for i := v.rowOff; i < end; i++ {
		lines = append(lines, m.gridRow(v, i, slots, gw, r.w))
	}
	if v.loading && v.more && len(lines) < r.h {
		lines = append(lines, strings.Repeat(" ", gw)+t.Accent.Render(theme.Spin(m.now.Sub(v.since)))+" "+t.Faint.Render("cargando más filas"))
	}
	out := fx.Fit(strings.Join(lines, "\n"), r.w, r.h)
	// Hay más columnas a la derecha: una flecha discreta en el encabezado.
	if len(slots) > 0 {
		last := slots[len(slots)-1]
		if last.c < len(v.schema.Columns)-1 || last.w < v.width(last.c) {
			out[0] = fx.PadRight(cutANSI(out[0], r.w-1), r.w-1) + t.Faint.Render(theme.GlyphArrow)
		}
	}
	return out
}

// gridHead dibuja los nombres de las columnas (types=false) o sus tipos.
func (m *Model) gridHead(v *tableView, slots []slot, gw, w int, types bool) string {
	t := m.th
	p := t.P
	sc, desc := v.sortState()
	var b strings.Builder
	b.WriteString(strings.Repeat(" ", gw))
	x := gw
	for _, s := range slots {
		if s.x > x {
			b.WriteString(m.gap(s.x-x, slotFrozenBefore(slots, s)))
		}
		c := v.schema.Columns[s.c]
		var text string
		var st lipgloss.Style
		if types {
			text = typeLabel(c)
			st = t.Faint
			if c.Ref != nil {
				st = theme.Fg(p.Sky.Mix(p.Ink, 0.3))
			}
		} else {
			text = c.Name
			st = t.Muted.Bold(true)
			if v.sel[s.c] {
				text = theme.GlyphBoxOn + " " + text
				st = t.Accent.Bold(true)
			}
			if s.c == v.col && (v.sheet && v.focused || !v.sheet && m.focus != focusTables) {
				st = t.Key
			}
			if s.c == sc {
				arrow := theme.GlyphAsc
				if desc {
					arrow = theme.GlyphDesc
				}
				text += " " + arrow
			}
		}
		b.WriteString(st.Render(align(cut(text, s.w), s.w, c.Kind == KindNumber)))
		x = s.x + s.w
	}
	return fx.PadRight(b.String(), w)
}

func slotFrozenBefore(slots []slot, s slot) bool {
	return len(slots) > 1 && slots[0].frozen && slots[1].c == s.c
}

// gap es el espacio entre columnas; después de la columna fija lleva una guía.
func (m *Model) gap(n int, divider bool) string {
	if !divider || n < 3 {
		return strings.Repeat(" ", n)
	}
	return " " + theme.Fg(m.th.P.Line).Render(theme.GlyphGuide) + strings.Repeat(" ", n-2)
}

func align(s string, w int, right bool) string {
	n := runeLen(s)
	if n >= w {
		return s
	}
	if right {
		return strings.Repeat(" ", w-n) + s
	}
	return s + strings.Repeat(" ", w-n)
}

func (m *Model) gridRow(v *tableView, i int, slots []slot, gw, w int) string {
	t := m.th
	p := t.P
	focused := m.focus == focusMain
	if v.sheet {
		focused = v.focused
	}
	cursor := i == v.row
	mark := v.rowMark(i)

	// Margen: cursor o estado, y el número de fila.
	var b strings.Builder
	switch {
	case cursor && focused:
		b.WriteString(t.Accent.Render(theme.GlyphCursor))
	case cursor:
		b.WriteString(t.Faint.Render(theme.GlyphCursor))
	case mark == markAdded:
		b.WriteString(t.Success.Render(theme.GlyphAdded))
	case mark == markRemoved:
		b.WriteString(t.Danger.Render(theme.GlyphRemoved))
	case mark == markEdited:
		b.WriteString(t.Warn.Render(theme.GlyphEdited))
	default:
		b.WriteByte(' ')
	}
	num := ""
	if i >= len(v.pend.inserts) {
		num = itoa(i - len(v.pend.inserts) + 1)
	} else {
		num = theme.GlyphAdded
	}
	numCol := p.Faint
	switch {
	case mark == markAdded:
		numCol = p.Sage
	case cursor:
		numCol = p.Muted
	}
	b.WriteString(theme.Fg(numCol).Render(align(num, gw-2, true)) + " ")

	x := gw
	for _, s := range slots {
		if s.x > x {
			b.WriteString(m.gap(s.x-x, slotFrozenBefore(slots, s)))
		}
		c := v.schema.Columns[s.c]
		val, cm := v.cell(i, s.c)
		text := display(val)
		st := t.Text
		switch {
		case cm == markDefault:
			st = t.Null
			switch {
			case c.auto():
				text = "auto"
			case !val.Null:
				text = val.S
			}
		case cm == markEdited:
			st = t.Warn
		case cm == markAdded:
			st = t.Success
		case cm == markRemoved:
			st = t.Faint.Strikethrough(true)
		case val.Null:
			st = t.Null
		case c.Kind == KindJSON, c.Kind == KindBinary:
			st = t.Muted
		}
		if v.paint != nil {
			if ps, ok := v.paint(i, s.c, val); ok {
				st = ps
			}
		}
		cell := align(cut(text, s.w), s.w, c.Kind == KindNumber)
		switch {
		case cursor && s.c == v.col && focused:
			st = st.Background(p.Raised).Bold(true)
			if cm == markNone && !val.Null {
				st = st.Foreground(p.Bright)
			}
		case cursor && v.sel[s.c]:
			// Las columnas elegidas para copiar, en la fila del cursor.
			st = st.Background(p.Raised)
		}
		b.WriteString(st.Render(cell))
		x = s.x + s.w
	}
	line := b.String()
	if cursor {
		return fx.Fill(line, p.Surface, w)
	}
	return fx.PadRight(line, w)
}

// skeleton dibuja barras apagadas mientras llegan los datos. Solo aparece si
// la espera se nota, y un brillo suave las recorre.
func (m *Model) skeleton(v *tableView, r rect) []string {
	p := m.th.P
	age := m.now.Sub(v.since)
	out := make([]string, r.h)
	if age < skelDelay {
		return fx.Fit("", r.w, r.h)
	}
	k := fx.OutCubic(fx.Progress(age, skelDelay, fx.Dur(fadeDur)))
	widths := []int{5, 14, 10, 18, 9, 12, 16, 8}
	phase := age.Seconds() * 1.6
	for y := range r.h {
		var b strings.Builder
		b.WriteString("   ")
		x := 3
		for j := 0; x < r.w-2; j++ {
			cw := widths[(j+y)%len(widths)]
			fill := cw * (5 + (y*7+j*3)%5) / 10
			if y < 2 {
				fill = cw * 6 / 10
			}
			glow := 0.5 + 0.5*math.Sin(phase-float64(y)*0.35-float64(j)*0.5)
			col := p.Ink.Mix(p.Surface.Mix(p.Line, glow), k)
			n := min(fill, r.w-x)
			b.WriteString(theme.Fg(col).Render(strings.Repeat(theme.GlyphSkel, max(n, 0))))
			b.WriteString(strings.Repeat(" ", max(min(cw-fill+2, r.w-x-n), 0)))
			x += cw + 2
		}
		out[y] = fx.PadRight(b.String(), r.w)
	}
	return out
}

// --- Ficha del registro ------------------------------------------------------

// recordLines dibuja la fila del cursor en vertical: columna y valor
// completos, con la columna del cursor resaltada. full es la vista de
// registro (ocupa todo el panel): muestra además el tipo de cada columna,
// más renglones por valor y cómo cambiar de fila.
func (m *Model) recordLines(v *tableView, r rect, full bool) []string {
	t := m.th
	p := t.P
	v.recMap = v.recMap[:0]
	if v.schema == nil || v.rowCount() == 0 {
		return fx.Fit(t.Section.Render("REGISTRO")+"\n\n"+t.Faint.Render("sin filas"), r.w, r.h)
	}
	cols := v.schema.Columns
	nameW, typeW := 4, 0
	for _, c := range cols {
		nameW = max(nameW, runeLen(c.Name))
		typeW = max(typeW, runeLen(typeLabelLong(c)))
	}
	nameW = min(nameW, max(r.w/3, 8))
	maxLines := 6
	if full {
		nameW = min(nameW, 30)
		maxLines = 14
	}
	if !full || r.w < 72 {
		typeW = 0
	}
	typeW = min(typeW, 24)
	valW := max(r.w-nameW-3, 4)
	if typeW > 0 {
		valW = max(valW-typeW-3, 4)
	}
	v.recValX = nameW + 3

	pos := "nueva"
	if v.row >= len(v.pend.inserts) && v.res != nil {
		pos = itoa(v.row-len(v.pend.inserts)+1) + " de " + v.totalText()
	}
	head := t.Section.Render("REGISTRO") + " " + t.Faint.Render(pos)
	var right []string
	switch v.rowMark(v.row) {
	case markEdited:
		right = append(right, t.Warn.Render("con cambios"))
	case markAdded:
		right = append(right, t.Success.Render("sin guardar"))
	case markRemoved:
		right = append(right, t.Danger.Render("se borrará"))
	}
	if full {
		if v.autoVertical {
			head += t.Faint.Render("   una sola fila: ") + t.Hint("v", "ver como tabla")
		}
		prev, next := t.Faint, t.Faint
		if v.row > 0 {
			prev = t.Key
		}
		if v.row < v.rowCount()-1 || v.res != nil && v.res.More {
			next = t.Key
		}
		right = append(right, prev.Render(theme.GlyphBack+" ←")+t.Muted.Render(" fila ")+next.Render("→ "+theme.GlyphArrow))
	}
	lines := []string{spread(head, strings.Join(right, "   ")+" ", r.w), ""}
	owner := []int{-1, -1}

	// Al cambiar de fila, los valores aparecen con un fundido breve: se nota
	// que cambió el registro sin mover nada de lugar.
	k := 1.0
	if full {
		k = fx.OutCubic(fx.Progress(m.now.Sub(v.recAt), 0, fx.Dur(recFade)))
	}
	fade := func(c theme.RGB) theme.RGB { return p.Surface.Mix(c, 0.35+0.65*k) }

	start, end := 0, 0
	for ci, c := range cols {
		val, cm := v.cell(v.row, ci)
		text := val.S
		if val.Null {
			text = "NULL"
		}
		if cm == markDefault && c.auto() {
			text = "auto"
		}
		wrapped := wrap(text, valW, maxLines)
		cur := ci == v.col
		nameSt := t.Muted
		if cur {
			nameSt = t.Key
			start = len(lines)
		}
		valCol, italic, strike := p.Text, false, false
		switch {
		case cm == markEdited:
			valCol = p.Gold
		case cm == markAdded:
			valCol = p.Sage
		case cm == markRemoved:
			valCol, strike = p.Faint, true
		case val.Null || cm == markDefault:
			valCol, italic = p.Faint, true
		case cur:
			valCol = p.Bright
		case c.Kind == KindJSON:
			valCol = p.Muted
		}
		valSt := theme.Fg(fade(valCol)).Italic(italic).Strikethrough(strike)
		for j, wl := range wrapped {
			name, typ := "", ""
			if j == 0 {
				name = cut(c.Name, nameW)
				if typeW > 0 {
					typ = typeLabelLong(c)
				}
			}
			mark := " "
			if j == 0 && v.sel[ci] {
				mark = t.Accent.Render(theme.GlyphBoxOn)
				if !cur {
					nameSt = t.Accent
				}
			}
			l := mark + nameSt.Render(align(name, nameW, false)) + "  " + valSt.Render(align(wl, valW, false))
			if typ != "" {
				st := t.Faint
				if c.Ref != nil {
					st = theme.Fg(p.Sky.Mix(p.Ink, 0.3))
				}
				l += "   " + st.Render(align(cut(typ, typeW), typeW, true))
			}
			if cur && m.focus == focusMain {
				l = fx.Fill(l, p.Surface, r.w)
			}
			lines = append(lines, l)
			owner = append(owner, ci)
		}
		if cur {
			var info []string
			if !full || typeW == 0 {
				info = append(info, c.Type)
			}
			if c.Nullable {
				info = append(info, "admite NULL")
			}
			if c.HasDef {
				info = append(info, "por omisión "+c.Default)
			}
			if c.Ref != nil {
				info = append(info, theme.GlyphLink+" "+c.Ref.Table+"."+c.Ref.Column+"  (> o ctrl+clic para ir)")
			}
			if c.Comment != "" {
				info = append(info, c.Comment)
			}
			if len(info) > 0 {
				lines = append(lines, " "+strings.Repeat(" ", nameW)+"  "+t.Faint.Render(cut(strings.Join(info, " · "), valW)))
				owner = append(owner, ci)
			}
			end = len(lines)
		}
	}
	// Desplazamiento: la columna del cursor siempre a la vista, con aire.
	h := max(r.h-2, 1)
	body, bodyOwner := lines[2:], owner[2:]
	s, e := start-2, end-2
	off := v.recOff
	const margin = 2
	if s-margin < off {
		off = s - margin
	}
	if e+margin > off+h {
		off = e + margin - h
	}
	off = max(min(off, len(body)-h), 0)
	v.recOff = off
	out := append([]string{}, lines[:2]...)
	v.recMap = append(v.recMap, owner[:2]...)
	hi := min(off+h, len(body))
	out = append(out, body[min(off, len(body)):hi]...)
	v.recMap = append(v.recMap, bodyOwner[min(off, len(body)):hi]...)
	v.recLine = s - off + 2
	return fx.Fit(strings.Join(out, "\n"), r.w, r.h)
}

// typeLabelLong es el tipo completo con su llave, para la vista de registro.
func typeLabelLong(c Column) string {
	switch {
	case c.Ref != nil:
		return theme.GlyphLink + " " + c.Ref.Table
	case c.Primary:
		return "pk · " + c.Type
	}
	return c.Type
}

// wrap parte un texto en renglones de w columnas (máximo n; el último con «…»).
func wrap(s string, w, n int) []string {
	s = strings.ReplaceAll(s, "\r", "")
	var out []string
	for _, para := range strings.Split(s, "\n") {
		r := []rune(para)
		for len(r) > w {
			cutAt := w
			for i := w; i > w/2; i-- {
				if r[i] == ' ' {
					cutAt = i
					break
				}
			}
			out = append(out, string(r[:cutAt]))
			r = []rune(strings.TrimLeft(string(r[cutAt:]), " "))
		}
		out = append(out, string(r))
	}
	if len(out) > n {
		out = out[:n]
		out[n-1] = cut(out[n-1]+"  ", w-1) + theme.GlyphMore
	}
	if len(out) == 0 {
		out = []string{""}
	}
	return out
}

// --- Teclado -----------------------------------------------------------------

func (m *Model) gridKey(k tea.KeyPressMsg) tea.Cmd {
	v := m.view()
	if v == nil || v.schema == nil {
		switch k.String() {
		case "esc", "left", "h":
			m.focus = focusTables
		}
		return nil
	}
	g := m.geom()
	page := max(g.grid.h-3, 1)
	if g.grid.w == 0 {
		page = max(g.content.h-3, 1)
	}
	cols := len(v.schema.Columns)
	key := k.String()
	// Elegir columnas: shift+flecha extiende el rango (en el registro las
	// columnas van hacia abajo); cualquier otra tecla lo termina.
	selPrev, selNext := "shift+left", "shift+right"
	if v.vertical {
		selPrev, selNext = "shift+up", "shift+down"
	}
	switch key {
	case selPrev:
		v.extendSel(-1)
		return nil
	case selNext:
		v.extendSel(1)
		return nil
	}
	v.selAnchor = -1
	if v.vertical {
		if cmd, ok := m.recordKey(v, key, page); ok {
			return cmd
		}
	}
	switch key {
	case "up", "k":
		v.row--
	case "down", "j":
		v.row++
		return m.maybeMore(v)
	case "left", "h":
		if v.col == 0 {
			m.focus = focusTables
			return nil
		}
		v.col--
	case "right", "l":
		v.col = min(v.col+1, cols-1)
	case "home", "g", "ctrl+up":
		v.row = 0
	case "end", "G", "ctrl+down":
		return m.jumpEnd(v)
	case "0", "ctrl+left":
		v.col = 0
	case "$", "ctrl+right":
		v.col = cols - 1
	case "pgup", "ctrl+u":
		v.row -= page
	case "pgdown", "ctrl+d":
		v.row += page
		return m.maybeMore(v)
	case "H":
		v.col = max(v.col-max(len(m.slots(v, g.grid.w))-1, 1), 0)
	case "L":
		v.col = min(v.col+max(len(m.slots(v, g.grid.w))-1, 1), cols-1)
	case "esc":
		switch {
		case len(v.sel) > 0:
			v.clearSel()
		case m.record:
			m.record = false
		default:
			m.focus = focusTables
		}
	}
	return nil
}

// dataAction es una acción de la rejilla de datos (tecla o paleta).
func (m *Model) dataAction(id string) tea.Cmd {
	v := m.view()
	if v == nil || v.schema == nil {
		if id == "reread" && v != nil {
			v.schemaErr = nil
			return m.query(v, false)
		}
		return nil
	}
	v.selAnchor = -1
	switch id {
	case "vertical":
		m.toggleVertical(v)
	case "edit":
		m.startEdit(v)
	case "new_row":
		m.newRow(v, false)
	case "copy_row_new":
		m.newRow(v, true)
	case "delete_row":
		m.deleteRow(v)
	case "undo":
		if v.undoLast() {
			m.notify("Deshecho", toastInfo)
		} else {
			m.notify("No hay nada que deshacer", toastInfo)
		}
	case "record":
		m.record = !m.record
	case "filter":
		m.focus = focusBar
		m.barField = 0
		v.whereIn.pos = len(v.whereIn.r)
	case "filter_value":
		return m.filterValue(v, false)
	case "exclude_value":
		return m.filterValue(v, true)
	case "clear_filter":
		if v.where != "" {
			v.where = ""
			v.whereIn.set("")
			m.notify("Filtro quitado", toastInfo)
			return m.query(v, false)
		}
	case "sort":
		return m.sortBy(v, v.col)
	case "copy":
		return m.copyCells(v)
	case "copy_row":
		return m.copy(m.rowTSV(v, v.row, nil), "fila completa")
	case "select_column":
		v.toggleSel(v.col)
	case "export":
		return m.exportGrid(v)
	case "import":
		if v.sheet {
			return nil
		}
		return m.startImport(v.name)
	case "follow":
		return m.followCell(v)
	case "back":
		return m.back()
	case "reread":
		m.notify("Recargando "+v.name, toastInfo)
		return m.reread(v, false, false)
	case "wider":
		v.adjust[v.col] += 4
	case "narrower":
		v.adjust[v.col] -= 4
	case "width_reset":
		delete(v.adjust, v.col)
	}
	return nil
}

// recordKey son las teclas propias de la vista de registro: ←→ cambian de
// fila y ↑↓ de columna. Devuelve false si la tecla no es de aquí.
func (m *Model) recordKey(v *tableView, key string, page int) (tea.Cmd, bool) {
	last := len(v.schema.Columns) - 1
	switch key {
	case "left", "h":
		return m.recordStep(v, -1), true
	case "right", "l":
		return m.recordStep(v, 1), true
	case "up", "k":
		v.col = max(v.col-1, 0)
	case "down", "j":
		v.col = min(v.col+1, last)
	case "pgup", "ctrl+u":
		v.col = max(v.col-page, 0)
	case "pgdown", "ctrl+d":
		v.col = min(v.col+page, last)
	case "home", "ctrl+up":
		v.col = 0
	case "end", "ctrl+down":
		v.col = last
	case "g", "ctrl+left":
		v.row, v.recAt = 0, m.now
	case "G", "ctrl+right":
		return m.jumpEnd(v), true
	default:
		return nil, false
	}
	return nil, true
}

// recordStep pasa a la fila anterior o siguiente en la vista de registro.
func (m *Model) recordStep(v *tableView, d int) tea.Cmd {
	n := v.rowCount()
	to := min(max(v.row+d, 0), max(n-1, 0))
	if to == v.row {
		if d > 0 && v.res != nil && v.res.More {
			return m.maybeMore(v)
		}
		return nil
	}
	v.row, v.recAt = to, m.now
	return m.maybeMore(v)
}

// maxJump es lo más que se trae de una vez para llegar al último registro.
const maxJump = 50_000

// jumpEnd va al último registro de verdad, no solo al último cargado: si
// faltan filas, las pide de una vez (hasta maxJump) y el cursor llega al
// final cuando lleguen.
func (m *Model) jumpEnd(v *tableView) tea.Cmd {
	v.row, v.recAt = v.rowCount()-1, m.now
	if v.res == nil || !v.res.More {
		return nil
	}
	v.toEnd = true
	if v.loading {
		return nil // al llegar lo que está en camino se pide el resto
	}
	return m.query(v, true)
}

// maybeMore pide la página siguiente al acercarse al final de lo cargado.
func (m *Model) maybeMore(v *tableView) tea.Cmd {
	if v.res == nil || v.loading || !v.res.More {
		return nil
	}
	if v.row >= v.rowCount()-8 {
		return m.query(v, true)
	}
	return nil
}

func (m *Model) canEdit(v *tableView) bool {
	switch {
	case m.o.ReadOnly:
		m.notify("La conexión es de solo lectura", toastWarn)
		return false
	case v.readOnly() != "":
		m.notify("No se puede editar: "+v.readOnly(), toastWarn)
		return false
	}
	return true
}

func (m *Model) startEdit(v *tableView) {
	if v.rowCount() == 0 {
		return
	}
	// Un JSON se puede leer formateado aunque la tabla no se pueda editar.
	if v.schema.Columns[v.col].Kind == KindJSON && (m.o.ReadOnly || v.readOnly() != "") {
		m.edit = newEditor(v, v.row, v.col)
		m.edit.readOnly = true
		return
	}
	if !m.canEdit(v) {
		return
	}
	if v.rowMark(v.row) == markRemoved {
		m.notify("La fila está marcada para borrar: d la desmarca", toastWarn)
		return
	}
	if why := v.schema.Columns[v.col].locked(); why != "" {
		m.notify(why, toastInfo)
		return
	}
	m.edit = newEditor(v, v.row, v.col)
}

func (m *Model) newRow(v *tableView, clone bool) {
	if !m.canEdit(v) {
		return
	}
	var from []Value
	if clone {
		vals, ins, _ := v.rowAt(v.row)
		if vals == nil {
			return
		}
		from = vals
		if ins == nil {
			// Toma los valores como se ven, con sus cambios.
			from = make([]Value, len(vals))
			for c := range vals {
				from[c], _ = v.cell(v.row, c)
			}
		}
	}
	v.insert(from)
	v.row, v.rowOff = 0, 0
	// El cursor va a la primera columna que hay que escribir.
	v.col = 0
	for i, c := range v.schema.Columns {
		if !c.auto() && c.locked() == "" {
			v.col = i
			break
		}
	}
	m.edit = newEditor(v, 0, v.col)
	m.edit.chain = true
}

func (m *Model) deleteRow(v *tableView) {
	if !m.canEdit(v) || v.rowCount() == 0 {
		return
	}
	before := v.rowMark(v.row)
	v.toggleDelete(v.row)
	switch before {
	case markAdded:
		m.notify("Fila nueva descartada", toastInfo)
	case markRemoved:
		m.notify("Ya no se borrará", toastInfo)
	default:
		m.notify("Se borrará al guardar · ctrl+s", toastWarn)
		v.row++
	}
}

// filterValue filtra (o excluye) por el valor de la celda del cursor.
func (m *Model) filterValue(v *tableView, exclude bool) tea.Cmd {
	if v.rowCount() == 0 {
		return nil
	}
	c := v.schema.Columns[v.col]
	val, _ := v.cell(v.row, v.col)
	expr := m.condFor(c, val, exclude)
	if v.where != "" {
		v.where += " and " + expr
	} else {
		v.where = expr
	}
	v.whereIn.set(v.where)
	v.row, v.rowOff = 0, 0
	m.pushHistory(v.where)
	m.notify("Filtro: "+expr, toastInfo)
	return m.query(v, false)
}

// condFor arma una condición «columna = valor» en el texto del filtro.
// El nombre y el texto los escribe la fuente con las reglas del motor.
func (m *Model) condFor(c Column, val Value, exclude bool) string {
	src := m.o.Source
	name := src.Ident(c.Name)
	switch {
	case val.Null && exclude:
		return name + " is not null"
	case val.Null:
		return name + " is null"
	}
	op := " = "
	if exclude {
		op = " != "
	}
	lit := src.Literal(val.S)
	if c.Kind == KindNumber || c.Kind == KindBool {
		if _, err := strconv.ParseFloat(val.S, 64); err == nil {
			lit = val.S
		}
	}
	return name + op + lit
}

// sortBy cambia el orden por la columna c: ascendente, descendente, sin orden.
func (m *Model) sortBy(v *tableView, c int) tea.Cmd {
	name := m.o.Source.Ident(v.schema.Columns[c].Name)
	sc, desc := v.sortState()
	switch {
	case sc == c && !desc:
		v.order = name + " desc"
	case sc == c:
		v.order = ""
	default:
		v.order = name
	}
	v.orderIn.set(v.order)
	v.row, v.rowOff = 0, 0
	return m.query(v, false)
}

// followCell sigue la llave foránea de la celda del cursor: abre la tabla a
// la que apunta, filtrada en esa fila.
func (m *Model) followCell(v *tableView) tea.Cmd {
	c := m.curColumn(v)
	if c == nil {
		return nil
	}
	if c.Ref == nil {
		m.setTab(tabRelations)
		m.notify("Esta columna no apunta a otra tabla: aquí están sus relaciones", toastInfo)
		return nil
	}
	val, _ := v.cell(v.row, v.col)
	if val.Null {
		m.notify("El valor es NULL: no apunta a ninguna fila", toastInfo)
		return nil
	}
	return m.follow(c.Ref.Table, m.condFor(Column{Name: c.Ref.Column, Kind: c.Kind}, val, false))
}

func (m *Model) copy(text, what string) tea.Cmd {
	m.notify("Copiado: "+what, toastOK)
	return tea.SetClipboard(text)
}

// copyCells copia lo elegido de la fila del cursor: las columnas elegidas
// (con su encabezado, separadas por tabuladores) o, si no hay, la celda.
func (m *Model) copyCells(v *tableView) tea.Cmd {
	if v.rowCount() == 0 {
		return nil
	}
	sel := v.selCols()
	switch len(sel) {
	case 0:
		val, _ := v.cell(v.row, v.col)
		return m.copy(val.S, "valor de "+v.schema.Columns[v.col].Name)
	case 1:
		val, _ := v.cell(v.row, sel[0])
		return m.copy(val.S, "valor de "+v.schema.Columns[sel[0]].Name)
	}
	return m.copy(m.rowTSV(v, v.row, sel), plural(len(sel), "columna", "columnas")+" de la fila")
}

// rowTSV es la fila como texto separado por tabuladores, con encabezado:
// las columnas cols o, si es nil, todas.
func (m *Model) rowTSV(v *tableView, i int, cols []int) string {
	if cols == nil {
		for c := range v.schema.Columns {
			cols = append(cols, c)
		}
	}
	var names, vals []string
	for _, c := range cols {
		col := v.schema.Columns[c]
		val, _ := v.cell(i, c)
		names = append(names, col.Name)
		if val.Null {
			vals = append(vals, "NULL")
		} else {
			vals = append(vals, val.S)
		}
	}
	return strings.Join(names, "\t") + "\n" + strings.Join(vals, "\t")
}
