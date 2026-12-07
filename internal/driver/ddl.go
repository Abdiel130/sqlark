// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package driver

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Este archivo define el contrato para cambiar la estructura: crear, editar y
// eliminar bases (CapDatabaseDDL) y tablas (CapDDL). La interfaz describe lo
// que quiere (una definición) y el motor arma el plan con su SQL; nadie fuera
// del adaptador escribe SQL de estructura. Un plan se muestra antes de
// aplicarse cuando hace falta confirmar.

// Plan son las sentencias que llevan la estructura de como está a como se
// pidió, listas para mostrarse y aplicarse con ApplyPlan.
type Plan struct {
	// Database es la base donde corren las sentencias ("" = la de la
	// conexión).
	Database string
	// Statements es el SQL que se ejecuta, en orden.
	Statements []string
	// Notes son avisos para quien confirma: qué se pierde, si la tabla se
	// reconstruye, si las sentencias no se deshacen juntas…
	Notes []string
	// Rebuild indica que la tabla se reconstruye (se crea de nuevo y se
	// copian sus filas): el motor lo aplica a su manera.
	Rebuild bool
}

// Empty indica que no hay nada que aplicar.
func (p *Plan) Empty() bool { return p == nil || len(p.Statements) == 0 }

// SQL es el plan como guion, para mostrarse.
func (p *Plan) SQL() string {
	if p.Empty() {
		return ""
	}
	return strings.Join(p.Statements, ";\n\n") + ";"
}

// PlanApplier aplica un plan armado por el mismo motor.
type PlanApplier interface {
	ApplyPlan(ctx context.Context, plan *Plan) error
}

// --- Bases de datos ----------------------------------------------------------

// DatabaseDef es la definición de una base: nombre y cotejamiento (el juego
// de caracteres sale del cotejamiento).
type DatabaseDef struct {
	Name      string
	Collation string
}

// Collation es un cotejamiento con su juego de caracteres.
type Collation struct {
	Name    string
	Charset string
	// Default: es el cotejamiento por omisión de su juego de caracteres.
	Default bool
}

// DatabaseChoices es lo que el motor ofrece al crear o editar una base.
type DatabaseChoices struct {
	Collations []Collation
	// DefaultCollation es el que usa el servidor si no se indica otro.
	DefaultCollation string
	// Rename: el motor puede cambiarle el nombre a una base.
	Rename bool
}

// DatabaseEditor es la capacidad CapDatabaseDDL: crear, editar y eliminar
// bases de datos.
type DatabaseEditor interface {
	// DatabaseDef lee la definición actual (ErrNotFound si no existe).
	DatabaseDef(ctx context.Context, name string) (*DatabaseDef, error)
	DatabaseChoices(ctx context.Context) (*DatabaseChoices, error)
	// PlanDatabase arma el plan: old nil crea la base, def nil la elimina y
	// con las dos la edita (un plan vacío: no hay cambios).
	PlanDatabase(ctx context.Context, old, def *DatabaseDef) (*Plan, error)
	PlanApplier
}

// --- Tablas ------------------------------------------------------------------

// ColumnDef es una columna como se edita.
type ColumnDef struct {
	// Orig es el nombre que tenía la columna en la tabla ("" si es nueva).
	// Así un cambio de nombre no se confunde con quitar y agregar.
	Orig string
	Name string
	// Type es el tipo como lo escribe el motor: varchar(80), int unsigned…
	Type     string
	Nullable bool
	// Default es el valor por omisión escrito como SQL: 'activo', 0,
	// CURRENT_TIMESTAMP, NULL. Vacío: sin valor por omisión.
	Default       string
	AutoIncrement bool
	// OnUpdate es la expresión que el motor pone al actualizar la fila
	// (CURRENT_TIMESTAMP); vacía si no tiene.
	OnUpdate string
	// Generated es la expresión de una columna calculada ("" si no lo es);
	// Stored, si se guarda en lugar de calcularse al leer.
	Generated string
	Stored    bool
	// Collation es el cotejamiento propio de la columna ("" = el de la tabla).
	Collation string
	Comment   string
	// Check es la restricción CHECK escrita en la columna, en los motores que
	// la guardan con ella (MariaDB): se conserva al cambiar la columna.
	Check string
}

// IndexPart es una columna de un índice; Length, el prefijo que se indexa
// (0: la columna completa).
type IndexPart struct {
	Column string
	Length int
}

// String escribe la parte como se lee: «nombre» o «nombre(10)».
func (p IndexPart) String() string {
	if p.Length > 0 {
		return fmt.Sprintf("%s(%d)", p.Column, p.Length)
	}
	return p.Column
}

// IndexDef es un índice que no es la llave primaria.
type IndexDef struct {
	// Orig es el nombre que tenía ("" si es nuevo).
	Orig    string
	Name    string
	Columns []IndexPart
	Unique  bool
	// Kind es un tipo especial del motor (FULLTEXT, SPATIAL); vacío para uno
	// común.
	Kind string
	// Raw es la definición tal como la guarda el motor, para los índices que
	// sqlark no edita (sobre expresiones o parciales): se conserva tal cual.
	Raw string
}

// Editable indica si sqlark sabe editar el índice (no es de expresión ni
// parcial).
func (ix IndexDef) Editable() bool { return ix.Raw == "" }

// ForeignKeyDef es una llave foránea: Columns apunta a RefTable.RefColumns.
type ForeignKeyDef struct {
	// Orig identifica la llave como estaba ("" si es nueva). Si el motor no
	// le dio nombre, es un identificador propio del adaptador.
	Orig    string
	Name    string
	Columns []string
	// RefDatabase es la base de la tabla de destino ("" = la misma).
	RefDatabase string
	RefTable    string
	RefColumns  []string
	OnDelete    string
	OnUpdate    string
}

// CheckDef es una restricción CHECK. sqlark las conserva, no las edita.
type CheckDef struct {
	Name string
	Expr string
}

// TableDef es una tabla como se edita: todo lo que hace falta para crearla de
// nuevo sin perder nada de lo que el motor guarda.
type TableDef struct {
	// Orig es el nombre que tenía la tabla ("" si es nueva).
	Orig    string
	Name    string
	Columns []ColumnDef
	// PrimaryKey son las columnas de la llave primaria, en orden.
	PrimaryKey  []string
	Indexes     []IndexDef
	ForeignKeys []ForeignKeyDef
	Checks      []CheckDef
	Comment     string
	// Engine es el motor de almacenamiento (InnoDB…); Collation, el
	// cotejamiento por omisión de sus columnas de texto.
	Engine    string
	Collation string
	// Extra son opciones del motor que sqlark conserva sin editarlas
	// (WITHOUT ROWID, STRICT…).
	Extra string
}

// Clone devuelve una copia que no comparte nada con t.
func (t *TableDef) Clone() *TableDef {
	if t == nil {
		return nil
	}
	c := *t
	c.Columns = slices.Clone(t.Columns)
	c.PrimaryKey = slices.Clone(t.PrimaryKey)
	c.Indexes = make([]IndexDef, len(t.Indexes))
	for i, ix := range t.Indexes {
		ix.Columns = slices.Clone(ix.Columns)
		c.Indexes[i] = ix
	}
	c.ForeignKeys = make([]ForeignKeyDef, len(t.ForeignKeys))
	for i, fk := range t.ForeignKeys {
		fk.Columns = slices.Clone(fk.Columns)
		fk.RefColumns = slices.Clone(fk.RefColumns)
		c.ForeignKeys[i] = fk
	}
	c.Checks = slices.Clone(t.Checks)
	return &c
}

// Column devuelve la columna name (nil si no existe).
func (t *TableDef) Column(name string) *ColumnDef {
	for i := range t.Columns {
		if strings.EqualFold(t.Columns[i].Name, name) {
			return &t.Columns[i]
		}
	}
	return nil
}

// TableFeatures dice qué partes de la definición entiende el motor; la
// interfaz oculta las demás.
type TableFeatures struct {
	Comments bool // comentario de la tabla y de cada columna
	Engines  bool // motor de almacenamiento
	// Collation: cotejamiento de cada columna; TableCollation, el de la
	// tabla.
	Collation      bool
	TableCollation bool
	OnUpdate       bool // ON UPDATE en columnas de fecha
	// IndexPrefix: un índice puede tomar solo el principio de una columna.
	IndexPrefix bool
}

// TableChoices es lo que el motor ofrece al crear o editar una tabla.
type TableChoices struct {
	Features TableFeatures
	// Types son tipos sugeridos (se puede escribir cualquier otro).
	Types         []string
	Engines       []string
	DefaultEngine string
	Collations    []Collation
	// DefaultCollation es el de la base donde vive la tabla.
	DefaultCollation string
	// Actions son las reglas de una llave foránea al borrar o actualizar.
	Actions []string
	// IndexKinds son los tipos especiales de índice (FULLTEXT…).
	IndexKinds []string
}

// TableEditor es la capacidad CapDDL: crear, editar y eliminar tablas.
type TableEditor interface {
	// TableDef lee la definición de una tabla (ErrNoTable si no existe).
	TableDef(ctx context.Context, database, table string) (*TableDef, error)
	TableChoices(ctx context.Context, database string) (*TableChoices, error)
	// PlanTable arma el plan: old nil crea la tabla, def nil la elimina y con
	// las dos la edita (un plan vacío: no hay cambios). El motor valida la
	// definición antes de armarlo.
	PlanTable(ctx context.Context, database string, old, def *TableDef) (*Plan, error)
	PlanApplier
}

// DatabaseEditorOf devuelve el DatabaseEditor de la conexión, o ErrUnsupported.
func DatabaseEditorOf(c Conn, driverName string) (DatabaseEditor, error) {
	if e, ok := As[DatabaseEditor](c); ok {
		return e, nil
	}
	return nil, Unsupported(driverName, CapDatabaseDDL)
}

// TableEditorOf devuelve el TableEditor de la conexión, o ErrUnsupported.
func TableEditorOf(c Conn, driverName string) (TableEditor, error) {
	if e, ok := As[TableEditor](c); ok {
		return e, nil
	}
	return nil, Unsupported(driverName, CapDDL)
}

// --- Validación común --------------------------------------------------------

// ErrInvalidDef: la definición pedida no se puede aplicar (nombre vacío,
// columna repetida…). El mensaje explica qué corregir.
var ErrInvalidDef = errors.New("definición inválida")

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidDef, fmt.Sprintf(format, args...))
}

// ValidName revisa un nombre de base, tabla, columna o índice: no vacío, sin
// espacios al principio o al final y sin caracteres de control.
func ValidName(what, name string) error {
	if name == "" {
		return invalid("falta el nombre de %s", what)
	}
	if strings.TrimSpace(name) != name {
		return invalid("el nombre de %s %q empieza o termina con espacios", what, name)
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return invalid("el nombre de %s %q tiene caracteres de control", what, name)
		}
	}
	return nil
}

// ValidateDatabase revisa una definición de base.
func ValidateDatabase(def *DatabaseDef) error { return ValidName("la base", def.Name) }

// ValidateTable revisa lo que vale para cualquier motor: nombres, columnas
// sin repetir, y que la llave, los índices y las relaciones nombren columnas
// que existen.
func ValidateTable(def *TableDef) error {
	if err := ValidName("la tabla", def.Name); err != nil {
		return err
	}
	if len(def.Columns) == 0 {
		return invalid("la tabla %q necesita al menos una columna", def.Name)
	}
	seen := map[string]bool{}
	for i, c := range def.Columns {
		if err := ValidName(fmt.Sprintf("la columna %d", i+1), c.Name); err != nil {
			return err
		}
		k := strings.ToLower(c.Name)
		if seen[k] {
			return invalid("la columna %q está repetida", c.Name)
		}
		seen[k] = true
		if strings.TrimSpace(c.Type) == "" {
			return invalid("falta el tipo de la columna %q", c.Name)
		}
		if c.Generated != "" && (c.Default != "" || c.AutoIncrement) {
			return invalid("la columna %q es calculada: no lleva valor por omisión ni autoincremento", c.Name)
		}
	}
	has := func(name string) bool { return seen[strings.ToLower(name)] }
	pk := map[string]bool{}
	for _, c := range def.PrimaryKey {
		if !has(c) {
			return invalid("la llave primaria usa %q, que no es columna de la tabla", c)
		}
		if pk[strings.ToLower(c)] {
			return invalid("la columna %q está dos veces en la llave primaria", c)
		}
		pk[strings.ToLower(c)] = true
	}
	names := map[string]bool{}
	for _, ix := range def.Indexes {
		if !ix.Editable() {
			continue
		}
		if err := ValidName("un índice", ix.Name); err != nil {
			return err
		}
		k := strings.ToLower(ix.Name)
		if names[k] || k == "primary" {
			return invalid("el nombre de índice %q está repetido o reservado", ix.Name)
		}
		names[k] = true
		if len(ix.Columns) == 0 {
			return invalid("el índice %q no tiene columnas", ix.Name)
		}
		for _, p := range ix.Columns {
			if !has(p.Column) {
				return invalid("el índice %q usa %q, que no es columna de la tabla", ix.Name, p.Column)
			}
			if p.Length < 0 {
				return invalid("el índice %q tiene un largo negativo en %q", ix.Name, p.Column)
			}
		}
	}
	for _, fk := range def.ForeignKeys {
		label := fk.Name
		if label == "" {
			label = strings.Join(fk.Columns, ", ")
		}
		if len(fk.Columns) == 0 {
			return invalid("la relación %q no tiene columnas", label)
		}
		if strings.TrimSpace(fk.RefTable) == "" {
			return invalid("la relación %q no dice a qué tabla apunta", label)
		}
		if len(fk.RefColumns) != len(fk.Columns) {
			return invalid("la relación %q tiene %d columnas y apunta a %d", label, len(fk.Columns), len(fk.RefColumns))
		}
		for _, c := range fk.Columns {
			if !has(c) {
				return invalid("la relación %q usa %q, que no es columna de la tabla", label, c)
			}
		}
		for _, c := range fk.RefColumns {
			if strings.TrimSpace(c) == "" {
				return invalid("la relación %q tiene una columna de destino vacía", label)
			}
		}
	}
	return nil
}

// --- Diferencias -------------------------------------------------------------

// ColumnChange es una columna que sigue en la tabla, con cómo estaba y cómo
// queda.
type ColumnChange struct {
	Old, New ColumnDef
	// Renamed: cambió el nombre; Altered: cambió otra cosa (tipo, nulo,
	// valor por omisión…); Moved: cambió de lugar respecto de las demás.
	Renamed, Altered, Moved bool
}

// TableDiff es lo que cambia entre dos definiciones de la misma tabla. Los
// adaptadores la usan para armar sus sentencias.
type TableDiff struct {
	Renamed bool
	// DroppedColumns son las que se quitan; AddedColumns, las nuevas (con su
	// lugar en Final); Changed, las que siguen.
	DroppedColumns []ColumnDef
	AddedColumns   []ColumnDef
	Changed        []ColumnChange
	// PrimaryKey: cambió la llave primaria.
	PrimaryKey bool
	// Índices y relaciones: un cambio se trata como quitar y agregar.
	DroppedIndexes []IndexDef
	AddedIndexes   []IndexDef
	DroppedFKs     []ForeignKeyDef
	AddedFKs       []ForeignKeyDef
	Checks         bool
	Comment        bool
	Engine         bool
	Collation      bool
	Extra          bool
}

// Empty indica que no hay cambios.
func (d *TableDiff) Empty() bool {
	if d.Renamed || d.PrimaryKey || d.Checks || d.Comment || d.Engine || d.Collation || d.Extra {
		return false
	}
	if len(d.DroppedColumns)+len(d.AddedColumns)+len(d.DroppedIndexes)+len(d.AddedIndexes)+
		len(d.DroppedFKs)+len(d.AddedFKs) > 0 {
		return false
	}
	for _, c := range d.Changed {
		if c.Renamed || c.Altered || c.Moved {
			return false
		}
	}
	return true
}

// ColumnsAltered indica si alguna columna que sigue cambió algo más que el
// nombre, o de lugar.
func (d *TableDiff) ColumnsAltered() bool {
	for _, c := range d.Changed {
		if c.Altered || c.Moved {
			return true
		}
	}
	return false
}

// Renames devuelve, de las columnas que siguen, nombre anterior → nuevo.
func (d *TableDiff) Renames() map[string]string {
	out := map[string]string{}
	for _, c := range d.Changed {
		if c.Renamed {
			out[c.Old.Name] = c.New.Name
		}
	}
	return out
}

// Diff compara dos definiciones de la misma tabla. Las columnas, índices y
// relaciones se reconocen por Orig.
func Diff(old, def *TableDef) *TableDiff {
	d := &TableDiff{
		Renamed:   old.Name != def.Name,
		Comment:   old.Comment != def.Comment,
		Engine:    !strings.EqualFold(old.Engine, def.Engine),
		Collation: !strings.EqualFold(old.Collation, def.Collation),
		Extra:     old.Extra != def.Extra,
		Checks:    !slices.Equal(old.Checks, def.Checks),
	}
	oldCols := map[string]ColumnDef{}
	for _, c := range old.Columns {
		oldCols[c.Name] = c
	}
	kept := map[string]bool{}
	for _, c := range def.Columns {
		if o, ok := oldCols[c.Orig]; ok && c.Orig != "" && !kept[c.Orig] {
			kept[c.Orig] = true
			ch := ColumnChange{Old: o, New: c, Renamed: o.Name != c.Name}
			cmp, ocmp := c, o
			cmp.Orig, cmp.Name, ocmp.Orig, ocmp.Name = "", "", "", ""
			ch.Altered = cmp != ocmp
			d.Changed = append(d.Changed, ch)
			continue
		}
		d.AddedColumns = append(d.AddedColumns, c)
	}
	for _, c := range old.Columns {
		if !kept[c.Name] {
			d.DroppedColumns = append(d.DroppedColumns, c)
		}
	}
	// Lugar: de las columnas que siguen, se quedan quietas las de la
	// secuencia más larga que conserva el orden anterior; las demás se
	// marcan como movidas (así mover una columna no mueve todas).
	pos := map[string]int{}
	for i, c := range old.Columns {
		pos[c.Name] = i
	}
	seq := make([]int, len(d.Changed))
	for i, c := range d.Changed {
		seq[i] = pos[c.Old.Name]
	}
	still := longestIncreasing(seq)
	for i := range d.Changed {
		d.Changed[i].Moved = !still[i]
	}
	// Llave primaria: por nombre nuevo de las columnas.
	rename := d.Renames()
	oldPK := make([]string, len(old.PrimaryKey))
	for i, c := range old.PrimaryKey {
		if n, ok := rename[c]; ok {
			c = n
		}
		oldPK[i] = c
	}
	d.PrimaryKey = !slices.EqualFunc(oldPK, def.PrimaryKey, strings.EqualFold)

	oldIx := map[string]IndexDef{}
	for _, ix := range old.Indexes {
		oldIx[ix.Name] = ix
	}
	keptIx := map[string]bool{}
	for _, ix := range def.Indexes {
		if o, ok := oldIx[ix.Orig]; ok && ix.Orig != "" && sameIndex(o, ix, rename) {
			keptIx[ix.Orig] = true
			continue
		}
		d.AddedIndexes = append(d.AddedIndexes, ix)
	}
	for _, ix := range old.Indexes {
		if !keptIx[ix.Name] {
			d.DroppedIndexes = append(d.DroppedIndexes, ix)
		}
	}

	oldFK := map[string]ForeignKeyDef{}
	for _, fk := range old.ForeignKeys {
		oldFK[fk.Orig] = fk
	}
	keptFK := map[string]bool{}
	for _, fk := range def.ForeignKeys {
		if o, ok := oldFK[fk.Orig]; ok && fk.Orig != "" && sameFK(o, fk, rename) {
			keptFK[fk.Orig] = true
			continue
		}
		d.AddedFKs = append(d.AddedFKs, fk)
	}
	for _, fk := range old.ForeignKeys {
		if !keptFK[fk.Orig] {
			d.DroppedFKs = append(d.DroppedFKs, fk)
		}
	}
	return d
}

// sameIndex: mismo índice, contando que sus columnas pudieron cambiar de
// nombre (el motor las sigue solo).
func sameIndex(o, n IndexDef, rename map[string]string) bool {
	if o.Name != n.Name || o.Unique != n.Unique || !strings.EqualFold(o.Kind, n.Kind) || o.Raw != n.Raw ||
		len(o.Columns) != len(n.Columns) {
		return false
	}
	for i, p := range o.Columns {
		if r, ok := rename[p.Column]; ok {
			p.Column = r
		}
		if !strings.EqualFold(p.Column, n.Columns[i].Column) || p.Length != n.Columns[i].Length {
			return false
		}
	}
	return true
}

func sameFK(o, n ForeignKeyDef, rename map[string]string) bool {
	if o.Name != n.Name || o.RefTable != n.RefTable || o.RefDatabase != n.RefDatabase || !strings.EqualFold(o.OnDelete, n.OnDelete) ||
		!strings.EqualFold(o.OnUpdate, n.OnUpdate) || !slices.Equal(o.RefColumns, n.RefColumns) ||
		len(o.Columns) != len(n.Columns) {
		return false
	}
	for i, c := range o.Columns {
		if r, ok := rename[c]; ok {
			c = r
		}
		if !strings.EqualFold(c, n.Columns[i]) {
			return false
		}
	}
	return true
}

// longestIncreasing marca los elementos de una subsecuencia creciente de
// largo máximo.
func longestIncreasing(seq []int) []bool {
	n := len(seq)
	length := make([]int, n)
	prev := make([]int, n)
	best := -1
	for i := range seq {
		length[i], prev[i] = 1, -1
		for j := range i {
			if seq[j] < seq[i] && length[j]+1 > length[i] {
				length[i], prev[i] = length[j]+1, j
			}
		}
		if best < 0 || length[i] > length[best] {
			best = i
		}
	}
	out := make([]bool, n)
	for i := best; i >= 0; i = prev[i] {
		out[i] = true
	}
	return out
}
