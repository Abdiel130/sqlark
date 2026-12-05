// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package driver

import (
	"context"
	"fmt"
	"time"
)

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

// Describe llama a Describer si la conexión lo implementa.
func Describe(ctx context.Context, c Conn, driverName, database, table string) (*TableSchema, error) {
	if d, ok := c.(Describer); ok {
		return d.Describe(ctx, database, table)
	}
	return nil, Unsupported(driverName, CapSchema)
}

// QuerierOf devuelve el Querier de la conexión, o ErrUnsupported.
func QuerierOf(c Conn, driverName string) (Querier, error) {
	if q, ok := c.(Querier); ok {
		return q, nil
	}
	return nil, Unsupported(driverName, CapQuery)
}

// DefaultTimeout es el tiempo para conectar cuando ni la configuración ni el
// contexto indican otro.
const DefaultTimeout = 10 * time.Second

// AdapterError agrega a un error la versión del adaptador que lo produjo,
// para saber exactamente qué versión falló: «… [adaptador mysql 1.1.0]».
type AdapterError struct {
	Adapter string // Info.Label()
	Err     error
}

func (e *AdapterError) Error() string { return fmt.Sprintf("%v [adaptador %s]", e.Err, e.Adapter) }

// Unwrap conserva la categoría y la causa para errors.Is.
func (e *AdapterError) Unwrap() error { return e.Err }

// Open abre una conexión con d de forma uniforme para cualquier motor: pone
// el tiempo de espera por defecto, limita la espera al contexto, se asegura
// de que el error tenga categoría (ErrUnreachable si el motor no la dio) y
// le agrega la versión del adaptador.
func Open(ctx context.Context, d Driver, cfg ConnConfig) (Conn, error) {
	info := d.Info()
	cfg = cfg.Clone()
	if cfg.Driver == "" {
		cfg.Driver = info.Name
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = DefaultTimeout
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, cfg.Timeout)
		defer cancel()
	}
	c, err := d.Open(ctx, cfg)
	if err != nil {
		if c != nil {
			_ = c.Close()
		}
		if KindOf(err) == nil {
			err = Classify(err, nil, ErrUnreachable)
		}
		return nil, &AdapterError{Adapter: info.Label(), Err: err}
	}
	return c, nil
}
