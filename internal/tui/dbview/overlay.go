// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package dbview

import (
	"context"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/Abdiel130/sqlark/internal/theme"
	"github.com/Abdiel130/sqlark/internal/tui/fx"
)

// --- Ventanas flotantes ------------------------------------------------------

// modal es una ventana flotante centrada (ayuda, revisar cambios, salir con
// cambios). update devuelve true cuando se cierra.
type modal interface {
	update(m *Model, k tea.KeyPressMsg) (done bool, cmd tea.Cmd)
	view(m *Model) (title string, body []string, width int)
	hints(m *Model) string
}

// card arma una tarjeta: el horizonte de marca arriba y fondo elevado.
func (m *Model) card(title string, body []string, hints string, cw int) []string {
	p := m.th.P
	inner := cw - 4
	lines := []string{fx.HeaderHorizon.Line(cw, p), ""}
	if title != "" {
		lines = append(lines, "  "+m.th.Title.Render(title), "")
	}
	for _, l := range body {
		lines = append(lines, "  "+fx.PadRight(l, inner))
	}
	if hints != "" {
		lines = append(lines, "", "  "+hints)
	}
	lines = append(lines, "")
	for i, l := range lines {
		lines[i] = fx.Fill(l, p.Surface, cw)
	}
	return lines
}

func (m *Model) overlay(bg []string) []string {
	title, body, cw := m.modal.view(m)
	cw = min(cw, m.w-4)
	lines := m.card(title, body, m.modal.hints(m), cw)
	if len(lines) > m.h-2 {
		lines = append(lines[:m.h-3], lines[len(lines)-1])
	}
	x := (m.w - cw) / 2
	y := max((m.h-len(lines))/2-1, 1)
	return fx.Overlay(fx.Dim(bg, m.th.P.Line), strings.Join(lines, "\n"), x, y)
}

// modalRect es dónde queda la ventana (para el ratón).
func (m *Model) modalRect() rect {
	title, body, cw := m.modal.view(m)
	cw = min(cw, m.w-4)
	n := len(m.card(title, body, m.modal.hints(m), cw))
	return rect{(m.w - cw) / 2, max((m.h-n)/2-1, 1), cw, n}
}

// --- Ayuda -------------------------------------------------------------------

type helpModal struct{}

func (helpModal) update(_ *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	switch k.String() {
	case "esc", "q", "?", "enter":
		return true, nil
	}
	return false, nil
}

// helpGroups son las teclas de la ayuda. «@ámbito.acción» se cambia por la
// tecla en uso (los atajos se pueden cambiar); lo demás es fijo.
var helpGroups = []struct {
	title string
	keys  [][2]string
}{
	{"Moverse", [][2]string{
		{"tab", "tablas ⇄ datos"}, {"1-6  @base.tab_prev @base.tab_next", "datos, columnas, índices…"}, {"↑↓←→ hjkl", "celdas"},
		{"ctrl+flecha", "hasta el extremo en esa dirección"}, {"g G  0 $", "primera y última fila o columna"},
		{"pgup pgdn", "página (H L: saltar columnas)"}, {"esc", "volver un nivel"},
		{"@global.palette", "paleta: comandos, ajustes y atajos"}, {"@global.quit", "salir de la base sin preguntar"},
	}},
	{"Tablas", [][2]string{
		{"@tablas.search", "buscar tabla"}, {"@tablas.sort_next", "orden: inteligente, recientes, frecuentes, a-z, tuyo"},
		{"@tablas.pin", "fijar arriba"}, {"@tablas.move_up @tablas.move_down", "mover (orden propio)"},
		{"⏎", "abrir"}, {"@tablas.reload", "recargar lista"},
		{"@tablas.create  @tablas.edit  @tablas.drop", "crear, editar o eliminar tabla"},
		{"@tablas.export", "exportar la tabla (SQL, CSV, JSON o XLSX)"},
		{"@tablas.import", "importar un CSV a la tabla"},
	}},
	{"Editar", [][2]string{
		{"@datos.edit", "editar celda"}, {"@datos.new_row  @datos.copy_row_new", "fila nueva o copia de esta"},
		{"@datos.delete_row", "marcar para borrar"}, {"@datos.undo", "deshacer"},
		{"@base.save", "guardar (producción: revisar antes)"}, {"ctrl+n", "NULL (al editar)"},
		{"⏎ en JSON", "editor grande: ctrl+s listo, ctrl+f formatear"},
	}},
	{"Datos", [][2]string{
		{"@datos.filter", "filtrar (where, orden, límite)"},
		{"@datos.filter_value  @datos.exclude_value  @datos.clear_filter", "filtrar, excluir este valor, quitar"},
		{"@datos.sort", "ordenar por la columna"}, {"@datos.vertical", "un registro a la vez (←→ filas)"},
		{"@datos.record", "ficha al lado"},
		{"@datos.copy  @datos.copy_row", "copiar celda (o las elegidas) o fila"},
		{"shift+←→ @datos.select_column", "elegir columnas (registro: shift+↑↓)"},
		{"@datos.wider @datos.narrower @datos.width_reset", "ancho de la columna"}, {"@datos.reread", "volver a leer la tabla"},
		{"@base.refresh_all", "actualizar todo (y solo, si está activo)"},
		{"@datos.export", "exportar lo que se ve (columnas, filtro, orden)"},
		{"@datos.import", "importar un CSV a la tabla"},
	}},
	{"Consola SQL", [][2]string{
		{"@base.console", "abrir o cerrar la consola"}, {"@consola.run", "ejecutar la sentencia del cursor"},
		{"@consola.run_all", "ejecutar todo (en una transacción)"}, {"@consola.preview", "vista previa de una escritura"},
		{"@base.history", "historial de consultas (tab: todas las bases)"},
		{"@consola.history_prev @consola.history_next", "consulta anterior o siguiente del historial"},
		{"esc", "cancelar lo que corre / ir a resultados"}, {"@resultados.prev @resultados.next", "resultado anterior o siguiente"},
		{"producción", "las escrituras siempre se previsualizan"},
		{"v (ctrl+t)", "en la vista previa: filas o tabla completas"},
		{"n", "en la tabla completa: siguiente fila que cambia"},
		{"@resultados.export en resultados", "exportar el resultado (o sus columnas elegidas)"},
	}},
	{"Autocompletado", [][2]string{
		{"al escribir", "tablas, columnas y lo que sigue según la posición"},
		{"ctrl+espacio", "abrir las sugerencias"}, {"tab", "escribir la sugerencia"},
		{"↑↓  enter", "elegir otra y escribirla"}, {"esc", "cerrar la lista"},
		{"clic  rueda", "elegir con el ratón"},
		{"también en", "filtro y orden de la barra, tipos y columnas de tablas"},
	}},
	{"Ratón", [][2]string{
		{"clic", "elegir; en un título, ordenar"}, {"doble clic", "abrir o editar"}, {"rueda", "desplazar (shift: columnas)"},
		{"arrastrar", "ancho del panel y orden de tablas"}, {"ctrl+clic", "relación o tabla en otra pestaña"},
		{"clic medio", "abrir en otra pestaña o cerrarla"}, {"shift+clic", "elegir columna (o alt+clic)"},
	}},
	{"Pestañas", [][2]string{
		{"@base.new_tab", "pestaña nueva"}, {"@base.close_tab", "cerrar pestaña"}, {"alt+1-9", "ir a la pestaña"},
		{"@base.prev_tab @base.next_tab", "anterior o siguiente"}, {"@tablas.open_tab", "en tablas: abrir en otra pestaña"},
		{"@datos.follow  @datos.back", "relación en otra pestaña y volver"},
	}},
}

func (helpModal) view(m *Model) (string, []string, int) {
	t := m.th
	cw := min(m.w-4, 104)
	colW := (cw - 4 - 4) / 2
	render := func(g int) []string {
		grp := helpGroups[g]
		out := []string{t.Section.Render(strings.ToUpper(grp.title))}
		for _, k := range grp.keys {
			key := cut(m.keys().Expand(k[0]), 15)
			out = append(out, t.Key.Render(align(key, 15, false))+" "+t.Muted.Render(cut(k[1], colW-16)))
		}
		return append(out, "")
	}
	var left, right []string
	for i := range helpGroups {
		if i%2 == 0 {
			left = append(left, render(i)...)
		} else {
			right = append(right, render(i)...)
		}
	}
	if cw < 80 {
		return "Teclas de la vista de base", append(left, right...), cw
	}
	var body []string
	for i := range max(len(left), len(right)) {
		l, r := "", ""
		if i < len(left) {
			l = left[i]
		}
		if i < len(right) {
			r = right[i]
		}
		body = append(body, fx.PadRight(l, colW)+"    "+r)
	}
	return "Teclas de la vista de base", body, cw
}

func (helpModal) hints(m *Model) string { return m.th.Hints("esc", "cerrar") }

// --- Revisar y guardar -------------------------------------------------------

// review guarda los cambios de la tabla: directo, o en modo producción
// mostrándolos antes para confirmarlos.
func (m *Model) review() tea.Cmd {
	v := m.view()
	if v == nil || v.pend.count() == 0 {
		m.notify("No hay cambios por guardar", toastInfo)
		return nil
	}
	if !m.o.Production {
		return m.apply(v)
	}
	m.modal = &reviewModal{table: v.name}
	return nil
}

// apply manda a la base los cambios pendientes de la tabla.
func (m *Model) apply(v *tableView) tea.Cmd {
	m.console.release()
	changes := v.changes()
	v.applying, v.since = true, m.now
	v.insertedDelta = len(v.pend.inserts) - len(v.pend.deletes)
	src, name, n := m.o.Source, v.name, v.pend.count()
	timeout := m.queryTimeout()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		return appliedMsg{v: v, n: n, err: src.Apply(ctx, name, changes)}
	}
}

type reviewModal struct{ table string }

func (r *reviewModal) update(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	v := m.viewOf(r.table)
	switch k.String() {
	case "esc", "q":
		return true, nil
	case "enter", "ctrl+s":
		return true, m.apply(v)
	case "D":
		v.pend.reset()
		m.notify("Cambios descartados", toastInfo)
		return true, nil
	}
	return false, nil
}

func (r *reviewModal) view(m *Model) (string, []string, int) {
	t := m.th
	v := m.viewOf(r.table)
	cw := min(m.w-4, 96)
	inner := cw - 6
	cols := v.schema.Columns
	keyText := func(vals []Value) string {
		var parts []string
		for _, c := range v.schema.Key() {
			parts = append(parts, display(vals[c]))
		}
		return "#" + strings.Join(parts, ",")
	}
	var body []string
	for _, ins := range v.pend.inserts {
		var parts []string
		for i, c := range cols {
			if ins.set[i] {
				parts = append(parts, c.Name+"="+display(ins.vals[i]))
			}
		}
		desc := strings.Join(parts, "  ")
		if desc == "" {
			desc = "con los valores por omisión"
		}
		body = append(body, t.Success.Render(theme.GlyphAdded+" nueva   ")+t.Text.Render(cut(desc, inner-10)))
	}
	for _, key := range sortedKeys(v.pend.edits) {
		if v.pend.deletes[key] {
			continue
		}
		orig := v.pend.orig[key]
		for c := range cols {
			val, ok := v.pend.edits[key][c]
			if !ok {
				continue
			}
			left := t.Warn.Render(theme.GlyphEdited+" "+align(keyText(orig), 7, false)) + " " + t.Bright.Render(cols[c].Name) + "  "
			room := max(inner-ansiWidth(left)-3, 8)
			before, after := display(orig[c]), display(val)
			half := room / 2
			body = append(body, left+t.Faint.Render(cut(before, half))+t.Faint.Render(" "+theme.GlyphLink+" ")+t.Text.Render(cut(after, room-min(runeLen(before), half))))
		}
	}
	for _, key := range sortedKeys(v.pend.deletes) {
		body = append(body, t.Danger.Render(theme.GlyphRemoved+" "+align(keyText(v.pend.orig[key]), 7, false))+" "+t.Muted.Render("se borra la fila"))
	}
	const maxLines = 14
	if len(body) > maxLines {
		extra := len(body) - maxLines + 1
		body = append(body[:maxLines-1], t.Faint.Render("y "+plural(extra, "cambio más", "cambios más")))
	}
	title := "Guardar " + plural(v.pend.count(), "cambio", "cambios") + " en " + v.name
	return title, body, cw
}

func (r *reviewModal) hints(m *Model) string {
	return m.th.Hints(theme.GlyphEnter, "guardar", "esc", "seguir editando", "D", "descartar todo")
}

// --- Salir con cambios -------------------------------------------------------

// leaveConfirm pregunta antes de salir con cambios sin guardar; quit: se
// sale con el atajo de salir directo (sin preguntar por el espacio).
type leaveConfirm struct {
	changes, tables int
	quit            bool
}

func (l *leaveConfirm) update(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	switch k.String() {
	case "esc", "n":
		return true, nil
	case "D":
		for _, p := range m.pend {
			p.reset()
		}
		if l.quit {
			m.closeSpace()
			return true, nil
		}
		m.askSpace()
		return true, nil
	}
	return false, nil
}

func (l *leaveConfirm) view(m *Model) (string, []string, int) {
	t := m.th
	var names []string
	for _, r := range m.side.rows {
		if p, ok := m.pend[r.table]; ok && p.count() > 0 && !slices.Contains(names, r.table) {
			names = append(names, r.table)
		}
	}
	body := []string{
		t.Text.Render("Hay " + plural(l.changes, "cambio", "cambios") + " sin guardar en " + strings.Join(names, ", ") + "."),
		t.Muted.Render("Guárdalos con ctrl+s en cada tabla, o descártalos y sal."),
	}
	return "¿Salir sin guardar?", body, 64
}

func (l *leaveConfirm) hints(m *Model) string {
	return m.th.Hints("esc", "quedarme", "D", "descartar y salir")
}

// --- Editor de celda ---------------------------------------------------------

// editor edita una celda en una tarjeta pegada a ella: el campo, las
// opciones si es un enum o un booleano, y el tipo para saber qué se espera.
// En una fila nueva, Enter pasa a la siguiente columna (se llena como un
// formulario, sin soltar el teclado).
type editor struct {
	row, col int
	in       input
	null     bool // el valor es NULL y no se ha escrito nada
	nullable bool
	opts     []string
	chain    bool // fila nueva: Enter avanza a la siguiente columna

	// JSON: se edita formateado en una ventana grande y se guarda compacto.
	area     *textArea
	areaH    int    // líneas visibles del área (para pgup y pgdn)
	orig     string // el valor al abrir, para no marcar cambios de puro formato
	readOnly bool   // solo para leer (la tabla no se puede editar)
}

func newEditor(v *tableView, row, col int) *editor {
	c := v.schema.Columns[col]
	val, mark := v.cell(row, col)
	e := &editor{row: row, col: col, nullable: c.Nullable, opts: c.Enum}
	if c.Kind == KindBool {
		e.opts = []string{"1", "0"}
	}
	if c.Kind == KindJSON {
		e.opts = nil
		switch {
		case mark == markDefault && c.auto(), val.Null:
			e.null = val.Null
			e.area = newTextArea("")
		default:
			e.orig = val.S
			e.area = newTextArea(prettyJSON(val.S))
		}
		return e
	}
	switch {
	case mark == markDefault && c.auto():
		e.in = newInput("")
	case val.Null:
		e.null = true
		e.in = newInput("")
	default:
		e.in = newInput(val.S)
	}
	return e
}

func (e *editor) value() Value {
	if e.area != nil {
		if e.null && e.area.empty() {
			return Null
		}
		return V(e.area.value())
	}
	if e.null && len(e.in.r) == 0 {
		return Null
	}
	return V(e.in.value())
}

// commit deja el valor como cambio pendiente. Devuelve false si no es válido.
func (e *editor) commit(m *Model, v *tableView) bool {
	c := v.schema.Columns[e.col]
	val := e.value()
	if !val.Null {
		switch c.Kind {
		case KindNumber:
			if _, err := strconv.ParseFloat(strings.TrimSpace(val.S), 64); err != nil && val.S != "" {
				m.notify(c.Name+" espera un número", toastWarn)
				return false
			}
		case KindBool:
			if val.S != "0" && val.S != "1" {
				m.notify(c.Name+" acepta 1 (sí) o 0 (no)", toastWarn)
				return false
			}
		case KindEnum:
			ok := false
			for _, o := range c.Enum {
				ok = ok || o == val.S
			}
			if !ok {
				m.notify(c.Name+" acepta: "+strings.Join(c.Enum, ", "), toastWarn)
				return false
			}
		case KindJSON:
			if e.area == nil {
				break
			}
			compact, err := compactJSON(val.S)
			if err != nil {
				m.notify(c.Name+": "+err.Error(), toastWarn)
				return false
			}
			// Si solo cambió el formato, el valor sigue siendo el original.
			if was, err := compactJSON(e.orig); err == nil && was == compact {
				compact = e.orig
			}
			val = V(compact)
		}
	}
	if val.Null && !c.Nullable && (!c.auto() || v.rowMark(e.row) != markAdded) {
		m.notify(c.Name+" no acepta NULL", toastWarn)
		return false
	}
	_, mark := v.cell(e.row, e.col)
	if mark == markDefault && c.auto() && val.S == "" {
		return true
	}
	v.setCell(e.row, e.col, val)
	return true
}

func (e *editor) key(m *Model, k tea.KeyPressMsg) tea.Cmd {
	v := m.view()
	if v == nil || v.schema == nil {
		m.edit = nil
		return nil
	}
	if e.area != nil {
		return e.jsonKey(m, v, k)
	}
	move := func(d int) { e.next(m, v, d) }
	switch k.String() {
	case "esc":
		m.edit = nil
	case "enter":
		if !e.commit(m, v) {
			return nil
		}
		if e.chain {
			move(1)
		} else {
			m.edit = nil
		}
	case "tab":
		if e.commit(m, v) {
			move(1)
		}
	case "shift+tab":
		if e.commit(m, v) {
			move(-1)
		}
	case "ctrl+n":
		if !e.nullable {
			m.notify(v.schema.Columns[e.col].Name+" no acepta NULL", toastWarn)
			return nil
		}
		e.null, e.in = true, newInput("")
		if e.commit(m, v) {
			m.edit = nil
		}
	case "up", "down":
		if len(e.opts) > 0 {
			i := -1
			for j, o := range e.opts {
				if o == e.in.value() {
					i = j
				}
			}
			d := 1
			if k.String() == "up" {
				d = -1
			}
			i = ((i+d)%len(e.opts) + len(e.opts)) % len(e.opts)
			e.in.set(e.opts[i])
			e.null = false
		}
	default:
		if e.in.key(k) {
			e.null = false
		}
	}
	return nil
}

// next pasa a editar la columna siguiente (d=1) o la anterior (d=-1).
func (e *editor) next(m *Model, v *tableView, d int) {
	cols := v.schema.Columns
	c := e.col
	for {
		c += d
		if c < 0 || c >= len(cols) {
			m.edit = nil
			if d > 0 && e.chain {
				m.notify("Fila lista · ctrl+s para guardar", toastOK)
			}
			return
		}
		if cols[c].locked() == "" && (!cols[c].auto() || v.rowMark(e.row) != markAdded) {
			break
		}
	}
	v.col = c
	ne := newEditor(v, e.row, c)
	ne.chain = e.chain
	m.edit = ne
}

// editorCard arma la tarjeta del editor y dice dónde va.
func (e *editor) layout(m *Model, g geom) (lines []string, x, y int) {
	if e.area != nil {
		return e.jsonLayout(m)
	}
	t := m.th
	p := t.P
	v := m.view()
	c := v.schema.Columns[e.col]
	area := g.grid
	if area.w == 0 {
		area = g.content
	}
	// Celda de referencia.
	cx, cw := area.x, 20
	for _, s := range m.slots(v, max(area.w, 1)) {
		if s.c == e.col {
			cx, cw = area.x+s.x, s.w
		}
	}
	cy := area.y + 2 + e.row - v.rowOff
	if g.grid.w == 0 {
		// En la ficha: pegado al renglón de la columna.
		cx, cw = g.rec.x+v.recValX, max(g.rec.w-v.recValX-4, 20)
		cy = g.rec.y + v.recLine
	}
	width := min(max(cw+6, 46), max(g.main.w, 20))
	inner := width - 4

	var info []string
	info = append(info, c.Type)
	switch {
	case c.Nullable:
		info = append(info, "admite NULL")
	default:
		info = append(info, "obligatoria")
	}
	if c.HasDef {
		info = append(info, "por omisión "+c.Default)
	}
	if c.Ref != nil {
		info = append(info, theme.GlyphLink+" "+c.Ref.Table)
	}
	head := t.Bright.Render(c.Name) + "  " + t.Faint.Render(cut(strings.Join(info, " · "), inner-runeLen(c.Name)-2))
	ph := ""
	if e.null {
		ph = "NULL"
	}
	field := e.in.view(t, inner, true, ph, "", p.Raised)
	body := []string{head, "", fx.Fill(field, p.Raised, inner)}
	if len(e.opts) > 0 {
		var opts []string
		for _, o := range e.opts {
			label := o
			if c.Kind == KindBool {
				label = map[string]string{"1": "1 sí", "0": "0 no"}[o]
			}
			if o == e.in.value() {
				opts = append(opts, theme.Fg(p.Ink).Background(p.Amber).Bold(true).Render(" "+label+" "))
			} else {
				opts = append(opts, t.Muted.Render(" "+label+" "))
			}
		}
		body = append(body, "", cutANSI(strings.Join(opts, " "), inner))
	}
	hints := []string{theme.GlyphEnter, "listo"}
	if e.chain {
		hints = []string{theme.GlyphEnter, "siguiente"}
	}
	hints = append(hints, "esc", "cancelar")
	if len(e.opts) > 0 {
		hints = append(hints, "↑↓", "elegir")
	}
	if e.nullable {
		hints = append(hints, "ctrl+n", "NULL")
	}
	lines = m.card("", body, t.Hints(hints...), width)
	x = min(max(cx-2, 1), m.w-width-1)
	y = cy + 1
	if y+len(lines) > m.h-1 {
		y = cy - len(lines)
	}
	y = max(y, 1)
	return lines, x, y
}

func (e *editor) overlay(m *Model, g geom, bg []string) []string {
	lines, x, y := e.layout(m, g)
	if e.area != nil {
		// La ventana grande del JSON va sobre el fondo apagado, como las demás.
		bg = fx.Dim(bg, m.th.P.Line)
	}
	return fx.Overlay(bg, strings.Join(lines, "\n"), x, y)
}
