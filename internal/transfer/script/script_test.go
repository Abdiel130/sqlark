// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package script

import (
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/Abdiel130/sqlark/internal/driver"
)

var (
	mysqlSyn  = driver.Syntax{Backtick: true, Backslash: true, HashComment: true, ConditionalComments: true}
	sqliteSyn = driver.Syntax{Backtick: true, Brackets: true}
)

func readAll(t *testing.T, src string, syn driver.Syntax) []Statement {
	t.Helper()
	// De un byte a la vez: los cortes del búfer no deben cambiar nada.
	rd := NewReader(iotest.OneByteReader(strings.NewReader(src)), syn)
	var out []Statement
	for {
		st, err := rd.Next()
		if errors.Is(err, io.EOF) {
			return out
		}
		if err != nil {
			t.Fatalf("Next: %v", err)
		}
		out = append(out, st)
	}
}

func sqls(sts []Statement) []string {
	out := make([]string, len(sts))
	for i, s := range sts {
		out[i] = s.SQL
	}
	return out
}

func TestRespaldoDeMySQL(t *testing.T) {
	src := "\xEF\xBB\xBF/*M!999999\\- enable the sandbox mode */\n" +
		"-- MariaDB dump\n" +
		"/*!40101 SET NAMES utf8mb4 */;\n" +
		"/*!40014 SET @OLD_FK=@@FOREIGN_KEY_CHECKS, FOREIGN_KEY_CHECKS=0 */;\n" +
		"DROP TABLE IF EXISTS `t;x`;\n" +
		"# comentario con ; adentro\n" +
		"INSERT INTO `t;x` VALUES (1,'a;b\\';c'),(2,\"d;\"\"e\");\n" +
		"/* solo comentario */;\n" +
		"DELIMITER ;;\n" +
		"CREATE TRIGGER tr BEFORE INSERT ON t FOR EACH ROW BEGIN SET NEW.a = 1; SET NEW.b = 2; END ;;\n" +
		"DELIMITER ;\n" +
		"SELECT 1"
	got := sqls(readAll(t, src, mysqlSyn))
	want := []string{
		"-- MariaDB dump\n/*!40101 SET NAMES utf8mb4 */",
		"/*!40014 SET @OLD_FK=@@FOREIGN_KEY_CHECKS, FOREIGN_KEY_CHECKS=0 */",
		"DROP TABLE IF EXISTS `t;x`",
		"# comentario con ; adentro\nINSERT INTO `t;x` VALUES (1,'a;b\\';c'),(2,\"d;\"\"e\")",
		"CREATE TRIGGER tr BEFORE INSERT ON t FOR EACH ROW BEGIN SET NEW.a = 1; SET NEW.b = 2; END",
		"SELECT 1",
	}
	if strings.Join(got, "\n|\n") != strings.Join(want, "\n|\n") {
		t.Fatalf("sentencias:\n%q\nquería:\n%q", got, want)
	}
}

func TestDisparadorDeSQLiteSinDelimiter(t *testing.T) {
	src := "PRAGMA foreign_keys=OFF;\nBEGIN TRANSACTION;\n" +
		"CREATE TABLE [a;b] (x);\n" +
		"CREATE TRIGGER tg AFTER INSERT ON t BEGIN\n  UPDATE t SET x = 1;\n  INSERT INTO u VALUES ('/*;');\nEND;\n" +
		"COMMIT;\n"
	got := readAll(t, src, sqliteSyn)
	if len(got) != 5 {
		t.Fatalf("esperaba 5 sentencias, hubo %d: %q", len(got), sqls(got))
	}
	if !strings.HasSuffix(got[3].SQL, "END") || got[3].Line != 4 {
		t.Errorf("disparador mal leído: %q línea %d", got[3].SQL, got[3].Line)
	}
	if got[4].SQL != "COMMIT" || got[4].Line != 8 {
		t.Errorf("COMMIT: %q línea %d", got[4].SQL, got[4].Line)
	}
}

func TestComentarioCondicionalEnSQLiteEsComentario(t *testing.T) {
	got := readAll(t, "/*!40101 SET x */;\nSELECT 1;", sqliteSyn)
	if len(got) != 1 || got[0].SQL != "SELECT 1" {
		t.Fatalf("sentencias: %q", sqls(got))
	}
}

func TestSourceSeRechaza(t *testing.T) {
	rd := NewReader(strings.NewReader("SELECT 1;\n  source otro.sql\n"), mysqlSyn)
	if _, err := rd.Next(); err != nil {
		t.Fatal(err)
	}
	_, err := rd.Next()
	if !errors.Is(err, ErrClientCommand) || !strings.Contains(err.Error(), "línea 2") {
		t.Fatalf("esperaba ErrClientCommand en la línea 2, fue %v", err)
	}
}

func TestComentarioQueParecenCerrarse(t *testing.T) {
	got := readAll(t, "/*/ ; */ SELECT 1; SELECT 2", sqliteSyn)
	if len(got) != 2 || got[0].SQL != "/*/ ; */ SELECT 1" {
		t.Fatalf("sentencias: %q", sqls(got))
	}
}

func TestLineasYOffset(t *testing.T) {
	src := "\n\nSELECT\n1;\n\nSELECT 2;"
	rd := NewReader(strings.NewReader(src), sqliteSyn)
	a, _ := rd.Next()
	b, _ := rd.Next()
	if a.Line != 3 || b.Line != 6 {
		t.Errorf("líneas %d y %d, quería 3 y 6", a.Line, b.Line)
	}
	if _, err := rd.Next(); !errors.Is(err, io.EOF) {
		t.Errorf("esperaba EOF: %v", err)
	}
	if rd.Offset() != int64(len(src)) {
		t.Errorf("offset %d, quería %d", rd.Offset(), len(src))
	}
}

func TestTextoDolar(t *testing.T) {
	got := readAll(t, "SELECT $f$a;b$f$; SELECT $1;", driver.Syntax{DollarQuote: true})
	if len(got) != 2 || got[0].SQL != "SELECT $f$a;b$f$" {
		t.Fatalf("sentencias: %q", sqls(got))
	}
}
