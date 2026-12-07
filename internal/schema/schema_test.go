// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package schema

import (
	"context"
	"errors"
	"testing"

	"github.com/Abdiel130/sqlark/internal/driver"
	"github.com/Abdiel130/sqlark/internal/drivers/sqlite"
)

func TestConfirmacionSegunModo(t *testing.T) {
	cases := []struct {
		a    Action
		m    Mode
		want Confirm
	}{
		{Create, ModeNormal, ConfirmNone},
		{Edit, ModeNormal, ConfirmNone},
		{Drop, ModeNormal, ConfirmYesNo},
		{Create, ModeProduction, ConfirmYesNo},
		{Edit, ModeProduction, ConfirmYesNo},
		{Drop, ModeProduction, ConfirmName},
		{Create, ModeReadOnly, ConfirmBlocked},
		{Edit, ModeReadOnly, ConfirmBlocked},
		{Drop, ModeReadOnly, ConfirmBlocked},
	}
	for _, c := range cases {
		if got := ConfirmFor(c.a, c.m); got != c.want {
			t.Errorf("ConfirmFor(%d, %d) = %d, esperaba %d", c.a, c.m, got, c.want)
		}
	}
}

func TestModoDeLaConexion(t *testing.T) {
	if ModeOf(true, true) != ModeReadOnly || ModeOf(false, true) != ModeProduction || ModeOf(false, false) != ModeNormal {
		t.Fatal("solo lectura gana sobre producción y sin marcas es normal")
	}
}

func TestNombreExacto(t *testing.T) {
	if !NameMatches(" clientes ", "clientes") || NameMatches("Clientes", "clientes") || NameMatches("client", "clientes") {
		t.Fatal("el nombre debe coincidir exacto (sin contar espacios a los lados)")
	}
}

func openMemory(t *testing.T) (driver.Conn, driver.Info) {
	t.Helper()
	d := sqlite.New()
	c, err := d.Open(context.Background(), driver.ConnConfig{Path: sqlite.MemoryPath})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c, d.Info()
}

func TestSoloLecturaNoCambiaNada(t *testing.T) {
	c, info := openMemory(t)
	e := New(c, info, ModeReadOnly)
	if e.Tables() || e.Databases() || e.Why(true) == "" {
		t.Fatal("en solo lectura no se ofrece nada")
	}
	ctx := context.Background()
	if _, err := e.LoadTable(ctx, "", ""); !errors.Is(err, ErrReadOnly) {
		t.Errorf("LoadTable = %v", err)
	}
	if _, err := e.PlanTable(ctx, "", nil, NewTable(nil)); !errors.Is(err, ErrReadOnly) {
		t.Errorf("PlanTable = %v", err)
	}
	if err := e.ApplyTable(ctx, &driver.Plan{Statements: []string{"CREATE TABLE x (id INTEGER)"}}); !errors.Is(err, ErrReadOnly) {
		t.Errorf("ApplyTable = %v", err)
	}
}

func TestSQLiteSoloTablas(t *testing.T) {
	c, info := openMemory(t)
	e := New(c, info, ModeNormal)
	if !e.Tables() || e.Databases() {
		t.Fatal("SQLite edita tablas pero no administra bases")
	}
	if why := e.Why(false); why == "" {
		t.Error("debe explicar por qué no administra bases")
	}
	if _, err := e.LoadDatabase(context.Background(), ""); !errors.Is(err, driver.ErrUnsupported) {
		t.Errorf("LoadDatabase = %v", err)
	}
}

func TestCrearEditarEliminarTabla(t *testing.T) {
	c, info := openMemory(t)
	e := New(c, info, ModeProduction)
	ctx := context.Background()
	f, err := e.LoadTable(ctx, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if f.Old != nil || len(f.Def.Columns) != 1 || f.Def.PrimaryKey[0] != "id" {
		t.Fatalf("plantilla = %+v", f.Def)
	}
	f.Def.Name = "clientes"
	f.Def.Columns = append(f.Def.Columns, driver.ColumnDef{Name: "nombre", Type: "TEXT"})
	p, err := e.PlanTable(ctx, "", nil, f.Def)
	if err != nil || p.Empty() {
		t.Fatalf("plan: %v", err)
	}
	if err := e.ApplyTable(ctx, p); err != nil {
		t.Fatal(err)
	}
	f, err = e.LoadTable(ctx, "", "clientes")
	if err != nil || f.Old == nil || len(f.Def.Columns) != 2 {
		t.Fatalf("LoadTable = %+v, %v", f, err)
	}
	f.Def.Columns[1].Nullable = true
	if p, err = e.PlanTable(ctx, "", f.Old, f.Def); err != nil || p.Empty() {
		t.Fatalf("plan de edición: %v", err)
	}
	if err := e.ApplyTable(ctx, p); err != nil {
		t.Fatal(err)
	}
	if p, err = e.PlanDropTable(ctx, "", "clientes"); err != nil || len(p.Notes) == 0 {
		t.Fatalf("plan de eliminar: %+v, %v", p, err)
	}
	if err := e.ApplyTable(ctx, p); err != nil {
		t.Fatal(err)
	}
	if _, err := e.LoadTable(ctx, "", "clientes"); !errors.Is(err, driver.ErrNoTable) {
		t.Errorf("después de eliminarla: %v", err)
	}
}
