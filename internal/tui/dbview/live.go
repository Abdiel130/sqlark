// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package dbview

import (
	"context"
	"strings"
	"sync"

	"github.com/Abdiel130/sqlark/internal/data"
	"github.com/Abdiel130/sqlark/internal/driver"
)

// LiveSource es la base real: lee y escribe con el motor de datos. Recuerda
// la estructura de cada tabla que se abrió (la necesita para leer páginas y
// guardar cambios) y la olvida al recargar.
type LiveSource struct {
	db *data.DB

	mu      sync.Mutex
	schemas map[string]*driver.TableSchema
}

var (
	_ Source    = (*LiveSource)(nil)
	_ SQLSource = (*LiveSource)(nil)
	_ Selector  = (*LiveSource)(nil)
)

// NewLiveSource crea la fuente sobre una base abierta.
func NewLiveSource(db *data.DB) *LiveSource {
	return &LiveSource{db: db, schemas: map[string]*driver.TableSchema{}}
}

// SQL da la consola: ejecutar SQL libre y previsualizar escrituras.
func (s *LiveSource) SQL() SQLRunner { return s.db }

// Ident escribe un nombre como lo pide el motor.
func (s *LiveSource) Ident(name string) string { return s.db.Ident(name) }

// Literal escribe un texto como lo pide el motor.
func (s *LiveSource) Literal(v string) string { return s.db.Literal(v) }

// Tables lista las tablas y vistas. La estructura recordada se olvida: la
// lista se recarga cuando algo pudo cambiar.
func (s *LiveSource) Tables(ctx context.Context) ([]Table, error) {
	list, err := s.db.Tables(ctx)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.schemas = map[string]*driver.TableSchema{}
	s.mu.Unlock()
	out := make([]Table, len(list))
	for i, t := range list {
		out[i] = Table{Name: t.Name, View: t.Kind == driver.KindView, Rows: -1, Comment: t.Comment}
		if t.RowsKnown {
			out[i].Rows = int(t.Rows)
		}
	}
	return out, nil
}

// Describe lee la estructura de la tabla (siempre de nuevo: la vista la pide
// al abrir la tabla o al recargarla).
func (s *LiveSource) Describe(ctx context.Context, table string) (*Schema, error) {
	ds, err := s.db.Describe(ctx, table)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.schemas[table] = ds
	s.mu.Unlock()
	return convertSchema(ds), nil
}

// schema devuelve la estructura recordada o la lee.
func (s *LiveSource) schema(ctx context.Context, table string) (*driver.TableSchema, error) {
	s.mu.Lock()
	ds, ok := s.schemas[table]
	s.mu.Unlock()
	if ok {
		return ds, nil
	}
	if _, err := s.Describe(ctx, table); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.schemas[table], nil
}

// Query lee una página. Solo la primera cuenta el total: las siguientes lo
// conservan.
func (s *LiveSource) Query(ctx context.Context, q Query) (*Result, error) {
	ds, err := s.schema(ctx, q.Table)
	if err != nil {
		return nil, err
	}
	p, err := s.db.Page(ctx, ds, data.PageQuery{
		Where: q.Where, Order: q.Order, Limit: q.Limit, Offset: q.Offset, Count: q.Offset == 0,
	})
	if err != nil {
		return nil, err
	}
	return &Result{Rows: p.Rows, Total: int(p.Total), Capped: p.Capped, More: p.More, Elapsed: p.Elapsed}, nil
}

// SelectQuery es la consulta que lee la tabla entera con las columnas, el
// filtro y el orden de la rejilla (para exportar lo que se ve).
func (s *LiveSource) SelectQuery(ctx context.Context, table string, columns []string, where, order string) (string, error) {
	ds, err := s.schema(ctx, table)
	if err != nil {
		return "", err
	}
	return s.db.SelectQuery(ds, columns, where, order)
}

// Apply guarda los cambios de la tabla en una transacción.
func (s *LiveSource) Apply(ctx context.Context, table string, changes []Change) error {
	ds, err := s.schema(ctx, table)
	if err != nil {
		return err
	}
	out := make([]data.Change, len(changes))
	for i, ch := range changes {
		out[i] = data.Change{Key: ch.Key, Values: ch.Values}
		switch ch.Kind {
		case ChangeEdit:
			out[i].Kind = data.ChangeUpdate
		case ChangeInsert:
			out[i].Kind = data.ChangeInsert
		case ChangeDelete:
			out[i].Kind = data.ChangeDelete
		}
	}
	_, err = s.db.Apply(ctx, ds, out)
	return err
}

// KindOf traduce la familia de un tipo a la de la vista.
func KindOf(f driver.Family) ValueKind {
	switch f {
	case driver.FamilyNumber:
		return KindNumber
	case driver.FamilyTime:
		return KindTime
	case driver.FamilyBool:
		return KindBool
	case driver.FamilyEnum:
		return KindEnum
	case driver.FamilyJSON:
		return KindJSON
	case driver.FamilyBinary:
		return KindBinary
	}
	return KindText
}

// convertSchema pasa la estructura del contrato a la de la vista.
func convertSchema(ds *driver.TableSchema) *Schema {
	s := &Schema{
		Table: Table{Name: ds.Name, View: ds.Kind == driver.KindView, Rows: int(ds.Rows), Comment: ds.Comment},
		DDL:   ds.DDL,
	}
	refs := map[string]*Ref{}
	for _, fk := range ds.ForeignKeys {
		if len(fk.Columns) == 1 && len(fk.RefColumns) == 1 {
			refs[fk.Columns[0]] = &Ref{Table: fk.RefTable, Column: fk.RefColumns[0]}
		}
		s.Relations = append(s.Relations, Relation{
			Name: fk.Name, Table: fk.RefTable, Column: strings.Join(fk.Columns, ", "),
			RefCol: strings.Join(fk.RefColumns, ", "), OnDelete: fk.OnDelete, OnUpdate: fk.OnUpdate,
		})
	}
	for _, fk := range ds.Referenced {
		s.Relations = append(s.Relations, Relation{
			Name: fk.Name, Incoming: true, Table: fk.Table, Column: strings.Join(fk.Columns, ", "),
			RefCol: strings.Join(fk.RefColumns, ", "), OnDelete: fk.OnDelete, OnUpdate: fk.OnUpdate,
		})
	}
	s.Columns = make([]Column, len(ds.Columns))
	for i, c := range ds.Columns {
		s.Columns[i] = Column{
			Name: c.Name, Type: c.Type, Kind: KindOf(c.Family), Nullable: c.Nullable,
			Default: c.Default, HasDef: c.HasDefault, Primary: c.Primary, Unique: c.Unique,
			Auto: c.AutoIncrement, Generated: c.Generated, Ref: refs[c.Name], Enum: c.Enum, Comment: c.Comment,
		}
	}
	s.Indexes = make([]Index, len(ds.Indexes))
	for i, ix := range ds.Indexes {
		s.Indexes[i] = Index{Name: ix.Name, Columns: ix.Columns, Unique: ix.Unique, Primary: ix.Primary, Method: ix.Method}
	}
	s.Info = make([][2]string, len(ds.Properties))
	for i, p := range ds.Properties {
		s.Info[i] = [2]string{p.Name, p.Value}
	}
	return s
}
