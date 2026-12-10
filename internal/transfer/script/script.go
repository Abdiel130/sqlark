// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

// Package script lee un guion .sql por partes y lo entrega sentencia por
// sentencia, sin cargarlo entero en memoria: así se corre un respaldo de
// varios GB con la memoria de una sola sentencia.
//
// Entiende lo que escribe la consola de los motores en sus respaldos:
//
//   - Textos, identificadores entre comillas y comentarios (un ; ahí no corta).
//   - La directiva DELIMITER al inicio de una línea, para los cuerpos de
//     rutinas y disparadores con ; adentro.
//   - Los cuerpos BEGIN … END de un disparador o rutina aunque no haya
//     DELIMITER (como en los respaldos de SQLite).
//   - Los comentarios condicionales /*! … */, que son SQL para el motor que
//     los entiende (driver.Syntax.ConditionalComments); los que son órdenes
//     para la consola (/*M!999999\- …*/) se omiten.
//
// SOURCE y \. (cargar otro archivo) son órdenes de la consola, no SQL: se
// rechazan con un error claro en lugar de mandarlas al servidor.
package script

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/Abdiel130/sqlark/internal/data/sqltext"
	"github.com/Abdiel130/sqlark/internal/driver"
)

// Statement es una sentencia del guion, sin el delimitador final.
type Statement struct {
	SQL string
	// Line es la línea (desde 1) donde empieza.
	Line int
}

// ErrClientCommand: el guion trae una orden de la consola que no es SQL.
var ErrClientCommand = errors.New("orden de consola que no es SQL")

// Reader lee un guion sentencia por sentencia.
type Reader struct {
	r     *bufio.Reader
	syn   driver.Syntax
	delim string
	line  int
	off   int64
	bol   bool // al inicio de una línea
	buf   []byte
	err   error
}

// NewReader lee r con las reglas léxicas syn. Omite la marca BOM inicial.
func NewReader(r io.Reader, syn driver.Syntax) *Reader {
	br := bufio.NewReaderSize(r, 256<<10)
	rd := &Reader{r: br, syn: syn, delim: ";", line: 1, bol: true}
	if b, err := br.Peek(3); err == nil && bytes.Equal(b, []byte{0xEF, 0xBB, 0xBF}) {
		_, _ = br.Discard(3)
		rd.off = 3
	}
	return rd
}

// Offset son los bytes leídos hasta ahora.
func (r *Reader) Offset() int64 { return r.off }

// Line es la línea en la que va la lectura.
func (r *Reader) Line() int { return r.line }

func (r *Reader) read() (byte, error) {
	c, err := r.r.ReadByte()
	if err != nil {
		return 0, err
	}
	r.off++
	r.buf = append(r.buf, c)
	if c == '\n' {
		r.line++
		r.bol = true
	} else {
		r.bol = false
	}
	return c, nil
}

func (r *Reader) peek(n int) []byte {
	b, _ := r.r.Peek(n)
	return b
}

// Next devuelve la siguiente sentencia, o io.EOF al terminar.
func (r *Reader) Next() (Statement, error) {
	if r.err != nil {
		return Statement{}, r.err
	}
	st, err := r.next()
	if err != nil {
		r.err = err
	}
	return st, err
}

func (r *Reader) next() (Statement, error) {
	r.buf = r.buf[:0]
	start := 0 // línea donde empieza lo significativo (0: aún nada)
	sig := func() {
		if start == 0 {
			start = r.line
		}
	}
	for {
		if start == 0 && r.bol {
			handled, err := r.directive()
			if err != nil {
				return Statement{}, err
			}
			if handled {
				r.buf = r.buf[:0]
				continue
			}
		}
		if r.atDelimiter() {
			if start == 0 {
				// Solo espacios y comentarios: no hay nada que correr.
				_, _ = r.r.Discard(len(r.delim))
				r.off += int64(len(r.delim))
				r.buf = r.buf[:0]
				continue
			}
			if r.delim != ";" || !r.openRoutine() {
				_, _ = r.r.Discard(len(r.delim))
				r.off += int64(len(r.delim))
				r.bol = false
				return Statement{SQL: strings.TrimSpace(string(r.buf)), Line: start}, nil
			}
		}
		c, err := r.read()
		if errors.Is(err, io.EOF) {
			if start == 0 {
				return Statement{}, io.EOF
			}
			return Statement{SQL: strings.TrimSpace(string(r.buf)), Line: start}, nil
		}
		if err != nil {
			return Statement{}, err
		}
		next := byte(0)
		if p := r.peek(1); len(p) == 1 {
			next = p[0]
		}
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v':
		case c == '-' && next == '-', c == '#' && r.syn.HashComment:
			if err := r.untilLineEnd(); err != nil {
				return Statement{}, err
			}
		case c == '/' && next == '*':
			at := len(r.buf) - 1
			line := r.line
			if err := r.blockComment(); err != nil {
				return Statement{}, err
			}
			if r.syn.ConditionalComments && isConditional(r.buf[at:]) {
				if isClientCommand(r.buf[at:]) {
					r.buf = r.buf[:at]
					continue
				}
				if start == 0 {
					start = line
				}
			}
		case c == '\'':
			sig()
			if err := r.quoted('\'', r.syn.Backslash); err != nil {
				return Statement{}, err
			}
		case c == '"':
			sig()
			if err := r.quoted('"', r.syn.Backslash); err != nil {
				return Statement{}, err
			}
		case c == '`' && r.syn.Backtick:
			sig()
			if err := r.quoted('`', false); err != nil {
				return Statement{}, err
			}
		case c == '[' && r.syn.Brackets:
			sig()
			if err := r.until("]"); err != nil {
				return Statement{}, err
			}
		case c == '$' && r.syn.DollarQuote:
			sig()
			if err := r.dollar(); err != nil {
				return Statement{}, err
			}
		default:
			sig()
		}
	}
}

func (r *Reader) atDelimiter() bool {
	p := r.peek(len(r.delim))
	return len(p) == len(r.delim) && string(p) == r.delim
}

// openRoutine indica si la sentencia leída es un disparador o una rutina con
// su cuerpo BEGIN … END abierto: el ; que sigue es parte del cuerpo.
func (r *Reader) openRoutine() bool {
	head := r.buf[:min(len(r.buf), 512)]
	up := bytes.ToUpper(head)
	if !bytes.Contains(up, []byte("CREATE")) {
		return false
	}
	routine := false
	for _, w := range []string{"TRIGGER", "PROCEDURE", "FUNCTION", "EVENT"} {
		if bytes.Contains(up, []byte(w)) {
			routine = true
			break
		}
	}
	return routine && sqltext.OpenBlock(string(r.buf), r.syn)
}

// directive revisa si la línea es una orden de la consola: DELIMITER cambia
// el delimitador; SOURCE y \. se rechazan.
func (r *Reader) directive() (bool, error) {
	p := r.peek(64)
	i := 0
	for i < len(p) && (p[i] == ' ' || p[i] == '\t') {
		i++
	}
	rest := p[i:]
	word := func(w string) bool {
		return len(rest) > len(w) && strings.EqualFold(string(rest[:len(w)]), w) &&
			(rest[len(w)] == ' ' || rest[len(w)] == '\t')
	}
	switch {
	case word("DELIMITER"), word(`\d`):
		line := r.line
		text, err := r.readLine()
		if err != nil {
			return false, err
		}
		fields := strings.Fields(text)
		if len(fields) < 2 {
			return false, fmt.Errorf("línea %d: DELIMITER sin delimitador", line)
		}
		r.delim = fields[1]
		return true, nil
	case word("SOURCE"), bytes.HasPrefix(rest, []byte(`\.`)):
		line := r.line
		text, _ := r.readLine()
		return false, fmt.Errorf("línea %d: %w: %q (carga ese archivo por separado)", line, ErrClientCommand, strings.TrimSpace(text))
	}
	return false, nil
}

// readLine lee hasta el fin de la línea (incluido) y la devuelve sin él.
func (r *Reader) readLine() (string, error) {
	from := len(r.buf)
	for {
		c, err := r.read()
		if errors.Is(err, io.EOF) || err == nil && c == '\n' {
			break
		}
		if err != nil {
			return "", err
		}
	}
	return strings.TrimRight(string(r.buf[from:]), "\r\n"), nil
}

// untilLineEnd lee un comentario de línea (sin consumir el fin de línea).
func (r *Reader) untilLineEnd() error {
	for {
		p := r.peek(1)
		if len(p) == 0 || p[0] == '\n' {
			return nil
		}
		if _, err := r.read(); err != nil {
			return eof(err)
		}
	}
}

// blockComment lee /* … */ (ya leído el /).
func (r *Reader) blockComment() error {
	if _, err := r.read(); err != nil { // *
		return eof(err)
	}
	return r.until("*/")
}

// until lee hasta end (incluido), buscándolo solo en lo que lee ahora.
func (r *Reader) until(end string) error {
	from := len(r.buf)
	for {
		if _, err := r.read(); err != nil {
			return eof(err)
		}
		if len(r.buf)-from >= len(end) && bytes.HasSuffix(r.buf, []byte(end)) {
			return nil
		}
	}
}

// quoted lee un texto o identificador entre q (ya leída la primera): la
// comilla doble escapa y, con backslash, también la barra invertida.
func (r *Reader) quoted(q byte, backslash bool) error {
	for {
		c, err := r.read()
		if err != nil {
			return eof(err)
		}
		switch {
		case c == '\\' && backslash:
			if _, err := r.read(); err != nil {
				return eof(err)
			}
		case c == q:
			if p := r.peek(1); len(p) == 1 && p[0] == q {
				_, _ = r.read()
				continue
			}
			return nil
		}
	}
}

// dollar lee $etiqueta$ … $etiqueta$ (ya leído el primer $). Si no es una
// etiqueta (por ejemplo $1), no lee nada más.
func (r *Reader) dollar() error {
	p := r.peek(64)
	i := 0
	for i < len(p) && (p[i] == '_' || p[i] >= 'a' && p[i] <= 'z' || p[i] >= 'A' && p[i] <= 'Z' || i > 0 && p[i] >= '0' && p[i] <= '9') {
		i++
	}
	if i >= len(p) || p[i] != '$' {
		return nil
	}
	tag := "$" + string(p[:i+1])
	for range i + 1 {
		if _, err := r.read(); err != nil {
			return eof(err)
		}
	}
	return r.until(tag)
}

// isConditional indica si el comentario es /*!…*/ o /*M!…*/.
func isConditional(c []byte) bool {
	return bytes.HasPrefix(c, []byte("/*!")) || bytes.HasPrefix(c, []byte("/*M!"))
}

// isClientCommand indica si un comentario condicional es una orden para la
// consola (/*M!999999\- enable the sandbox mode */), no SQL.
func isClientCommand(c []byte) bool {
	body := bytes.TrimPrefix(bytes.TrimPrefix(c[2:], []byte("M")), []byte("!"))
	body = bytes.TrimLeft(body, "0123456789")
	return bytes.HasPrefix(body, []byte(`\`))
}

// eof convierte el fin del archivo a mitad de un texto o comentario en el
// fin normal: lo que quedó se manda como está y el servidor dirá si falta
// cerrar algo.
func eof(err error) error {
	if errors.Is(err, io.EOF) {
		return nil
	}
	return err
}
