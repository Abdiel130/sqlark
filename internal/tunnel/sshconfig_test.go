// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package tunnel

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestLookupHost_ReglasDelArchivoSSH(t *testing.T) {
	file := filepath.Join(t.TempDir(), "config")
	conf := `User global
Host prod prod-*
  HostName=db.ejemplo.com
  Port 2222
  IdentityFile "~/.ssh/prod"

Host prod
  # el primer valor gana
  Port 2200
  IdentityFile ~/.ssh/extra

Match host prod
  User nunca

Host *.interno !secreto.interno
  User interno

Host *
  User ultimo
  Port 22
`
	if err := os.WriteFile(file, []byte(conf), 0o600); err != nil {
		t.Fatal(err)
	}
	e := lookupHost(file, "prod")
	if e.HostName != "db.ejemplo.com" || e.Port != 2222 || e.User != "global" {
		t.Fatalf("prod: %+v", e)
	}
	if !slices.Equal(e.IdentityFiles, []string{"~/.ssh/prod", "~/.ssh/extra"}) {
		t.Fatalf("las llaves se acumulan: %v", e.IdentityFiles)
	}
	if e := lookupHost(file, "PROD-2"); e.HostName != "db.ejemplo.com" {
		t.Fatalf("comodín sin distinguir mayúsculas: %+v", e)
	}
	if e := lookupHost(file, "app.interno"); e.User != "global" {
		// «User global» va antes de todo Host y gana.
		t.Fatalf("app.interno: %+v", e)
	}
	if e := lookupHost(file, "otro"); e.HostName != "" || e.Port != 22 {
		t.Fatalf("otro: %+v", e)
	}
	if e := lookupHost(filepath.Join(t.TempDir(), "no"), "prod"); e.HostName != "" || len(e.IdentityFiles) != 0 {
		t.Fatal("sin archivo no hay datos")
	}
}

func TestHostMatches(t *testing.T) {
	cases := []struct {
		pats  []string
		alias string
		want  bool
	}{
		{[]string{"*"}, "x", true},
		{[]string{"db?"}, "db1", true},
		{[]string{"db?"}, "db10", false},
		{[]string{"*.interno", "!secreto.interno"}, "secreto.interno", false},
		{[]string{"!secreto.interno", "*.interno"}, "app.interno", true},
		{[]string{"!x"}, "y", false},
	}
	for _, c := range cases {
		if got := hostMatches(c.pats, c.alias); got != c.want {
			t.Errorf("hostMatches(%v, %q) = %v", c.pats, c.alias, got)
		}
	}
}

func TestExpandPath(t *testing.T) {
	t.Setenv("USER", "ana")
	got := expandPath("~/.ssh/%h_%r_%u_%d_100%%", "/home/ana", "db", "deploy")
	if got != "/home/ana/.ssh/db_deploy_ana_/home/ana_100%" {
		t.Fatalf("expandPath = %q", got)
	}
	if expandPath("/abs/%x", "/h", "", "") != "/abs/%x" {
		t.Fatal("un comodín desconocido se deja igual")
	}
}
