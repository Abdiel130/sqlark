// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

//go:build integration

package mysql

import (
	"context"
	"os"
	"testing"

	"github.com/Abdiel130/sqlark/internal/driver"
	"github.com/Abdiel130/sqlark/internal/driver/drivertest"
	"github.com/Abdiel130/sqlark/internal/dsn"
)

// Pruebas contra servidores reales. Levantarlos con `make db-up` y correr
// `make test-integration`. Cada variable apunta a un servidor:
//
//	SQLARK_TEST_MYSQL_DSN=mysql://root:sqlark@127.0.0.1:13306/sqlark
//	SQLARK_TEST_MARIADB_DSN=mariadb://root:sqlark@127.0.0.1:13307/sqlark
func TestIntegration(t *testing.T) {
	servers := []struct{ env, flavor string }{
		{"SQLARK_TEST_MYSQL_DSN", "mysql"},
		{"SQLARK_TEST_MARIADB_DSN", "mariadb"},
	}
	for _, s := range servers {
		t.Run(s.flavor, func(t *testing.T) {
			raw := os.Getenv(s.env)
			if raw == "" {
				t.Skipf("%s no definida", s.env)
			}
			cfg, err := dsn.ParseURL(raw)
			if err != nil {
				t.Fatal(err)
			}
			drivertest.Run(t, New(), func(*testing.T) driver.ConnConfig { return cfg })

			ctx := context.Background()
			c, err := New().Open(ctx, cfg)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			info, err := c.Server(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if info.Flavor != s.flavor {
				t.Errorf("flavor = %q, esperaba %q (versión %s)", info.Flavor, s.flavor, info.Version)
			}
		})
	}
}
