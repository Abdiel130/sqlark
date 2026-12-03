// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

// Package fx reúne las piezas comunes de movimiento y composición de la TUI:
// un lienzo de celdas para animaciones cuadro a cuadro, curvas de suavizado,
// el horizonte de marca y la superposición de ventanas flotantes.
//
// Todo aquí es puro (sin estado global ni reloj): cada cuadro se calcula a
// partir del tiempo transcurrido, así las animaciones se pueden probar.
package fx

import (
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/Abdiel130/sqlark/internal/theme"
)

// --- Suavizado ---------------------------------------------------------------

// Clamp limita t a 0..1.
func Clamp(t float64) float64 { return math.Max(0, math.Min(1, t)) }

// Progress devuelve el avance (0..1) de un tramo que empieza en start y dura d.
func Progress(now, start, d time.Duration) float64 {
	if d <= 0 {
		if now >= start {
			return 1
		}
		return 0
	}
	return Clamp(float64(now-start) / float64(d))
}

// OutCubic frena al final.
func OutCubic(t float64) float64 { t = Clamp(t); return 1 - math.Pow(1-t, 3) }

// InCubic arranca lento y acelera.
func InCubic(t float64) float64 { t = Clamp(t); return t * t * t }

// InOutCubic arranca y frena suave.
func InOutCubic(t float64) float64 {
	t = Clamp(t)
	if t < 0.5 {
		return 4 * t * t * t
	}
	return 1 - math.Pow(-2*t+2, 3)/2
}

// OutBack se pasa un poco de largo y regresa, como un resorte corto.
func OutBack(t float64) float64 {
	t = Clamp(t)
	const c1 = 1.70158
	const c3 = c1 + 1
	return 1 + c3*math.Pow(t-1, 3) + c1*math.Pow(t-1, 2)
}

// Lerp interpola entre a y b.
func Lerp(a, b, t float64) float64 { return a + (b-a)*t }

// --- Lienzo ------------------------------------------------------------------

// Cell es una celda del lienzo. Las celdas vacías (Rune 0) se dibujan como espacio.
type Cell struct {
	Rune rune
	FG   theme.RGB
	Bold bool
}

// Canvas es una rejilla de celdas de ancho 1 que se convierte en texto ANSI.
type Canvas struct {
	W, H  int
	cells []Cell
}

// NewCanvas crea un lienzo vacío.
func NewCanvas(w, h int) *Canvas {
	w, h = max(w, 0), max(h, 0)
	return &Canvas{W: w, H: h, cells: make([]Cell, w*h)}
}

// Set pinta una celda; fuera de los límites no hace nada.
func (c *Canvas) Set(x, y int, r rune, fg theme.RGB, bold bool) {
	if x < 0 || y < 0 || x >= c.W || y >= c.H {
		return
	}
	c.cells[y*c.W+x] = Cell{Rune: r, FG: fg, Bold: bold}
}

// At devuelve la celda en (x, y); fuera de los límites, una vacía.
func (c *Canvas) At(x, y int) Cell {
	if x < 0 || y < 0 || x >= c.W || y >= c.H {
		return Cell{}
	}
	return c.cells[y*c.W+x]
}

// Text escribe una cadena (de runas de ancho 1) desde (x, y).
func (c *Canvas) Text(x, y int, s string, fg theme.RGB, bold bool) {
	for _, r := range s {
		c.Set(x, y, r, fg, bold)
		x++
	}
}

// Lines devuelve una línea de texto ANSI por fila. Agrupa las celdas contiguas
// con el mismo estilo para emitir pocas secuencias.
func (c *Canvas) Lines() []string {
	out := make([]string, c.H)
	var b strings.Builder
	for y := range c.H {
		b.Reset()
		var cur Cell
		styled := false
		for x := range c.W {
			cell := c.cells[y*c.W+x]
			if cell.Rune == 0 || cell.Rune == ' ' {
				if styled {
					b.WriteString("\x1b[m")
					styled = false
				}
				b.WriteByte(' ')
				continue
			}
			if !styled || cell.FG != cur.FG || cell.Bold != cur.Bold {
				b.WriteString(sgr(cell))
				cur, styled = cell, true
			}
			b.WriteRune(cell.Rune)
		}
		if styled {
			b.WriteString("\x1b[m")
		}
		out[y] = b.String()
	}
	return out
}

// String devuelve el lienzo completo, una fila por línea.
func (c *Canvas) String() string { return strings.Join(c.Lines(), "\n") }

func sgr(c Cell) string {
	var b strings.Builder
	b.WriteString("\x1b[0;")
	if c.Bold {
		b.WriteString("1;")
	}
	b.WriteString("38;2;")
	b.WriteString(strconv.Itoa(int(c.FG.R)))
	b.WriteByte(';')
	b.WriteString(strconv.Itoa(int(c.FG.G)))
	b.WriteByte(';')
	b.WriteString(strconv.Itoa(int(c.FG.B)))
	b.WriteByte('m')
	return b.String()
}
