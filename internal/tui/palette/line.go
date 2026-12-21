// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package palette

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/Abdiel130/sqlark/internal/theme"
	"github.com/Abdiel130/sqlark/internal/tui/fx"
)

// line es un campo de una línea (la búsqueda y el valor de un ajuste).
type line struct {
	r   []rune
	pos int
}

func (l *line) value() string { return string(l.r) }

func (l *line) set(s string) {
	l.r = []rune(s)
	l.pos = len(l.r)
}

// key atiende la edición; false si la tecla no es de escribir.
func (l *line) key(k tea.KeyPressMsg) bool {
	switch k.String() {
	case "left", "ctrl+b":
		l.pos = max(l.pos-1, 0)
	case "right", "ctrl+f":
		l.pos = min(l.pos+1, len(l.r))
	case "home", "ctrl+a":
		l.pos = 0
	case "end", "ctrl+e":
		l.pos = len(l.r)
	case "backspace", "ctrl+h":
		if l.pos > 0 {
			l.r = append(l.r[:l.pos-1:l.pos-1], l.r[l.pos:]...)
			l.pos--
		}
	case "delete", "ctrl+d":
		if l.pos < len(l.r) {
			l.r = append(l.r[:l.pos:l.pos], l.r[l.pos+1:]...)
		}
	case "ctrl+u":
		l.r = append([]rune(nil), l.r[l.pos:]...)
		l.pos = 0
	case "ctrl+k":
		l.r = l.r[:l.pos]
	case "ctrl+w", "alt+backspace", "ctrl+backspace":
		s := l.pos
		for s > 0 && l.r[s-1] == ' ' {
			s--
		}
		for s > 0 && l.r[s-1] != ' ' {
			s--
		}
		l.r = append(l.r[:s:s], l.r[l.pos:]...)
		l.pos = s
	case "space":
		l.insert(" ")
	default:
		if k.Text == "" || k.Mod&(tea.ModCtrl|tea.ModAlt) != 0 {
			return false
		}
		l.insert(k.Text)
	}
	return true
}

func (l *line) insert(s string) {
	r := []rune(s)
	l.r = append(l.r[:l.pos:l.pos], append(r, l.r[l.pos:]...)...)
	l.pos += len(r)
}

// view dibuja el campo en w columnas sobre el fondo bg.
func (l *line) view(th theme.Theme, w int, focused bool, placeholder string, bg theme.RGB) string {
	p := th.P
	if w <= 0 {
		return ""
	}
	text := theme.Fg(p.Bright).Background(bg)
	faint := theme.Fg(p.Faint).Background(bg)
	if !focused {
		if len(l.r) == 0 {
			return fx.Fill(faint.Render(cut(placeholder, w)), bg, w)
		}
		return fx.Fill(text.Render(cut(string(l.r), w)), bg, w)
	}
	caret := theme.Fg(p.Amber).Background(bg).Bold(true).Render(theme.GlyphCaret)
	room := w - 1
	start := max(l.pos-room, 0)
	end := min(len(l.r), start+room)
	before, after := string(l.r[start:l.pos]), string(l.r[l.pos:end])
	s := text.Render(before) + caret + text.Render(after)
	if len(l.r) == 0 && placeholder != "" {
		s += faint.Render(cut(placeholder, w-1))
	}
	return fx.Fill(s, bg, w)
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

func runeLen(s string) int { return len([]rune(s)) }

func itoa(n int) string { return strconv.Itoa(n) }

// lipWidth es el ancho visible de un texto con estilos.
func lipWidth(s string) int { return lipgloss.Width(s) }

// wrap parte un texto en líneas de hasta w columnas, entre palabras.
func wrap(s string, w int) []string {
	var out []string
	cur := ""
	for _, word := range strings.Fields(s) {
		switch {
		case cur == "":
			cur = word
		case runeLen(cur)+1+runeLen(word) <= w:
			cur += " " + word
		default:
			out = append(out, cur)
			cur = word
		}
	}
	if cur != "" {
		out = append(out, cur)
	}
	return out
}
