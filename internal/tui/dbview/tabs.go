// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package dbview

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/Abdiel130/sqlark/internal/theme"
	"github.com/Abdiel130/sqlark/internal/tui/fx"
)

// Las pestañas de estructura: columnas, índices, relaciones, DDL e
// información. Todas son listas con cursor (menos el DDL, que se desplaza) y
// cada una lleva a algo: una columna a sus datos, una relación a la tabla
// relacionada ya filtrada.

// listSpec describe una tabla de texto para dibujar.
type listSpec struct {
	head  []string
	rows  [][]string
	right map[int]bool
	flex  int // columna que se queda con el espacio sobrante (-1: ninguna)
	keep  int // columna que no se angosta si falta espacio (el nombre)
	style func(r, c int) lipgloss.Style
}

func (m *Model) listLen(v *tableView, t tab) int {
	if v == nil || v.schema == nil {
		return 0
	}
	switch t {
	case tabColumns:
		return len(v.schema.Columns)
	case tabIndexes:
		return len(v.schema.Indexes)
	case tabRelations:
		return len(v.schema.Relations)
	case tabDDL:
		return len(strings.Split(strings.TrimRight(v.schema.DDL, "\n"), "\n"))
	case tabInfo:
		return len(v.schema.Info)
	}
	return 0
}

func (m *Model) listLines(v *tableView, t tab, r rect) []string {
	th := m.th
	switch {
	case v.schemaErr != nil:
		return m.centered(r, []string{th.Danger.Render(theme.GlyphError + " " + cut(v.schemaErr.Error(), r.w-4))})
	case v.schema == nil:
		return m.skeleton(v, r)
	}
	switch t {
	case tabColumns:
		return m.renderList(m.columnsSpec(v), v.lcur[t], v.loff[t], r)
	case tabIndexes:
		if len(v.schema.Indexes) == 0 {
			return m.centered(r, []string{th.Muted.Render("Sin índices")})
		}
		return m.renderList(m.indexesSpec(v), v.lcur[t], v.loff[t], r)
	case tabRelations:
		if len(v.schema.Relations) == 0 {
			return m.centered(r, []string{th.Muted.Render("Ninguna relación"), th.Faint.Render("ni apunta a otras tablas ni otras la usan")})
		}
		return m.renderList(m.relationsSpec(v), v.lcur[t], v.loff[t], r)
	case tabDDL:
		return m.ddlLines(v, r)
	case tabInfo:
		return m.renderList(m.infoSpec(v), v.lcur[t], v.loff[t], r)
	}
	return nil
}

func (m *Model) columnsSpec(v *tableView) listSpec {
	t := m.th
	p := t.P
	s := listSpec{
		head:  []string{"#", "columna", "tipo", "nulo", "por omisión", "llave", "extra", "comentario"},
		right: map[int]bool{0: true},
		flex:  7,
		keep:  1,
	}
	for i, c := range v.schema.Columns {
		null := ""
		if c.Nullable {
			null = "sí"
		}
		def := ""
		switch {
		case c.HasDef:
			def = c.Default
		case c.Nullable:
			def = "NULL"
		}
		var key []string
		if c.Primary {
			key = append(key, "PK")
		}
		if c.Unique {
			key = append(key, "única")
		}
		if c.Ref != nil {
			key = append(key, theme.GlyphLink+" "+c.Ref.Table+"."+c.Ref.Column)
		}
		extra := ""
		switch {
		case c.Auto:
			extra = "auto_increment"
		case c.Generated:
			extra = "generada"
		}
		s.rows = append(s.rows, []string{itoa(i + 1), c.Name, c.Type, null, def, strings.Join(key, " · "), extra, c.Comment})
	}
	s.style = func(r, c int) lipgloss.Style {
		col := v.schema.Columns[r]
		switch c {
		case 0:
			return t.Faint
		case 1:
			if col.Primary {
				return t.Bright
			}
			return t.Text
		case 2:
			return theme.Fg(p.Sky)
		case 4:
			return t.Muted
		case 5:
			if col.Primary {
				return t.Accent
			}
			return theme.Fg(p.Sky.Mix(p.Ink, 0.2))
		}
		return t.Faint
	}
	return s
}

func (m *Model) indexesSpec(v *tableView) listSpec {
	t := m.th
	s := listSpec{head: []string{"índice", "columnas", "tipo", "método"}, flex: 1, keep: 0}
	for _, ix := range v.schema.Indexes {
		kind := "índice"
		switch {
		case ix.Primary:
			kind = "primaria"
		case ix.Unique:
			kind = "única"
		}
		s.rows = append(s.rows, []string{ix.Name, strings.Join(ix.Columns, ", "), kind, ix.Method})
	}
	s.style = func(r, c int) lipgloss.Style {
		switch c {
		case 0:
			if v.schema.Indexes[r].Primary {
				return t.Bright
			}
			return t.Text
		case 1:
			return theme.Fg(t.P.Sky)
		}
		return t.Muted
	}
	return s
}

func (m *Model) relationsSpec(v *tableView) listSpec {
	t := m.th
	p := t.P
	s := listSpec{head: []string{"", "esta tabla", "", "relacionada", "al borrar", "al actualizar"}, flex: 3, keep: 3}
	for _, r := range v.schema.Relations {
		if r.Incoming {
			s.rows = append(s.rows, []string{theme.GlyphLinkIn, v.name + "." + r.RefCol, "la usa", r.Table + "." + r.Column, r.OnDelete, r.OnUpdate})
		} else {
			s.rows = append(s.rows, []string{theme.GlyphLink, v.name + "." + r.Column, "apunta a", r.Table + "." + r.RefCol, r.OnDelete, r.OnUpdate})
		}
	}
	s.style = func(r, c int) lipgloss.Style {
		switch c {
		case 0:
			if v.schema.Relations[r].Incoming {
				return theme.Fg(p.Plum)
			}
			return theme.Fg(p.Sky)
		case 1:
			return t.Text
		case 2:
			return t.Faint
		case 3:
			return t.Bright
		}
		return t.Muted
	}
	return s
}

func (m *Model) infoSpec(v *tableView) listSpec {
	t := m.th
	s := listSpec{head: []string{"dato", "valor"}, flex: 1, keep: 0}
	for _, kv := range v.schema.Info {
		s.rows = append(s.rows, []string{kv[0], kv[1]})
	}
	s.style = func(_, c int) lipgloss.Style {
		if c == 0 {
			return t.Muted
		}
		return t.Text
	}
	return s
}

// renderList dibuja una lista con encabezado, columnas alineadas y cursor.
func (m *Model) renderList(s listSpec, cur, off int, r rect) []string {
	t := m.th
	p := t.P
	n := len(s.head)
	widths := make([]int, n)
	for i, h := range s.head {
		widths[i] = runeLen(h)
	}
	for _, row := range s.rows {
		for i, c := range row {
			widths[i] = max(widths[i], min(runeLen(c), 40))
		}
	}
	total := 2 + 2*(n-1)
	for _, w := range widths {
		total += w
	}
	switch {
	case s.flex >= 0 && total < r.w:
		widths[s.flex] += r.w - total
	case total > r.w:
		// No cabe: se angosta la columna más ancha, una letra a la vez, para
		// que todas se sigan viendo.
		for total > r.w {
			wi := -1
			for i, w := range widths {
				if i != s.keep && (wi < 0 || w > widths[wi]) {
					wi = i
				}
			}
			if widths[wi] <= 6 {
				break
			}
			widths[wi]--
			total--
		}
	}
	cell := func(text string, i int) string {
		return align(cut(text, widths[i]), widths[i], s.right[i])
	}
	var head strings.Builder
	head.WriteString("  ")
	for i, h := range s.head {
		if i > 0 {
			head.WriteString("  ")
		}
		head.WriteString(t.Section.Render(cell(strings.ToUpper(h), i)))
	}
	out := []string{fx.PadRight(head.String(), r.w), ""}
	focused := m.focus == focusMain
	for ri := off; ri < len(s.rows) && len(out) < r.h; ri++ {
		var b strings.Builder
		selected := ri == cur
		switch {
		case selected && focused:
			b.WriteString(t.Accent.Render(theme.GlyphCursor) + " ")
		case selected:
			b.WriteString(t.Faint.Render(theme.GlyphCursor) + " ")
		default:
			b.WriteString("  ")
		}
		for i, c := range s.rows[ri] {
			if i > 0 {
				b.WriteString("  ")
			}
			st := t.Text
			if s.style != nil {
				st = s.style(ri, i)
			}
			if selected && i == 1 {
				st = st.Bold(true)
			}
			b.WriteString(st.Render(cell(c, i)))
		}
		line := b.String()
		if selected && focused {
			line = fx.Fill(line, p.Surface, r.w)
		}
		out = append(out, line)
	}
	return fx.Fit(strings.Join(out, "\n"), r.w, r.h)
}

// ddlLines dibuja el DDL con un resaltado discreto: palabras clave apagadas,
// nombres en texto, tipos en azul y textos en verde.
func (m *Model) ddlLines(v *tableView, r rect) []string {
	lines := strings.Split(strings.TrimRight(v.schema.DDL, "\n"), "\n")
	off := v.loff[tabDDL]
	out := make([]string, 0, r.h)
	numW := len(itoa(len(lines)))
	for i := off; i < len(lines) && len(out) < r.h; i++ {
		num := m.th.Faint.Render(align(itoa(i+1), numW, true)) + "  "
		out = append(out, num+m.highlightSQL(cut(lines[i], r.w-numW-2)))
	}
	return fx.Fit(strings.Join(out, "\n"), r.w, r.h)
}

var sqlKeywords = map[string]bool{
	"CREATE": true, "TABLE": true, "VIEW": true, "AS": true, "SELECT": true, "FROM": true, "GROUP": true, "BY": true,
	"NOT": true, "NULL": true, "DEFAULT": true, "AUTO_INCREMENT": true, "PRIMARY": true, "KEY": true, "UNIQUE": true,
	"CONSTRAINT": true, "FOREIGN": true, "REFERENCES": true, "ON": true, "DELETE": true, "UPDATE": true, "RESTRICT": true,
	"CASCADE": true, "ENGINE": true, "CHARSET": true, "COLLATE": true, "COMMENT": true, "UNSIGNED": true, "SET": true,
	"CURRENT_TIMESTAMP": true,
}

var sqlTypes = map[string]bool{
	"bigint": true, "int": true, "tinyint": true, "smallint": true, "varchar": true, "char": true, "text": true,
	"decimal": true, "date": true, "datetime": true, "timestamp": true, "enum": true, "json": true, "unsigned": true,
}

func (m *Model) highlightSQL(line string) string {
	t := m.th
	p := t.P
	var b strings.Builder
	r := []rune(line)
	for i := 0; i < len(r); {
		switch {
		case r[i] == '\'':
			j := i + 1
			for j < len(r) && r[j] != '\'' {
				j++
			}
			j = min(j+1, len(r))
			b.WriteString(theme.Fg(p.Sage).Render(string(r[i:j])))
			i = j
		case r[i] == '`':
			j := i + 1
			for j < len(r) && r[j] != '`' {
				j++
			}
			j = min(j+1, len(r))
			b.WriteString(t.Text.Render(string(r[i:j])))
			i = j
		case isWord(r[i]):
			j := i
			for j < len(r) && isWord(r[j]) {
				j++
			}
			w := string(r[i:j])
			switch {
			case sqlKeywords[strings.ToUpper(w)] && strings.ToUpper(w) == w:
				b.WriteString(theme.Fg(p.Plum).Render(w))
			case sqlTypes[strings.ToLower(w)]:
				b.WriteString(theme.Fg(p.Sky).Render(w))
			default:
				b.WriteString(t.Muted.Render(w))
			}
			i = j
		default:
			b.WriteString(t.Faint.Render(string(r[i])))
			i++
		}
	}
	return b.String()
}

// --- Teclado -----------------------------------------------------------------

func (m *Model) listKey(k tea.KeyPressMsg) tea.Cmd {
	v := m.view()
	if v == nil {
		return nil
	}
	g := m.geom()
	page := max(g.content.h-3, 1)
	t := m.tab
	scroll := t == tabDDL
	move := func(d int) {
		if scroll {
			v.loff[t] += d
		} else {
			v.lcur[t] += d
		}
	}
	switch k.String() {
	case "up", "k":
		move(-1)
	case "down", "j":
		move(1)
	case "pgup", "ctrl+u":
		move(-page)
	case "pgdown", "ctrl+d":
		move(page)
	case "home", "g", "ctrl+up":
		v.lcur[t], v.loff[t] = 0, 0
	case "end", "G", "ctrl+down":
		n := m.listLen(v, t)
		v.lcur[t], v.loff[t] = n-1, n
	case "enter", "right", "l":
		return m.activate(v)
	case "esc", "left", "h":
		m.focus = focusTables
	}
	return nil
}

// structureAction es una acción de las pestañas de estructura.
func (m *Model) structureAction(id string) tea.Cmd {
	v := m.view()
	if v == nil {
		return nil
	}
	switch id {
	case "copy":
		return m.copyListItem(v)
	case "back":
		return m.back()
	}
	return nil
}

// activate es Enter en una pestaña de estructura.
func (m *Model) activate(v *tableView) tea.Cmd {
	if v.schema == nil {
		return nil
	}
	i := v.lcur[m.tab]
	switch m.tab {
	case tabColumns:
		if i < len(v.schema.Columns) {
			v.col = i
			m.setTab(tabData)
		}
	case tabRelations:
		if i >= len(v.schema.Relations) {
			return nil
		}
		r := v.schema.Relations[i]
		// Si hay una fila elegida en Datos, la relacionada se abre filtrada
		// en lo que corresponde a esa fila.
		where := ""
		own, other := r.Column, r.RefCol
		if r.Incoming {
			own, other = r.RefCol, r.Column
		}
		if c := v.schema.Col(own); c >= 0 && v.rowCount() > 0 {
			if val, _ := v.cell(v.row, c); !val.Null {
				kind := v.schema.Columns[c].Kind
				where = m.condFor(Column{Name: other, Kind: kind}, val, false)
			}
		}
		return m.follow(r.Table, where)
	}
	return nil
}

// followItem es ctrl+clic en una pestaña de estructura: una relación se
// sigue como con Enter y una columna con llave foránea abre su tabla.
func (m *Model) followItem(v *tableView) tea.Cmd {
	if v.schema == nil {
		return nil
	}
	i := v.lcur[m.tab]
	switch m.tab {
	case tabRelations:
		return m.activate(v)
	case tabColumns:
		if i < len(v.schema.Columns) {
			if ref := v.schema.Columns[i].Ref; ref != nil {
				return m.follow(ref.Table, "")
			}
		}
	}
	m.notify("Eso no apunta a otra tabla", toastInfo)
	return nil
}

func (m *Model) copyListItem(v *tableView) tea.Cmd {
	if v.schema == nil {
		return nil
	}
	i := v.lcur[m.tab]
	switch m.tab {
	case tabColumns:
		if i < len(v.schema.Columns) {
			return m.copy(v.schema.Columns[i].Name, "nombre de la columna")
		}
	case tabIndexes:
		if i < len(v.schema.Indexes) {
			return m.copy(v.schema.Indexes[i].Name, "nombre del índice")
		}
	case tabRelations:
		if i < len(v.schema.Relations) {
			return m.copy(v.schema.Relations[i].Name, "nombre de la relación")
		}
	case tabDDL:
		return m.copy(v.schema.DDL, "DDL de "+v.name)
	case tabInfo:
		if i < len(v.schema.Info) {
			return m.copy(v.schema.Info[i][1], strings.ToLower(v.schema.Info[i][0]))
		}
	}
	return nil
}
