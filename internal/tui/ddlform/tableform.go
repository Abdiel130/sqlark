// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package ddlform

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Abdiel130/sqlark/internal/complete"
	"github.com/Abdiel130/sqlark/internal/driver"
	"github.com/Abdiel130/sqlark/internal/schema"
	"github.com/Abdiel130/sqlark/internal/theme"
	"github.com/Abdiel130/sqlark/internal/tui/fx"
	"github.com/Abdiel130/sqlark/internal/tui/suggest"
)

// El editor de tabla: el nombre arriba y cuatro secciones (columnas,
// índices, relaciones y opciones). Las tres primeras son rejillas: cada
// renglón es una columna, un índice o una relación y cada celda un dato. Se
// recorren con las flechas; ⏎ edita la celda (o la activa, o abre la lista
// de opciones), n agrega un renglón, d lo quita, K y J mueven columnas y u
// deshace. Nada toca la base hasta ctrl+s.

type section int

const (
	secColumns section = iota
	secIndexes
	secRelations
	secOptions
	secCount
)

var sectionNames = [secCount]string{"Columnas", "Índices", "Relaciones", "Opciones"}

type cellKind int

const (
	cellText cellKind = iota
	cellBool
	cellChoice
)

// field describe una celda de una rejilla (o un renglón de las opciones).
type field struct {
	title       string
	width       int
	kind        cellKind
	placeholder string
	help        string
	get         func(f *tableForm, row int) string
	set         func(f *tableForm, row int, v string)
	on          func(f *tableForm, row int) bool
	toggle      func(f *tableForm, row int)
	choices     func(f *tableForm) []pickItem
	suggest     func(f *tableForm) []string
	sugKind     complete.Kind // cómo se ven las sugerencias en la lista
	// locked explica por qué la celda no se edita ("" si se puede).
	locked func(f *tableForm, row int) string
}

type snapshot struct {
	def  *driver.TableDef
	name string
}

type tableForm struct {
	db      string
	old     *driver.TableDef
	def     *driver.TableDef
	ch      *driver.TableChoices
	tables  []string
	name    input
	onName  bool // el foco está en el nombre
	sec     section
	row     int
	col     int
	top     int // primer renglón visible
	editing bool
	in      input
	pop     suggest.Popup // sugerencias de la celda que se escribe
	pick    *picker
	undo    []snapshot
	err     string
	info    string
	discard bool // se preguntó si se descartan los cambios
	fields  [secCount][]field
}

func newTableForm(req Request, f *schema.TableForm) *tableForm {
	t := &tableForm{db: f.Database, old: f.Old, def: f.Def, ch: f.Choices, tables: req.Tables}
	t.name = newInput(f.Def.Name)
	t.onName = f.Old == nil
	t.buildFields()
	return t
}

func (t *tableForm) features() driver.TableFeatures { return t.ch.Features }

func (t *tableForm) newName() string { return strings.TrimSpace(t.name.value()) }

func (t *tableForm) title() string {
	if t.old == nil {
		return "Nueva tabla"
	}
	return "Editar la tabla " + t.old.Name
}

func (t *tableForm) width() int { return 118 }

func (t *tableForm) setError(msg string) { t.err, t.info = msg, "" }
func (t *tableForm) setInfo(msg string)  { t.info, t.err = msg, "" }

func (t *tableForm) current() *driver.TableDef {
	d := t.def.Clone()
	d.Name = t.newName()
	return d
}

func (t *tableForm) planCmd(ctx context.Context, f *Flow) func() (*driver.Plan, error) {
	old, def, ed, db := t.old, t.current(), f.req.Editor, t.db
	return func() (*driver.Plan, error) { return ed.PlanTable(ctx, db, old, def) }
}

func (t *tableForm) changed() bool {
	if t.old == nil {
		return t.newName() != "" || len(t.def.Columns) > 1 || len(t.def.Indexes)+len(t.def.ForeignKeys) > 0
	}
	return !driver.Diff(t.old, t.current()).Empty()
}

// save guarda el estado para deshacer.
func (t *tableForm) save() {
	t.undo = append(t.undo, snapshot{def: t.def.Clone(), name: t.name.value()})
	if len(t.undo) > 100 {
		t.undo = t.undo[1:]
	}
	t.err, t.info = "", ""
}

func (t *tableForm) rows() int {
	switch t.sec {
	case secColumns:
		return len(t.def.Columns)
	case secIndexes:
		return len(t.def.Indexes)
	case secRelations:
		return len(t.def.ForeignKeys)
	}
	return len(t.fields[secOptions])
}

// cell devuelve el campo y el renglón bajo el cursor.
func (t *tableForm) cell() (*field, int) {
	fs := t.fields[t.sec]
	if t.sec == secOptions {
		if t.row < len(fs) {
			return &fs[t.row], 0
		}
		return nil, 0
	}
	if t.row >= t.rows() || t.col >= len(fs) {
		return nil, 0
	}
	return &fs[t.col], t.row
}

// --- Campos ------------------------------------------------------------------

func yes(b bool) string {
	if b {
		return theme.GlyphBoxOn
	}
	return theme.GlyphBoxOff
}

func (t *tableForm) buildFields() {
	ft := t.features()
	col := func(f *tableForm, r int) *driver.ColumnDef { return &f.def.Columns[r] }
	cols := []field{
		{title: "Nombre", width: 18, placeholder: "nombre",
			get: func(f *tableForm, r int) string { return col(f, r).Name },
			set: func(f *tableForm, r int, v string) { f.renameColumn(r, strings.TrimSpace(v)) }},
		{title: "Tipo", width: 16, placeholder: "tipo", help: "Escribe el tipo; tab completa con los más comunes.",
			get:     func(f *tableForm, r int) string { return col(f, r).Type },
			set:     func(f *tableForm, r int, v string) { col(f, r).Type = strings.TrimSpace(v) },
			suggest: func(f *tableForm) []string { return f.ch.Types }, sugKind: complete.KindType},
		{title: "Nulo", width: 4, kind: cellBool, help: "Acepta NULL.",
			on:     func(f *tableForm, r int) bool { return col(f, r).Nullable },
			toggle: func(f *tableForm, r int) { col(f, r).Nullable = !col(f, r).Nullable }},
		{title: "Llave", width: 5, kind: cellBool, help: "Parte de la llave primaria (en el orden en que se marcan).",
			on: func(f *tableForm, r int) bool { return f.pkPos(col(f, r).Name) > 0 },
			get: func(f *tableForm, r int) string {
				if p := f.pkPos(col(f, r).Name); p > 0 && len(f.def.PrimaryKey) > 1 {
					return strconv.Itoa(p)
				}
				return ""
			},
			toggle: func(f *tableForm, r int) { f.togglePK(col(f, r).Name) }},
		{title: "Auto", width: 4, kind: cellBool, help: "Autoincremental: el motor pone el valor al insertar.",
			on:     func(f *tableForm, r int) bool { return col(f, r).AutoIncrement },
			toggle: func(f *tableForm, r int) { col(f, r).AutoIncrement = !col(f, r).AutoIncrement }},
		{title: "Por omisión", width: 16, placeholder: "—",
			help: "Escrito como SQL: 'texto', 0, NULL, CURRENT_TIMESTAMP. Vacío: sin valor por omisión.",
			get:  func(f *tableForm, r int) string { return col(f, r).Default },
			set:  func(f *tableForm, r int, v string) { col(f, r).Default = strings.TrimSpace(v) },
			locked: func(f *tableForm, r int) string {
				if col(f, r).Generated != "" {
					return "Una columna calculada no lleva valor por omisión."
				}
				return ""
			}},
	}
	if ft.Collation {
		cols = append(cols, field{title: "Cotejamiento", width: 18, kind: cellChoice, placeholder: "—",
			help:    "Cotejamiento propio de la columna (solo texto). Vacío: el de la tabla.",
			get:     func(f *tableForm, r int) string { return col(f, r).Collation },
			set:     func(f *tableForm, r int, v string) { col(f, r).Collation = v },
			choices: func(f *tableForm) []pickItem { return f.collationItems("el de la tabla") }})
	}
	if ft.OnUpdate {
		cols = append(cols, field{title: "Al actualizar", width: 17, placeholder: "—",
			help:    "Valor que el motor pone al actualizar la fila (CURRENT_TIMESTAMP).",
			get:     func(f *tableForm, r int) string { return col(f, r).OnUpdate },
			set:     func(f *tableForm, r int, v string) { col(f, r).OnUpdate = strings.TrimSpace(v) },
			suggest: func(*tableForm) []string { return []string{"CURRENT_TIMESTAMP"} }, sugKind: complete.KindKeyword})
	}
	cols = append(cols,
		field{title: "Calculada", width: 16, placeholder: "—",
			help: "Expresión de una columna calculada (por ejemplo precio * cantidad). Vacía: columna normal.",
			get:  func(f *tableForm, r int) string { return col(f, r).Generated },
			set: func(f *tableForm, r int, v string) {
				c := col(f, r)
				c.Generated = strings.TrimSpace(v)
				if c.Generated != "" {
					c.Default, c.AutoIncrement = "", false
				}
			}},
		field{title: "Guardada", width: 8, kind: cellBool, help: "La calculada se guarda en la tabla en vez de calcularse al leer.",
			on:     func(f *tableForm, r int) bool { return col(f, r).Stored },
			toggle: func(f *tableForm, r int) { col(f, r).Stored = !col(f, r).Stored },
			locked: func(f *tableForm, r int) string {
				if col(f, r).Generated == "" {
					return "Solo las columnas calculadas se guardan o no."
				}
				return ""
			}},
	)
	if ft.Comments {
		cols = append(cols, field{title: "Comentario", width: 22, placeholder: "—",
			get: func(f *tableForm, r int) string { return col(f, r).Comment },
			set: func(f *tableForm, r int, v string) { col(f, r).Comment = v }})
	}
	t.fields[secColumns] = cols

	ix := func(f *tableForm, r int) *driver.IndexDef { return &f.def.Indexes[r] }
	rawLock := func(f *tableForm, r int) string {
		if !ix(f, r).Editable() {
			return "Índice sobre una expresión o parcial: sqlark lo conserva tal cual; solo se puede quitar (d)."
		}
		return ""
	}
	idx := []field{
		{title: "Nombre", width: 24, placeholder: "nombre", locked: rawLock,
			get: func(f *tableForm, r int) string { return ix(f, r).Name },
			set: func(f *tableForm, r int, v string) { ix(f, r).Name = strings.TrimSpace(v) }},
		{title: "Columnas", width: 34, placeholder: "a, b", locked: rawLock,
			help: "Columnas separadas por coma, en orden." + prefixHelp(ft),
			get: func(f *tableForm, r int) string {
				x := ix(f, r)
				if !x.Editable() {
					return x.Raw
				}
				parts := make([]string, len(x.Columns))
				for i, p := range x.Columns {
					parts[i] = p.String()
				}
				return strings.Join(parts, ", ")
			},
			set:     func(f *tableForm, r int, v string) { ix(f, r).Columns = parseParts(v) },
			suggest: func(f *tableForm) []string { return f.columnNames() }, sugKind: complete.KindColumn},
		{title: "Único", width: 5, kind: cellBool, locked: rawLock, help: "No acepta valores repetidos.",
			on:     func(f *tableForm, r int) bool { return ix(f, r).Unique },
			toggle: func(f *tableForm, r int) { ix(f, r).Unique = !ix(f, r).Unique }},
	}
	if len(t.ch.IndexKinds) > 0 {
		idx = append(idx, field{title: "Tipo", width: 10, kind: cellChoice, placeholder: "común", locked: rawLock,
			get: func(f *tableForm, r int) string { return ix(f, r).Kind },
			set: func(f *tableForm, r int, v string) { ix(f, r).Kind = v },
			choices: func(f *tableForm) []pickItem {
				items := []pickItem{{value: "", label: "común"}}
				for _, k := range f.ch.IndexKinds {
					items = append(items, pickItem{value: k, label: k})
				}
				return items
			}})
	}
	t.fields[secIndexes] = idx

	fk := func(f *tableForm, r int) *driver.ForeignKeyDef { return &f.def.ForeignKeys[r] }
	actions := func(f *tableForm) []pickItem {
		items := []pickItem{{value: "", label: "la del motor"}}
		for _, a := range f.ch.Actions {
			items = append(items, pickItem{value: a, label: a})
		}
		return items
	}
	t.fields[secRelations] = []field{
		{title: "Nombre", width: 20, placeholder: "automático",
			get: func(f *tableForm, r int) string { return fk(f, r).Name },
			set: func(f *tableForm, r int, v string) { fk(f, r).Name = strings.TrimSpace(v) }},
		{title: "Columnas", width: 18, placeholder: "a, b",
			get:     func(f *tableForm, r int) string { return strings.Join(fk(f, r).Columns, ", ") },
			set:     func(f *tableForm, r int, v string) { fk(f, r).Columns = parseNames(v) },
			suggest: func(f *tableForm) []string { return f.columnNames() }, sugKind: complete.KindColumn},
		{title: "Apunta a", width: 20, placeholder: "tabla", help: "Tabla de destino; tab completa con las de la base.",
			get:     func(f *tableForm, r int) string { return fk(f, r).RefTable },
			set:     func(f *tableForm, r int, v string) { fk(f, r).RefTable = strings.TrimSpace(v) },
			suggest: func(f *tableForm) []string { return f.tables }, sugKind: complete.KindTable},
		{title: "Columnas destino", width: 18, placeholder: "id",
			get: func(f *tableForm, r int) string { return strings.Join(fk(f, r).RefColumns, ", ") },
			set: func(f *tableForm, r int, v string) { fk(f, r).RefColumns = parseNames(v) }},
		{title: "Al borrar", width: 11, kind: cellChoice, placeholder: "—",
			get: func(f *tableForm, r int) string { return fk(f, r).OnDelete },
			set: func(f *tableForm, r int, v string) { fk(f, r).OnDelete = v }, choices: actions},
		{title: "Al actualizar", width: 13, kind: cellChoice, placeholder: "—",
			get: func(f *tableForm, r int) string { return fk(f, r).OnUpdate },
			set: func(f *tableForm, r int, v string) { fk(f, r).OnUpdate = v }, choices: actions},
	}

	var opts []field
	if ft.Comments {
		opts = append(opts, field{title: "Comentario", placeholder: "sin comentario",
			get: func(f *tableForm, _ int) string { return f.def.Comment },
			set: func(f *tableForm, _ int, v string) { f.def.Comment = v }})
	}
	if ft.Engines {
		opts = append(opts, field{title: "Motor", kind: cellChoice, placeholder: "el de la base",
			get: func(f *tableForm, _ int) string { return f.def.Engine },
			set: func(f *tableForm, _ int, v string) { f.def.Engine = v },
			choices: func(f *tableForm) []pickItem {
				items := []pickItem{{value: "", label: "el del servidor", detail: f.ch.DefaultEngine}}
				for _, e := range f.ch.Engines {
					items = append(items, pickItem{value: e, label: e})
				}
				return items
			}})
	}
	if ft.TableCollation {
		opts = append(opts, field{title: "Cotejamiento", kind: cellChoice, placeholder: "el de la base",
			help:    "Cotejamiento por omisión de las columnas de texto.",
			get:     func(f *tableForm, _ int) string { return f.def.Collation },
			set:     func(f *tableForm, _ int, v string) { f.def.Collation = v },
			choices: func(f *tableForm) []pickItem { return f.collationItems("el de la base") }})
	}
	t.fields[secOptions] = opts
}

func prefixHelp(ft driver.TableFeatures) string {
	if ft.IndexPrefix {
		return " Con (n) se indexan solo los primeros n caracteres: nombre(10)."
	}
	return ""
}

func (t *tableForm) collationItems(empty string) []pickItem {
	items := []pickItem{{value: "", label: empty}}
	for _, c := range t.ch.Collations {
		items = append(items, pickItem{value: c.Name, label: c.Name, detail: c.Charset})
	}
	return items
}

func (t *tableForm) columnNames() []string {
	out := make([]string, len(t.def.Columns))
	for i, c := range t.def.Columns {
		out[i] = c.Name
	}
	return out
}

var partRE = regexp.MustCompile(`^(.*?)\s*\(\s*(\d+)\s*\)$`)

func parseParts(v string) []driver.IndexPart {
	var out []driver.IndexPart
	for _, s := range strings.Split(v, ",") {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		p := driver.IndexPart{Column: s}
		if m := partRE.FindStringSubmatch(s); m != nil {
			p.Column = strings.TrimSpace(m[1])
			p.Length, _ = strconv.Atoi(m[2])
		}
		out = append(out, p)
	}
	return out
}

func parseNames(v string) []string {
	var out []string
	for _, s := range strings.Split(v, ",") {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// pkPos es la posición (desde 1) de la columna en la llave primaria; 0 si no
// está.
func (t *tableForm) pkPos(name string) int {
	for i, c := range t.def.PrimaryKey {
		if strings.EqualFold(c, name) {
			return i + 1
		}
	}
	return 0
}

func (t *tableForm) togglePK(name string) {
	if p := t.pkPos(name); p > 0 {
		t.def.PrimaryKey = slices.Delete(t.def.PrimaryKey, p-1, p)
		return
	}
	t.def.PrimaryKey = append(t.def.PrimaryKey, name)
	if c := t.def.Column(name); c != nil {
		c.Nullable = false
	}
}

// renameColumn cambia el nombre de una columna y lo sigue en la llave, los
// índices y las relaciones.
func (t *tableForm) renameColumn(r int, name string) {
	old := t.def.Columns[r].Name
	t.def.Columns[r].Name = name
	if old == "" || old == name {
		return
	}
	for i, c := range t.def.PrimaryKey {
		if c == old {
			t.def.PrimaryKey[i] = name
		}
	}
	for i := range t.def.Indexes {
		for j := range t.def.Indexes[i].Columns {
			if t.def.Indexes[i].Columns[j].Column == old {
				t.def.Indexes[i].Columns[j].Column = name
			}
		}
	}
	for i := range t.def.ForeignKeys {
		for j, c := range t.def.ForeignKeys[i].Columns {
			if c == old {
				t.def.ForeignKeys[i].Columns[j] = name
			}
		}
	}
}

// dropColumn quita la columna y lo que dependía de ella: su lugar en la
// llave, en los índices (un índice que se queda sin columnas se quita) y las
// relaciones que la usan.
func (t *tableForm) dropColumn(r int) {
	name := t.def.Columns[r].Name
	t.def.Columns = slices.Delete(t.def.Columns, r, r+1)
	if name == "" {
		return
	}
	eq := func(s string) bool { return s == name }
	t.def.PrimaryKey = slices.DeleteFunc(t.def.PrimaryKey, eq)
	var ixs []driver.IndexDef
	for _, ix := range t.def.Indexes {
		ix.Columns = slices.DeleteFunc(ix.Columns, func(p driver.IndexPart) bool { return p.Column == name })
		if len(ix.Columns) > 0 || !ix.Editable() {
			ixs = append(ixs, ix)
		}
	}
	t.def.Indexes = ixs
	t.def.ForeignKeys = slices.DeleteFunc(t.def.ForeignKeys, func(fk driver.ForeignKeyDef) bool {
		return slices.ContainsFunc(fk.Columns, eq)
	})
}

// --- Teclas ------------------------------------------------------------------

func (t *tableForm) key(k tea.KeyPressMsg) (closeForm, submit, preview bool) {
	if t.pick != nil {
		if t.pick.key(k) {
			t.pick = nil
		}
		return false, false, false
	}
	if t.discard {
		t.discard = false
		switch k.String() {
		case "s", "S", "y", "Y":
			return true, false, false
		}
		t.info = ""
		return false, false, false
	}
	switch k.String() {
	case "ctrl+s":
		if t.editing {
			t.commit()
		}
		return false, true, false
	case "ctrl+p":
		if t.editing {
			t.commit()
		}
		return false, false, true
	}
	if t.editing {
		t.editKey(k)
		return false, false, false
	}
	if t.onName {
		return t.nameKey(k), false, false
	}
	return t.gridKey(k), false, false
}

func (t *tableForm) nameKey(k tea.KeyPressMsg) bool {
	switch k.String() {
	case "esc":
		return t.leave()
	case "enter", "down", "tab":
		t.onName = false
		return false
	}
	before := t.name.value()
	if t.name.key(k) && t.name.value() != before {
		t.err, t.info = "", ""
	}
	return false
}

// leave cierra el editor, preguntando antes si hay cambios.
func (t *tableForm) leave() bool {
	if !t.changed() {
		return true
	}
	t.discard = true
	t.info = "¿Descartar los cambios? s para descartar, otra tecla para seguir editando."
	return false
}

func (t *tableForm) gridKey(k tea.KeyPressMsg) bool {
	fs := t.fields[t.sec]
	rows := t.rows()
	switch k.String() {
	case "esc":
		return t.leave()
	case "up", "k":
		if t.row == 0 {
			t.onName = true
		} else {
			t.row--
		}
	case "down", "j":
		t.row = min(t.row+1, max(rows-1, 0))
	case "left", "h", "shift+tab":
		if t.sec != secOptions {
			t.col = max(t.col-1, 0)
		}
	case "right", "l", "tab":
		if t.sec != secOptions {
			t.col = min(t.col+1, len(fs)-1)
		}
	case "home", "g":
		t.row = 0
	case "end", "G":
		t.row = max(rows-1, 0)
	case "1", "2", "3", "4":
		t.goSection(section(k.String()[0] - '1'))
	case "[":
		t.goSection((t.sec + secCount - 1) % secCount)
	case "]":
		t.goSection((t.sec + 1) % secCount)
	case "enter", "e":
		t.activate(false)
	case "space":
		t.activate(true)
	case "n", "a":
		t.addRow()
	case "d", "delete":
		t.deleteRow()
	case "K", "alt+up":
		t.moveRow(-1)
	case "J", "alt+down":
		t.moveRow(1)
	case "u":
		t.undoLast()
	}
	return false
}

func (t *tableForm) goSection(s section) {
	if s == t.sec || s < 0 || s >= secCount {
		return
	}
	t.sec, t.row, t.col, t.top = s, 0, 0, 0
	t.err, t.info = "", ""
}

// activate edita la celda, la activa o abre su lista. onlyToggle: solo las
// casillas (espacio).
func (t *tableForm) activate(onlyToggle bool) {
	f, r := t.cell()
	if f == nil {
		if t.sec != secOptions && t.rows() == 0 {
			t.addRow()
		}
		return
	}
	if f.locked != nil {
		if why := f.locked(t, r); why != "" {
			t.info = why
			return
		}
	}
	switch f.kind {
	case cellBool:
		t.save()
		f.toggle(t, r)
	case cellChoice:
		if onlyToggle {
			return
		}
		cur := f.get(t, r)
		t.pick = newPicker(f.title, f.choices(t), cur, func(v string) {
			t.save()
			f.set(t, r, v)
		})
	default:
		if onlyToggle {
			return
		}
		t.editing = true
		t.in = newInput(f.get(t, r))
		t.pop.Close()
	}
}

func (t *tableForm) editKey(k tea.KeyPressMsg) {
	f, _ := t.cell()
	switch t.pop.Key(k.String()) {
	case suggest.Accept:
		t.acceptSuggestion()
		return
	case suggest.Handled, suggest.Dismiss:
		return
	}
	switch k.String() {
	case "esc":
		t.editing = false
		return
	case "enter":
		t.pop.Close()
		t.commit()
		return
	case "ctrl+space", "ctrl+@":
		t.suggestCell(f, true)
		return
	case "tab":
		if f != nil && f.suggest != nil {
			if g := t.ghost(f); g != "" {
				t.in.insert(g)
				return
			}
		}
		t.pop.Close()
		// Como en una hoja de cálculo: se pasa a la celda siguiente y, si es
		// de texto, se sigue escribiendo en ella.
		t.commit()
		if t.sec == secOptions || t.col+1 >= len(t.fields[t.sec]) {
			return
		}
		t.col++
		if nf, r := t.cell(); nf != nil && nf.kind == cellText && (nf.locked == nil || nf.locked(t, r) == "") {
			t.editing = true
			t.in = newInput(nf.get(t, r))
		}
		return
	}
	before := t.in.value()
	t.in.key(k)
	if t.in.value() != before {
		t.suggestCell(f, false)
	} else {
		t.pop.Close()
	}
}

// ghost es lo que falta para completar la palabra que se escribe (en listas
// separadas por coma, la última).
func (t *tableForm) ghost(f *field) string {
	if f.suggest == nil {
		return ""
	}
	v := t.in.value()
	if t.in.pos != len(t.in.r) {
		return ""
	}
	last := v
	if i := strings.LastIndex(v, ","); i >= 0 {
		last = strings.TrimLeft(v[i+1:], " ")
	}
	return remainder(last, f.suggest(t))
}

func (t *tableForm) commit() {
	f, r := t.cell()
	t.editing = false
	if f == nil || f.set == nil {
		return
	}
	v := t.in.value()
	if v == f.get(t, r) {
		return
	}
	t.save()
	f.set(t, r, v)
}

func (t *tableForm) addRow() {
	t.save()
	at := min(t.row+1, t.rows())
	switch t.sec {
	case secColumns:
		t.def.Columns = slices.Insert(t.def.Columns, at, driver.ColumnDef{Nullable: true})
		t.row, t.col = at, 0
	case secIndexes:
		t.def.Indexes = slices.Insert(t.def.Indexes, at, driver.IndexDef{Name: t.freeIndexName()})
		t.row, t.col = at, 1
	case secRelations:
		t.def.ForeignKeys = slices.Insert(t.def.ForeignKeys, at, driver.ForeignKeyDef{})
		t.row, t.col = at, 1
	default:
		t.undo = t.undo[:len(t.undo)-1]
		return
	}
	t.editing = true
	t.in = newInput("")
}

// freeIndexName propone un nombre de índice que no esté en uso.
func (t *tableForm) freeIndexName() string {
	prefix := "ix_"
	if n := strings.ToLower(t.newName()); n != "" {
		prefix += n + "_"
	}
	for i := len(t.def.Indexes) + 1; ; i++ {
		name := prefix + strconv.Itoa(i)
		if !slices.ContainsFunc(t.def.Indexes, func(ix driver.IndexDef) bool { return strings.EqualFold(ix.Name, name) }) {
			return name
		}
	}
}

func (t *tableForm) deleteRow() {
	if t.sec == secOptions || t.rows() == 0 {
		return
	}
	t.save()
	switch t.sec {
	case secColumns:
		t.dropColumn(t.row)
	case secIndexes:
		t.def.Indexes = slices.Delete(t.def.Indexes, t.row, t.row+1)
	case secRelations:
		t.def.ForeignKeys = slices.Delete(t.def.ForeignKeys, t.row, t.row+1)
	}
	t.row = max(min(t.row, t.rows()-1), 0)
}

func (t *tableForm) moveRow(d int) {
	if t.sec != secColumns {
		return
	}
	to := t.row + d
	if to < 0 || to >= len(t.def.Columns) {
		return
	}
	t.save()
	c := t.def.Columns
	c[t.row], c[to] = c[to], c[t.row]
	t.row = to
}

func (t *tableForm) undoLast() {
	if len(t.undo) == 0 {
		t.info = "No hay nada que deshacer"
		return
	}
	s := t.undo[len(t.undo)-1]
	t.undo = t.undo[:len(t.undo)-1]
	t.def = s.def
	t.name = newInput(s.name)
	t.row = max(min(t.row, t.rows()-1), 0)
	t.err, t.info = "", "Se deshizo el último cambio"
}

// --- Dibujo ------------------------------------------------------------------

// status marca un renglón nuevo o cambiado respecto de la tabla original.
func (t *tableForm) status(r int) string {
	if t.old == nil {
		return ""
	}
	switch t.sec {
	case secColumns:
		c := t.def.Columns[r]
		if c.Orig == "" {
			return theme.GlyphAdded
		}
		if o := t.old.Column(c.Orig); o != nil && *o != c {
			return theme.GlyphEdited
		}
	case secIndexes:
		x := t.def.Indexes[r]
		if x.Orig == "" {
			return theme.GlyphAdded
		}
		for _, o := range t.old.Indexes {
			if o.Name == x.Orig && !equalIndex(o, x) {
				return theme.GlyphEdited
			}
		}
	case secRelations:
		x := t.def.ForeignKeys[r]
		if x.Orig == "" {
			return theme.GlyphAdded
		}
		for _, o := range t.old.ForeignKeys {
			if o.Orig == x.Orig && fmt.Sprint(o) != fmt.Sprint(x) {
				return theme.GlyphEdited
			}
		}
	}
	return ""
}

func equalIndex(a, b driver.IndexDef) bool {
	return a.Name == b.Name && a.Unique == b.Unique && a.Kind == b.Kind && a.Raw == b.Raw && slices.Equal(a.Columns, b.Columns)
}

// removed cuenta lo que se quitó de la sección respecto de la original.
func (t *tableForm) removed() int {
	if t.old == nil {
		return 0
	}
	d := driver.Diff(t.old, t.current())
	switch t.sec {
	case secColumns:
		return len(d.DroppedColumns)
	case secIndexes:
		n := 0
		for _, x := range d.DroppedIndexes {
			if !slices.ContainsFunc(t.def.Indexes, func(i driver.IndexDef) bool { return i.Orig == x.Name }) {
				n++
			}
		}
		return n
	case secRelations:
		n := 0
		for _, x := range d.DroppedFKs {
			if !slices.ContainsFunc(t.def.ForeignKeys, func(i driver.ForeignKeyDef) bool { return i.Orig == x.Orig }) {
				n++
			}
		}
		return n
	}
	return 0
}

func (t *tableForm) view(th theme.Theme, w, h int) []string {
	tt := th
	// Alto fijo y cómodo: la ventana no salta al agregar renglones.
	h = min(h, 26)
	// Nombre.
	label := tt.Muted.Render("Nombre  ")
	if t.onName {
		label = tt.Accent.Render("Nombre  ")
	}
	out := []string{label + t.name.view(th, min(w-8, 48), t.onName && !t.editing, "nombre de la tabla", "", bgOf(th, t.onName)), ""}
	// Secciones.
	var tabs []string
	for s := range secCount {
		name := sectionNames[s]
		n := -1
		switch s {
		case secColumns:
			n = len(t.def.Columns)
		case secIndexes:
			n = len(t.def.Indexes)
		case secRelations:
			n = len(t.def.ForeignKeys)
		}
		txt := strconv.Itoa(int(s)+1) + " " + name
		if n >= 0 {
			txt += " " + strconv.Itoa(n)
		}
		if s == t.sec {
			tabs = append(tabs, tt.Accent.Bold(true).Render(txt))
		} else {
			tabs = append(tabs, tt.Muted.Render(txt))
		}
	}
	out = append(out, strings.Join(tabs, tt.Faint.Render("   ·   ")), tt.Faint.Render(strings.Repeat(theme.GlyphHorizon, w)))
	if t.pick != nil {
		return append(out, t.pick.view(th, w, h-len(out))...)
	}
	foot := t.footer(th, w)
	room := max(h-len(out)-len(foot)-1, 3)
	if t.sec == secOptions {
		out = append(out, t.optionsView(th, w, room)...)
	} else {
		out = append(out, t.gridView(th, w, room)...)
	}
	for len(out) < h-len(foot) {
		out = append(out, "")
	}
	return append(out, foot...)
}

// footer explica la celda bajo el cursor y muestra errores y avisos.
func (t *tableForm) footer(th theme.Theme, w int) []string {
	tt := th
	var out []string
	switch {
	case t.err != "":
		for _, l := range wrap(t.err, w) {
			out = append(out, tt.Danger.Render(l))
		}
	case t.info != "":
		for _, l := range wrap(t.info, w) {
			out = append(out, tt.Info.Render(l))
		}
	default:
		if f, r := t.cell(); f != nil && !t.onName {
			help := f.help
			if f.locked != nil {
				if why := f.locked(t, r); why != "" {
					help = why
				}
			}
			if help != "" {
				out = append(out, tt.Faint.Render(cut(help, w)))
			}
		}
		if t.sec == secOptions && t.old != nil {
			if n := len(t.def.Checks); n > 0 {
				out = append(out, tt.Faint.Render(cut("La tabla tiene "+strconv.Itoa(n)+" restricciones CHECK: se conservan tal cual.", w)))
			}
			if t.def.Extra != "" {
				out = append(out, tt.Faint.Render(cut("Opciones que se conservan: "+t.def.Extra, w)))
			}
		}
	}
	return out
}

// widths calcula el ancho de cada campo: el que pide, o menos si el
// contenido es corto.
func (t *tableForm) widths() []int {
	fs := t.fields[t.sec]
	out := make([]int, len(fs))
	for i, f := range fs {
		need := max(len([]rune(f.title)), len([]rune(f.placeholder)))
		for r := range t.rows() {
			if f.kind == cellBool {
				continue
			}
			need = max(need, len([]rune(f.get(t, r))))
		}
		if f.kind == cellBool {
			out[i] = max(need, 3)
			continue
		}
		out[i] = max(min(need+1, f.width), min(len([]rune(f.title)), f.width))
		out[i] = max(out[i], 4)
		if t.editing && i == t.col {
			// Al escribir, la celda toma todo su ancho para ver lo que se
			// escribe y la sugerencia.
			out[i] = max(out[i], f.width)
		}
	}
	return out
}

func (t *tableForm) gridView(th theme.Theme, w, room int) []string {
	tt := th
	p := th.P
	fs := t.fields[t.sec]
	if t.rows() == 0 {
		what := map[section]string{secColumns: "columnas", secIndexes: "índices", secRelations: "relaciones"}[t.sec]
		return []string{"", tt.Faint.Render("  Sin " + what + ". n agrega uno.")}
	}
	ws := t.widths()
	// Ventana horizontal: el nombre siempre se ve; los demás campos se
	// recorren para que el del cursor quepa.
	const gutter = 3
	avail := w - gutter
	first := 1
	used := ws[0] + 2
	for {
		total := used
		last := first
		for last < len(fs) && total+ws[last]+2 <= avail {
			total += ws[last] + 2
			last++
		}
		if t.col == 0 || t.col < last || first >= t.col {
			break
		}
		first++
	}
	visible := []int{0}
	total := used
	for i := first; i < len(fs) && total+ws[i]+2 <= avail; i++ {
		visible = append(visible, i)
		total += ws[i] + 2
	}
	// Encabezado.
	head := strings.Repeat(" ", gutter)
	for _, i := range visible {
		title := fs[i].title
		if i == first && first > 1 {
			title = theme.GlyphBack + " " + title
		}
		head += tt.Section.Render(pad(title, ws[i])) + "  "
	}
	if visible[len(visible)-1] < len(fs)-1 {
		head += tt.Faint.Render(theme.GlyphMore)
	}
	out := []string{head}
	caretX, caretY := -1, -1
	rows := room - 1
	if t.row < t.top {
		t.top = t.row
	}
	if t.row >= t.top+rows {
		t.top = t.row - rows + 1
	}
	for r := t.top; r < t.rows() && r < t.top+rows; r++ {
		cursorRow := r == t.row && !t.onName
		line := " "
		if cursorRow {
			line = tt.Accent.Render(theme.GlyphCursor)
		}
		st := t.status(r)
		switch st {
		case theme.GlyphAdded:
			line += tt.Success.Render(st) + " "
		case theme.GlyphEdited:
			line += tt.Warn.Render(st) + " "
		default:
			line += "  "
		}
		for _, i := range visible {
			f := fs[i]
			cur := cursorRow && i == t.col
			bg := p.Ink
			if cursorRow {
				bg = p.Surface
			}
			if cur {
				bg = p.Raised
			}
			locked := f.locked != nil && f.locked(t, r) != ""
			var cell string
			switch {
			case cur && t.editing:
				cell = t.in.view(th, ws[i], true, f.placeholder, t.ghost(&f), bg)
				caretX = ansi.StringWidth(line) + t.in.pos - max(t.in.pos-(ws[i]-1), 0)
				caretY = len(out)
			case f.kind == cellBool:
				txt := yes(f.on(t, r))
				if f.get != nil {
					if s := f.get(t, r); s != "" {
						txt = s
					}
				}
				style := theme.Fg(p.Muted)
				if f.on(t, r) {
					style = theme.Fg(p.Amber)
				}
				if locked {
					style = theme.Fg(p.Line)
				}
				cell = style.Background(bg).Render(pad(" "+txt, ws[i]))
			default:
				v := f.get(t, r)
				style := theme.Fg(p.Text)
				if v == "" {
					v = f.placeholder
					style = theme.Fg(p.Faint)
				}
				if locked {
					style = theme.Fg(p.Faint)
				}
				if f.kind == cellChoice && cur {
					v = cut(v, ws[i]-2)
					cell = style.Background(bg).Render(pad(v, ws[i]-2)) + theme.Fg(p.Amber).Background(bg).Render(" "+theme.GlyphOpen)
				} else {
					cell = style.Background(bg).Render(pad(v, ws[i]))
				}
			}
			line += cell
			sep := "  "
			if cursorRow {
				line += fx.Fill(sep, p.Surface, 2)
			} else {
				line += sep
			}
		}
		if cursorRow {
			line = fx.Fill(line, p.Surface, w)
		}
		out = append(out, line)
	}
	if n := t.removed(); n > 0 {
		out = append(out, tt.Danger.Render(" "+theme.GlyphRemoved+" "+plural(n, "1 quitado", strconv.Itoa(n)+" quitados")+" (u deshace)"))
	}
	if t.editing && caretY >= 0 && t.pop.Open() {
		// La lista de sugerencias ocupa el alto de la rejilla.
		for len(out) < room {
			out = append(out, "")
		}
		for i := range out {
			out[i] = fx.PadRight(out[i], w)
		}
		out = t.pop.Overlay(th, out, caretX, caretY, 1, len(out))
	}
	return out
}

func (t *tableForm) optionsView(th theme.Theme, w, room int) []string {
	tt := th
	p := th.P
	fs := t.fields[secOptions]
	if len(fs) == 0 {
		return []string{"", tt.Faint.Render("  Este motor no tiene opciones de tabla que sqlark edite.")}
	}
	var out []string
	for r, f := range fs {
		if r >= room {
			break
		}
		cur := r == t.row && !t.onName
		lbl := tt.Muted.Render(pad(f.title, 16))
		if cur {
			lbl = tt.Accent.Render(pad(f.title, 16))
		}
		bg := p.Ink
		if cur {
			bg = p.Raised
		}
		fw := min(w-18, 60)
		var val string
		if cur && t.editing {
			val = t.in.view(th, fw, true, f.placeholder, "", bg)
		} else {
			v := f.get(t, 0)
			style := theme.Fg(p.Text).Background(bg)
			if v == "" {
				v = f.placeholder
				style = theme.Fg(p.Faint).Background(bg)
			}
			suffix := ""
			if f.kind == cellChoice {
				suffix = "  " + theme.GlyphEnter + " elegir"
			}
			val = fx.Fill(style.Render(" "+v)+theme.Fg(p.Faint).Background(bg).Render(suffix), bg, fw)
		}
		out = append(out, "  "+lbl+val, "")
	}
	return out
}

func (t *tableForm) hints(th theme.Theme) string {
	switch {
	case t.pick != nil:
		return th.Hints(theme.GlyphEnter, "elegir", "esc", "volver")
	case t.discard:
		return th.Hints("s", "descartar", "otra", "seguir")
	case t.editing:
		return th.Hints(theme.GlyphEnter, "listo", "tab", "completar", "esc", "cancelar")
	case t.onName:
		return th.Hints(theme.GlyphEnter, "a las columnas", "ctrl+s", "guardar", "ctrl+p", "ver SQL", "esc", "cerrar")
	case t.sec == secOptions:
		return th.Hints(theme.GlyphEnter, "editar", "1-4", "sección", "ctrl+s", "guardar", "ctrl+p", "ver SQL", "esc", "cerrar")
	}
	pairs := []string{theme.GlyphEnter, "editar", "n", "agregar", "d", "quitar"}
	if t.sec == secColumns {
		pairs = append(pairs, "K J", "mover")
	}
	pairs = append(pairs, "u", "deshacer", "1-4", "sección", "ctrl+s", "guardar", "ctrl+p", "SQL", "esc", "cerrar")
	return th.Hints(pairs...)
}
