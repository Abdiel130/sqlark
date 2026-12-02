// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

// Package drivertest es la suite de conformidad que todo motor debe pasar.
//
// Cada paquete de motor llama a Run desde sus tests:
//
//	func TestConformance(t *testing.T) {
//	    drivertest.Run(t, mydriver.New(), func(t *testing.T) driver.ConnConfig { … })
//	}
//
// Qué se valida:
//   - Siempre: que Info sea coherente y que el motor se pueda registrar.
//   - Motores StatusPlanned: que Open devuelva ErrNotImplemented.
//   - Con conexión (cfg != nil): Ping, Server, Dialect y cada capacidad
//     declarada en Info.Capabilities. Las capacidades no declaradas se saltan,
//     así un motor experimental queda validado en lo que sí promete.
package drivertest

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Abdiel130/sqlark/internal/driver"
)

// ConfigFunc devuelve la configuración para abrir una conexión de prueba.
// Puede llamar t.Skip si el servidor de pruebas no está disponible.
type ConfigFunc func(t *testing.T) driver.ConnConfig

// Run corre la suite completa contra d.
func Run(t *testing.T, d driver.Driver, cfg ConfigFunc) {
	t.Helper()
	info := d.Info()

	t.Run("Static", func(t *testing.T) { CheckStatic(t, d) })

	if info.Status == driver.StatusPlanned {
		t.Run("PlannedReturnsNotImplemented", func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			c, err := d.Open(ctx, driver.ConnConfig{Driver: info.Name})
			if c != nil {
				_ = c.Close()
			}
			if !errors.Is(err, driver.ErrNotImplemented) {
				t.Fatalf("Open de un motor planeado debe devolver ErrNotImplemented, devolvió %v", err)
			}
			if len(info.Capabilities) != 0 {
				t.Fatalf("un motor planeado no debe declarar capacidades: %v", info.Capabilities)
			}
		})
		return
	}

	if cfg == nil {
		t.Run("Live", func(t *testing.T) { t.Skip("sin configuración de conexión") })
		return
	}
	t.Run("Live", func(t *testing.T) { runLive(t, d, cfg(t)) })
}

// CheckStatic valida Info sin conectarse.
func CheckStatic(t *testing.T, d driver.Driver) {
	t.Helper()
	info := d.Info()
	if err := info.Validate(); err != nil {
		t.Fatalf("Info inválida: %v", err)
	}
	if err := driver.NewRegistry().Register(d); err != nil {
		t.Fatalf("no se puede registrar: %v", err)
	}
	if info.Status != driver.StatusPlanned && len(info.Capabilities) == 0 {
		t.Logf("aviso: %s no declara capacidades; solo se probará la conexión", info.Name)
	}
}

func runLive(t *testing.T, d driver.Driver, cfg driver.ConnConfig) {
	info := d.Info()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	conn, err := d.Open(ctx, cfg)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() {
		if err := conn.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
		if err := conn.Close(); err != nil {
			t.Errorf("Close dos veces no debe fallar: %v", err)
		}
	})

	t.Run("Ping", func(t *testing.T) {
		if err := conn.Ping(ctx); err != nil {
			t.Fatalf("Ping: %v", err)
		}
	})

	t.Run("Server", func(t *testing.T) {
		s, err := conn.Server(ctx)
		if err != nil {
			t.Fatalf("Server: %v", err)
		}
		if s.Flavor == "" || s.Version == "" {
			t.Fatalf("Server debe reportar Flavor y Version: %+v", s)
		}
	})

	t.Run("Dialect", func(t *testing.T) {
		dl := conn.Dialect()
		if dl == nil {
			t.Fatal("Dialect nil")
		}
		if dl.Name() == "" {
			t.Error("Dialect.Name vacío")
		}
		if q := dl.QuoteIdent("col"); q == "col" || q == "" {
			t.Errorf("QuoteIdent no entrecomilla: %q", q)
		}
		if dl.QuoteIdent("a") == dl.QuoteIdent("a\"`]b") {
			t.Error("QuoteIdent debe escapar comillas internas")
		}
		if dl.Placeholder(1) == "" {
			t.Error("Placeholder vacío")
		}
	})

	for _, c := range driver.KnownCapabilities() {
		t.Run("Cap/"+string(c), func(t *testing.T) {
			if !info.Has(c) {
				t.Skipf("%s no declara %q", info.Name, c)
			}
			check, ok := capChecks[c]
			if !ok {
				t.Fatalf("drivertest no sabe validar la capacidad %q: agrégala a capChecks", c)
			}
			check(t, ctx, conn, cfg)
		})
	}
}

// capChecks valida cada capacidad. Al crear una capacidad nueva en
// driver.knownCapabilities hay que agregar aquí su verificación; si falta,
// la suite falla para cualquier motor que la declare.
var capChecks = map[driver.Capability]func(t *testing.T, ctx context.Context, c driver.Conn, cfg driver.ConnConfig){
	driver.CapDatabases: func(t *testing.T, ctx context.Context, c driver.Conn, _ driver.ConnConfig) {
		l, ok := c.(driver.DatabaseLister)
		if !ok {
			t.Fatal("declara CapDatabases pero no implementa driver.DatabaseLister")
		}
		dbs, err := l.Databases(ctx)
		if err != nil {
			t.Fatalf("Databases: %v", err)
		}
		if len(dbs) == 0 {
			t.Fatal("Databases devolvió una lista vacía")
		}
	},
	driver.CapTables: func(t *testing.T, ctx context.Context, c driver.Conn, cfg driver.ConnConfig) {
		l, ok := c.(driver.TableLister)
		if !ok {
			t.Fatal("declara CapTables pero no implementa driver.TableLister")
		}
		if _, err := l.Tables(ctx, cfg.Database); err != nil {
			t.Fatalf("Tables(%q): %v", cfg.Database, err)
		}
	},
}
