// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package dsn_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/Abdiel130/sqlark/internal/driver"
	_ "github.com/Abdiel130/sqlark/internal/drivers/all"
	"github.com/Abdiel130/sqlark/internal/dsn"
)

func TestParse(t *testing.T) {
	cases := []struct {
		in   string
		want driver.ConnConfig
	}{
		{"mysql://root@127.0.0.1:13306/app?tls=true", driver.ConnConfig{
			Driver: "mysql", Host: "127.0.0.1", Port: 13306, User: "root", Database: "app",
			Params: map[string]string{"tls": "true"},
		}},
		{"mariadb://u:p%40ss@db.local/", driver.ConnConfig{
			Driver: "mysql", Host: "db.local", Port: 3306, User: "u", Password: "p@ss",
		}},
		{"sqlite:/tmp/a.db", driver.ConnConfig{Driver: "sqlite", Path: "/tmp/a.db"}},
		{"sqlite:///tmp/a.db", driver.ConnConfig{Driver: "sqlite", Path: "/tmp/a.db"}},
		{"sqlite:rel.db", driver.ConnConfig{Driver: "sqlite", Path: "rel.db"}},
		{"sqlite://./rel.db", driver.ConnConfig{Driver: "sqlite", Path: "./rel.db"}},
		{"sqlite::memory:", driver.ConnConfig{Driver: "sqlite", Path: ":memory:"}},
		{"./datos.sqlite", driver.ConnConfig{Driver: "sqlite", Path: "./datos.sqlite"}},
		{"/var/lib/app/x.DB", driver.ConnConfig{Driver: "sqlite", Path: "/var/lib/app/x.DB"}},
	}
	for _, c := range cases {
		got, err := dsn.Parse(c.in)
		if err != nil {
			t.Errorf("Parse(%q): %v", c.in, err)
			continue
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("Parse(%q)\n got  %+v\n want %+v", c.in, got, c.want)
		}
	}
}

func TestParseErrors(t *testing.T) {
	if _, err := dsn.Parse("oracle://x"); !errors.Is(err, driver.ErrUnknownDriver) {
		t.Errorf("esquema desconocido: %v", err)
	}
	// PostgreSQL queda fuera del binario de la 1.0.
	if _, err := dsn.Parse("postgres://u@h/db"); !errors.Is(err, driver.ErrUnknownDriver) {
		t.Errorf("motor fuera del binario: %v", err)
	}
	if _, err := dsn.Parse("cosa-rara"); !errors.Is(err, dsn.ErrUnrecognized) {
		t.Errorf("texto sin forma: %v", err)
	}
	if _, err := dsn.Parse("mysql://h:99999/x"); err == nil {
		t.Error("puerto fuera de rango debe fallar")
	}
}

func TestPasswordHelpers(t *testing.T) {
	if !dsn.HasPassword("mysql://u:p@h/") || dsn.HasPassword("mysql://u@h/") {
		t.Error("HasPassword")
	}
	if got := dsn.Redact("mysql://u:secreto@h/db"); got != "mysql://u:xxxxx@h/db" {
		t.Errorf("Redact = %s", got)
	}
}
