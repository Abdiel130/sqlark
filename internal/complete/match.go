// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package complete

import (
	"unicode"
	"unicode/utf8"
)

// Calidad de una coincidencia: entre más alta, más arriba en la lista.
const (
	matchExact   = 1000
	matchPrefix  = 900
	matchSegment = 700 // empieza una parte del nombre: «mail» en «user_email»
	matchContain = 500
	matchFuzzy   = 300 // las letras en orden, con saltos: «usid» en «user_id»
)

// Match compara lo escrito (pattern) con label sin distinguir mayúsculas.
// Devuelve qué tan bien coincide (0 si no coincide; con pattern vacío
// coincide todo con 1) y las posiciones, en runas, de las letras de label
// que coinciden, para resaltarlas.
func Match(pattern, label string) (int, []int) {
	if pattern == "" {
		return 1, nil
	}
	p := lowerRunes(pattern)
	l := lowerRunes(label)
	if len(p) > len(l) {
		return 0, nil
	}
	if i := index(l, p, 0); i >= 0 {
		pos := span(i, len(p))
		switch {
		case i == 0 && len(p) == len(l):
			return matchExact, pos
		case i == 0:
			// Entre más corto el nombre, más se parece a lo escrito.
			return matchPrefix - min(len(l)-len(p), 99), pos
		}
		// La primera vez que empieza una parte del nombre vale más que una
		// coincidencia a la mitad de una palabra.
		for j := i; j >= 0; j = index(l, p, j+1) {
			if boundary(l, j) {
				return matchSegment - min(j, 99), span(j, len(p))
			}
		}
		return matchContain - min(i, 99), pos
	}
	// Letras en orden: se prefieren los inicios de cada parte.
	pos := make([]int, 0, len(p))
	score := matchFuzzy
	j := 0
	for i, c := range p {
		found := -1
		// Primero en un inicio de parte, luego en cualquier lugar.
		for k := j; k < len(l); k++ {
			if l[k] == c && boundary(l, k) {
				found = k
				break
			}
		}
		if found < 0 {
			for k := j; k < len(l); k++ {
				if l[k] == c {
					found = k
					break
				}
			}
		}
		if found < 0 {
			return 0, nil
		}
		switch {
		case boundary(l, found):
			score += 8
		case i > 0 && found == pos[len(pos)-1]+1:
			score += 4
		default:
			score -= min(found-j, 10)
		}
		pos = append(pos, found)
		j = found + 1
	}
	if pos[0] != 0 {
		score -= 20
	}
	return max(score, 1), pos
}

// boundary indica si en l[i] empieza una parte del nombre.
func boundary(l []rune, i int) bool {
	if i == 0 {
		return true
	}
	prev := l[i-1]
	return prev == '_' || prev == '.' || prev == ' ' || prev == '-' || prev == '(' ||
		(unicode.IsDigit(l[i]) && !unicode.IsDigit(prev))
}

func lowerRunes(s string) []rune {
	out := make([]rune, 0, utf8.RuneCountInString(s))
	for _, r := range s {
		out = append(out, unicode.ToLower(r))
	}
	return out
}

func index(l, p []rune, from int) int {
outer:
	for i := from; i+len(p) <= len(l); i++ {
		for k := range p {
			if l[i+k] != p[k] {
				continue outer
			}
		}
		return i
	}
	return -1
}

func span(from, n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = from + i
	}
	return out
}
