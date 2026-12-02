// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

// Package mssql anuncia el motor SQL Server, aún no implementado.
//
// Está registrado como driver.StatusPlanned: la app lo lista y reconoce sus
// URLs, pero al conectar responde con driver.ErrNotImplemented. Para
// implementarlo, ver docs/agregar-un-driver.md.
package mssql

import "github.com/Abdiel130/sqlark/internal/driver"

func init() { driver.Register(New()) }

// New devuelve el motor planeado.
func New() driver.Driver {
	return driver.Planned(driver.Info{
		Name:        "mssql",
		Version:     EngineVersion(),
		DisplayName: "SQL Server",
		Aliases:     []string{"sqlserver"},
		Schemes:     []string{"sqlserver", "mssql"},
		DefaultPort: 1433,
	})
}
