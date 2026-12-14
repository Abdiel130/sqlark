// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, name, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestImportarCSVEnLaCLI(t *testing.T) {
	db := filepath.Join(t.TempDir(), "x.db")
	if _, e, code := run(t, "ping", db, "--create"); code != 0 {
		t.Fatal(e)
	}
	sql := writeFile(t, "a.sql", "CREATE TABLE p (id INTEGER PRIMARY KEY, nombre TEXT NOT NULL, nota TEXT); INSERT INTO p VALUES (1, 'viejo', 'x');")
	if _, e, code := run(t, "import", db, sql, "--yes"); code != 0 {
		t.Fatal(e)
	}
	csv := writeFile(t, "d.csv", "Clave;Descripción\n1;nuevo\n2;otro\n")

	if _, e, code := run(t, "import", db, csv, "--yes"); code == 0 || !strings.Contains(e, "--table") {
		t.Errorf("sin --table: %d %q", code, e)
	}
	if _, e, code := run(t, "import", db, csv, "--table", "p", "--yes"); code == 0 || !strings.Contains(e, "--map") {
		t.Errorf("sin campos que coincidan: %d %q", code, e)
	}
	if _, e, code := run(t, "import", db, csv, "--table", "p", "--map", "id=1", "--map", "nombre=descripción"); code == 0 || !strings.Contains(e, "--yes") {
		t.Errorf("sin confirmar: %d %q", code, e)
	}
	out, e, code := run(t, "import", db, csv, "--table", "p", "--map", "id=1", "--map", "nombre=descripción", "--upsert", "--yes")
	if code != 0 || !strings.Contains(out, "1 filas nuevas, 1 actualizadas de 2 leídas") {
		t.Fatalf("upsert: %d %q %q", code, out, e)
	}
	out, _, _ = run(t, "export", db, "--query", "SELECT id, nombre, nota FROM p ORDER BY id", "--format", "csv")
	if out != "id,nombre,nota\n1,nuevo,x\n2,otro,\n" {
		t.Errorf("tabla:\n%s", out)
	}
	if _, e, code := run(t, "import", db, sql, "--table", "p", "--yes"); code == 0 || !strings.Contains(e, "para un .csv") {
		t.Errorf("--table con .sql: %d %q", code, e)
	}
	if _, e, code := run(t, "import", db, csv, "--table", "p", "--delimiter", "ab", "--yes"); code == 0 || !strings.Contains(e, "separador") {
		t.Errorf("separador: %d %q", code, e)
	}
}
