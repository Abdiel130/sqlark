// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package fx

import (
	"math"

	"github.com/charmbracelet/x/ansi"

	"github.com/Abdiel130/sqlark/internal/theme"
)

// Split es la transición para entrar a una base: la pantalla se abre como un
// telón desde la fila elegida. Lo de arriba sube, lo de abajo baja (los dos
// ya apagados, porque la atención pasa a lo nuevo) y en medio aparece la
// pantalla nueva, en su lugar, enmarcada por dos horizontes que brillan
// alrededor de anchor (0..1 del ancho) y se apagan al llegar a las orillas.
//
// t=0 es from intacta; t=1 es to completa. Para salir se recorre al revés,
// así la pantalla vuelve a cerrarse sobre la misma fila. from y to deben
// medir lo mismo (h líneas de w columnas).
func Split(from, to []string, pivot int, anchor, t float64, p theme.Palette) []string {
	h := min(len(from), len(to))
	if h == 0 {
		return nil
	}
	e := Clamp(t)
	switch {
	case e <= 0:
		return append([]string(nil), from[:h]...)
	case e >= 1:
		return append([]string(nil), to[:h]...)
	}
	pivot = min(max(pivot, 0), h-1)
	top := int(math.Round(float64(pivot) * (1 - e)))
	bot := int(math.Round(float64(pivot) + float64(h-pivot)*e))
	up, down := pivot-top, bot-pivot

	old := Dim(from[:h], p.Faint.Mix(p.Line, e))
	out := make([]string, h)
	for y := range h {
		switch {
		case y < top:
			out[y] = old[min(y+up, h-1)]
		case y >= bot:
			out[y] = old[max(y-down, 0)]
		default:
			out[y] = to[y]
		}
	}
	// Los bordes del corte: horizontes que crecen desde el ancla.
	if e < 0.92 && bot-top >= 2 {
		w := ansi.StringWidth(to[0])
		hz := Horizon{Anchor: anchor, Spread: 0.3, Reach: OutCubic(e * 1.6)}
		out[top] = hz.Line(w, p)
		out[bot-1] = hz.Line(w, p)
	}
	return out
}
