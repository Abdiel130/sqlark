// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

// Package envfile lee archivos .env (KEY=valor) como los usan los proyectos:
// comentarios, «export», comillas simples y dobles (con saltos de línea),
// comentarios al final de la línea y referencias ${OTRA} a variables
// anteriores del mismo archivo o del entorno.
//
// Solo lee: nunca escribe ni modifica un .env.
package envfile

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
)

// MaxSize es el tamaño máximo que se lee de un .env (protege de archivos que
// no son .env, como un volcado renombrado).
const MaxSize = 1 << 20

// Env son las variables de un .env, en el orden en que aparecen.
type Env struct {
	Keys   []string
	Values map[string]string
}

// Get devuelve el valor de una variable y si existe.
func (e *Env) Get(key string) (string, bool) {
	if e == nil {
		return "", false
	}
	v, ok := e.Values[key]
	return v, ok
}

// Lookup devuelve el valor o "" si no existe.
func (e *Env) Lookup(key string) string {
	v, _ := e.Get(key)
	return v
}

// ReadFile lee y analiza un .env.
func ReadFile(path string) (*Env, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	env, err := Parse(io.LimitReader(f, MaxSize+1))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return env, nil
}

var keyRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.\-]*$`)

// Parse analiza el contenido de un .env. Una línea que no se entiende es
// error con su número, para que el usuario pueda corregirla.
func Parse(r io.Reader) (*Env, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	if len(data) > MaxSize {
		return nil, fmt.Errorf("el archivo pasa de %d bytes; no parece un .env", MaxSize)
	}
	data = bytes.TrimPrefix(data, []byte("\uFEFF"))
	env := &Env{Values: map[string]string{}}
	p := parser{env: env, lines: splitLines(string(data))}
	for p.i < len(p.lines) {
		if err := p.line(); err != nil {
			return nil, err
		}
	}
	return env, nil
}

func splitLines(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	var lines []string
	sc := bufio.NewScanner(strings.NewReader(s))
	sc.Buffer(make([]byte, 0, 64*1024), MaxSize)
	for sc.Scan() {
		lines = append(lines, sc.Text())
	}
	return lines
}

type parser struct {
	env   *Env
	lines []string
	i     int
}

func (p *parser) line() error {
	n := p.i + 1
	raw := strings.TrimSpace(p.lines[p.i])
	p.i++
	if raw == "" || strings.HasPrefix(raw, "#") {
		return nil
	}
	raw = strings.TrimPrefix(raw, "export ")
	key, rest, ok := strings.Cut(raw, "=")
	key = strings.TrimSpace(key)
	if !ok || !keyRE.MatchString(key) {
		return fmt.Errorf("línea %d: se esperaba NOMBRE=valor", n)
	}
	rest = strings.TrimLeft(rest, " \t")

	var val string
	switch {
	case strings.HasPrefix(rest, `"`):
		body, err := p.quoted(rest[1:], '"', n)
		if err != nil {
			return err
		}
		val = p.expand(unescape(body))
	case strings.HasPrefix(rest, `'`):
		body, err := p.quoted(rest[1:], '\'', n)
		if err != nil {
			return err
		}
		val = body // comillas simples: literal
	default:
		if i := strings.Index(rest, " #"); i >= 0 {
			rest = rest[:i]
		}
		if i := strings.Index(rest, "\t#"); i >= 0 {
			rest = rest[:i]
		}
		val = p.expand(strings.TrimSpace(rest))
	}
	if _, seen := p.env.Values[key]; !seen {
		p.env.Keys = append(p.env.Keys, key)
	}
	p.env.Values[key] = val
	return nil
}

// quoted lee hasta la comilla de cierre, que puede estar en otra línea.
func (p *parser) quoted(s string, q byte, start int) (string, error) {
	var b strings.Builder
	for {
		if end := closing(s, q); end >= 0 {
			b.WriteString(s[:end])
			return b.String(), nil
		}
		b.WriteString(s)
		if p.i >= len(p.lines) {
			return "", fmt.Errorf("línea %d: falta cerrar la comilla %c", start, q)
		}
		b.WriteByte('\n')
		s = p.lines[p.i]
		p.i++
	}
}

// closing busca la comilla de cierre; en comillas dobles se salta las \".
func closing(s string, q byte) int {
	for i := 0; i < len(s); i++ {
		switch {
		case q == '"' && s[i] == '\\':
			i++
		case s[i] == q:
			return i
		}
	}
	return -1
}

func unescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 == len(s) {
			b.WriteByte(s[i])
			continue
		}
		i++
		switch s[i] {
		case 'n':
			b.WriteByte('\n')
		case 't':
			b.WriteByte('\t')
		case 'r':
			b.WriteByte('\r')
		case '$':
			b.WriteString(`\$`) // se resuelve en expand como $ literal
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

var refRE = regexp.MustCompile(`\\\$|\$\{([A-Za-z_][A-Za-z0-9_]*)(?::?-([^}]*))?\}`)

// expand resuelve ${VAR} y ${VAR:-defecto} con las variables anteriores del
// archivo y, si no están, con las del entorno. Un $ suelto queda tal cual
// (contraseñas como «pa$$word» no se alteran).
func (p *parser) expand(s string) string {
	if !strings.Contains(s, "$") {
		return s
	}
	return refRE.ReplaceAllStringFunc(s, func(m string) string {
		if m == `\$` {
			return "$"
		}
		sub := refRE.FindStringSubmatch(m)
		name, def := sub[1], sub[2]
		if v, ok := p.env.Values[name]; ok && v != "" {
			return v
		}
		if v, ok := os.LookupEnv(name); ok && v != "" {
			return v
		}
		return def
	})
}
