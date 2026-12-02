// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package driver

import "context"

// Planned crea un motor en estado StatusPlanned: aparece en la lista de
// motores y reconoce sus esquemas, pero Open devuelve ErrNotImplemented.
// Sirve para anunciar un motor antes de implementarlo.
func Planned(info Info) Driver {
	info.Status = StatusPlanned
	info.Capabilities = nil
	return plannedDriver{info: info}
}

type plannedDriver struct{ info Info }

func (p plannedDriver) Info() Info { return p.info }

func (p plannedDriver) Open(context.Context, ConnConfig) (Conn, error) {
	return nil, &ConnError{Kind: ErrNotImplemented, Cause: errPlanned{}}
}

type errPlanned struct{}

func (errPlanned) Error() string { return "llegará en una fase futura" }

// ListDatabases llama a DatabaseLister si la conexión lo implementa.
func ListDatabases(ctx context.Context, c Conn, driverName string) ([]string, error) {
	if l, ok := c.(DatabaseLister); ok {
		return l.Databases(ctx)
	}
	return nil, Unsupported(driverName, CapDatabases)
}

// ListTables llama a TableLister si la conexión lo implementa.
func ListTables(ctx context.Context, c Conn, driverName, database string) ([]TableInfo, error) {
	if l, ok := c.(TableLister); ok {
		return l.Tables(ctx, database)
	}
	return nil, Unsupported(driverName, CapTables)
}
