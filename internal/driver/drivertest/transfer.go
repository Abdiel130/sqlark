// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package drivertest

import (
	"context"
	"testing"

	"github.com/Abdiel130/sqlark/internal/driver"
)

// checkImport: la sesión fija corre sentencias, lee filas y se cierra dos
// veces sin error.
func checkImport(t *testing.T, ctx context.Context, c driver.Conn, cfg driver.ConnConfig) { //nolint:revive // misma firma que capChecks
	o, ok := driver.As[driver.SessionOpener](c)
	if !ok {
		t.Fatal("declara CapImport pero no implementa driver.SessionOpener")
	}
	s, err := o.Session(ctx, cfg.Database)
	if err != nil {
		t.Fatalf("Session: %v", err)
	}
	if _, err := s.Exec(ctx, "SELECT 1"); err != nil {
		t.Errorf("Exec en la sesión: %v", err)
	}
	rows, err := s.Query(ctx, "SELECT 1")
	if err != nil {
		t.Fatalf("Query en la sesión: %v", err)
	}
	got, err := rows.Fetch(10)
	if err != nil || len(got) != 1 || len(got[0]) != 1 || got[0][0].S != "1" {
		t.Errorf("Query en la sesión devolvió %v, %v; quería una fila con 1", got, err)
	}
	_ = rows.Close()
	if err := s.Close(); err != nil {
		t.Errorf("Close de la sesión: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Errorf("cerrar la sesión dos veces no debe ser error: %v", err)
	}
	// La conexión sigue sirviendo después de descartar la sesión.
	if err := c.Ping(ctx); err != nil {
		t.Errorf("Ping después de cerrar la sesión: %v", err)
	}
}

// checkExport: el respaldo describe la base sin error y cada tabla con
// columnas trae cómo leerlas.
func checkExport(t *testing.T, ctx context.Context, c driver.Conn, cfg driver.ConnConfig) { //nolint:revive // misma firma que capChecks
	if _, ok := driver.As[driver.SessionOpener](c); !ok {
		t.Fatal("declara CapExport pero no implementa driver.SessionOpener")
	}
	d, ok := driver.As[driver.Dumper](c)
	if !ok {
		t.Fatal("declara CapExport pero no implementa driver.Dumper")
	}
	s, err := driver.SessionOf(ctx, c, "", cfg.Database)
	if err != nil {
		t.Fatalf("Session: %v", err)
	}
	defer func() { _ = s.Close() }()
	for _, st := range d.Snapshot() {
		if _, err := s.Exec(ctx, st); err != nil {
			t.Fatalf("Snapshot %q: %v", st, err)
		}
	}
	plan, err := d.Dump(ctx, s, cfg.Database, nil)
	if err != nil {
		t.Fatalf("Dump: %v", err)
	}
	for _, o := range plan.Objects {
		if o.Name == "" || o.Create == "" && o.Kind != driver.DumpTable {
			t.Errorf("objeto sin nombre o sin sentencia: %+v", o)
		}
		if o.Kind == driver.DumpTable && (o.Select == "") != (len(o.Columns) == 0) {
			t.Errorf("tabla %q: Select y Columns deben ir juntos", o.Name)
		}
		if o.Kind == driver.DumpTable && o.Select != "" {
			rows, err := s.Query(ctx, o.Select)
			if err != nil {
				t.Errorf("Select de %q: %v", o.Name, err)
				continue
			}
			if n := len(rows.Columns()); n != len(o.Columns) {
				t.Errorf("Select de %q da %d columnas, Columns dice %d", o.Name, n, len(o.Columns))
			}
			_ = rows.Close()
		}
	}
}
