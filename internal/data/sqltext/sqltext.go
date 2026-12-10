// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

// Package sqltext lee SQL sin ejecutarlo: lo parte en piezas (palabras,
// textos, comentarios, signos), separa un guion en sentencias y ayuda a
// encontrar sus cláusulas. No conoce ningún motor: las diferencias de
// comillas y comentarios llegan como driver.Syntax.
//
// No es un analizador completo de SQL: entiende lo suficiente para no
// equivocarse con un punto y coma dentro de un texto o un comentario, y para
// ubicar SET, WHERE, ORDER BY o LIMIT fuera de los paréntesis.
package sqltext

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Abdiel130/sqlark/internal/driver"
)

// Kind es el tipo de una pieza.
type Kind uint8

// Tipos de pieza.
const (
	Space Kind = iota
	Comment
	Word        // identificador o palabra clave sin comillas
	QuotedIdent // `x`, "x" o [x]
	String      // 'texto' (y $$texto$$)
	Number
	Param // ?, :nombre, $1, @variable
	Punct // operadores y signos
	Semicolon
)

// Token es una pieza del texto: src[Start:End]. Depth es cuántos paréntesis
// la rodean.
type Token struct {
	Kind       Kind
	Start, End int
	Depth      int
}

// Significant indica si la pieza cuenta para el sentido (no es espacio ni
// comentario).
func (t Token) Significant() bool { return t.Kind != Space && t.Kind != Comment }

// Scan parte src en piezas.
func Scan(src string, syn driver.Syntax) []Token {
	out := make([]Token, 0, len(src)/4+1)
	depth := 0
	for i := 0; i < len(src); {
		start := i
		k, end := next(src, i, syn)
		t := Token{Kind: k, Start: start, End: end, Depth: depth}
		if k == Punct && end == start+1 {
			switch src[start] {
			case '(':
				depth++
			case ')':
				depth = max(depth-1, 0)
				t.Depth = depth
			}
		}
		out = append(out, t)
		i = end
	}
	return out
}

// next lee la pieza que empieza en i y devuelve su tipo y dónde termina.
func next(s string, i int, syn driver.Syntax) (Kind, int) {
	c := s[i]
	at := func(j int) byte {
		if j < len(s) {
			return s[j]
		}
		return 0
	}
	switch {
	case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v':
		j := i + 1
		for j < len(s) && strings.IndexByte(" \t\n\r\f\v", s[j]) >= 0 {
			j++
		}
		return Space, j
	case c == '-' && at(i+1) == '-', c == '#' && syn.HashComment:
		j := strings.IndexByte(s[i:], '\n')
		if j < 0 {
			return Comment, len(s)
		}
		return Comment, i + j
	case c == '/' && at(i+1) == '*':
		j := strings.Index(s[i+2:], "*/")
		if j < 0 {
			return Comment, len(s)
		}
		return Comment, i + 2 + j + 2
	case c == '\'':
		return String, quoted(s, i, '\'', syn.Backslash)
	case c == '"':
		return QuotedIdent, quoted(s, i, '"', syn.Backslash)
	case c == '`' && syn.Backtick:
		return QuotedIdent, quoted(s, i, '`', false)
	case c == '[' && syn.Brackets:
		j := strings.IndexByte(s[i+1:], ']')
		if j < 0 {
			return QuotedIdent, len(s)
		}
		return QuotedIdent, i + 1 + j + 1
	case c == '$' && syn.DollarQuote && (at(i+1) == '$' || isIdentStart(rune(at(i+1)))):
		if end, ok := dollar(s, i); ok {
			return String, end
		}
		fallthrough
	case c == '$' && isDigit(at(i+1)):
		j := i + 1
		for j < len(s) && isDigit(s[j]) {
			j++
		}
		return Param, j
	case c == '?':
		return Param, i + 1
	case (c == ':' || c == '@') && (isIdentStart(rune(at(i+1))) || c == '@' && at(i+1) == '@'):
		j := i + 1
		for j < len(s) && (s[j] == '@' || isIdentByte(s[j])) {
			j++
		}
		return Param, j
	case isDigit(c) || c == '.' && isDigit(at(i+1)):
		j := i + 1
		for j < len(s) {
			d := s[j]
			switch {
			case isDigit(d) || d == '.' || d == '_' || d >= 'a' && d <= 'z' || d >= 'A' && d <= 'Z':
				j++
			case (d == '+' || d == '-') && (s[j-1] == 'e' || s[j-1] == 'E') && !strings.HasPrefix(s[i:j], "0x"):
				j++
			default:
				return Number, j
			}
		}
		return Number, j
	case c == ';':
		return Semicolon, i + 1
	}
	r, size := utf8.DecodeRuneInString(s[i:])
	if isIdentStart(r) {
		j := i + size
		for j < len(s) {
			r, n := utf8.DecodeRuneInString(s[j:])
			if !isIdentPart(r) {
				break
			}
			j += n
		}
		return Word, j
	}
	for _, op := range []string{"<=>", "->>", "<=", ">=", "<>", "!=", ":=", "||", "::", "->", "<<", ">>"} {
		if strings.HasPrefix(s[i:], op) {
			return Punct, i + len(op)
		}
	}
	return Punct, i + size
}

// quoted encuentra el final de un texto entre comillas q (la comilla doble
// escapa; con backslash, también la barra invertida).
func quoted(s string, i int, q byte, backslash bool) int {
	for j := i + 1; j < len(s); j++ {
		switch s[j] {
		case '\\':
			if backslash {
				j++
			}
		case q:
			if j+1 < len(s) && s[j+1] == q {
				j++
				continue
			}
			return j + 1
		}
	}
	return len(s)
}

// dollar lee $etiqueta$…$etiqueta$.
func dollar(s string, i int) (int, bool) {
	j := i + 1
	for j < len(s) && isIdentByte(s[j]) {
		j++
	}
	if j >= len(s) || s[j] != '$' {
		return 0, false
	}
	tag := s[i : j+1]
	k := strings.Index(s[j+1:], tag)
	if k < 0 {
		return len(s), true
	}
	return j + 1 + k + len(tag), true
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func isIdentByte(c byte) bool {
	return c == '_' || c == '$' || isDigit(c) || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

func isIdentStart(r rune) bool { return r == '_' || unicode.IsLetter(r) }

func isIdentPart(r rune) bool {
	return r == '_' || r == '$' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

// --- Sentencias --------------------------------------------------------------

// Stmt es una sentencia de un guion: su texto (sin el punto y coma ni los
// comentarios de alrededor) y dónde está en el guion.
type Stmt struct {
	Text       string
	Start, End int
}

// Split parte un guion en sentencias. Respeta los textos, los comentarios y
// los cuerpos BEGIN … END de disparadores y rutinas, que llevan puntos y
// coma adentro. Omite las sentencias vacías.
func Split(src string, syn driver.Syntax) []Stmt {
	out, _ := split(src, syn)
	return out
}

// OpenBlock indica si la última sentencia de src crea un disparador o una
// rutina cuyo cuerpo BEGIN … END sigue abierto: un ; ahí no la termina. Sirve
// para leer un guion por partes sin cortar una rutina a la mitad.
func OpenBlock(src string, syn driver.Syntax) bool {
	_, open := split(src, syn)
	return open
}

func split(src string, syn driver.Syntax) ([]Stmt, bool) {
	toks := Scan(src, syn)
	var out []Stmt
	first, last := -1, -1 // primera y última pieza con sentido de la sentencia
	routine := false      // la sentencia crea un disparador o una rutina
	block := 0            // bloques BEGIN … END abiertos en la rutina
	words := 0
	flush := func() {
		if first >= 0 {
			out = append(out, Stmt{Text: src[toks[first].Start:toks[last].End], Start: toks[first].Start, End: toks[last].End})
		}
		first, last, routine, block, words = -1, -1, false, 0, 0
	}
	for i, t := range toks {
		if t.Kind == Semicolon && block == 0 {
			flush()
			continue
		}
		if !t.Significant() {
			continue
		}
		if first < 0 {
			first = i
		}
		last = i
		if t.Kind != Word {
			continue
		}
		w := strings.ToUpper(src[t.Start:t.End])
		words++
		switch {
		case words == 1:
			routine = false
		case words <= 6 && (w == "TRIGGER" || w == "PROCEDURE" || w == "FUNCTION" || w == "EVENT"):
			if strings.EqualFold(firstWord(src, toks, first), "CREATE") {
				routine = true
			}
		case !routine:
		case w == "BEGIN":
			block++
		case block == 0:
			// Antes del cuerpo (IF NOT EXISTS, FOR EACH ROW…) nada abre bloques.
		case w == "CASE", w == "LOOP", w == "WHILE", w == "REPEAT":
			if !afterEnd(src, toks, i) {
				block++
			}
		case w == "IF":
			// IF como sentencia (no la función IF(…)): va al inicio de una.
			if startsStatement(src, toks, i) {
				block++
			}
		case w == "END":
			block--
		}
	}
	open := block > 0
	flush()
	return out, open
}

func firstWord(src string, toks []Token, i int) string {
	return src[toks[i].Start:toks[i].End]
}

// afterEnd indica si la palabra i va justo después de END (END IF, END LOOP…).
func afterEnd(src string, toks []Token, i int) bool {
	for j := i - 1; j >= 0; j-- {
		if toks[j].Significant() {
			return toks[j].Kind == Word && strings.EqualFold(src[toks[j].Start:toks[j].End], "END")
		}
	}
	return false
}

// startsStatement indica si la pieza i inicia una sentencia dentro de un
// cuerpo: va después de ; o de BEGIN, THEN, ELSE, DO, LOOP o REPEAT.
func startsStatement(src string, toks []Token, i int) bool {
	for j := i - 1; j >= 0; j-- {
		t := toks[j]
		if !t.Significant() {
			continue
		}
		if t.Kind == Semicolon {
			return true
		}
		if t.Kind != Word {
			return false
		}
		switch strings.ToUpper(src[t.Start:t.End]) {
		case "BEGIN", "THEN", "ELSE", "DO", "LOOP", "REPEAT":
			return true
		}
		return false
	}
	return false
}

// At devuelve la sentencia en la posición pos del guion (byte): la que la
// contiene o, si pos cae entre dos, la anterior. -1 si no hay ninguna.
func At(stmts []Stmt, pos int) int {
	best := -1
	for i, s := range stmts {
		if s.Start <= pos {
			best = i
		}
		if pos <= s.End {
			break
		}
	}
	if best < 0 && len(stmts) > 0 {
		return 0
	}
	return best
}

// --- Cláusulas ---------------------------------------------------------------

// Tokens son las piezas con sentido de una sentencia, para recorrer sus
// cláusulas.
type Tokens struct {
	Src  string
	List []Token
}

// Parse lee las piezas con sentido de una sentencia.
func Parse(src string, syn driver.Syntax) Tokens {
	all := Scan(src, syn)
	out := make([]Token, 0, len(all))
	for _, t := range all {
		if t.Significant() && t.Kind != Semicolon {
			out = append(out, t)
		}
	}
	return Tokens{Src: src, List: out}
}

// Len es la cantidad de piezas.
func (ts Tokens) Len() int { return len(ts.List) }

// Text es el texto de la pieza i.
func (ts Tokens) Text(i int) string {
	if i < 0 || i >= len(ts.List) {
		return ""
	}
	t := ts.List[i]
	return ts.Src[t.Start:t.End]
}

// Is indica si la pieza i es la palabra w (sin importar mayúsculas).
func (ts Tokens) Is(i int, w string) bool {
	return i >= 0 && i < len(ts.List) && ts.List[i].Kind == Word && strings.EqualFold(ts.Text(i), w)
}

// Upper es la palabra i en mayúsculas ("" si no es palabra).
func (ts Tokens) Upper(i int) string {
	if i < 0 || i >= len(ts.List) || ts.List[i].Kind != Word {
		return ""
	}
	return strings.ToUpper(ts.Text(i))
}

// Find busca desde from la primera palabra de words fuera de paréntesis
// (profundidad depth). Devuelve -1 si no está. Una palabra compuesta («ORDER
// BY») se escribe con un espacio.
func (ts Tokens) Find(from, depth int, words ...string) int {
	for i := max(from, 0); i < len(ts.List); i++ {
		if ts.List[i].Depth != depth || ts.List[i].Kind != Word {
			continue
		}
		for _, w := range words {
			if ts.match(i, w) {
				return i
			}
		}
	}
	return -1
}

// match indica si en i empieza la palabra (o palabras) w.
func (ts Tokens) match(i int, w string) bool {
	for j, part := range strings.Fields(w) {
		if !ts.Is(i+j, part) {
			return false
		}
	}
	return true
}

// Span es el texto entre las piezas from y to (sin incluir to), tal cual
// estaba escrito. Vacío si from >= to.
func (ts Tokens) Span(from, to int) string {
	if to < 0 || to > len(ts.List) {
		to = len(ts.List)
	}
	if from < 0 || from >= to {
		return ""
	}
	return ts.Src[ts.List[from].Start:ts.List[to-1].End]
}

// SplitAt parte las piezas [from, to) en las comas fuera de paréntesis y
// devuelve los límites de cada parte (from, to de cada una).
func (ts Tokens) SplitAt(from, to int, sep string) [][2]int {
	if to < 0 || to > len(ts.List) {
		to = len(ts.List)
	}
	if from >= to {
		return nil
	}
	depth := ts.List[from].Depth
	var out [][2]int
	start := from
	for i := from; i < to; i++ {
		t := ts.List[i]
		if t.Depth == depth && t.Kind == Punct && ts.Text(i) == sep {
			out = append(out, [2]int{start, i})
			start = i + 1
		}
	}
	return append(out, [2]int{start, to})
}

// IsSimpleIdent indica si name se puede escribir sin comillas.
func IsSimpleIdent(name string) bool {
	if name == "" {
		return false
	}
	for i, r := range name {
		letter := r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
		if !letter && (i == 0 || r < '0' || r > '9') {
			return false
		}
	}
	return !reserved[strings.ToUpper(name)]
}

// reserved son palabras reservadas comunes que no pueden ir sin comillas
// como nombre de columna en la mayoría de los motores.
var reserved = map[string]bool{
	"ADD": true, "ALL": true, "ALTER": true, "AND": true, "AS": true, "ASC": true, "BETWEEN": true, "BY": true,
	"CASE": true, "CHECK": true, "COLUMN": true, "CONSTRAINT": true, "CREATE": true, "CROSS": true,
	"DEFAULT": true, "DELETE": true, "DESC": true, "DISTINCT": true, "DROP": true, "ELSE": true, "END": true,
	"EXISTS": true, "FALSE": true, "FOR": true, "FOREIGN": true, "FROM": true, "FULL": true, "GROUP": true,
	"HAVING": true, "IN": true, "INDEX": true, "INNER": true, "INSERT": true, "INTO": true, "IS": true,
	"JOIN": true, "KEY": true, "LEFT": true, "LIKE": true, "LIMIT": true, "NOT": true, "NULL": true,
	"OF": true, "OFFSET": true, "ON": true, "OR": true, "ORDER": true, "OUTER": true, "PRIMARY": true,
	"REFERENCES": true, "RIGHT": true, "SELECT": true, "SET": true, "TABLE": true, "THEN": true, "TO": true,
	"TRUE": true, "UNION": true, "UNIQUE": true, "UPDATE": true, "USING": true, "VALUES": true, "WHEN": true,
	"WHERE": true, "WITH": true, "RANGE": true, "ROWS": true, "READ": true, "WRITE": true, "RANK": true,
	"GROUPS": true, "WINDOW": true, "OVER": true, "INTERVAL": true, "CHANGE": true, "CONDITION": true,
}

// IsKeyword indica si w es una palabra clave de SQL (para colorearla): las
// reservadas y las de uso común en sentencias y funciones de control.
func IsKeyword(w string) bool {
	u := strings.ToUpper(w)
	return reserved[u] || keywords[u]
}

var keywords = map[string]bool{
	"BEGIN": true, "COMMIT": true, "ROLLBACK": true, "TRUNCATE": true, "REPLACE": true, "IF": true,
	"VIEW": true, "TRIGGER": true, "PROCEDURE": true, "FUNCTION": true, "RETURNS": true, "RETURN": true,
	"RETURNING": true, "DECLARE": true, "CALL": true, "SHOW": true, "DESCRIBE": true, "EXPLAIN": true,
	"PRAGMA": true, "USE": true, "GRANT": true, "REVOKE": true, "RENAME": true, "MODIFY": true,
	"AUTO_INCREMENT": true, "AUTOINCREMENT": true, "CASCADE": true, "RESTRICT": true, "ENGINE": true,
	"CHARSET": true, "COLLATE": true, "COMMENT": true, "UNSIGNED": true, "IGNORE": true, "DUPLICATE": true,
	"CONFLICT": true, "DO": true, "NOTHING": true, "RECURSIVE": true, "EXCEPT": true, "INTERSECT": true,
	"NATURAL": true, "LATERAL": true, "PARTITION": true, "FETCH": true, "FIRST": true, "NEXT": true,
	"ONLY": true, "NULLS": true, "LAST": true, "ANY": true, "SOME": true, "CAST": true, "COALESCE": true,
	"TEMPORARY": true, "TEMP": true, "GENERATED": true, "ALWAYS": true, "VIRTUAL": true, "STORED": true,
	"WITHOUT": true, "ROWID": true, "STRICT": true, "DATABASE": true, "SCHEMA": true, "LOOP": true,
	"WHILE": true, "REPEAT": true, "ELSEIF": true, "LOCK": true, "UNLOCK": true, "TABLES": true,
}
