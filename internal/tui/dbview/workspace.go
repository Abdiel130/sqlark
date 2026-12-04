// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package dbview

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/Abdiel130/sqlark/internal/config"
	"github.com/Abdiel130/sqlark/internal/theme"
	"github.com/Abdiel130/sqlark/internal/tui/fx"
)

// Las pestañas de trabajo. Cada una es una tabla con su filtro, su orden, su
// posición y la pestaña interna a la vista (datos, columnas…). Elegir una
// tabla en la lista la muestra en la pestaña del frente; ctrl+⏎ (o ctrl+clic)
// la abre en otra, y seguir una relación siempre abre otra junto a la actual,
// así lo que se estaba viendo no se pierde: «<» regresa a ella.
//
// Al salir se puede guardar el espacio de trabajo: las pestañas y cómo se
// dejó cada una. Al volver a abrir la base se restaura tal cual.

// workTab es una pestaña de trabajo.
type workTab struct {
	id     int
	table  string // la tabla que se muestra ("" = pestaña vacía)
	tab    tab    // pestaña interna: datos, columnas…
	tabAt  time.Time
	tabX0  [2]int // posición del subrayado antes del cambio (inicio, ancho)
	record bool   // la ficha del registro está abierta
	// views es lo de cada tabla que se mostró en esta pestaña: al volver a
	// una, sigue donde se dejó.
	views  map[string]*tableView
	opener int       // id de la pestaña desde la que se abrió (0: ninguna)
	born   time.Time // al abrirse brilla un momento
	// Al recorrer la lista, la pestaña muestra cada tabla al pasar; before es
	// la que tenía antes de empezar, para devolvérsela si lo elegido se abre
	// en otra pestaña.
	browsing bool
	before   string
}

func (m *Model) blankTab() *workTab {
	m.nextTab++
	return &workTab{id: m.nextTab, views: map[string]*tableView{}}
}

// tabIndex es el lugar de la pestaña con ese id (-1: ya no existe).
func (m *Model) tabIndex(id int) int {
	for i, t := range m.tabs {
		if t.id == id {
			return i
		}
	}
	return -1
}

func (m *Model) tabsGlowing() bool {
	for _, t := range m.tabs {
		if !t.born.IsZero() && m.now.Sub(t.born) < newTabGlow {
			return true
		}
	}
	return false
}

// tabKey son las teclas de las pestañas de trabajo; sirven en cualquier panel.
func (m *Model) tabKey(s string) (tea.Cmd, bool) {
	switch s {
	case "ctrl+t":
		return m.newEmptyTab(), true
	case "ctrl+w":
		return m.closeTab(m.tabIndex(m.id)), true
	case "alt+right", "ctrl+pgdown":
		return m.cycleTab(1), true
	case "alt+left", "ctrl+pgup":
		return m.cycleTab(-1), true
	}
	if len(s) == 5 && strings.HasPrefix(s, "alt+") && s[4] >= '1' && s[4] <= '9' {
		i := int(s[4] - '1')
		if i >= len(m.tabs) {
			m.notify("Solo hay "+plural(len(m.tabs), "pestaña", "pestañas"), toastInfo)
			return nil, true
		}
		return m.switchTab(i), true
	}
	return nil, false
}

// switchTab pasa a la pestaña i.
func (m *Model) switchTab(i int) tea.Cmd {
	if i < 0 || i >= len(m.tabs) {
		return nil
	}
	m.edit = nil
	m.browsing = false
	t := m.tabs[i]
	m.workTab = t
	m.tabAt = time.Time{}
	if t.table == "" {
		m.focus = focusTables
		return nil
	}
	m.side.moveTo(t.table)
	m.focus = focusMain
	m.countUse()
	return m.load(t.table)
}

func (m *Model) cycleTab(d int) tea.Cmd {
	if len(m.tabs) < 2 {
		return nil
	}
	n := len(m.tabs)
	return m.switchTab(((m.tabIndex(m.id)+d)%n + n) % n)
}

// insertTab pone la pestaña junto a la actual (after) o al final, y la trae
// al frente.
func (m *Model) insertTab(t *workTab, after bool) tea.Cmd {
	t.born = m.now
	at := len(m.tabs)
	if after {
		at = m.tabIndex(m.id) + 1
	}
	m.tabs = append(m.tabs[:at:at], append([]*workTab{t}, m.tabs[at:]...)...)
	return m.switchTab(at)
}

// newEmptyTab abre una pestaña vacía: el foco va a la lista para elegir qué
// mostrar en ella.
func (m *Model) newEmptyTab() tea.Cmd {
	cmd := m.insertTab(m.blankTab(), false)
	m.notify("Pestaña nueva · elige una tabla", toastInfo)
	return cmd
}

// openTab abre la tabla (con un filtro) en otra pestaña. fromHere: la abre
// junto a la actual y «<» regresa a esta. dedup: si ya hay una pestaña con la
// misma tabla y el mismo filtro, pasa a ella en vez de repetirla.
func (m *Model) openTab(table, where string, fromHere, dedup bool) tea.Cmd {
	if dedup {
		for i, t := range m.tabs {
			if t.table != table {
				continue
			}
			if v := t.views[table]; v == nil && where == "" || v != nil && v.where == where {
				t.tab = tabData
				return m.switchTab(i)
			}
		}
	}
	if m.browsing {
		m.browsing = false
		m.table = m.before
		m.side.moveTo(table)
	}
	t := m.blankTab()
	t.table = table
	if fromHere && m.table != "" {
		t.opener = m.id
	}
	v := m.newView(table)
	v.where, v.whereIn = where, newInput(where)
	t.views[table] = v
	return m.insertTab(t, fromHere)
}

// closeTab cierra la pestaña i. La última no se cierra: se vacía. Los cambios
// sin guardar no se pierden: son de la tabla y siguen ahí al volver a abrirla.
func (m *Model) closeTab(i int) tea.Cmd {
	if i < 0 || i >= len(m.tabs) {
		return nil
	}
	closing := m.tabs[i]
	if p := m.pend[closing.table]; p != nil && p.count() > 0 {
		m.notify(closing.table+" sigue con cambios sin guardar · ctrl+s al volver a abrirla", toastWarn)
	}
	if len(m.tabs) == 1 {
		m.tabs[0] = m.blankTab()
		m.workTab = m.tabs[0]
		m.focus = focusTables
		return nil
	}
	m.tabs = append(m.tabs[:i:i], m.tabs[i+1:]...)
	for _, t := range m.tabs {
		if t.opener == closing.id {
			t.opener = closing.opener
		}
	}
	if closing != m.workTab {
		return nil
	}
	// Se regresa a la pestaña de origen; si no hay, a la de al lado.
	next := m.tabIndex(closing.opener)
	if next < 0 {
		next = min(i, len(m.tabs)-1)
	}
	return m.switchTab(next)
}

// --- Franja de pestañas ------------------------------------------------------

// stripItem es una pestaña dibujada en la franja (o el «+» para abrir otra).
type stripItem struct {
	tab    int // índice de la pestaña; -1: el «+»
	x, w   int // relativo a la franja
	closeX int // la × de la pestaña del frente (relativo; -1: no hay)
	text   string
}

// tabCell dibuja una pestaña. level recorta: 0 completa, 1 sin filtro,
// 2 además con el nombre corto.
func (m *Model) tabCell(i, level int) (text string, w, closeAt int) {
	th := m.th
	p := th.P
	t := m.tabs[i]
	active := t == m.workTab
	var bg lipgloss.Style
	if active {
		bg = lipgloss.NewStyle().Background(p.Raised)
	}
	st := func(s lipgloss.Style) lipgloss.Style {
		if active {
			return s.Background(p.Raised)
		}
		return s
	}
	var b strings.Builder
	add := func(s lipgloss.Style, part string) {
		b.WriteString(st(s).Render(part))
		w += runeLen(part)
	}
	closeAt = -1
	add(bg, " ")
	if i < 9 {
		add(th.Faint, itoa(i+1)+" ")
	}
	name := t.table
	glyph := theme.GlyphTable
	if info := m.tableInfo(t.table); info != nil && info.View {
		glyph = theme.GlyphView
	}
	nameCol := p.Muted
	if active {
		nameCol = p.Bright
	}
	if !t.born.IsZero() {
		if g := 1 - fx.OutCubic(fx.Progress(m.now.Sub(t.born), 0, newTabGlow)); g > 0 {
			nameCol = nameCol.Mix(p.Amber, g)
		}
	}
	if name == "" {
		add(th.Faint, "nueva pestaña")
	} else {
		if level >= 2 {
			name = cut(name, 12)
		}
		add(th.Faint, glyph+" ")
		add(theme.Fg(nameCol).Bold(active), name)
		if v := t.views[t.table]; v != nil && v.where != "" && level == 0 {
			add(th.Faint, " "+theme.GlyphDot+" "+cut(v.where, 22))
		}
		if pd := m.pend[t.table]; pd != nil && pd.count() > 0 {
			add(th.Warn, " "+theme.GlyphEdited)
		}
	}
	if active && len(m.tabs) > 1 || active && t.table != "" {
		add(bg, " ")
		closeAt = w
		add(th.Faint, theme.GlyphClose)
	}
	add(bg, " ")
	return b.String(), w, closeAt
}

// stripLayout acomoda las pestañas en w columnas. Si no caben, primero se
// recortan los filtros, luego los nombres y al final se muestran las que
// rodean a la del frente, con «‹ n» y «n ›» contando las escondidas.
func (m *Model) stripLayout(w int) (items []stripItem, hiddenL, hiddenR int) {
	const gap = 1
	newW := 2 // « +»
	var cells []stripItem
	for level := 0; level <= 2; level++ {
		cells = cells[:0]
		total := newW
		for i := range m.tabs {
			text, cw, cx := m.tabCell(i, level)
			cells = append(cells, stripItem{tab: i, w: cw, closeX: cx, text: text})
			total += cw + gap
		}
		if total <= w {
			break
		}
	}
	active := max(m.tabIndex(m.id), 0)
	lo, hi := 0, len(cells)-1
	fits := func(lo, hi int) bool {
		used := newW
		if lo > 0 {
			used += 4
		}
		if hi < len(cells)-1 {
			used += 4
		}
		for i := lo; i <= hi; i++ {
			used += cells[i].w + gap
		}
		return used <= w
	}
	if !fits(lo, hi) {
		lo, hi = active, active
		for {
			grew := false
			if hi+1 < len(cells) && fits(lo, hi+1) {
				hi++
				grew = true
			}
			if lo > 0 && fits(lo-1, hi) {
				lo--
				grew = true
			}
			if !grew {
				break
			}
		}
	}
	hiddenL, hiddenR = lo, len(cells)-1-hi
	x := 0
	if hiddenL > 0 {
		x = 4
	}
	for i := lo; i <= hi; i++ {
		c := cells[i]
		c.x = x
		if c.closeX >= 0 {
			c.closeX += x
		}
		items = append(items, c)
		x += c.w + gap
	}
	if hiddenR > 0 {
		x += 4
	}
	items = append(items, stripItem{tab: -1, x: x, w: 1, closeX: -1, text: m.th.Faint.Render(theme.GlyphNew)})
	return items, hiddenL, hiddenR
}

// tabStrip dibuja la franja de pestañas en w columnas.
func (m *Model) tabStrip(w int) string {
	t := m.th
	items, hl, hr := m.stripLayout(w)
	var b strings.Builder
	x := 0
	if hl > 0 {
		b.WriteString(t.Faint.Render(theme.GlyphBack + itoa(min(hl, 9)) + "  "))
		x = 4
	}
	for _, it := range items {
		if it.tab < 0 && hr > 0 {
			b.WriteString(strings.Repeat(" ", max(it.x-4-x, 0)))
			b.WriteString(t.Faint.Render(itoa(min(hr, 9)) + theme.GlyphArrow + "  "))
			x = it.x
		}
		b.WriteString(strings.Repeat(" ", max(it.x-x, 0)))
		b.WriteString(it.text)
		x = it.x + it.w
	}
	return fx.PadRight(cutANSI(b.String(), w), w)
}

// clickStrip maneja un clic en la franja (x relativo a ella).
func (m *Model) clickStrip(x int, button tea.MouseButton, double bool) tea.Cmd {
	g := m.geom()
	items, _, _ := m.stripLayout(g.strip.w)
	for _, it := range items {
		x0, x1 := it.x, it.x+it.w
		if it.tab < 0 { // el «+» es angosto: se le da aire para atinarle
			x0, x1 = x0-1, x1+1
		}
		if x < x0 || x >= x1 {
			continue
		}
		switch {
		case it.tab < 0:
			return m.newEmptyTab()
		case button == tea.MouseMiddle || it.closeX >= 0 && x == it.closeX:
			return m.closeTab(it.tab)
		}
		return m.switchTab(it.tab)
	}
	if double && button == tea.MouseLeft {
		return m.newEmptyTab()
	}
	return nil
}

// --- Espacio de trabajo ------------------------------------------------------

// paneName es el nombre de una pestaña interna en el espacio guardado.
func paneName(t tab) string { return strings.ToLower(tabNames[t]) }

func paneByName(s string) tab {
	for i := range tabCount {
		if paneName(i) == s {
			return i
		}
	}
	return tabData
}

// snapshot arma el espacio de trabajo tal como está.
func (m *Model) snapshot() *config.Space {
	sp := &config.Space{Saved: m.now.UTC().Truncate(time.Second), Focus: "datos"}
	if m.focus == focusTables {
		sp.Focus = "tablas"
	}
	if n := len(m.history); n > 0 {
		sp.History = append([]string(nil), m.history[max(n-20, 0):]...)
	}
	for i, t := range m.tabs {
		if t == m.workTab {
			sp.Active = i
		}
		st := config.SpaceTab{Table: t.table, Record: t.record}
		if t.tab != tabData {
			st.Pane = paneName(t.tab)
		}
		if o := m.tabIndex(t.opener); o >= 0 {
			st.Opener = o + 1
		}
		if v := t.views[t.table]; v != nil {
			m.snapView(v, &st)
		}
		sp.Tabs = append(sp.Tabs, st)
	}
	return sp
}

func (m *Model) snapView(v *tableView, st *config.SpaceTab) {
	st.Where, st.Order = v.where, v.order
	if v.limit != defaultLimit {
		st.Limit = v.limit
	}
	// Las filas nuevas sin guardar no se guardan: la posición se cuenta sin ellas.
	ins := len(v.pend.inserts)
	st.Row, st.RowOff = max(v.row-ins, 0), max(v.rowOff-ins, 0)
	if v.wantRow >= 0 {
		st.Row, st.RowOff = v.wantRow, v.wantOff
	}
	for t := tabColumns; t < tabCount; t++ {
		if v.lcur[t] > 0 {
			if st.Lists == nil {
				st.Lists = map[string]int{}
			}
			st.Lists[paneName(t)] = v.lcur[t]
		}
	}
	if v.schema == nil {
		// Nunca se mostró: se conserva lo que traía del espacio anterior.
		if r := v.restore; r != nil {
			st.Col, st.Widths, st.Selected = r.Col, r.Widths, r.Selected
		}
		return
	}
	cols := v.schema.Columns
	if c := m.curColumn(v); c != nil {
		st.Col = c.Name
	}
	for c, d := range v.adjust {
		if d != 0 && c < len(cols) {
			if st.Widths == nil {
				st.Widths = map[string]int{}
			}
			st.Widths[cols[c].Name] = d
		}
	}
	for _, c := range v.selCols() {
		if c < len(cols) {
			st.Selected = append(st.Selected, cols[c].Name)
		}
	}
}

// restore abre el espacio guardado. Las tablas que ya no existen se omiten.
// Solo se lee la pestaña del frente; las demás, al mostrarse.
func (m *Model) restore(sp *config.Space) (tea.Cmd, bool) {
	byIndex := map[int]*workTab{}
	var tabs []*workTab
	missing := 0
	for i, st := range sp.Tabs {
		if st.Table != "" && m.tableInfo(st.Table) == nil {
			missing++
			continue
		}
		t := m.blankTab()
		t.table, t.record, t.tab = st.Table, st.Record, paneByName(st.Pane)
		if st.Table != "" {
			v := m.newView(st.Table)
			v.where, v.whereIn = st.Where, newInput(st.Where)
			v.order, v.orderIn = st.Order, newInput(st.Order)
			if st.Limit > 0 {
				v.limit = st.Limit
				v.limitIn.set(itoa(st.Limit))
			}
			v.wantRow, v.wantOff = max(st.Row, 0), max(st.RowOff, 0)
			for name, cur := range st.Lists {
				if p := paneByName(name); p != tabData {
					v.lcur[p] = cur
				}
			}
			r := st
			v.restore = &r
			t.views[st.Table] = v
		}
		byIndex[i] = t
		tabs = append(tabs, t)
	}
	if len(tabs) == 0 {
		return nil, false
	}
	for i, st := range sp.Tabs {
		if t, o := byIndex[i], byIndex[st.Opener-1]; t != nil && o != nil && st.Opener > 0 {
			t.opener = o.id
		}
	}
	m.tabs = tabs
	m.history = append([]string(nil), sp.History...)
	m.histPos = len(m.history)
	active := 0
	if t := byIndex[sp.Active]; t != nil {
		active = m.tabIndex(t.id)
	}
	cmd := m.switchTab(active)
	if sp.Focus == "tablas" {
		m.focus = focusTables
	}
	// Abrir una tabla desde el árbol la trae al frente (o la agrega).
	if m.o.Table != "" && m.tableInfo(m.o.Table) != nil {
		cmd = m.openTab(m.o.Table, "", false, true)
		m.focus = focusMain
	}
	msg := "Espacio restaurado · " + plural(len(tabs), "pestaña", "pestañas")
	if missing > 0 {
		msg += " (" + plural(missing, "tabla ya no existe", "tablas ya no existen") + ")"
	}
	m.notify(msg, toastOK)
	return cmd, true
}

// askSpace pregunta si guardar el espacio antes de salir. Sin nada abierto
// no hay qué guardar: se sale y la próxima vez empieza vacío.
func (m *Model) askSpace() {
	for _, t := range m.tabs {
		if t.table != "" {
			m.modal = &spaceModal{}
			return
		}
	}
	m.forgetSpace()
	m.closed = true
}

func (m *Model) forgetSpace() {
	if m.base.Space != nil {
		m.base.Space = nil
		m.savePrefs()
	}
}

type spaceModal struct{}

func (spaceModal) update(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	switch k.String() {
	case "enter", "s", "g":
		m.base.Space = m.snapshot()
		m.savePrefs()
		m.closed = true
		return true, nil
	case "n":
		m.forgetSpace()
		m.closed = true
		return true, nil
	case "esc":
		return true, nil
	}
	return false, nil
}

func (spaceModal) view(m *Model) (string, []string, int) {
	t := m.th
	cw := min(m.w-4, 76)
	inner := cw - 6
	body := []string{
		t.Text.Render(cut("Al volver a abrir "+m.Title()+" todo se abre como lo dejas:", inner)),
		t.Muted.Render(cut("pestañas, filtros, orden, columnas elegidas y posición.", inner)),
		"",
	}
	const maxTabs = 8
	for i, tb := range m.tabs {
		if i == maxTabs {
			body = append(body, t.Faint.Render("y "+plural(len(m.tabs)-maxTabs, "pestaña más", "pestañas más")))
			break
		}
		name := tb.table
		if name == "" {
			body = append(body, t.Faint.Render(itoa(i+1)+"  nueva pestaña"))
			continue
		}
		line := t.Faint.Render(itoa(i+1)+"  "+theme.GlyphTable+" ") + t.Bright.Render(name)
		if v := tb.views[name]; v != nil && v.where != "" {
			line += t.Faint.Render("  " + theme.GlyphDot + "  " + cut(v.where, max(inner-runeLen(name)-10, 8)))
		}
		body = append(body, line)
	}
	body = append(body, "", t.Faint.Render("Si no lo guardas, la próxima vez empieza vacío."))
	return "¿Guardar el espacio de trabajo?", body, cw
}

func (spaceModal) hints(m *Model) string {
	return m.th.Hints(theme.GlyphEnter, "guardar y salir", "n", "no guardar", "esc", "quedarme")
}
