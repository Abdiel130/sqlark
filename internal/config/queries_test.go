// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Abdiel130/sqlark/internal/config"
)

func TestHistorialJuntaRepetidas(t *testing.T) {
	path := filepath.Join(t.TempDir(), "estado", "queries.jsonl")
	l := config.NewFileQueryLog(path, 100)
	t0 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	add := func(db, sql string, minute int, rows int64, errText string) {
		t.Helper()
		if err := l.Add(config.QueryEntry{Conn: "local", DB: db, SQL: sql, At: t0.Add(time.Duration(minute) * time.Minute), Rows: rows, Err: errText}); err != nil {
			t.Fatal(err)
		}
	}
	add("ventas", "select 1", 0, 1, "")
	add("ventas", "select * from x", 1, 0, "no existe x")
	add("ventas", "  select 1  ", 2, 1, "")
	add("compras", "select 1", 3, 1, "")
	add("ventas", "select * from x", 4, 3, "")

	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("permisos = %v %v", info, err)
	}
	got, err := l.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("entradas = %d: %+v", len(got), got)
	}
	if got[0].SQL != "select * from x" || got[0].Count != 2 || got[0].Err != "" || got[0].Rows != 3 {
		t.Errorf("la más reciente = %+v", got[0])
	}
	if got[1].DB != "compras" || got[2].DB != "ventas" || got[2].Count != 2 {
		t.Errorf("orden y bases = %+v", got)
	}

	if err := l.Delete(got[0].Key()); err != nil {
		t.Fatal(err)
	}
	got, _ = l.List()
	if len(got) != 2 || got[0].DB != "compras" {
		t.Errorf("tras borrar = %+v", got)
	}
	// Lo borrado no vuelve aunque otra instancia lea el archivo.
	again, _ := config.NewFileQueryLog(path, 100).List()
	if len(again) != 2 || again[1].Count != 2 {
		t.Errorf("relectura = %+v", again)
	}
}

func TestHistorialCompactaAlLimite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "queries.jsonl")
	l := config.NewFileQueryLog(path, 100)
	t0 := time.Now()
	for i := range 250 {
		sql := "select " + strings.Repeat("x", i%130+1)
		if err := l.Add(config.QueryEntry{Conn: "c", SQL: sql, At: t0.Add(time.Duration(i) * time.Second)}); err != nil {
			t.Fatal(err)
		}
	}
	data, _ := os.ReadFile(path)
	if n := strings.Count(string(data), "\n"); n > 120 {
		t.Errorf("el archivo debe compactarse: %d líneas", n)
	}
	got, _ := l.List()
	if len(got) != 100 {
		t.Errorf("conserva %d, quiero 100", len(got))
	}
	if got[0].SQL != "select "+strings.Repeat("x", 249%130+1) {
		t.Errorf("la más reciente = %+v", got[0])
	}
}

func TestHistorialNoGuardaContrasenas(t *testing.T) {
	l := config.NewMemoryQueryLog()
	secretos := []string{
		"CREATE USER app IDENTIFIED BY 'secreto'",
		"alter user 'app'@'%' identified with mysql_native_password by 'x'",
		"SET PASSWORD FOR app = 'x'",
		"grant all on *.* to app identified by 'x'",
		"select password('x')",
		"CHANGE MASTER TO MASTER_PASSWORD='x'",
		"   ",
		"select '" + strings.Repeat("a", config.MaxQueryBytes) + "'",
	}
	for _, s := range secretos {
		if config.Storable(s) {
			t.Errorf("no debe guardarse: %.60q", s)
		}
		_ = l.Add(config.QueryEntry{Conn: "c", SQL: s})
	}
	if got, _ := l.List(); len(got) != 0 {
		t.Errorf("guardó %d sentencias con secreto", len(got))
	}
	for _, s := range []string{"select * from usuarios", "update t set nombre = 'x' where id = 1", "show grants"} {
		if !config.Storable(s) {
			t.Errorf("sí debe guardarse: %q", s)
		}
	}
}

func TestHistorialLineaDanadaSeSalta(t *testing.T) {
	path := filepath.Join(t.TempDir(), "queries.jsonl")
	body := `{"conn":"c","sql":"select 1","at":"2026-12-01T10:00:00Z"}` + "\nbasura\n" +
		`{"conn":"c","sql":"select 2","at":"2026-12-01T11:00:00Z","count":4}` + "\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := config.NewFileQueryLog(path, 10).List()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].SQL != "select 2" || got[0].Count != 4 || got[1].Count != 1 {
		t.Errorf("leído = %+v", got)
	}
}
