// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package drivertest

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Abdiel130/sqlark/internal/driver"
)

// Verificación de las capacidades de estructura: se crean, editan y eliminan
// tablas y bases propias, solo a través del contrato (definición → plan →
// aplicar).

const (
	ddlTable    = "sqlark_conformidad_ddl"
	ddlRenamed  = "sqlark_conformidad_ddl2"
	ddlRefTable = "sqlark_conformidad_ddl_ref"
	ddlDatabase = "sqlark_conformidad_base"
)

// dropTable elimina la tabla si existe, con el plan del propio motor.
func dropTable(ctx context.Context, te driver.TableEditor, db, name string) {
	old, err := te.TableDef(ctx, db, name)
	if err != nil {
		return
	}
	if p, err := te.PlanTable(ctx, db, old, nil); err == nil {
		_ = te.ApplyPlan(ctx, p)
	}
}

func checkDDL(t *testing.T, ctx context.Context, c driver.Conn, cfg driver.ConnConfig) { //nolint:revive // misma firma que capChecks
	te, ok := c.(driver.TableEditor)
	if !ok {
		t.Fatal("declara CapDDL pero no implementa driver.TableEditor")
	}
	db := dbOf(cfg)
	cleanup := func() {
		bg := context.Background()
		for _, n := range []string{ddlTable, ddlRenamed, ddlRefTable} {
			dropTable(bg, te, db, n)
		}
	}
	cleanup()
	t.Cleanup(cleanup)

	if _, err := te.TableDef(ctx, db, "sqlark_no_existe_tabla"); !errors.Is(err, driver.ErrNoTable) {
		t.Errorf("TableDef de una tabla que no existe debe devolver ErrNoTable, devolvió %v", err)
	}
	ch, err := te.TableChoices(ctx, db)
	if err != nil {
		t.Fatalf("TableChoices: %v", err)
	}
	if len(ch.Types) == 0 || len(ch.Actions) == 0 {
		t.Errorf("TableChoices debe sugerir tipos y reglas de relación: %+v", ch)
	}

	apply := func(t *testing.T, old, def *driver.TableDef) *driver.Plan {
		t.Helper()
		p, err := te.PlanTable(ctx, db, old, def)
		if err != nil {
			t.Fatalf("PlanTable: %v", err)
		}
		if p.Empty() {
			t.Fatal("el plan no debe ir vacío")
		}
		if err := te.ApplyPlan(ctx, p); err != nil {
			t.Fatalf("ApplyPlan: %v\n%s", err, p.SQL())
		}
		return p
	}
	read := func(t *testing.T, name string) *driver.TableDef {
		t.Helper()
		def, err := te.TableDef(ctx, db, name)
		if err != nil {
			t.Fatalf("TableDef(%s): %v", name, err)
		}
		return def
	}

	ref := &driver.TableDef{Name: ddlRefTable, PrimaryKey: []string{"id"},
		Columns: []driver.ColumnDef{{Name: "id", Type: "INTEGER"}}}
	def := &driver.TableDef{
		Name: ddlTable, PrimaryKey: []string{"id"},
		Columns: []driver.ColumnDef{
			{Name: "id", Type: "INTEGER", AutoIncrement: true},
			{Name: "nombre", Type: "VARCHAR(40)", Default: "'sin nombre'"},
			{Name: "ref_id", Type: "INTEGER", Nullable: true},
		},
		Indexes: []driver.IndexDef{{Name: "ix_conformidad_nombre", Columns: []driver.IndexPart{{Column: "nombre"}}}},
		ForeignKeys: []driver.ForeignKeyDef{{Columns: []string{"ref_id"}, RefTable: ddlRefTable,
			RefColumns: []string{"id"}, OnDelete: "SET NULL"}},
	}

	t.Run("Invalida", func(t *testing.T) {
		bad := def.Clone()
		bad.Columns = append(bad.Columns, driver.ColumnDef{Name: "NOMBRE", Type: "INTEGER"})
		if _, err := te.PlanTable(ctx, db, nil, bad); !errors.Is(err, driver.ErrInvalidDef) {
			t.Errorf("una columna repetida debe devolver ErrInvalidDef, devolvió %v", err)
		}
	})

	t.Run("Crear", func(t *testing.T) {
		apply(t, nil, ref)
		apply(t, nil, def)
		got := read(t, ddlTable)
		if len(got.Columns) != 3 || got.Columns[1].Name != "nombre" || got.Columns[1].Nullable || !got.Columns[2].Nullable {
			t.Fatalf("columnas = %+v", got.Columns)
		}
		if got.Columns[1].Default == "" {
			t.Errorf("nombre perdió su valor por omisión: %+v", got.Columns[1])
		}
		if len(got.PrimaryKey) != 1 || got.PrimaryKey[0] != "id" {
			t.Errorf("llave primaria = %v", got.PrimaryKey)
		}
		if !hasIndex(got, "ix_conformidad_nombre") {
			t.Errorf("falta el índice: %+v", got.Indexes)
		}
		if len(got.ForeignKeys) != 1 || got.ForeignKeys[0].RefTable != ddlRefTable ||
			!strings.EqualFold(got.ForeignKeys[0].OnDelete, "SET NULL") {
			t.Errorf("relaciones = %+v", got.ForeignKeys)
		}
		if p, err := te.PlanTable(ctx, db, got, got.Clone()); err != nil || !p.Empty() {
			t.Errorf("la misma definición debe dar un plan vacío: %v\n%s", err, p.SQL())
		}
	})

	q, hasQuery := c.(driver.Querier)
	quote := c.Dialect().QuoteIdent
	if hasQuery {
		if _, err := q.Exec(ctx, driver.Statement{Database: db,
			SQL: "INSERT INTO " + quote(ddlTable) + " (nombre) VALUES ('conservada')"}); err != nil {
			t.Fatalf("INSERT: %v", err)
		}
	}

	t.Run("Editar", func(t *testing.T) {
		old := read(t, ddlTable)
		def := old.Clone()
		def.Name = ddlRenamed
		// Renombrar y ensanchar una columna, agregar otra en medio y cambiar
		// los índices: obliga a los motores limitados a reconstruir.
		def.Columns[1].Name, def.Columns[1].Type = "titulo", "VARCHAR(80)"
		nota := driver.ColumnDef{Name: "nota", Type: "VARCHAR(20)", Nullable: true}
		def.Columns = append(def.Columns[:1], append([]driver.ColumnDef{nota}, def.Columns[1:]...)...)
		// Se quita el índice de nombre (el que el motor haya creado para la
		// relación se queda) y se agrega uno único.
		var kept []driver.IndexDef
		for _, ix := range def.Indexes {
			if ix.Name != "ix_conformidad_nombre" {
				kept = append(kept, ix)
			}
		}
		kept = append(kept, driver.IndexDef{Name: "ux_conformidad_titulo", Unique: true,
			Columns: []driver.IndexPart{{Column: "titulo"}}})
		def.Indexes = kept
		apply(t, old, def)
		got := read(t, ddlRenamed)
		var names []string
		for _, c := range got.Columns {
			names = append(names, c.Name)
		}
		if strings.Join(names, ",") != "id,nota,titulo,ref_id" {
			t.Errorf("columnas = %v", names)
		}
		if !strings.Contains(strings.ToLower(got.Columns[2].Type), "80") {
			t.Errorf("titulo debió ensancharse: %+v", got.Columns[2])
		}
		if hasIndex(got, "ix_conformidad_nombre") || !hasIndex(got, "ux_conformidad_titulo") {
			t.Errorf("índices = %+v", got.Indexes)
		}
		if len(got.ForeignKeys) != 1 {
			t.Errorf("la relación debe seguir: %+v", got.ForeignKeys)
		}
		if _, err := te.TableDef(ctx, db, ddlTable); !errors.Is(err, driver.ErrNoTable) {
			t.Errorf("el nombre anterior ya no debe existir: %v", err)
		}
		if hasQuery {
			rows, err := q.Query(ctx, driver.Statement{Database: db, SQL: "SELECT titulo FROM " + quote(ddlRenamed)})
			if err != nil {
				t.Fatal(err)
			}
			defer rows.Close()
			r, err := rows.Fetch(5)
			if err != nil || len(r) != 1 || r[0][0].S != "conservada" {
				t.Errorf("las filas deben conservarse: %+v, %v", r, err)
			}
		}
	})

	t.Run("Eliminar", func(t *testing.T) {
		old := read(t, ddlRenamed)
		apply(t, old, nil)
		if _, err := te.TableDef(ctx, db, ddlRenamed); !errors.Is(err, driver.ErrNoTable) {
			t.Errorf("después de eliminarla, TableDef debe devolver ErrNoTable: %v", err)
		}
	})
}

func hasIndex(def *driver.TableDef, name string) bool {
	for _, ix := range def.Indexes {
		if ix.Name == name {
			return true
		}
	}
	return false
}

func checkDatabaseDDL(t *testing.T, ctx context.Context, c driver.Conn, _ driver.ConnConfig) { //nolint:revive // misma firma que capChecks
	de, ok := c.(driver.DatabaseEditor)
	if !ok {
		t.Fatal("declara CapDatabaseDDL pero no implementa driver.DatabaseEditor")
	}
	drop := func() {
		bg := context.Background()
		if old, err := de.DatabaseDef(bg, ddlDatabase); err == nil {
			if p, err := de.PlanDatabase(bg, old, nil); err == nil {
				_ = de.ApplyPlan(bg, p)
			}
		}
	}
	drop()
	t.Cleanup(drop)

	if _, err := de.DatabaseDef(ctx, missingDatabase); !errors.Is(err, driver.ErrNotFound) {
		t.Errorf("DatabaseDef de una base que no existe debe devolver ErrNotFound, devolvió %v", err)
	}
	ch, err := de.DatabaseChoices(ctx)
	if err != nil {
		t.Fatalf("DatabaseChoices: %v", err)
	}
	if len(ch.Collations) == 0 || ch.DefaultCollation == "" {
		t.Fatalf("DatabaseChoices debe ofrecer cotejamientos: %+v", ch)
	}
	if _, err := de.PlanDatabase(ctx, nil, &driver.DatabaseDef{Name: " "}); !errors.Is(err, driver.ErrInvalidDef) {
		t.Errorf("un nombre inválido debe devolver ErrInvalidDef, devolvió %v", err)
	}
	p, err := de.PlanDatabase(ctx, nil, &driver.DatabaseDef{Name: ddlDatabase})
	if err != nil || p.Empty() {
		t.Fatalf("PlanDatabase (crear): %v", err)
	}
	if err := de.ApplyPlan(ctx, p); err != nil {
		t.Fatalf("crear la base: %v", err)
	}
	old, err := de.DatabaseDef(ctx, ddlDatabase)
	if err != nil || old.Name != ddlDatabase || old.Collation == "" {
		t.Fatalf("DatabaseDef = %+v, %v", old, err)
	}
	if p, err := de.PlanDatabase(ctx, old, &driver.DatabaseDef{Name: old.Name, Collation: old.Collation}); err != nil || !p.Empty() {
		t.Errorf("sin cambios el plan debe ir vacío: %v", err)
	}
	other := ""
	for _, co := range ch.Collations {
		if co.Name != old.Collation {
			other = co.Name
			break
		}
	}
	if other != "" {
		p, err := de.PlanDatabase(ctx, old, &driver.DatabaseDef{Name: old.Name, Collation: other})
		if err != nil || p.Empty() {
			t.Fatalf("PlanDatabase (editar): %v", err)
		}
		if err := de.ApplyPlan(ctx, p); err != nil {
			t.Fatalf("editar la base: %v", err)
		}
		if got, err := de.DatabaseDef(ctx, ddlDatabase); err != nil || !strings.EqualFold(got.Collation, other) {
			t.Errorf("cotejamiento = %+v, %v; esperaba %s", got, err, other)
		}
	}
	old, _ = de.DatabaseDef(ctx, ddlDatabase)
	p, err = de.PlanDatabase(ctx, old, nil)
	if err != nil || p.Empty() {
		t.Fatalf("PlanDatabase (eliminar): %v", err)
	}
	if err := de.ApplyPlan(ctx, p); err != nil {
		t.Fatalf("eliminar la base: %v", err)
	}
	if _, err := de.DatabaseDef(ctx, ddlDatabase); !errors.Is(err, driver.ErrNotFound) {
		t.Errorf("después de eliminarla, DatabaseDef debe devolver ErrNotFound: %v", err)
	}
}
