// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package ddlform

import (
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"

	"github.com/Abdiel130/sqlark/internal/theme"
	"github.com/Abdiel130/sqlark/internal/tui/fx"
)

// input es un campo de texto de una línea con cursor.
type input struct {
	r   []rune
	pos int
}

func newInput(s string) input {
	r := []rune(s)
	return input{r: r, pos: len(r)}
}

func (in *input) value() string { return string(in.r) }

func (in *input) insert(s string) {
	s = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ", "\t", " ").Replace(s)
	add := []rune(s)
	r := make([]rune, 0, len(in.r)+len(add))
	r = append(r, in.r[:in.pos]...)
	r = append(r, add...)
	r = append(r, in.r[in.pos:]...)
	in.r = r
	in.pos += len(add)
}

// key aplica una tecla de edición; devuelve true si la usó.
func (in *input) key(k tea.KeyPressMsg) bool {
	switch k.String() {
	case "left", "ctrl+b":
		in.pos = max(in.pos-1, 0)
	case "right", "ctrl+f":
		in.pos = min(in.pos+1, len(in.r))
	case "home", "ctrl+a":
		in.pos = 0
	case "end", "ctrl+e":
		in.pos = len(in.r)
	case "backspace", "ctrl+h":
		if in.pos > 0 {
			in.r = append(in.r[:in.pos-1:in.pos-1], in.r[in.pos:]...)
			in.pos--
		}
	case "delete", "ctrl+d":
		if in.pos < len(in.r) {
			in.r = append(in.r[:in.pos:in.pos], in.r[in.pos+1:]...)
		}
	case "ctrl+w", "alt+backspace", "ctrl+backspace":
		s := in.pos
		for s > 0 && !isWord(in.r[s-1]) {
			s--
		}
		for s > 0 && isWord(in.r[s-1]) {
			s--
		}
		in.r = append(in.r[:s:s], in.r[in.pos:]...)
		in.pos = s
	case "ctrl+u":
		in.r = append([]rune(nil), in.r[in.pos:]...)
		in.pos = 0
	case "space":
		in.insert(" ")
	default:
		if k.Text == "" || k.Mod&(tea.ModCtrl|tea.ModAlt) != 0 {
			return false
		}
		in.insert(k.Text)
	}
	return true
}

func isWord(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

// view dibuja el campo en w columnas sobre bg. Con foco muestra el cursor y
// la sugerencia (ghost) apagada después del texto.
func (in *input) view(th theme.Theme, w int, focused bool, placeholder, ghost string, bg theme.RGB) string {
	p := th.P
	if w <= 0 {
		return ""
	}
	base := theme.Fg(p.Text).Background(bg)
	faint := theme.Fg(p.Faint).Background(bg)
	if len(in.r) == 0 && !focused {
		return fx.PadRight(faint.Render(cut(placeholder, w)), w)
	}
	if !focused {
		return fx.PadRight(base.Render(cut(string(in.r), w)), w)
	}
	caret := theme.Fg(p.Amber).Background(bg).Bold(true).Render(theme.GlyphCaret)
	room := w - 1
	start := 0
	if in.pos > room {
		start = in.pos - room
	}
	end := min(len(in.r), start+room)
	before := string(in.r[start:in.pos])
	after := string(in.r[in.pos:end])
	bright := theme.Fg(p.Bright).Background(bg)
	s := bright.Render(before) + caret + bright.Render(after)
	used := len([]rune(before)) + 1 + len([]rune(after))
	switch {
	case len(in.r) == 0 && placeholder != "":
		s += faint.Render(cut(placeholder, w-used))
	case ghost != "" && in.pos == len(in.r):
		s += faint.Render(cut(ghost, w-used))
	}
	return fx.PadRight(s, w)
}

// cut recorta s a w columnas con «…».
func cut(s string, w int) string {
	r := []rune(s)
	switch {
	case w <= 0:
		return ""
	case len(r) <= w:
		return s
	case w == 1:
		return theme.GlyphMore
	}
	return string(r[:w-1]) + theme.GlyphMore
}

// pad rellena con espacios a w columnas (texto sin estilos).
func pad(s string, w int) string {
	s = cut(s, w)
	if n := len([]rune(s)); n < w {
		s += strings.Repeat(" ", w-n)
	}
	return s
}

// wrap parte un texto en renglones de hasta w columnas, entre palabras.
func wrap(s string, w int) []string {
	if w <= 4 {
		return []string{s}
	}
	var out []string
	for _, para := range strings.Split(s, "\n") {
		line := ""
		for _, word := range strings.Fields(para) {
			switch {
			case line == "":
				line = word
			case len([]rune(line))+1+len([]rune(word)) <= w:
				line += " " + word
			default:
				out = append(out, line)
				line = word
			}
		}
		out = append(out, line)
	}
	return out
}

// remainder devuelve lo que falta para completar prefix con la primera
// opción que empieza igual (sin distinguir mayúsculas).
func remainder(prefix string, options []string) string {
	if prefix == "" {
		return ""
	}
	lp := strings.ToLower(prefix)
	for _, o := range options {
		if len(o) > len(prefix) && strings.HasPrefix(strings.ToLower(o), lp) {
			return o[len(prefix):]
		}
	}
	return ""
}
