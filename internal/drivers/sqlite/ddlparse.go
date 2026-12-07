// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package sqlite

import (
	"strings"
)

// Lectura del CREATE TABLE que guarda SQLite. Los PRAGMA no dicen todo lo
// que hace falta para reconstruir una tabla sin perder nada (cotejamiento de
// cada columna, columnas calculadas, CHECK, AUTOINCREMENT, nombres de las
// relaciones, WITHOUT ROWID…): eso se lee del texto.

type tokKind int

const (
	tokWord tokKind = iota
	tokQuoted
	tokString
	tokPunct
)

type token struct {
	kind       tokKind
	text       string
	start, end int
}

// upper es la palabra en mayúsculas (solo para palabras sin comillas).
func (t token) upper() string {
	if t.kind != tokWord {
		return ""
	}
	return strings.ToUpper(t.text)
}

// name es el identificador sin comillas.
func (t token) name() string {
	if t.kind != tokQuoted || len(t.text) < 2 {
		return t.text
	}
	inner := t.text[1 : len(t.text)-1]
	switch t.text[0] {
	case '"':
		return strings.ReplaceAll(inner, `""`, `"`)
	case '`':
		return strings.ReplaceAll(inner, "``", "`")
	}
	return inner // [nombre]
}

// lex parte el texto en piezas, sin espacios ni comentarios.
func lex(s string) []token {
	var out []token
	i := 0
	for i < len(s) {
		c := s[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			i++
		case c == '-' && i+1 < len(s) && s[i+1] == '-':
			for i < len(s) && s[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < len(s) && s[i+1] == '*':
			end := strings.Index(s[i+2:], "*/")
			if end < 0 {
				return out
			}
			i += end + 4
		case c == '\'' || c == '"' || c == '`':
			j := i + 1
			for j < len(s) {
				if s[j] == c {
					if j+1 < len(s) && s[j+1] == c {
						j += 2
						continue
					}
					break
				}
				j++
			}
			end := min(j+1, len(s))
			kind := tokQuoted
			if c == '\'' {
				kind = tokString
			}
			out = append(out, token{kind, s[i:end], i, end})
			i = end
		case c == '[':
			j := strings.IndexByte(s[i:], ']')
			end := len(s)
			if j >= 0 {
				end = i + j + 1
			}
			out = append(out, token{tokQuoted, s[i:end], i, end})
			i = end
		case c == '(' || c == ')' || c == ',' || c == ';':
			out = append(out, token{tokPunct, string(c), i, i + 1})
			i++
		default:
			j := i
			for j < len(s) && !strings.ContainsRune(" \t\n\r(),;'\"`[", rune(s[j])) {
				if s[j] == '-' && j+1 < len(s) && s[j+1] == '-' || s[j] == '/' && j+1 < len(s) && s[j+1] == '*' {
					break
				}
				j++
			}
			if j == i {
				j++
			}
			out = append(out, token{tokWord, s[i:j], i, j})
			i = j
		}
	}
	return out
}

// colExtra es lo que el texto dice de una columna.
type colExtra struct {
	collation     string
	generated     string
	stored        bool
	autoIncrement bool
}

// tableText es lo que se leyó del CREATE TABLE.
type tableText struct {
	cols   map[string]colExtra // por nombre en minúsculas
	checks []checkText
	// fkNames: nombre de la restricción por sus columnas (en minúsculas,
	// unidas por coma).
	fkNames map[string]string
	// extra es lo que sigue al paréntesis de cierre (WITHOUT ROWID, STRICT).
	extra string
}

type checkText struct{ name, expr string }

// parseCreateTable lee la definición de una tabla. Si el texto no se
// entiende, devuelve lo que pudo leer.
func parseCreateTable(src string) tableText {
	out := tableText{cols: map[string]colExtra{}, fkNames: map[string]string{}}
	toks := lex(src)
	open := -1
	for i, t := range toks {
		if t.kind == tokPunct && t.text == "(" {
			open = i
			break
		}
		if t.upper() == "AS" { // CREATE TABLE … AS SELECT: no hay columnas escritas
			return out
		}
	}
	if open < 0 {
		return out
	}
	depth, itemStart := 0, open+1
	var items [][]token
	closeAt := -1
	for i := open; i < len(toks); i++ {
		t := toks[i]
		if t.kind != tokPunct {
			continue
		}
		switch t.text {
		case "(":
			depth++
		case ")":
			depth--
			if depth == 0 {
				items = append(items, toks[itemStart:i])
				closeAt = i
			}
		case ",":
			if depth == 1 {
				items = append(items, toks[itemStart:i])
				itemStart = i + 1
			}
		}
		if closeAt >= 0 {
			break
		}
	}
	if closeAt < 0 {
		return out
	}
	out.extra = strings.TrimSpace(strings.TrimRight(strings.TrimSpace(src[toks[closeAt].end:]), ";"))
	for _, it := range items {
		if len(it) == 0 {
			continue
		}
		switch it[0].upper() {
		case "CONSTRAINT", "PRIMARY", "UNIQUE", "CHECK", "FOREIGN":
			out.tableConstraint(src, it)
		default:
			out.column(src, it)
		}
	}
	return out
}

// parenText devuelve el texto entre el paréntesis en toks[i] y su cierre, y
// la posición después del cierre.
func parenText(src string, toks []token, i int) (string, int) {
	if i >= len(toks) || toks[i].text != "(" || toks[i].kind != tokPunct {
		return "", i
	}
	depth := 0
	for j := i; j < len(toks); j++ {
		if toks[j].kind != tokPunct {
			continue
		}
		switch toks[j].text {
		case "(":
			depth++
		case ")":
			depth--
			if depth == 0 {
				return strings.TrimSpace(src[toks[i].end:toks[j].start]), j + 1
			}
		}
	}
	return strings.TrimSpace(src[toks[i].end:]), len(toks)
}

// nameList lee (a, "b", c) desde toks[i].
func nameList(toks []token, i int) []string {
	var out []string
	if i >= len(toks) || toks[i].text != "(" {
		return nil
	}
	for j := i + 1; j < len(toks); j++ {
		t := toks[j]
		if t.kind == tokPunct {
			if t.text == ")" {
				break
			}
			continue
		}
		if t.kind == tokWord && (t.upper() == "ASC" || t.upper() == "DESC" || t.upper() == "COLLATE") {
			continue
		}
		out = append(out, t.name())
	}
	return out
}

func (tt *tableText) tableConstraint(src string, it []token) {
	name := ""
	i := 0
	if it[0].upper() == "CONSTRAINT" && len(it) > 1 {
		name = it[1].name()
		i = 2
	}
	if i >= len(it) {
		return
	}
	switch it[i].upper() {
	case "CHECK":
		expr, _ := parenText(src, it, i+1)
		tt.checks = append(tt.checks, checkText{name, expr})
	case "FOREIGN":
		// FOREIGN KEY (cols) REFERENCES …
		if i+2 < len(it) && name != "" {
			cols := nameList(it, i+2)
			tt.fkNames[fkKey(cols)] = name
		}
	}
}

func (tt *tableText) column(src string, it []token) {
	col := strings.ToLower(it[0].name())
	var ex colExtra
	cname := ""
	for i := 1; i < len(it); i++ {
		switch it[i].upper() {
		case "CONSTRAINT":
			if i+1 < len(it) {
				cname = it[i+1].name()
				i++
			}
			continue
		case "COLLATE":
			if i+1 < len(it) {
				ex.collation = it[i+1].name()
				i++
			}
		case "AUTOINCREMENT":
			ex.autoIncrement = true
		case "AS":
			var next int
			ex.generated, next = parenText(src, it, i+1)
			i = next - 1
		case "STORED":
			ex.stored = true
		case "CHECK":
			var next int
			var expr string
			expr, next = parenText(src, it, i+1)
			tt.checks = append(tt.checks, checkText{cname, expr})
			i = next - 1
		case "DEFAULT", "REFERENCES":
			// Se leen de los PRAGMA; se brinca su paréntesis si lo trae.
			if i+1 < len(it) && it[i+1].text == "(" {
				_, next := parenText(src, it, i+1)
				i = next - 1
			}
		}
		cname = ""
	}
	tt.cols[col] = ex
}

func fkKey(cols []string) string {
	return strings.ToLower(strings.Join(cols, ","))
}
