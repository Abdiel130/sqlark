// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package dbview

import (
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"

	"github.com/Abdiel130/sqlark/internal/theme"
	"github.com/Abdiel130/sqlark/internal/tui/fx"
)

// input es un campo de texto de una línea con cursor: se mueve con las
// flechas, Inicio y Fin (o ctrl+a / ctrl+e), borra palabras con ctrl+w y
// acepta texto pegado.
type input struct {
	r   []rune
	pos int
}

func newInput(s string) input {
	r := []rune(s)
	return input{r: r, pos: len(r)}
}

func (in *input) value() string { return string(in.r) }

func (in *input) set(s string) { *in = newInput(s) }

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
	case "alt+left", "ctrl+left":
		in.pos = in.wordStart()
	case "alt+right", "ctrl+right":
		for in.pos < len(in.r) && !isWord(in.r[in.pos]) {
			in.pos++
		}
		for in.pos < len(in.r) && isWord(in.r[in.pos]) {
			in.pos++
		}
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
		s := in.wordStart()
		in.r = append(in.r[:s:s], in.r[in.pos:]...)
		in.pos = s
	case "ctrl+u":
		in.r = append([]rune(nil), in.r[in.pos:]...)
		in.pos = 0
	case "ctrl+k":
		in.r = in.r[:in.pos]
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

func (in *input) wordStart() int {
	i := in.pos
	for i > 0 && !isWord(in.r[i-1]) {
		i--
	}
	for i > 0 && isWord(in.r[i-1]) {
		i--
	}
	return i
}

func isWord(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

// word devuelve la palabra que termina en el cursor (para completar).
func (in *input) word() string {
	if in.pos != len(in.r) {
		return ""
	}
	i := in.pos
	for i > 0 && isWord(in.r[i-1]) {
		i--
	}
	return string(in.r[i:in.pos])
}

// view dibuja el campo en w columnas sobre el fondo bg. Con foco muestra el
// cursor y, si hay, la sugerencia (ghost) apagada después del texto. Si el
// texto no cabe, se recorre para que el cursor siempre se vea.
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
	// Ventana visible alrededor del cursor.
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
	used := runeLen(before) + 1 + runeLen(after)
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
