// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

//go:build integration

package mysql

import (
	"context"
	"errors"
	"os"
	"testing"

	gomysql "github.com/go-sql-driver/mysql"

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
			checkErrors(t, cfg)
			checkReadOnly(t, cfg)
		})
	}
}

// checkErrors: cada falla típica llega con su categoría.
func checkErrors(t *testing.T, cfg driver.ConnConfig) {
	ctx := context.Background()
	cases := []struct {
		name string
		edit func(*driver.ConnConfig)
		want error
	}{
		{"ContrasenaIncorrecta", func(c *driver.ConnConfig) { c.Password = "incorrecta" }, driver.ErrAuth},
		{"BaseInexistente", func(c *driver.ConnConfig) { c.Database = "sqlark_no_existe" }, driver.ErrNotFound},
		{"ParametroDesconocido", func(c *driver.ConnConfig) { c.Params = map[string]string{"no_existe_var": "1"} }, driver.ErrConfig},
		{"TLSInvalido", func(c *driver.ConnConfig) { c.Params = map[string]string{"tls": "quizas"} }, driver.ErrConfig},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := cfg.Clone()
			tc.edit(&c)
			conn, err := driver.Open(ctx, New(), c)
			if conn != nil {
				_ = conn.Close()
			}
			if !errors.Is(err, tc.want) {
				t.Fatalf("esperaba %v, fue %v", tc.want, err)
			}
		})
	}
}

// checkReadOnly: en solo lectura, todas las conexiones del pool rechazan escribir.
func checkReadOnly(t *testing.T, cfg driver.ConnConfig) {
	t.Run("SoloLectura", func(t *testing.T) {
		ctx := context.Background()
		c := cfg.Clone()
		c.ReadOnly = true
		conn, err := New().Open(ctx, c)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		db := conn.(*Conn).SQL()
		// Se toman varias conexiones del pool a la vez: todas deben venir en
		// solo lectura, no solo la primera.
		for i := range 3 {
			sc, err := db.Conn(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer sc.Close()
			_, err = sc.ExecContext(ctx, "CREATE TABLE sqlark_ro_prueba (id INT)")
			if err == nil {
				_, _ = sc.ExecContext(ctx, "DROP TABLE sqlark_ro_prueba")
				t.Fatalf("conexión %d: en solo lectura no se debe poder crear una tabla", i)
			}
			var me *gomysql.MySQLError
			if !errors.As(err, &me) || me.Number != 1792 {
				t.Fatalf("conexión %d: esperaba el error 1792 (transacción de solo lectura), fue %v", i, err)
			}
		}
	})
}
