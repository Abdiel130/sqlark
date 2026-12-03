// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package splash

// Tipografía propia del logotipo: minúsculas en una rejilla de 9 filas de
// píxeles (2 de ascendente, 5 de altura de x y 2 de descendente). Cada píxel
// encendido es una partícula del arranque.
const logoRows = 9

var glyphs = map[rune][logoRows]string{
	's': {"", "", ".####", "#....", ".###.", "....#", "####.", "", ""},
	'q': {"", "", ".####", "#...#", "#...#", "#...#", ".####", "....#", "....#"},
	'l': {"##.", ".#.", ".#.", ".#.", ".#.", ".#.", ".##", "", ""},
	'a': {"", "", ".###.", "....#", ".####", "#...#", ".####", "", ""},
	'r': {"", "", "#.##", "##..", "#...", "#...", "#...", "", ""},
	'k': {"#...", "#...", "#..#", "#.#.", "##..", "#.#.", "#..#", "", ""},
}

// pixel es un píxel encendido del logotipo, en coordenadas de la rejilla.
type pixel struct{ x, y int }

// logoPixels devuelve los píxeles de la palabra y su ancho total en píxeles.
func logoPixels(word string) ([]pixel, int) {
	var px []pixel
	x := 0
	for i, r := range word {
		g := glyphs[r]
		w := 0
		for y, row := range g {
			w = max(w, len(row))
			for dx, c := range row {
				if c == '#' {
					px = append(px, pixel{x + dx, y})
				}
			}
		}
		x += w
		if i < len(word)-1 {
			x++ // un píxel de separación entre letras
		}
	}
	return px, x
}
