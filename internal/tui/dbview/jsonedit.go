// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package dbview

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/Abdiel130/sqlark/internal/theme"
	"github.com/Abdiel130/sqlark/internal/tui/fx"
)

// --- Área de texto de varias líneas ------------------------------------------

// textArea es un campo de varias líneas con cursor, para editar JSON
// formateado: Enter abre una línea con la sangría de la actual, tab sangra y
// el texto pegado conserva sus saltos de línea.
type textArea struct {
	lines    [][]rune
	row, col int
	top      int // primera línea visible
}

const jsonIndent = "  "

func newTextArea(s string) *textArea {
	ta := &textArea{}
	ta.set(s)
	return ta
}

func (ta *textArea) set(s string) {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	ta.lines = nil
	for _, l := range strings.Split(s, "\n") {
		ta.lines = append(ta.lines, []rune(strings.ReplaceAll(l, "\t", jsonIndent)))
	}
	ta.row, ta.col, ta.top = 0, 0, 0
}

func (ta *textArea) value() string {
	parts := make([]string, len(ta.lines))
	for i, l := range ta.lines {
		parts[i] = string(l)
	}
	return strings.Join(parts, "\n")
}

// setOffset pone el cursor en la posición off, en bytes de value().
func (ta *textArea) setOffset(off int) {
	for row, l := range ta.lines {
		n := len(string(l))
		if off <= n || row == len(ta.lines)-1 {
			ta.row = row
			ta.col = utf8.RuneCountInString(string(l)[:min(max(off, 0), n)])
			return
		}
		off -= n + 1
	}
}

func (ta *textArea) empty() bool { return len(ta.lines) == 1 && len(ta.lines[0]) == 0 }

func (ta *textArea) cur() []rune { return ta.lines[ta.row] }

// insert escribe s en el cursor; los saltos de línea parten la línea.
func (ta *textArea) insert(s string) {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	s = strings.ReplaceAll(s, "\t", jsonIndent)
	for i, part := range strings.Split(s, "\n") {
		if i > 0 {
			ta.split("")
		}
		add := []rune(part)
		l := ta.cur()
		nl := make([]rune, 0, len(l)+len(add))
		nl = append(nl, l[:ta.col]...)
		nl = append(nl, add...)
		nl = append(nl, l[ta.col:]...)
		ta.lines[ta.row] = nl
		ta.col += len(add)
	}
}

// split parte la línea en el cursor; la nueva empieza con indent.
func (ta *textArea) split(indent string) {
	l := ta.cur()
	head := append([]rune(nil), l[:ta.col]...)
	tail := append([]rune(indent), l[ta.col:]...)
	ta.lines = append(ta.lines[:ta.row+1], append([][]rune{tail}, ta.lines[ta.row+1:]...)...)
	ta.lines[ta.row] = head
	ta.row++
	ta.col = len([]rune(indent))
}

// newline abre una línea con la sangría de la actual; después de { o [ sangra
// un nivel más y, si el cierre está justo después, lo baja a su propia línea.
func (ta *textArea) newline() {
	l := ta.cur()
	lead := 0
	for lead < len(l) && l[lead] == ' ' {
		lead++
	}
	base := strings.Repeat(" ", min(lead, ta.col))
	prev := lastNonSpace(l[:ta.col])
	next := firstNonSpace(l[ta.col:])
	opens := prev == '{' || prev == '['
	if opens {
		// Los espacios entre la apertura y el cursor sobran.
		ta.lines[ta.row] = append(trimRightSpace(l[:ta.col]), l[ta.col:]...)
		ta.col = len(trimRightSpace(l[:ta.col]))
		ta.split(base + jsonIndent)
		if next == '}' || next == ']' {
			// Deja el cierre alineado con la apertura.
			l := ta.cur()
			rest := []rune(strings.TrimLeft(string(l[ta.col:]), " "))
			ta.lines[ta.row] = l[:ta.col]
			ta.lines = append(ta.lines[:ta.row+1], append([][]rune{append([]rune(base), rest...)}, ta.lines[ta.row+1:]...)...)
		}
		return
	}
	ta.split(base)
	// Sin espacios de más al inicio de lo que bajó.
	l = ta.cur()
	ta.lines[ta.row] = append(l[:ta.col:ta.col], []rune(strings.TrimLeft(string(l[ta.col:]), " "))...)
}

func lastNonSpace(r []rune) rune {
	for i := len(r) - 1; i >= 0; i-- {
		if r[i] != ' ' {
			return r[i]
		}
	}
	return 0
}

func firstNonSpace(r []rune) rune {
	for _, c := range r {
		if c != ' ' {
			return c
		}
	}
	return 0
}

func trimRightSpace(r []rune) []rune {
	return []rune(strings.TrimRight(string(r), " "))
}

// key aplica una tecla de edición; devuelve true si la usó. page es cuántas
// líneas se ven (para pgup y pgdn).
func (ta *textArea) key(k tea.KeyPressMsg, page int) bool {
	l := ta.cur()
	switch k.String() {
	case "left":
		switch {
		case ta.col > 0:
			ta.col--
		case ta.row > 0:
			ta.row--
			ta.col = len(ta.cur())
		}
	case "right":
		switch {
		case ta.col < len(l):
			ta.col++
		case ta.row < len(ta.lines)-1:
			ta.row++
			ta.col = 0
		}
	case "up":
		ta.moveRow(-1)
	case "down":
		ta.moveRow(1)
	case "pgup":
		ta.moveRow(-max(page-1, 1))
	case "pgdown":
		ta.moveRow(max(page-1, 1))
	case "home", "ctrl+a":
		// Primero al inicio del texto (después de la sangría), luego a la columna 0.
		lead := 0
		for lead < len(l) && l[lead] == ' ' {
			lead++
		}
		if ta.col == lead {
			lead = 0
		}
		ta.col = lead
	case "end", "ctrl+e":
		ta.col = len(l)
	case "ctrl+home":
		ta.row, ta.col = 0, 0
	case "ctrl+end":
		ta.row = len(ta.lines) - 1
		ta.col = len(ta.cur())
	case "alt+left", "ctrl+left":
		in := input{r: l, pos: ta.col}
		ta.col = in.wordStart()
	case "alt+right", "ctrl+right":
		for ta.col < len(l) && !isWord(l[ta.col]) {
			ta.col++
		}
		for ta.col < len(l) && isWord(l[ta.col]) {
			ta.col++
		}
	case "enter":
		ta.newline()
	case "tab":
		ta.insert(jsonIndent)
	case "shift+tab":
		// Quita un nivel de sangría a la línea.
		n := 0
		for n < len(jsonIndent) && n < len(l) && l[n] == ' ' {
			n++
		}
		ta.lines[ta.row] = l[n:]
		ta.col = max(ta.col-n, 0)
	case "backspace", "ctrl+h":
		switch {
		case ta.col > 0:
			// En la sangría borra un nivel completo.
			n := 1
			if strings.TrimLeft(string(l[:ta.col]), " ") == "" {
				n = (ta.col-1)%len(jsonIndent) + 1
			}
			ta.lines[ta.row] = append(l[:ta.col-n:ta.col-n], l[ta.col:]...)
			ta.col -= n
		case ta.row > 0:
			prev := ta.lines[ta.row-1]
			ta.col = len(prev)
			ta.lines[ta.row-1] = append(append([]rune(nil), prev...), l...)
			ta.lines = append(ta.lines[:ta.row], ta.lines[ta.row+1:]...)
			ta.row--
		}
	case "delete", "ctrl+d":
		switch {
		case ta.col < len(l):
			ta.lines[ta.row] = append(l[:ta.col:ta.col], l[ta.col+1:]...)
		case ta.row < len(ta.lines)-1:
			ta.lines[ta.row] = append(append([]rune(nil), l...), ta.lines[ta.row+1]...)
			ta.lines = append(ta.lines[:ta.row+1], ta.lines[ta.row+2:]...)
		}
	case "ctrl+w", "alt+backspace", "ctrl+backspace":
		in := input{r: l, pos: ta.col}
		s := in.wordStart()
		ta.lines[ta.row] = append(l[:s:s], l[ta.col:]...)
		ta.col = s
	case "ctrl+u":
		ta.lines[ta.row] = append([]rune(nil), l[ta.col:]...)
		ta.col = 0
	case "ctrl+k":
		ta.lines[ta.row] = l[:ta.col]
	case "space":
		ta.insert(" ")
	default:
		if k.Text == "" || k.Mod&(tea.ModCtrl|tea.ModAlt) != 0 {
			return false
		}
		ta.insert(k.Text)
	}
	return true
}

func (ta *textArea) moveRow(d int) {
	ta.row = min(max(ta.row+d, 0), len(ta.lines)-1)
	ta.col = min(ta.col, len(ta.cur()))
}

// scroll ajusta la primera línea visible para que el cursor se vea.
func (ta *textArea) scroll(h int) {
	if ta.row < ta.top {
		ta.top = ta.row
	}
	if ta.row >= ta.top+h {
		ta.top = ta.row - h + 1
	}
	ta.top = min(max(ta.top, 0), max(len(ta.lines)-h, 0))
}

// --- JSON --------------------------------------------------------------------

// prettyJSON formatea s con sangría de dos espacios; si no es JSON válido lo
// devuelve igual. Conserva el orden de las llaves y los números tal cual.
func prettyJSON(s string) string {
	var b bytes.Buffer
	if err := json.Indent(&b, []byte(strings.TrimSpace(s)), "", jsonIndent); err != nil {
		return s
	}
	return b.String()
}

// compactJSON deja el JSON en una línea, sin espacios de formato: así se
// guarda en la base.
func compactJSON(s string) (string, error) {
	var b bytes.Buffer
	if err := json.Compact(&b, []byte(s)); err != nil {
		return "", jsonProblem(s)
	}
	return b.String(), nil
}

// jsonProblem explica dónde está el error de un JSON inválido (línea y
// columna) en palabras de quien lo escribe; nil si es válido.
func jsonProblem(s string) error {
	if strings.TrimSpace(s) == "" {
		return errors.New("está vacío")
	}
	dec := json.NewDecoder(strings.NewReader(s))
	var v any
	err := dec.Decode(&v)
	if err == nil {
		if _, err2 := dec.Token(); err2 == nil {
			return errors.New("sobra texto después del valor " + at(s, int(dec.InputOffset())))
		}
		return nil
	}
	var se *json.SyntaxError
	switch {
	case errors.As(err, &se):
		msg := se.Error()
		switch {
		case strings.Contains(msg, "unexpected end"):
			msg = "falta cerrar algo (llave, corchete o comillas)"
		case strings.Contains(msg, "looking for beginning of object key"):
			msg = "se esperaba una llave entre comillas"
		case strings.Contains(msg, "after object key:value pair"), strings.Contains(msg, "after array element"):
			msg = "falta una coma o el cierre"
		case strings.Contains(msg, "after object key"):
			msg = "falta «:» después de la llave"
		case strings.Contains(msg, "in string literal"):
			msg = "carácter no válido dentro de un texto"
		default:
			msg = "carácter inesperado"
		}
		return errors.New(msg + " " + at(s, int(se.Offset)))
	case errors.Is(err, io.ErrUnexpectedEOF):
		return errors.New("falta cerrar algo (llave, corchete o comillas)")
	}
	return errors.New("no es JSON válido")
}

// at describe la posición offset (en bytes) como «en la línea L, columna C».
func at(s string, offset int) string {
	offset = min(max(offset, 0), len(s))
	before := s[:offset]
	line := strings.Count(before, "\n") + 1
	col := runeLen(before[strings.LastIndex(before, "\n")+1:])
	return "en la línea " + itoa(line) + ", columna " + itoa(max(col, 1))
}

// jsonColors da el color de cada carácter de una línea de JSON: llaves,
// textos, números y literales. Se calcula sobre la línea completa, para que
// el cursor o el recorte a lo ancho no cambien cómo se ve cada pieza.
func jsonColors(p theme.Palette, r []rune) []theme.RGB {
	out := make([]theme.RGB, len(r))
	paint := func(i, j int, c theme.RGB) {
		for ; i < j; i++ {
			out[i] = c
		}
	}
	for i := 0; i < len(r); {
		c := r[i]
		j := i + 1
		switch {
		case c == '"':
			for j < len(r) && r[j] != '"' {
				if r[j] == '\\' {
					j++
				}
				j++
			}
			j = min(j+1, len(r))
			k := j
			for k < len(r) && r[k] == ' ' {
				k++
			}
			if k < len(r) && r[k] == ':' {
				paint(i, j, p.Sky)
			} else {
				paint(i, j, p.Sage)
			}
		case c == '-' || c >= '0' && c <= '9':
			for j < len(r) && strings.ContainsRune("0123456789.eE+-", r[j]) {
				j++
			}
			paint(i, j, p.Gold)
		case c >= 'a' && c <= 'z':
			for j < len(r) && r[j] >= 'a' && r[j] <= 'z' {
				j++
			}
			paint(i, j, p.Coral)
		case strings.ContainsRune("{}[]:,", c):
			paint(i, j, p.Faint)
		default:
			paint(i, j, p.Text)
		}
		i = j
	}
	return out
}

// jsonPaint dibuja r[from:to] con sus colores; caret (si está en el rango o
// justo al final) es dónde va el cursor, -1 sin cursor.
func jsonPaint(t theme.Theme, r []rune, colors []theme.RGB, from, to, caret int, bg theme.RGB) string {
	var b strings.Builder
	for i := from; i < to; {
		if i == caret {
			b.WriteString(theme.Fg(t.P.Amber).Background(bg).Bold(true).Render(theme.GlyphCaret))
		}
		j := i + 1
		for j < to && colors[j] == colors[i] && j != caret {
			j++
		}
		b.WriteString(theme.Fg(colors[i]).Background(bg).Render(string(r[i:j])))
		i = j
	}
	if caret == to {
		b.WriteString(theme.Fg(t.P.Amber).Background(bg).Bold(true).Render(theme.GlyphCaret))
	}
	return b.String()
}

// --- Editor de JSON ----------------------------------------------------------

// jsonKey atiende las teclas del editor cuando la columna es JSON: Enter
// parte la línea, ctrl+s deja el valor, ctrl+f lo formatea.
func (e *editor) jsonKey(m *Model, v *tableView, k tea.KeyPressMsg) tea.Cmd {
	switch k.String() {
	case "esc":
		m.edit = nil
	case "ctrl+s", "alt+enter":
		if e.readOnly {
			m.edit = nil
			return nil
		}
		if !e.commit(m, v) {
			return nil
		}
		if e.chain {
			e.next(m, v, 1)
		} else {
			m.edit = nil
		}
	case "ctrl+n":
		if e.readOnly {
			return nil
		}
		if !e.nullable {
			m.notify(v.schema.Columns[e.col].Name+" no acepta NULL", toastWarn)
			return nil
		}
		e.null, e.area = true, newTextArea("")
		if e.commit(m, v) {
			m.edit = nil
		}
	case "ctrl+f", "ctrl+l":
		if e.readOnly {
			return nil
		}
		if err := jsonProblem(e.area.value()); err != nil {
			m.notify("No se puede formatear: "+err.Error(), toastWarn)
			return nil
		}
		row := e.area.row
		e.area.set(prettyJSON(e.area.value()))
		e.area.row = min(row, len(e.area.lines)-1)
	default:
		if e.readOnly {
			// Solo se recorre: también con j k g G, y Enter o q cierran.
			key := k.String()
			switch key {
			case "enter", "q":
				m.edit = nil
			case "k", "j", "g", "G":
				key = map[string]string{"k": "up", "j": "down", "g": "ctrl+home", "G": "ctrl+end"}[key]
				fallthrough
			case "up", "down", "left", "right", "pgup", "pgdown", "home", "end", "ctrl+home", "ctrl+end":
				e.area.key(tea.KeyPressMsg(tea.Key{Code: navCodes[key], Mod: navMods[key]}), e.areaH)
			}
			return nil
		}
		if e.area.key(k, e.areaH) {
			e.null = false
		}
	}
	return nil
}

var navCodes = map[string]rune{
	"up": tea.KeyUp, "down": tea.KeyDown, "left": tea.KeyLeft, "right": tea.KeyRight,
	"pgup": tea.KeyPgUp, "pgdown": tea.KeyPgDown, "home": tea.KeyHome, "end": tea.KeyEnd,
	"ctrl+home": tea.KeyHome, "ctrl+end": tea.KeyEnd,
}

var navMods = map[string]tea.KeyMod{"ctrl+home": tea.ModCtrl, "ctrl+end": tea.ModCtrl}

// jsonLayout arma la ventana grande del editor de JSON, centrada.
func (e *editor) jsonLayout(m *Model) (lines []string, x, y int) {
	t := m.th
	p := t.P
	v := m.view()
	c := v.schema.Columns[e.col]
	width := min(max(m.w*3/4, 60), m.w-4, 120)
	inner := width - 4
	// Alto: lo que pida el texto, sin pasar del alto disponible.
	const chrome = 10 // horizonte, título, estado, pistas y márgenes
	maxH := max(m.h-chrome-2, 3)
	h := min(max(len(e.area.lines), 6), maxH)
	e.areaH = h
	e.area.scroll(h)

	var info []string
	info = append(info, c.Type)
	if c.Nullable {
		info = append(info, "admite NULL")
	} else {
		info = append(info, "obligatoria")
	}
	if e.readOnly {
		info = append(info, "solo lectura")
	}
	head := t.Bright.Render(c.Name) + "  " + t.Faint.Render(cut(strings.Join(info, " · "), inner-runeLen(c.Name)-2))

	gutter := len(itoa(len(e.area.lines))) + 1
	textW := max(inner-gutter-1, 8)
	bg := p.Raised
	body := []string{head, ""}
	caret := theme.Fg(p.Amber).Background(bg).Bold(true).Render(theme.GlyphCaret)
	for i := e.area.top; i < e.area.top+h; i++ {
		num := ""
		var text string
		if i < len(e.area.lines) {
			num = itoa(i + 1)
			l := e.area.lines[i]
			// Recorre a lo ancho para que el cursor se vea en líneas largas.
			start := 0
			if i == e.area.row && e.area.col > textW-1 {
				start = e.area.col - (textW - 1)
			}
			colors := jsonColors(p, l)
			switch {
			case i == e.area.row && !e.readOnly:
				// El cursor ocupa una columna.
				end := min(len(l), start+textW-1)
				text = jsonPaint(t, l, colors, start, end, min(e.area.col, end), bg)
			case len(l)-start > textW:
				text = jsonPaint(t, l, colors, start, start+textW-1, -1, bg) +
					theme.Fg(p.Faint).Background(bg).Render(theme.GlyphMore)
			default:
				text = jsonPaint(t, l, colors, start, len(l), -1, bg)
			}
		}
		if i == 0 && e.null && e.area.empty() {
			text = caret + theme.Fg(p.Faint).Background(bg).Italic(true).Render("NULL")
		}
		numSt := t.Faint
		if i == e.area.row {
			numSt = t.Muted
		}
		line := numSt.Render(align(num, gutter-1, true)) + " " + fx.Fill(" "+text, bg, textW+1)
		body = append(body, line)
	}
	// Estado: válido o dónde está el error, y cuántas líneas hay.
	status := ""
	switch {
	case e.null && e.area.empty():
		status = t.Faint.Render("NULL")
	default:
		if err := jsonProblem(e.area.value()); err != nil {
			status = t.Danger.Render(theme.GlyphError + " " + cut(err.Error(), inner-20))
		} else {
			status = t.Success.Render(theme.GlyphCheck + " JSON válido")
		}
	}
	pos := t.Faint.Render("línea " + itoa(e.area.row+1) + "/" + itoa(len(e.area.lines)))
	body = append(body, "", spread(status, pos, inner))

	var hints []string
	switch {
	case e.readOnly:
		hints = []string{"↑↓", "recorrer", "esc", "cerrar"}
	default:
		done := "listo"
		if e.chain {
			done = "siguiente"
		}
		hints = []string{"ctrl+s", done, "esc", "cancelar", "ctrl+f", "formatear"}
		if e.nullable {
			hints = append(hints, "ctrl+n", "NULL")
		}
	}
	lines = m.card("", body, t.Hints(hints...), width)
	x = (m.w - width) / 2
	y = max((m.h-len(lines))/2-1, 1)
	return lines, x, y
}
