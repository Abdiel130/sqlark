// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package all

import (
	"testing"

	"github.com/Abdiel130/sqlark/internal/driver"
	"github.com/Abdiel130/sqlark/internal/driver/drivertest"
)

// TestAllRegistered valida en conjunto todos los motores del binario:
// que su Info sea coherente y que no choquen nombres, esquemas o extensiones.
func TestAllRegistered(t *testing.T) {
	all := driver.All()
	if len(all) == 0 {
		t.Fatal("no hay motores registrados")
	}
	r := driver.NewRegistry()
	for _, d := range all {
		t.Run(d.Info().Name, func(t *testing.T) { drivertest.CheckStatic(t, d) })
		if err := r.Register(d); err != nil {
			t.Errorf("conflicto entre motores: %v", err)
		}
	}
	for _, name := range []string{"mysql", "mariadb", "sqlite"} {
		d, err := driver.Lookup(name)
		if err != nil {
			t.Fatalf("falta el motor %q: %v", name, err)
		}
		if d.Info().Status != driver.StatusStable {
			t.Errorf("%q debería ser estable en el MVP", name)
		}
	}
}
