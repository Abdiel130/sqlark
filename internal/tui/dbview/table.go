// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package dbview

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/Abdiel130/sqlark/internal/config"
)

// tableView es lo que se sabe de una tabla en una pestaña mientras la vista
// está abierta: su estructura, las filas cargadas, el filtro, dónde está el
// cursor y las columnas elegidas. Cada tabla conserva el suyo: al volver a
// ella todo sigue donde se dejó. Los cambios sin guardar (pend) son de la
// tabla y los comparten todas las pestañas que la muestran.
type tableView struct {
	name      string
	schema    *Schema
	schemaErr error
	res       *Result
	resErr    error

	loading  bool
	more     bool // cargando la página siguiente
	toEnd    bool // se pidió ir al último registro: traer lo que falta
	stale    bool // hay que volver a pedir las filas al mostrarla
	applying bool // guardando cambios
	since    time.Time
	gen      int

	// Refresco (refresh.go): cuándo llegaron las filas; keepRows, cuántas
	// pedir en la siguiente lectura para no perder la posición; describe,
	// volver a leer la estructura; quiet, la pidió la lectura automática.
	fetchedAt time.Time
	keepRows  int
	describe  bool
	quiet     bool

	// Filtro aplicado y sus borradores en la barra.
	where, order string
	limit        int
	whereIn      input
	orderIn      input
	limitIn      input

	row, col       int
	rowOff, colOff int
	wantRow        int // fila a la que ir cuando lleguen los datos (-1: ninguna)
	wantOff        int // y la primera fila a la vista
	widths         []int
	adjust         map[int]int

	pend          *pending
	insertedDelta int

	// Cursor y desplazamiento de las otras pestañas.
	lcur, loff [tabCount]int
	recOff     int
	counted    bool

	// Vista de registro: una fila a la vez, en vertical, a todo el panel.
	vertical     bool
	autoVertical bool // se eligió sola: la tabla tiene una sola fila
	layoutSet    bool // ya se decidió cómo se ve (al cargar por primera vez)
	recAt        time.Time
	recMap       []int // renglón de la ficha → columna (-1: encabezado)
	recLine      int   // renglón de la ficha donde está la columna del cursor
	recValX      int   // dónde empiezan los valores en la ficha

	// Columnas elegidas para copiar (shift+flechas, shift+clic o m).
	sel       map[int]bool
	selAnchor int          // dónde empezó el rango con shift (-1: ninguno)
	selBase   map[int]bool // lo elegido antes de empezar el rango

	// restore es lo que falta aplicar de un espacio guardado cuando llegue
	// la estructura (columnas por nombre).
	restore *config.SpaceTab

	// paint colorea una celda a su manera (vista previa: antes y después).
	// Devuelve false para dejar el color normal.
	paint func(row, col int, val Value) (lipgloss.Style, bool)

	// sheet: no es una tabla sino el resultado de una consulta (consola o
	// vista previa); el foco lo decide su dueño (focused) y empty es lo que
	// se dice si no hay filas.
	sheet   bool
	focused bool
	empty   string
}

func newTableView(name string) *tableView {
	return &tableView{
		name: name, limit: defaultLimit, limitIn: newInput(strconv.Itoa(defaultLimit)),
		wantRow: -1, adjust: map[int]int{}, pend: newPending(), sel: map[int]bool{}, selAnchor: -1,
	}
}

func (v *tableView) field(i int) *input {
	switch i {
	case 1:
		return &v.orderIn
	case 2:
		return &v.limitIn
	}
	return &v.whereIn
}

func (v *tableView) setSchema(s *Schema) {
	v.schema = s
	v.schemaErr = nil
	if r := v.restore; r != nil {
		v.restore = nil
		if c := s.Col(r.Col); c >= 0 {
			v.col = c
		}
		for name, d := range r.Widths {
			if c := s.Col(name); c >= 0 {
				v.adjust[c] = d
			}
		}
		for _, name := range r.Selected {
			if c := s.Col(name); c >= 0 {
				v.sel[c] = true
			}
		}
	}
	v.col = min(v.col, max(len(s.Columns)-1, 0))
}

// --- Columnas elegidas -------------------------------------------------------

// selCols devuelve las columnas elegidas, en su orden.
func (v *tableView) selCols() []int {
	out := make([]int, 0, len(v.sel))
	for c, ok := range v.sel {
		if ok {
			out = append(out, c)
		}
	}
	slices.Sort(out)
	return out
}

// extendSel mueve el cursor d columnas eligiendo el rango desde donde empezó
// (shift+flecha). Lo elegido antes del rango se conserva.
func (v *tableView) extendSel(d int) {
	if v.schema == nil {
		return
	}
	if v.selAnchor < 0 {
		v.selAnchor = v.col
		v.selBase = maps.Clone(v.sel)
	}
	v.col = min(max(v.col+d, 0), len(v.schema.Columns)-1)
	v.sel = maps.Clone(v.selBase)
	if v.sel == nil {
		v.sel = map[int]bool{}
	}
	for c := min(v.selAnchor, v.col); c <= max(v.selAnchor, v.col); c++ {
		v.sel[c] = true
	}
}

// toggleSel agrega o quita una columna (shift+clic o m). La primera vez
// incluye la del cursor: es la que ya se estaba viendo.
func (v *tableView) toggleSel(c int) {
	if len(v.sel) == 0 && c != v.col {
		v.sel[v.col] = true
	}
	if v.sel[c] {
		delete(v.sel, c)
	} else {
		v.sel[c] = true
	}
	v.col, v.selAnchor = c, -1
}

func (v *tableView) clearSel() {
	v.sel, v.selBase, v.selAnchor = map[int]bool{}, nil, -1
}

// readOnly explica por qué no se puede editar la tabla ("" si se puede).
func (v *tableView) readOnly() string {
	switch {
	case v.schema == nil:
		return "cargando"
	case v.schema.Table.View:
		return "es una vista"
	case len(v.schema.Key()) == 0:
		return "no tiene llave primaria"
	}
	return ""
}

// --- Filas -------------------------------------------------------------------

// rowCount cuenta las filas que se muestran: las nuevas (arriba) y las cargadas.
func (v *tableView) rowCount() int {
	n := len(v.pend.inserts)
	if v.res != nil {
		n += len(v.res.Rows)
	}
	return n
}

// rowAt devuelve la fila i de las que se muestran: sus valores (con los
// cambios aplicados), si es nueva y su llave.
func (v *tableView) rowAt(i int) (vals []Value, ins *newRow, key string) {
	if i < len(v.pend.inserts) {
		ins = v.pend.inserts[i]
		return ins.vals, ins, ""
	}
	i -= len(v.pend.inserts)
	if v.res == nil || i < 0 || i >= len(v.res.Rows) {
		return nil, nil, ""
	}
	raw := v.res.Rows[i]
	return raw, nil, v.keyOf(raw)
}

// cell devuelve el valor de una celda tal como se ve (con su cambio
// pendiente) y en qué estado está.
func (v *tableView) cell(i, c int) (Value, cellMark) {
	vals, ins, key := v.rowAt(i)
	if c >= len(vals) {
		return Null, markNone
	}
	switch {
	case ins != nil:
		if !ins.set[c] {
			return vals[c], markDefault
		}
		return vals[c], markAdded
	case v.pend.deletes[key]:
		return vals[c], markRemoved
	}
	if e, ok := v.pend.edits[key][c]; ok {
		return e, markEdited
	}
	return vals[c], markNone
}

// rowMark es el estado de la fila completa (para el margen).
func (v *tableView) rowMark(i int) cellMark {
	_, ins, key := v.rowAt(i)
	switch {
	case ins != nil:
		return markAdded
	case v.pend.deletes[key]:
		return markRemoved
	case len(v.pend.edits[key]) > 0:
		return markEdited
	}
	return markNone
}

func (v *tableView) keyOf(vals []Value) string {
	if v.schema == nil {
		return ""
	}
	var b strings.Builder
	for _, c := range v.schema.Key() {
		if c < len(vals) {
			if vals[c].Null {
				b.WriteString("\x00")
			} else {
				b.WriteString(vals[c].S)
			}
		}
		b.WriteByte('\x1f')
	}
	return b.String()
}

// totalText escribe cuántas filas cumplen el filtro: 1 234, «100 000+» si se
// dejó de contar, o lo leído con «+» si no se contaron.
func (v *tableView) totalText() string {
	if v.res == nil {
		return "0"
	}
	switch {
	case v.res.Total < 0 && v.res.More:
		return grouped(len(v.res.Rows)) + "+"
	case v.res.Total < 0:
		return grouped(len(v.res.Rows))
	case v.res.Capped:
		return grouped(v.res.Total) + "+"
	}
	return grouped(v.res.Total)
}

// --- Anchos ------------------------------------------------------------------

// measure calcula el ancho natural de cada columna con su nombre, su tipo y
// una muestra de valores.
func (v *tableView) measure() {
	if v.schema == nil {
		return
	}
	cols := v.schema.Columns
	v.widths = make([]int, len(cols))
	for i, c := range cols {
		w := max(runeLen(c.Name)+2, min(runeLen(typeLabel(c)), 14), 4)
		if v.res != nil {
			for j, r := range v.res.Rows {
				if j >= 300 {
					break
				}
				if i < len(r) {
					w = max(w, runeLen(display(r[i])))
				}
			}
		}
		limit := 28
		switch c.Kind {
		case KindNumber:
			limit = 16
		case KindTime:
			limit = 19
		case KindJSON:
			limit = 34
		case KindBool:
			limit = 6
		}
		v.widths[i] = min(w, max(limit, runeLen(c.Name)+2))
	}
}

func (v *tableView) width(c int) int {
	if c < 0 || c >= len(v.widths) {
		return 8
	}
	return min(max(v.widths[c]+v.adjust[c], 3), 120)
}

// --- Cambios pendientes ------------------------------------------------------

type cellMark int

const (
	markNone cellMark = iota
	markEdited
	markAdded
	markRemoved
	markDefault // fila nueva: la columna aún no tiene valor
)

type newRow struct {
	vals []Value
	set  []bool
}

type opKind int

const (
	opEdit opKind = iota
	opInsert
	opInsertEdit
	opDelete
)

// undoOp es un paso que se puede deshacer.
type undoOp struct {
	kind    opKind
	key     string
	col     int
	prev    Value
	hadPrev bool
	ins     *newRow
	was     bool
}

// pending son los cambios sin guardar de una tabla.
type pending struct {
	edits   map[string]map[int]Value
	orig    map[string][]Value // la fila original de cada llave editada o borrada
	inserts []*newRow
	deletes map[string]bool
	undo    []undoOp
}

func newPending() *pending {
	return &pending{edits: map[string]map[int]Value{}, orig: map[string][]Value{}, deletes: map[string]bool{}}
}

// reset descarta los cambios. Se vacía en su lugar porque lo comparten todas
// las pestañas de la tabla.
func (p *pending) reset() { *p = *newPending() }

// count cuenta los cambios: cada celda editada, cada fila nueva y cada borrada.
func (p *pending) count() int {
	n := len(p.inserts)
	for k, e := range p.edits {
		if !p.deletes[k] {
			n += len(e)
		}
	}
	for _, d := range p.deletes {
		if d {
			n++
		}
	}
	return n
}

// setCell cambia una celda de una fila existente. Volver al valor original
// quita el cambio.
func (v *tableView) setCell(i, c int, val Value) {
	vals, ins, key := v.rowAt(i)
	if vals == nil {
		return
	}
	p := v.pend
	if ins != nil {
		p.undo = append(p.undo, undoOp{kind: opInsertEdit, ins: ins, col: c, prev: ins.vals[c], hadPrev: ins.set[c]})
		ins.vals[c], ins.set[c] = val, true
		return
	}
	prev, had := p.edits[key][c]
	if had && prev == val || !had && vals[c] == val {
		return
	}
	p.undo = append(p.undo, undoOp{kind: opEdit, key: key, col: c, prev: prev, hadPrev: had})
	if vals[c] == val {
		delete(p.edits[key], c)
		if len(p.edits[key]) == 0 {
			delete(p.edits, key)
		}
		return
	}
	if p.edits[key] == nil {
		p.edits[key] = map[int]Value{}
		p.orig[key] = append([]Value(nil), vals...)
	}
	p.edits[key][c] = val
}

// insert agrega una fila nueva arriba, vacía o copiada de from (sin las
// columnas automáticas ni las únicas, que deben ser distintas).
func (v *tableView) insert(from []Value) {
	cols := v.schema.Columns
	r := &newRow{vals: make([]Value, len(cols)), set: make([]bool, len(cols))}
	for i, c := range cols {
		switch {
		case from != nil && !c.auto() && !c.Unique && !c.Primary && c.locked() == "":
			r.vals[i], r.set[i] = from[i], true
		case c.HasDef:
			r.vals[i] = V(c.Default)
		case c.auto():
			r.vals[i] = V("auto")
		default:
			r.vals[i] = Null
		}
	}
	v.pend.inserts = append([]*newRow{r}, v.pend.inserts...)
	v.pend.undo = append(v.pend.undo, undoOp{kind: opInsert, ins: r})
}

// toggleDelete marca o desmarca una fila para borrar. Una fila nueva se
// quita sin más.
func (v *tableView) toggleDelete(i int) {
	vals, ins, key := v.rowAt(i)
	if vals == nil {
		return
	}
	p := v.pend
	if ins != nil {
		for j, r := range p.inserts {
			if r == ins {
				p.inserts = append(p.inserts[:j:j], p.inserts[j+1:]...)
			}
		}
		p.undo = append(p.undo, undoOp{kind: opInsert, ins: ins, was: true})
		return
	}
	was := p.deletes[key]
	p.undo = append(p.undo, undoOp{kind: opDelete, key: key, was: was})
	if was {
		delete(p.deletes, key)
		return
	}
	p.deletes[key] = true
	if _, ok := p.orig[key]; !ok {
		p.orig[key] = append([]Value(nil), vals...)
	}
}

// undoLast deshace el último cambio. Devuelve false si no había ninguno.
func (v *tableView) undoLast() bool {
	p := v.pend
	if len(p.undo) == 0 {
		return false
	}
	op := p.undo[len(p.undo)-1]
	p.undo = p.undo[:len(p.undo)-1]
	switch op.kind {
	case opEdit:
		if op.hadPrev {
			if p.edits[op.key] == nil {
				p.edits[op.key] = map[int]Value{}
			}
			p.edits[op.key][op.col] = op.prev
		} else {
			delete(p.edits[op.key], op.col)
			if len(p.edits[op.key]) == 0 {
				delete(p.edits, op.key)
			}
		}
	case opInsertEdit:
		op.ins.vals[op.col], op.ins.set[op.col] = op.prev, op.hadPrev
	case opInsert:
		if op.was { // se había quitado: vuelve
			p.inserts = append([]*newRow{op.ins}, p.inserts...)
			break
		}
		for j, r := range p.inserts {
			if r == op.ins {
				p.inserts = append(p.inserts[:j:j], p.inserts[j+1:]...)
			}
		}
	case opDelete:
		if op.was {
			p.deletes[op.key] = true
		} else {
			delete(p.deletes, op.key)
		}
	}
	return true
}

// changes arma la lista de cambios para la fuente.
func (v *tableView) changes() []Change {
	if v.schema == nil {
		return nil
	}
	cols := v.schema.Columns
	keyOf := func(vals []Value) []Value {
		var out []Value
		for _, c := range v.schema.Key() {
			out = append(out, vals[c])
		}
		return out
	}
	var out []Change
	for _, r := range v.pend.inserts {
		ch := Change{Kind: ChangeInsert, Values: map[string]Value{}}
		for i, c := range cols {
			if r.set[i] {
				ch.Values[c.Name] = r.vals[i]
			}
		}
		out = append(out, ch)
	}
	for _, key := range sortedKeys(v.pend.edits) {
		if v.pend.deletes[key] {
			continue
		}
		ch := Change{Kind: ChangeEdit, Key: keyOf(v.pend.orig[key]), Values: map[string]Value{}}
		for c, val := range v.pend.edits[key] {
			ch.Values[cols[c].Name] = val
		}
		out = append(out, ch)
	}
	for _, key := range sortedKeys(v.pend.deletes) {
		out = append(out, Change{Kind: ChangeDelete, Key: keyOf(v.pend.orig[key])})
	}
	return out
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	// Orden estable para mostrar y guardar: por la llave como número si se puede.
	less := func(a, b string) bool {
		x, e1 := strconv.Atoi(strings.TrimSuffix(a, "\x1f"))
		y, e2 := strconv.Atoi(strings.TrimSuffix(b, "\x1f"))
		if e1 == nil && e2 == nil {
			return x < y
		}
		return a < b
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && less(out[j], out[j-1]); j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// --- Texto -------------------------------------------------------------------

func runeLen(s string) int { return len([]rune(s)) }

func itoa(n int) string { return strconv.Itoa(n) }

// display es el texto de un valor en una celda: en una línea.
func display(v Value) string {
	if v.Null {
		return "NULL"
	}
	if strings.ContainsAny(v.S, "\n\r\t") {
		return strings.NewReplacer("\r\n", " ⏎ ", "\n", " ⏎ ", "\r", " ", "\t", " ").Replace(v.S)
	}
	return v.S
}

// typeLabel es el tipo corto que se muestra bajo el nombre de la columna.
func typeLabel(c Column) string {
	t := c.Type
	if c.Kind == KindEnum {
		t = "enum"
	}
	t = strings.TrimSuffix(t, " unsigned")
	switch {
	case c.Ref != nil:
		return "→ " + c.Ref.Table
	case c.Primary:
		return "pk"
	}
	return t
}

// compact escribe un número de filas en corto: 842, 1.2k, 15k, 1.3M.
func compact(n int) string {
	switch {
	case n < 1000:
		return strconv.Itoa(n)
	case n < 10_000:
		return strconv.FormatFloat(float64(n)/1000, 'f', 1, 64) + "k"
	case n < 1_000_000:
		return strconv.Itoa(n/1000) + "k"
	}
	return strconv.FormatFloat(float64(n)/1_000_000, 'f', 1, 64) + "M"
}

// grouped escribe un número con separador de miles: 15 230.
func grouped(n int) string {
	s := strconv.Itoa(n)
	if len(s) <= 3 {
		return s
	}
	var b strings.Builder
	pre := len(s) % 3
	if pre > 0 {
		b.WriteString(s[:pre])
	}
	for i := pre; i < len(s); i += 3 {
		if b.Len() > 0 {
			b.WriteString(" ")
		}
		b.WriteString(s[i : i+3])
	}
	return b.String()
}
