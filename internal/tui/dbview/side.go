// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package dbview

import (
	"math"
	"slices"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"

	"github.com/Abdiel130/sqlark/internal/config"
	"github.com/Abdiel130/sqlark/internal/schema"
	"github.com/Abdiel130/sqlark/internal/theme"
	"github.com/Abdiel130/sqlark/internal/tui/fx"
)

// El panel de tablas: una lista con secciones según el modo de orden. El
// orden se calcula al abrir la vista y al cambiar de modo, no cada vez que
// se usa una tabla: así la lista nunca se mueve bajo el cursor.

type sideRow struct {
	title string // sección ("" en una tabla)
	count int
	table string
	match []int
}

func (r sideRow) selectable() bool { return r.table != "" }

type sidebar struct {
	rows      []sideRow
	cur, off  int
	searching bool
	query     string
	cascadeAt time.Time // al reordenar, las filas aparecen en cascada
	glow      string    // tabla que brilla (recién movida o fijada)
	glowAt    time.Time
}

func (s *sidebar) firstTable() string {
	for _, r := range s.rows {
		if r.selectable() {
			return r.table
		}
	}
	return ""
}

func (s *sidebar) current() string {
	if s.cur >= 0 && s.cur < len(s.rows) {
		return s.rows[s.cur].table
	}
	return ""
}

func (s *sidebar) moveTo(name string) bool {
	for i, r := range s.rows {
		if r.table == name {
			s.cur = i
			return true
		}
	}
	return false
}

func (s *sidebar) step(d int) {
	for i := s.cur + d; i >= 0 && i < len(s.rows); i += d {
		if s.rows[i].selectable() {
			s.cur = i
			return
		}
	}
}

// Títulos de las secciones del panel de tablas.
const (
	secPinned  = "FIJADAS"
	secFreq    = "MÁS USADAS"
	secRecent  = "RECIENTES"
	secOther   = "OTRAS"
	secUnused  = "SIN USAR"
	secAll     = "TODAS"
	secViews   = "VISTAS"
	secCustom  = "TU ORDEN"
	secResults = "RESULTADOS"
)

// resort recalcula el orden y las secciones. cascade anima la lista nueva.
func (m *Model) resort(cascade bool) {
	keep := m.side.current()
	if keep == "" {
		keep = m.table
	}
	b := m.base
	var rows []sideRow
	add := func(title string, names []string) {
		if len(names) == 0 {
			return
		}
		if len(rows) > 0 {
			rows = append(rows, sideRow{})
		}
		rows = append(rows, sideRow{title: title, count: len(names)})
		for _, n := range names {
			rows = append(rows, sideRow{table: n})
		}
	}

	if q := m.side.query; q != "" {
		type hit struct {
			name  string
			pos   []int
			score int
		}
		var hits []hit
		for _, t := range m.tables {
			if pos, ok := fuzzy(q, t.Name); ok {
				hits = append(hits, hit{t.Name, pos, fuzzyScore(pos)})
			}
		}
		slices.SortStableFunc(hits, func(a, b hit) int { return a.score - b.score })
		if len(hits) > 0 {
			rows = append(rows, sideRow{title: secResults, count: len(hits)})
		}
		for _, h := range hits {
			rows = append(rows, sideRow{table: h.name, match: h.pos})
		}
	} else {
		pinned, rest := m.split()
		switch b.Sort {
		case config.SortCustom:
			add(secCustom, m.customOrder())
		case config.SortAlpha:
			add(secPinned, pinned)
			t, v := splitViews(m, rest)
			add(secAll, t)
			add(secViews, v)
		default:
			add(secPinned, pinned)
			used, unused := m.byUse(rest, b.Sort)
			title, other := secFreq, secOther
			switch b.Sort {
			case config.SortRecent:
				title, other = secRecent, secUnused
			case config.SortFreq:
				other = secUnused
			}
			add(title, used)
			t, v := splitViews(m, unused)
			if len(used) == 0 && len(pinned) == 0 {
				other = secAll
			}
			add(other, t)
			add(secViews, v)
		}
	}
	m.side.rows = rows
	if !m.side.moveTo(keep) {
		m.side.cur = 0
		m.side.step(1)
		if len(rows) > 0 && !rows[m.side.cur].selectable() {
			m.side.cur = 0
		}
	}
	if cascade {
		m.side.cascadeAt = m.now
		m.side.off = 0
	}
}

// split separa las fijadas (en su orden) del resto (a-z).
func (m *Model) split() (pinned, rest []string) {
	have := map[string]bool{}
	for _, t := range m.tables {
		have[t.Name] = true
	}
	for _, p := range m.base.Pinned {
		if have[p] {
			pinned = append(pinned, p)
		}
	}
	for _, t := range m.tables {
		if !m.base.IsPinned(t.Name) {
			rest = append(rest, t.Name)
		}
	}
	slices.SortFunc(rest, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
	return pinned, rest
}

func splitViews(m *Model, names []string) (tables, views []string) {
	for _, n := range names {
		if t := m.tableInfo(n); t != nil && t.View {
			views = append(views, n)
		} else {
			tables = append(tables, n)
		}
	}
	return tables, views
}

// byUse separa las tablas usadas (ordenadas según el modo) de las que nunca
// se han usado (a-z).
func (m *Model) byUse(names []string, mode string) (used, unused []string) {
	u := m.base.Usage
	for _, n := range names {
		if u[n].Count > 0 {
			used = append(used, n)
		} else {
			unused = append(unused, n)
		}
	}
	score := func(n string) float64 {
		x := u[n]
		switch mode {
		case config.SortRecent:
			return float64(x.Last.Unix())
		case config.SortFreq:
			return float64(x.Count) + float64(x.Last.Unix())/1e12
		}
		// Inteligente: la frecuencia pesa, pero se enfría con el tiempo. Una
		// tabla usada hoy sube aunque se haya usado poco.
		age := m.now.Sub(x.Last).Hours()
		return math.Log2(1+float64(x.Count)) / (1 + age/72)
	}
	slices.SortStableFunc(used, func(a, b string) int {
		sa, sb := score(a), score(b)
		switch {
		case sa > sb:
			return -1
		case sa < sb:
			return 1
		}
		return 0
	})
	return used, unused
}

// customOrder es el orden del usuario; las tablas nuevas van al final (a-z).
func (m *Model) customOrder() []string {
	have := map[string]bool{}
	for _, t := range m.tables {
		have[t.Name] = true
	}
	var out []string
	seen := map[string]bool{}
	for _, n := range m.base.Custom {
		if have[n] && !seen[n] {
			out = append(out, n)
			seen[n] = true
		}
	}
	var rest []string
	for _, t := range m.tables {
		if !seen[t.Name] {
			rest = append(rest, t.Name)
		}
	}
	slices.SortFunc(rest, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
	return append(out, rest...)
}

// visibleOrder es el orden en que se ven las tablas ahora (sin secciones).
func (m *Model) visibleOrder() []string {
	var out []string
	for _, r := range m.side.rows {
		if r.selectable() {
			out = append(out, r.table)
		}
	}
	return out
}

func (m *Model) cycleSort(d int) {
	i := slices.Index(config.SortModes, m.base.Sort)
	n := len(config.SortModes)
	m.base.Sort = config.SortModes[((i+d)%n+n)%n]
	m.savePrefs()
	m.resort(true)
	m.notify("Orden: "+m.base.Sort+sortHelp[m.base.Sort], toastInfo)
}

var sortHelp = map[string]string{
	config.SortSmart:  " · fijadas, luego lo que más usas últimamente",
	config.SortRecent: " · la última que abriste, arriba",
	config.SortFreq:   " · la que más abres, arriba",
	config.SortAlpha:  " · fijadas arriba y el resto a-z",
	config.SortCustom: " · muévelas con K y J o arrastrando",
}

// moveTable mueve la tabla del cursor d lugares en el orden propio. Si el
// modo no es el propio, lo activa partiendo del orden que se ve.
func (m *Model) moveTable(d int) {
	name := m.side.current()
	if name == "" || m.side.query != "" {
		return
	}
	if m.base.Sort != config.SortCustom {
		m.base.Custom = m.visibleOrder()
		m.base.Sort = config.SortCustom
		m.notify("Orden personalizado: acomoda las tablas a tu gusto", toastInfo)
	} else {
		m.base.Custom = m.customOrder()
	}
	i := slices.Index(m.base.Custom, name)
	j := min(max(i+d, 0), len(m.base.Custom)-1)
	if i < 0 || i == j {
		m.resort(false)
		return
	}
	m.base.Custom = slices.Delete(m.base.Custom, i, i+1)
	m.base.Custom = slices.Insert(m.base.Custom, j, name)
	m.savePrefs()
	m.resort(false)
	m.side.glow, m.side.glowAt = name, m.now
}

// moveTableTo deja la tabla name en la posición del renglón target (al arrastrar).
func (m *Model) moveTableTo(name string, target int) {
	if m.base.Sort != config.SortCustom || target < 0 || target >= len(m.side.rows) {
		return
	}
	to := m.side.rows[target].table
	if to == "" || to == name {
		return
	}
	order := m.customOrder()
	i, j := slices.Index(order, name), slices.Index(order, to)
	if i < 0 || j < 0 {
		return
	}
	order = slices.Delete(order, i, i+1)
	order = slices.Insert(order, j, name)
	m.base.Custom = order
	m.resort(false)
	m.side.moveTo(name)
	m.side.glow, m.side.glowAt = name, m.now
}

func (m *Model) togglePin() {
	name := m.side.current()
	if name == "" {
		return
	}
	on := m.base.TogglePin(name)
	m.savePrefs()
	m.resort(false)
	m.side.moveTo(name)
	m.side.glow, m.side.glowAt = name, m.now
	if on {
		m.notify(name+" fijada arriba", toastOK)
	} else {
		m.notify(name+" ya no está fijada", toastInfo)
	}
}

// --- Teclado -----------------------------------------------------------------

func (m *Model) sideKey(k tea.KeyPressMsg) tea.Cmd {
	prev := m.side.current()
	switch k.String() {
	case "up", "k":
		m.side.step(-1)
	case "down", "j":
		m.side.step(1)
	case "home", "g", "ctrl+up":
		m.side.cur = 0
		m.side.step(1)
	case "end", "G", "ctrl+down":
		m.side.cur = len(m.side.rows)
		m.side.step(-1)
	case "pgup":
		for range max(m.listHeight()-2, 1) {
			m.side.step(-1)
		}
	case "pgdown":
		for range max(m.listHeight()-2, 1) {
			m.side.step(1)
		}
	case "enter", "right", "l":
		if cur := m.side.current(); cur != "" {
			cmd := m.show(cur, false)
			return tea.Batch(cmd, m.setFocus(focusMain))
		}
	case "esc":
		if m.side.query != "" {
			m.side.query = ""
			m.resort(false)
			return nil
		}
		m.leave()
	}
	if cur := m.side.current(); cur != prev && cur != "" {
		return m.show(cur, true)
	}
	return nil
}

// tablesAction es una acción del panel de tablas (tecla o paleta).
func (m *Model) tablesAction(id string) tea.Cmd {
	prev := m.side.current()
	switch id {
	case "open_tab":
		if cur := m.side.current(); cur != "" {
			return m.openTab(cur, "", false, false)
		}
	case "search":
		m.focus = focusTables
		m.side.searching = true
	case "sort_next":
		m.cycleSort(1)
	case "sort_prev":
		m.cycleSort(-1)
	case "pin":
		m.togglePin()
	case "move_up":
		m.moveTable(-1)
	case "move_down":
		m.moveTable(1)
	case "reload":
		m.notify("Recargando tablas", toastInfo)
		return m.loadTables()
	case "record":
		m.record = !m.record
	case "create":
		return m.startDDL(schema.Create, "")
	case "edit":
		return m.startDDL(schema.Edit, m.side.current())
	case "drop":
		return m.startDDL(schema.Drop, m.side.current())
	case "export":
		return m.startExport(m.side.current(), "")
	case "import":
		return m.startImport(m.side.current())
	}
	if cur := m.side.current(); cur != prev && cur != "" {
		return m.show(cur, true)
	}
	return nil
}

func (m *Model) searchKey(k tea.KeyPressMsg) tea.Cmd {
	prev := m.side.current()
	switch k.String() {
	case "esc":
		m.side.searching, m.side.query = false, ""
		m.resort(false)
	case "enter", "ctrl+enter", "alt+enter":
		m.side.searching = false
		if cur := m.side.current(); cur != "" {
			m.side.query = ""
			m.resort(false)
			m.side.moveTo(cur)
			if k.String() != "enter" {
				return m.openTab(cur, "", false, false)
			}
			return tea.Batch(m.show(cur, false), m.setFocus(focusMain))
		}
	case "up", "ctrl+p":
		m.side.step(-1)
	case "down", "ctrl+n":
		m.side.step(1)
	case "backspace":
		if r := []rune(m.side.query); len(r) > 0 {
			m.side.query = string(r[:len(r)-1])
			m.resort(false)
			m.side.cur = 0
			m.side.step(1)
		} else {
			m.side.searching = false
		}
	case "tab":
		m.side.searching = false
		return m.setFocus(focusMain)
	default:
		if k.Text != "" && k.Mod&(tea.ModCtrl|tea.ModAlt) == 0 {
			m.side.query += k.Text
			m.resort(false)
			m.side.cur = 0
			m.side.step(1)
		}
	}
	if cur := m.side.current(); cur != prev && cur != "" {
		return m.show(cur, true)
	}
	return nil
}

// --- Dibujo ------------------------------------------------------------------

// sideHead dibuja el título del panel con el modo de orden a la derecha.
func (m *Model) sideHead(w int) string {
	t := m.th
	title := t.Section
	if m.focus == focusTables {
		title = t.Key
	}
	n := len(m.tables)
	left := " " + title.Render("TABLAS") + " " + t.Faint.Render(itoa(n))
	right := t.Muted.Render(m.base.Sort) + t.Faint.Render(" "+theme.GlyphOpen)
	return spread(left, right, w)
}

func (m *Model) sideSearch() string {
	t := m.th
	switch {
	case m.side.searching:
		return " " + t.Accent.Render("/ ") + t.Bright.Render(m.side.query) + t.Accent.Render(theme.GlyphCaret)
	case m.side.query != "":
		return " " + t.Accent.Render("/ ") + t.Text.Render(m.side.query) + t.Faint.Render("  esc")
	}
	return " " + t.Faint.Render("/ buscar tabla")
}

func (m *Model) listHeight() int {
	g := m.geom()
	return max(g.side.h-3, 1)
}

func (m *Model) sideLines(r rect) []string {
	t := m.th
	out := make([]string, 0, r.h)
	out = append(out, m.sideHead(r.w), fx.PadRight(m.sideSearch(), r.w), "")
	lh := max(r.h-3, 1)
	switch {
	case m.loadingT && len(m.tables) == 0:
		out = append(out, " "+t.Accent.Render(theme.Spin(m.now.Sub(m.side.cascadeAt)))+" "+t.Muted.Render("leyendo tablas"))
	case m.tablesErr != nil && len(m.tables) == 0:
		out = append(out, " "+t.Danger.Render(theme.GlyphError+" no se pudieron leer"), " "+t.Faint.Render("r reintentar"))
	case len(m.side.rows) == 0 && m.side.query != "":
		out = append(out, " "+t.Muted.Render("Nada coincide"))
	case len(m.side.rows) == 0:
		out = append(out, " "+t.Muted.Render("Esta base no tiene tablas"))
	}
	end := min(m.side.off+lh, len(m.side.rows))
	for i := m.side.off; i < end; i++ {
		out = append(out, m.sideRow(i, r.w))
	}
	lines := fx.Fit(strings.Join(out, "\n"), r.w, r.h)
	if m.side.off > 0 && r.h > 3 {
		lines[3] = fx.PadRight(cutANSI(lines[3], r.w-1), r.w-1) + t.Faint.Render("↑")
	}
	if end < len(m.side.rows) {
		lines[r.h-1] = fx.PadRight(cutANSI(lines[r.h-1], r.w-1), r.w-1) + t.Faint.Render("↓")
	}
	return lines
}

func (m *Model) sideRow(i, w int) string {
	t := m.th
	p := t.P
	row := m.side.rows[i]
	if row.title != "" {
		return spread(" "+t.Section.Render(row.title), t.Faint.Render(itoa(row.count))+" ", w)
	}
	if !row.selectable() {
		return ""
	}
	// Cascada: cada fila aparece un poco después que la anterior.
	k := 1.0
	if age := m.now.Sub(m.side.cascadeAt) - time.Duration(i-m.side.off)*fx.Dur(cascadeStep); age < fx.Dur(fadeDur) {
		k = fx.OutCubic(fx.Progress(age, 0, fx.Dur(fadeDur)))
	}
	fade := func(c theme.RGB) theme.RGB { return p.Ink.Mix(c, k) }

	selected := i == m.side.cur
	focused := m.focus == focusTables
	info := m.tableInfo(row.table)
	var b strings.Builder
	switch {
	case selected && focused:
		b.WriteString(t.Accent.Render(theme.GlyphCursor))
	case selected:
		b.WriteString(theme.Fg(p.Faint).Render(theme.GlyphCursor))
	default:
		b.WriteByte(' ')
	}
	glyph, gcol := theme.GlyphTable, p.Faint
	if info != nil && info.View {
		glyph = theme.GlyphView
	}
	if m.base.IsPinned(row.table) {
		glyph, gcol = theme.GlyphPin, p.Amber.Mix(p.Ink, 0.35)
	}
	b.WriteString(theme.Fg(fade(gcol)).Render(glyph) + " ")

	name := p.Text
	if selected {
		name = p.Bright
	}
	if row.table == m.side.glow {
		if g := 1 - fx.OutCubic(fx.Progress(m.now.Sub(m.side.glowAt), 0, fx.Dur(glowDur))); g > 0 {
			name = name.Mix(p.Amber, g)
		}
	}
	b.WriteString(highlight(row.table, row.match, fade(name), p.Amber, selected))

	meta := m.sideMeta(row.table)
	if pd, ok := m.pend[row.table]; ok && pd.count() > 0 {
		meta = t.Warn.Render(theme.GlyphEdited) + " " + meta
	}
	line := spread(b.String(), meta+" ", w)
	if selected && focused {
		return fx.Fill(line, p.Surface, w)
	}
	return line
}

// sideMeta es el dato a la derecha de cada tabla: depende del modo de orden,
// así la lista explica por qué está en ese lugar.
func (m *Model) sideMeta(name string) string {
	t := m.th
	u := m.base.Usage[name]
	switch {
	case m.base.Sort == config.SortRecent && u.Count > 0:
		return t.Faint.Render(ago(m.now.Sub(u.Last)))
	case m.base.Sort == config.SortFreq && u.Count > 0:
		return t.Faint.Render("×" + itoa(u.Count))
	}
	if info := m.tableInfo(name); info != nil && info.Rows >= 0 {
		return t.Faint.Render(compact(info.Rows))
	}
	return ""
}

// ago escribe un tiempo transcurrido en corto: ahora, 5m, 3h, 2d, 6sem.
func ago(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "ahora"
	case d < time.Hour:
		return itoa(int(d.Minutes())) + "m"
	case d < 48*time.Hour:
		return itoa(int(d.Hours())) + "h"
	case d < 14*24*time.Hour:
		return itoa(int(d.Hours()/24)) + "d"
	}
	return itoa(int(d.Hours()/24/7)) + "sem"
}

// --- Búsqueda ----------------------------------------------------------------

// fuzzy busca las letras de q en orden dentro de s, sin distinguir
// mayúsculas, y devuelve las posiciones (en runas) que coinciden. Prefiere
// coincidencias seguidas: «pag» en «pagos» antes que en «p_a_g».
func fuzzy(q, s string) ([]int, bool) {
	if q == "" {
		return nil, true
	}
	qr := []rune(strings.ToLower(q))
	sr := []rune(strings.ToLower(s))
	// Primero, como texto seguido.
	if i := strings.Index(string(sr), string(qr)); i >= 0 {
		start := len([]rune(string(sr)[:i]))
		pos := make([]int, len(qr))
		for j := range qr {
			pos[j] = start + j
		}
		return pos, true
	}
	var pos []int
	i := 0
	for j, r := range sr {
		if i < len(qr) && unicode.ToLower(r) == qr[i] {
			pos = append(pos, j)
			i++
		}
	}
	if i < len(qr) {
		return nil, false
	}
	return pos, true
}

// fuzzyScore: menor es mejor (empieza antes y está más junta).
func fuzzyScore(pos []int) int {
	if len(pos) == 0 {
		return 0
	}
	return pos[0]*2 + (pos[len(pos)-1] - pos[0])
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
