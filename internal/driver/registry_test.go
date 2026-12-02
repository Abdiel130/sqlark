// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package driver_test

import (
	"context"
	"errors"
	"testing"

	"github.com/Abdiel130/sqlark/internal/driver"
)

func planned(name string, schemes ...string) driver.Driver {
	return driver.Planned(driver.Info{Name: name, Version: "0.0.0", DisplayName: name, Schemes: schemes})
}

func TestRegistryLookup(t *testing.T) {
	r := driver.NewRegistry()
	d := driver.Planned(driver.Info{
		Name: "foo", Version: "1.2.3", DisplayName: "Foo", Aliases: []string{"bar"},
		Schemes: []string{"foo"}, FileExtensions: []string{".foo"},
	})
	if err := r.Register(d); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"foo", "FOO", "bar"} {
		if _, err := r.Lookup(n); err != nil {
			t.Errorf("Lookup(%q): %v", n, err)
		}
	}
	if _, err := r.ByScheme("foo"); err != nil {
		t.Error(err)
	}
	if _, err := r.ByPath("/tmp/x.FOO"); err != nil {
		t.Error(err)
	}
	if _, err := r.Lookup("nada"); !errors.Is(err, driver.ErrUnknownDriver) {
		t.Errorf("esperaba ErrUnknownDriver, fue %v", err)
	}
	if _, err := r.ByPath("sin-extension"); !errors.Is(err, driver.ErrUnknownDriver) {
		t.Errorf("esperaba ErrUnknownDriver, fue %v", err)
	}
}

func TestRegistryConflicts(t *testing.T) {
	r := driver.NewRegistry()
	if err := r.Register(planned("a", "x")); err != nil {
		t.Fatal(err)
	}
	if err := r.Register(planned("a", "y")); err == nil {
		t.Error("nombre duplicado debe fallar")
	}
	if err := r.Register(planned("b", "x")); err == nil {
		t.Error("esquema duplicado debe fallar")
	}
}

func TestInfoValidate(t *testing.T) {
	bad := []driver.Info{
		{Name: "", Version: "1.0.0", DisplayName: "x", Schemes: []string{"x"}},
		{Name: "Upper", Version: "1.0.0", DisplayName: "x", Schemes: []string{"x"}},
		{Name: "x", Version: "1.0.0", DisplayName: "", Schemes: []string{"x"}},
		{Name: "x", Version: "1.0.0", DisplayName: "x"},
		{Name: "x", Version: "1.0.0", DisplayName: "x", FileExtensions: []string{"db"}},
		{Name: "x", Version: "1.0.0", DisplayName: "x", Schemes: []string{"x"}, Capabilities: []driver.Capability{"magia"}},
		{Name: "x", Version: "1.0.0", DisplayName: "x", Schemes: []string{"x"}, Capabilities: []driver.Capability{driver.CapTables, driver.CapTables}},
		{Name: "x", Version: "1.0", DisplayName: "x", Schemes: []string{"x"}},
		{Name: "x", DisplayName: "x", Schemes: []string{"x"}},
	}
	for i, info := range bad {
		if err := info.Validate(); err == nil {
			t.Errorf("caso %d debía ser inválido: %+v", i, info)
		}
	}
}

func TestPlannedOpen(t *testing.T) {
	_, err := planned("p", "p").Open(context.Background(), driver.ConnConfig{})
	if !errors.Is(err, driver.ErrNotImplemented) {
		t.Fatalf("esperaba ErrNotImplemented, fue %v", err)
	}
}

func TestAllOrder(t *testing.T) {
	r := driver.NewRegistry()
	_ = r.Register(planned("zz", "zz"))
	_ = r.Register(planned("aa", "aa"))
	all := r.All()
	if len(all) != 2 || all[0].Info().Name != "aa" {
		t.Fatalf("orden inesperado")
	}
}
