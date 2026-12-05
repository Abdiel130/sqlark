// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package sqltext

import (
	"testing"

	"github.com/Abdiel130/sqlark/internal/driver"
)

var mysqlSyntax = driver.Syntax{Backtick: true, Backslash: true, HashComment: true}

func TestSplitRespetaTextosYComentarios(t *testing.T) {
	src := `-- primero
SELECT 'a;b', "c;d", ` + "`e;f`" + ` FROM t; # comentario; con punto y coma
/* bloque; */ UPDATE t SET x = 'it\'s; here' WHERE id = 1;;
DELETE FROM t`
	got := Split(src, mysqlSyntax)
	want := []string{
		"SELECT 'a;b', \"c;d\", `e;f` FROM t",
		`UPDATE t SET x = 'it\'s; here' WHERE id = 1`,
		"DELETE FROM t",
	}
	if len(got) != len(want) {
		t.Fatalf("sentencias = %d %+v", len(got), got)
	}
	for i, w := range want {
		if got[i].Text != w {
			t.Errorf("sentencia %d = %q, esperaba %q", i, got[i].Text, w)
		}
		if src[got[i].Start:got[i].End] != w {
			t.Errorf("posición de la sentencia %d no coincide", i)
		}
	}
}

func TestSplitCuerpoDeDisparador(t *testing.T) {
	src := `CREATE TRIGGER IF NOT EXISTS tr AFTER INSERT ON t FOR EACH ROW BEGIN
  UPDATE c SET n = CASE WHEN n > 0 THEN n + 1 ELSE 1 END;
  INSERT INTO log VALUES (1);
END;
SELECT 1`
	got := Split(src, driver.Syntax{})
	if len(got) != 2 || got[1].Text != "SELECT 1" {
		t.Fatalf("el cuerpo del disparador se partió: %+v", got)
	}
}

func TestSplitProcedimientoMySQL(t *testing.T) {
	src := `CREATE PROCEDURE p() BEGIN
  IF (SELECT 1) THEN SELECT 1; END IF;
  WHILE x < 3 DO SET x = x + 1; END WHILE;
END;
SELECT IF(1, 2, 3)`
	got := Split(src, mysqlSyntax)
	if len(got) != 2 || got[1].Text != "SELECT IF(1, 2, 3)" {
		t.Fatalf("el procedimiento se partió mal: %+v", got)
	}
}

func TestAt(t *testing.T) {
	src := "SELECT 1;\n\nSELECT 2;  SELECT 3"
	st := Split(src, driver.Syntax{})
	cases := map[int]int{0: 0, 8: 0, 10: 0, 11: 1, 19: 1, 21: 1, 22: 2, len(src): 2}
	for pos, want := range cases {
		if got := At(st, pos); got != want {
			t.Errorf("At(%d) = %d, esperaba %d", pos, got, want)
		}
	}
	if At(nil, 3) != -1 {
		t.Error("sin sentencias debe dar -1")
	}
}

func TestFindFueraDeParentesis(t *testing.T) {
	ts := Parse("UPDATE t SET a = (SELECT b FROM c WHERE d = 1) WHERE e = 2 ORDER BY f LIMIT 3", driver.Syntax{})
	set := ts.Find(0, 0, "SET")
	where := ts.Find(set, 0, "WHERE")
	order := ts.Find(where, 0, "ORDER BY")
	if ts.Span(where+1, order) != "e = 2" {
		t.Errorf("where = %q", ts.Span(where+1, order))
	}
	if ts.Span(set+1, where) != "a = (SELECT b FROM c WHERE d = 1)" {
		t.Errorf("set = %q", ts.Span(set+1, where))
	}
	parts := ts.SplitAt(set+1, where, ",")
	if len(parts) != 1 {
		t.Errorf("asignaciones = %v", parts)
	}
}

func TestPiezas(t *testing.T) {
	toks := Scan("x >= 1.5e-3 and y <> :p and z = ? -- fin", driver.Syntax{})
	var kinds []Kind
	for _, tk := range toks {
		if tk.Significant() {
			kinds = append(kinds, tk.Kind)
		}
	}
	want := []Kind{Word, Punct, Number, Word, Word, Punct, Param, Word, Word, Punct, Param}
	if len(kinds) != len(want) {
		t.Fatalf("piezas = %v", kinds)
	}
	for i := range want {
		if kinds[i] != want[i] {
			t.Errorf("pieza %d = %v, esperaba %v", i, kinds[i], want[i])
		}
	}
}

func TestIsSimpleIdent(t *testing.T) {
	for name, want := range map[string]bool{"estado": true, "order": false, "mi col": false, "1a": false, "a1": true, "": false, "año": false} {
		if got := IsSimpleIdent(name); got != want {
			t.Errorf("IsSimpleIdent(%q) = %v", name, got)
		}
	}
}
