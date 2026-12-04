// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

// Package theme es la identidad visual de sqlark: paleta «Alba», estilos
// semánticos, glifos y el color de cada motor de base de datos. La interfaz
// nunca escribe un color a mano: siempre lo pide aquí (ver docs/identidad.md).
package theme

import (
	"fmt"
	"math"
)

// RGB es un color de 24 bits. Implementa color.Color, así que se pasa directo
// a los estilos; además sabe mezclarse, que es lo que usan las animaciones.
type RGB struct{ R, G, B uint8 }

// Hex convierte "#rrggbb" en RGB. Entra en pánico con un valor inválido: solo
// se usa con constantes de la paleta, revisadas por las pruebas.
func Hex(s string) RGB {
	var c RGB
	if _, err := fmt.Sscanf(s, "#%02x%02x%02x", &c.R, &c.G, &c.B); err != nil || len(s) != 7 {
		panic("theme: color inválido " + s)
	}
	return c
}

// RGBA implementa color.Color.
func (c RGB) RGBA() (r, g, b, a uint32) {
	return uint32(c.R) * 0x101, uint32(c.G) * 0x101, uint32(c.B) * 0x101, 0xffff
}

// String devuelve el color como "#rrggbb".
func (c RGB) String() string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }

// Mix mezcla c con o: t=0 es c, t=1 es o.
func (c RGB) Mix(o RGB, t float64) RGB {
	t = math.Max(0, math.Min(1, t))
	m := func(a, b uint8) uint8 { return uint8(math.Round(float64(a) + (float64(b)-float64(a))*t)) }
	return RGB{m(c.R, o.R), m(c.G, o.G), m(c.B, o.B)}
}

// Ramp devuelve el color en la posición t (0..1) de un degradado con varias paradas.
func Ramp(t float64, stops ...RGB) RGB {
	switch {
	case len(stops) == 0:
		return RGB{}
	case len(stops) == 1 || t <= 0:
		return stops[0]
	case t >= 1:
		return stops[len(stops)-1]
	}
	seg := t * float64(len(stops)-1)
	i := int(seg)
	return stops[i].Mix(stops[i+1], seg-float64(i))
}
