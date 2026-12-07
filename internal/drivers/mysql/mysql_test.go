// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package mysql

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Abdiel130/sqlark/internal/driver"
	"github.com/Abdiel130/sqlark/internal/driver/drivertest"
)

func TestStatic(t *testing.T) {
	drivertest.CheckStatic(t, New())
}

func TestBuildConfig(t *testing.T) {
	mc, err := buildConfig(driver.ConnConfig{
		Host: "db.local", User: "u", Password: "p", Database: "app",
		Params: map[string]string{"tls": "skip-verify", "charset": "utf8mb4"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if mc.Addr != "db.local:3306" || mc.Net != "tcp" {
		t.Errorf("addr = %s %s", mc.Net, mc.Addr)
	}
	if mc.TLSConfig != "skip-verify" || mc.Params["charset"] != "utf8mb4" {
		t.Errorf("params no se pasaron: %+v", mc)
	}
	if mc.Timeout != driver.DefaultTimeout || mc.ParseTime || !mc.ClientFoundRows || !mc.InterpolateParams {
		t.Errorf("defaults incorrectos: %+v", mc)
	}

	mc, _ = buildConfig(driver.ConnConfig{Host: "::1", Port: 3307})
	if mc.Addr != "[::1]:3307" {
		t.Errorf("IPv6 addr = %s", mc.Addr)
	}
	mc, _ = buildConfig(driver.ConnConfig{Host: "/run/mysqld/mysqld.sock"})
	if mc.Net != "unix" {
		t.Errorf("socket net = %s", mc.Net)
	}
}

func TestFlavorOf(t *testing.T) {
	cases := map[string]string{
		"8.4.3":                     "mysql",
		"10.11.6-MariaDB-0+deb12u1": "mariadb",
		"11.4.2-MariaDB-ubu2404":    "mariadb",
		"5.7.44-log":                "mysql",
	}
	for v, want := range cases {
		if got := FlavorOf(v); got != want {
			t.Errorf("FlavorOf(%q) = %q, esperaba %q", v, got, want)
		}
	}
}

func TestUnreachable(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	// Puerto 1 en localhost: conexión rechazada de inmediato.
	_, err := New().Open(ctx, driver.ConnConfig{Host: "127.0.0.1", Port: 1, Timeout: time.Second})
	if !errors.Is(err, driver.ErrUnreachable) {
		t.Fatalf("esperaba ErrUnreachable, fue %v", err)
	}
}

func TestDialect(t *testing.T) {
	if got := (Dialect{}).QuoteIdent("a`b"); got != "`a``b`" {
		t.Errorf("QuoteIdent = %s", got)
	}
}
