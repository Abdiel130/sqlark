// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

// Package schema es el motor de estructura de sqlark: crear, editar y
// eliminar bases de datos y tablas, sin conocer ningún motor concreto.
//
// Pide al adaptador la definición actual, le entrega la definición nueva y
// recibe el plan (el SQL lo arma el adaptador). Además guarda la regla de
// cuándo se confirma según el modo de la conexión, para que todas las
// pantallas pregunten igual:
//
//	Acción    Modo normal                 Modo producción
//	Crear     se aplica directo           pregunta de confirmación (s/n)
//	Editar    se aplica directo           pregunta de confirmación (s/n)
//	Eliminar  «¿estás seguro?» (s/n)      escribir el nombre exacto
//
// En solo lectura ninguna acción está disponible.
package schema

import (
	"context"
	"errors"
	"strings"

	"github.com/Abdiel130/sqlark/internal/driver"
)

// Mode es el modo de la conexión.
type Mode int

// Modos.
const (
	ModeNormal Mode = iota
	// ModeProduction: se puede cambiar, pero siempre se confirma.
	ModeProduction
	// ModeReadOnly: no se cambia nada.
	ModeReadOnly
)

// ModeOf deduce el modo de las marcas de la conexión (solo lectura gana).
func ModeOf(readOnly, production bool) Mode {
	switch {
	case readOnly:
		return ModeReadOnly
	case production:
		return ModeProduction
	}
	return ModeNormal
}

// Action es lo que se hace con una base o una tabla.
type Action int

// Acciones.
const (
	Create Action = iota
	Edit
	Drop
)

// Confirm es cómo se confirma una acción.
type Confirm int

// Formas de confirmar.
const (
	// ConfirmNone: se aplica directo.
	ConfirmNone Confirm = iota
	// ConfirmYesNo: una pregunta que se responde con s o n.
	ConfirmYesNo
	// ConfirmName: hay que escribir el nombre exacto de la base o tabla.
	ConfirmName
	// ConfirmBlocked: la acción no se permite (solo lectura).
	ConfirmBlocked
)

// ConfirmFor es la regla de confirmación según la acción y el modo.
func ConfirmFor(a Action, m Mode) Confirm {
	switch {
	case m == ModeReadOnly:
		return ConfirmBlocked
	case a == Drop && m == ModeProduction:
		return ConfirmName
	case a == Drop, m == ModeProduction:
		return ConfirmYesNo
	}
	return ConfirmNone
}

// NameMatches dice si lo que se escribió confirma el nombre: exacto, sin
// contar espacios al principio o al final.
func NameMatches(typed, name string) bool { return strings.TrimSpace(typed) == name }

// ErrReadOnly: se pidió cambiar la estructura en una conexión de solo lectura.
var ErrReadOnly = errors.New("la conexión es de solo lectura: no se cambia la estructura")

// Editor cambia la estructura de una conexión abierta.
type Editor struct {
	info driver.Info
	mode Mode
	dbs  driver.DatabaseEditor // nil si el motor no administra bases
	tbs  driver.TableEditor    // nil si el motor no administra tablas
}

// New prepara el editor. Lo que el motor no declara queda sin ofrecerse.
func New(conn driver.Conn, info driver.Info, mode Mode) *Editor {
	e := &Editor{info: info, mode: mode}
	if info.Has(driver.CapDatabaseDDL) {
		e.dbs, _ = driver.As[driver.DatabaseEditor](conn)
	}
	if info.Has(driver.CapDDL) {
		e.tbs, _ = driver.As[driver.TableEditor](conn)
	}
	return e
}

// Mode es el modo de la conexión.
func (e *Editor) Mode() Mode { return e.mode }

// Confirm es cómo se confirma la acción en esta conexión.
func (e *Editor) Confirm(a Action) Confirm { return ConfirmFor(a, e.mode) }

// Databases indica si se pueden crear, editar y eliminar bases.
func (e *Editor) Databases() bool { return e != nil && e.dbs != nil && e.mode != ModeReadOnly }

// Tables indica si se pueden crear, editar y eliminar tablas.
func (e *Editor) Tables() bool { return e != nil && e.tbs != nil && e.mode != ModeReadOnly }

// Why explica por qué no se puede cambiar la estructura ("" si se puede).
func (e *Editor) Why(tables bool) string {
	switch {
	case e == nil:
		return "no hay conexión abierta"
	case e.mode == ModeReadOnly:
		return "la conexión es de solo lectura"
	case tables && e.tbs == nil:
		return e.info.DisplayName + " todavía no edita tablas desde sqlark"
	case !tables && e.dbs == nil:
		if e.info.FileBased() {
			return e.info.DisplayName + " tiene una sola base por archivo"
		}
		return e.info.DisplayName + " todavía no administra bases desde sqlark"
	}
	return ""
}

func (e *Editor) dbEditor() (driver.DatabaseEditor, error) {
	if e.mode == ModeReadOnly {
		return nil, ErrReadOnly
	}
	if e.dbs == nil {
		return nil, driver.Unsupported(e.info.Name, driver.CapDatabaseDDL)
	}
	return e.dbs, nil
}

func (e *Editor) tableEditor() (driver.TableEditor, error) {
	if e.mode == ModeReadOnly {
		return nil, ErrReadOnly
	}
	if e.tbs == nil {
		return nil, driver.Unsupported(e.info.Name, driver.CapDDL)
	}
	return e.tbs, nil
}

// --- Bases -------------------------------------------------------------------

// DatabaseForm es lo que hace falta para mostrar el formulario de una base.
type DatabaseForm struct {
	// Old es la base como está (nil al crear).
	Old     *driver.DatabaseDef
	Choices *driver.DatabaseChoices
}

// LoadDatabase prepara el formulario: name "" para crear una base nueva.
func (e *Editor) LoadDatabase(ctx context.Context, name string) (*DatabaseForm, error) {
	de, err := e.dbEditor()
	if err != nil {
		return nil, err
	}
	f := &DatabaseForm{}
	if f.Choices, err = de.DatabaseChoices(ctx); err != nil {
		return nil, err
	}
	if name != "" {
		if f.Old, err = de.DatabaseDef(ctx, name); err != nil {
			return nil, err
		}
	}
	return f, nil
}

// PlanDatabase arma el plan: old nil crea, def nil elimina.
func (e *Editor) PlanDatabase(ctx context.Context, old, def *driver.DatabaseDef) (*driver.Plan, error) {
	de, err := e.dbEditor()
	if err != nil {
		return nil, err
	}
	return de.PlanDatabase(ctx, old, def)
}

// PlanDropDatabase arma el plan para eliminar la base name.
func (e *Editor) PlanDropDatabase(ctx context.Context, name string) (*driver.Plan, error) {
	de, err := e.dbEditor()
	if err != nil {
		return nil, err
	}
	old, err := de.DatabaseDef(ctx, name)
	if err != nil {
		return nil, err
	}
	return de.PlanDatabase(ctx, old, nil)
}

// ApplyDatabase aplica un plan de base.
func (e *Editor) ApplyDatabase(ctx context.Context, p *driver.Plan) error {
	de, err := e.dbEditor()
	if err != nil {
		return err
	}
	return de.ApplyPlan(ctx, p)
}

// --- Tablas ------------------------------------------------------------------

// TableForm es lo que hace falta para mostrar el editor de una tabla.
type TableForm struct {
	Database string
	// Old es la tabla como está (nil al crear); Def, la que se edita.
	Old     *driver.TableDef
	Def     *driver.TableDef
	Choices *driver.TableChoices
}

// LoadTable prepara el editor: table "" para crear una tabla nueva (con una
// llave primaria autoincremental para empezar).
func (e *Editor) LoadTable(ctx context.Context, database, table string) (*TableForm, error) {
	te, err := e.tableEditor()
	if err != nil {
		return nil, err
	}
	f := &TableForm{Database: database}
	if f.Choices, err = te.TableChoices(ctx, database); err != nil {
		return nil, err
	}
	if table == "" {
		f.Def = NewTable(f.Choices)
		return f, nil
	}
	if f.Old, err = te.TableDef(ctx, database, table); err != nil {
		return nil, err
	}
	f.Def = f.Old.Clone()
	return f, nil
}

// NewTable es la plantilla de una tabla nueva: una columna id entera,
// autoincremental y llave primaria.
func NewTable(ch *driver.TableChoices) *driver.TableDef {
	typ := "INTEGER"
	if ch != nil {
		for _, t := range ch.Types {
			if u := strings.ToUpper(t); u == "INT" || u == "INTEGER" {
				typ = t
				break
			}
		}
	}
	// Motor y cotejamiento quedan vacíos: los de la base, salvo que se
	// elijan otros.
	return &driver.TableDef{
		Columns:    []driver.ColumnDef{{Name: "id", Type: typ, AutoIncrement: true}},
		PrimaryKey: []string{"id"},
	}
}

// PlanTable arma el plan: old nil crea, def nil elimina.
func (e *Editor) PlanTable(ctx context.Context, database string, old, def *driver.TableDef) (*driver.Plan, error) {
	te, err := e.tableEditor()
	if err != nil {
		return nil, err
	}
	return te.PlanTable(ctx, database, old, def)
}

// PlanDropTable arma el plan para eliminar la tabla.
func (e *Editor) PlanDropTable(ctx context.Context, database, table string) (*driver.Plan, error) {
	te, err := e.tableEditor()
	if err != nil {
		return nil, err
	}
	old, err := te.TableDef(ctx, database, table)
	if err != nil {
		return nil, err
	}
	return te.PlanTable(ctx, database, old, nil)
}

// ApplyTable aplica un plan de tabla.
func (e *Editor) ApplyTable(ctx context.Context, p *driver.Plan) error {
	te, err := e.tableEditor()
	if err != nil {
		return err
	}
	return te.ApplyPlan(ctx, p)
}
