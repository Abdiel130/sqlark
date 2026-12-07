// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package driver_test

import (
	"context"
	"errors"
	"testing"

	"github.com/Abdiel130/sqlark/internal/driver"
)

// baseConn es una conexión mínima que sabe listar bases.
type baseConn struct{}

func (baseConn) Ping(context.Context) error                        { return nil }
func (baseConn) Server(context.Context) (driver.ServerInfo, error) { return driver.ServerInfo{}, nil }
func (baseConn) Dialect() driver.Dialect                           { return nil }
func (baseConn) Close() error                                      { return nil }
func (baseConn) Databases(context.Context) ([]string, error)       { return []string{"ventas"}, nil }

// wrapped envuelve otra conexión, como la de un túnel SSH.
type wrapped struct{ driver.Conn }

func (w wrapped) Unwrap() driver.Conn { return w.Conn }

func TestAs_BuscaLaCapacidadEnLaConexionEnvuelta(t *testing.T) {
	c := wrapped{wrapped{baseConn{}}}
	if _, ok := driver.As[driver.DatabaseLister](c); !ok {
		t.Fatal("debe encontrar DatabaseLister dentro de dos envolturas")
	}
	dbs, err := driver.ListDatabases(context.Background(), c, "x")
	if err != nil || len(dbs) != 1 {
		t.Fatalf("ListDatabases = %v, %v", dbs, err)
	}
	if _, ok := driver.As[driver.Querier](c); ok {
		t.Fatal("no debe inventar capacidades que no hay")
	}
	if _, err := driver.QuerierOf(c, "x"); !errors.Is(err, driver.ErrUnsupported) {
		t.Fatalf("QuerierOf = %v", err)
	}
	if _, ok := driver.As[driver.DatabaseLister](nil); ok {
		t.Fatal("nil no tiene capacidades")
	}
}
