// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package fx

import (
	"math"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/Abdiel130/sqlark/internal/theme"
)

// --- Horizonte ---------------------------------------------------------------

// Horizon es la línea de marca: un trazo que brilla en ámbar alrededor de un
// punto (el sol) y se apaga hacia los extremos. El splash la dibuja centrada;
// la pantalla principal la usa como línea bajo el encabezado, con el brillo a
// la izquierda. La transición entre ambas solo mueve Anchor y Spread, así el
// horizonte del arranque se convierte, literalmente, en el del encabezado.
type Horizon struct {
	Anchor float64 // posición del brillo, 0..1 del ancho
	Spread float64 // alcance del brillo, fracción del ancho
	Reach  float64 // cuánto de la línea está trazado, 0..1 desde Anchor
}

// HeaderHorizon es el horizonte en reposo de la pantalla principal.
var HeaderHorizon = Horizon{Anchor: 0.02, Spread: 0.45, Reach: 1}

// SplashHorizon es el horizonte completo del arranque.
var SplashHorizon = Horizon{Anchor: 0.5, Spread: 0.32, Reach: 1}

// MixHorizon interpola entre dos horizontes.
func MixHorizon(a, b Horizon, t float64) Horizon {
	return Horizon{Lerp(a.Anchor, b.Anchor, t), Lerp(a.Spread, b.Spread, t), Lerp(a.Reach, b.Reach, t)}
}

// Draw traza el horizonte en la fila y del lienzo.
func (h Horizon) Draw(c *Canvas, y int, p theme.Palette) {
	w := c.W
	if w <= 0 {
		return
	}
	ax := h.Anchor * float64(w-1)
	// La línea crece desde el ancla hacia ambos lados hasta cubrir todo el ancho.
	reach := h.Reach * math.Max(ax, float64(w-1)-ax)
	spread := math.Max(h.Spread*float64(w), 1)
	for x := range w {
		d := math.Abs(float64(x) - ax)
		if d > reach+0.5 {
			continue
		}
		glow := 1 - smoothstep(d/spread)
		col := p.Line.Mix(p.Amber, glow)
		if glow > 0.92 {
			col = p.Amber.Mix(p.Bright, (glow-0.92)/0.08*0.6)
		}
		r := []rune(theme.GlyphHorizon)[0]
		if glow > 0.7 {
			r = []rune(theme.GlyphHorizonHi)[0]
		}
		c.Set(x, y, r, col, false)
	}
}

// Line devuelve el horizonte como una línea de texto de ancho w.
func (h Horizon) Line(w int, p theme.Palette) string {
	c := NewCanvas(w, 1)
	h.Draw(c, 0, p)
	return c.Lines()[0]
}

func smoothstep(x float64) float64 {
	x = Clamp(x)
	return x * x * (3 - 2*x)
}

// --- Composición -------------------------------------------------------------

// Fit ajusta un bloque de texto a exactamente w columnas y h filas: recorta lo
// que sobra y rellena con espacios lo que falta.
func Fit(s string, w, h int) []string {
	lines := strings.Split(s, "\n")
	out := make([]string, h)
	for i := range h {
		l := ""
		if i < len(lines) {
			l = lines[i]
		}
		out[i] = PadRight(l, w)
	}
	return out
}

// PadRight recorta o rellena una línea con estilos a exactamente w columnas.
func PadRight(s string, w int) string {
	n := ansi.StringWidth(s)
	if n > w {
		return ansi.Truncate(s, w, "")
	}
	return s + strings.Repeat(" ", w-n)
}

// Overlay coloca el bloque fg sobre las líneas bg, con su esquina superior
// izquierda en (x, y). Las líneas de bg deben medir lo mismo.
func Overlay(bg []string, fg string, x, y int) []string {
	out := append([]string(nil), bg...)
	for i, l := range strings.Split(fg, "\n") {
		row := y + i
		if row < 0 || row >= len(out) {
			continue
		}
		base := out[row]
		bw := ansi.StringWidth(base)
		lw := ansi.StringWidth(l)
		left := PadRight(ansi.Truncate(base, max(x, 0), ""), max(x, 0))
		right := ""
		if x+lw < bw {
			right = ansi.TruncateLeft(base, x+lw, "")
		}
		out[row] = left + "\x1b[m" + l + "\x1b[m" + right
	}
	return out
}

// Dim apaga un bloque: le quita sus colores y lo pinta de un solo tono. Se usa
// detrás de las ventanas flotantes para que la atención se quede en ellas.
func Dim(lines []string, c theme.RGB) []string {
	st := theme.Fg(c)
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = st.Render(ansi.Strip(l))
	}
	return out
}

// Fill pinta el fondo de una línea con estilos y la ajusta a w columnas. Los
// estilos internos reinician el fondo al cerrar; Fill lo vuelve a poner después
// de cada reinicio para que la franja quede pareja (fila seleccionada, tarjetas).
func Fill(s string, bg theme.RGB, w int) string {
	seq := "48;2;" + strconv.Itoa(int(bg.R)) + ";" + strconv.Itoa(int(bg.G)) + ";" + strconv.Itoa(int(bg.B))
	s = PadRight(s, w)
	s = strings.ReplaceAll(s, "\x1b[m", "\x1b[0;"+seq+"m")
	s = strings.ReplaceAll(s, "\x1b[0m", "\x1b[0;"+seq+"m")
	s = strings.ReplaceAll(s, "\x1b[0;38;", "\x1b[0;"+seq+";38;")
	s = strings.ReplaceAll(s, "\x1b[0;1;38;", "\x1b[0;1;"+seq+";38;")
	return "\x1b[" + seq + "m" + s + "\x1b[m"
}
