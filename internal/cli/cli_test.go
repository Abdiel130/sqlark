// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package cli

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func run(t *testing.T, args ...string) (string, string, int) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir()) // aísla de la config real
	var out, errb bytes.Buffer
	code := Execute(context.Background(), args, strings.NewReader(""), &out, &errb)
	return out.String(), errb.String(), code
}

func TestDrivers(t *testing.T) {
	out, _, code := run(t, "drivers")
	if code != 0 {
		t.Fatalf("código %d", code)
	}
	for _, want := range []string{"MySQL / MariaDB", "SQLite", "estable"} {
		if !strings.Contains(out, want) {
			t.Errorf("falta %q en:\n%s", want, out)
		}
	}
	// Los motores planeados quedan fuera del binario hasta después de la 1.0.
	for _, no := range []string{"PostgreSQL", "SQL Server", "planeado"} {
		if strings.Contains(out, no) {
			t.Errorf("sobra %q en:\n%s", no, out)
		}
	}
}

func TestPingAndLsSQLite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.db")
	out, errOut, code := run(t, "ping", path, "--create")
	if code != 0 || !strings.Contains(out, "ok  sqlite") {
		t.Fatalf("ping: %d %q %q", code, out, errOut)
	}
	if _, _, code := run(t, "ls", path); code != 0 {
		t.Fatalf("ls falló")
	}
}

func TestPingErrors(t *testing.T) {
	_, errOut, code := run(t, "ping", "postgres://u@h/db")
	if code == 0 || !strings.Contains(errOut, "motor desconocido") {
		t.Errorf("motor fuera del binario: %d %q", code, errOut)
	}
	_, errOut, code = run(t, "ping", filepath.Join(t.TempDir(), "no.db"))
	if code == 0 || !strings.Contains(errOut, "--create") {
		t.Errorf("archivo inexistente: %d %q", code, errOut)
	}
}

func TestConnListEmpty(t *testing.T) {
	out, _, code := run(t, "conn", "list")
	if code != 0 || !strings.Contains(out, "No hay conexiones") {
		t.Errorf("%d %q", code, out)
	}
}

func TestVaultStatusYLock(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_RUNTIME_DIR", "")
	out, errOut, code := run(t, "vault", "status")
	if code != 0 || !strings.Contains(out, "no inicializada") {
		t.Fatalf("vault status = %d %q %q", code, out, errOut)
	}
	out, errOut, code = run(t, "vault", "lock")
	if code != 0 || !strings.Contains(out, "bloqueada") {
		t.Fatalf("vault lock = %d %q %q", code, out, errOut)
	}
}
