// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package vaultgate

import (
	"math"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/Abdiel130/sqlark/internal/theme"
	"github.com/Abdiel130/sqlark/internal/tui/fx"
)

// renderCRT dibuja el efecto de apagado de televisor CRT al tercer fallo:
//
//	0..240ms   sacudida breve del aviso rojo 3 de 3
//	240..560ms colapso vertical hacia la línea central
//	560..740ms colapso horizontal hacia un punto luminoso central
//	740..900ms decaimiento del punto de fósforo hasta negro
func renderCRT(frozen []string, w, h int, elapsed time.Duration, p theme.Palette) []string {
	if w <= 0 || h <= 0 {
		return nil
	}
	cy := h / 2
	cx := w / 2

	// Fase 1: sacudida corta sobre la escena congelada.
	if elapsed < 240*time.Millisecond {
		k := fx.Progress(elapsed, 0, 240*time.Millisecond)
		shift := int(math.Round(math.Sin(k*math.Pi*8) * (1 - k) * 2))
		out := make([]string, h)
		for y := range h {
			line := ""
			if y < len(frozen) {
				line = frozen[y]
			}
			out[y] = shiftLine(line, shift, w)
		}
		return out
	}

	c := fx.NewCanvas(w, h)

	// Fase 2: colapso vertical hacia una franja brillante en cy.
	if elapsed < 560*time.Millisecond {
		k := fx.InCubic(fx.Progress(elapsed, 240*time.Millisecond, 320*time.Millisecond))
		halfH := fx.Lerp(float64(h)/2, 0.5, k)
		for y := range h {
			dy := math.Abs(float64(y) - float64(cy))
			if dy > halfH {
				continue
			}
			srcY := y
			if halfH > 0 {
				rel := (float64(y) - float64(cy)) / halfH
				srcY = int(math.Round(float64(cy) + rel*float64(h)/2))
			}
			srcY = max(min(srcY, len(frozen)-1), 0)
			if halfH <= 1.2 && y == cy {
				col := p.Amber.Mix(p.Bright, k)
				for x := range w {
					c.Set(x, cy, '━', col, true)
				}
				continue
			}
			plain := []rune(ansi.Strip(frozen[srcY]))
			col := p.Text.Mix(p.Bright, k*0.85)
			if k > 0.7 {
				col = p.Amber.Mix(p.Bright, (k-0.7)/0.3)
			}
			for x := 0; x < w && x < len(plain); x++ {
				if plain[x] != ' ' && plain[x] != 0 {
					c.Set(x, y, plain[x], col, k > 0.5)
				}
			}
		}
		return c.Lines()
	}

	// Fase 3: colapso horizontal de la línea central hacia el centro.
	if elapsed < 740*time.Millisecond {
		k := fx.InCubic(fx.Progress(elapsed, 560*time.Millisecond, 180*time.Millisecond))
		halfW := fx.Lerp(float64(w)/2, 0.5, k)
		for x := range w {
			dx := math.Abs(float64(x) - float64(cx))
			if dx > halfW {
				continue
			}
			r := '━'
			col := p.Bright
			if dx > halfW-1.5 {
				r = '─'
				col = p.Amber.Mix(p.Bright, 0.5)
			}
			c.Set(x, cy, r, col, true)
		}
		return c.Lines()
	}

	// Fase 4: punto central de fósforo que se apaga hasta desaparecer.
	k := fx.Progress(elapsed, 740*time.Millisecond, 160*time.Millisecond)
	switch {
	case k < 0.25:
		c.Set(cx, cy, '◆', p.Bright, true)
	case k < 0.52:
		c.Set(cx, cy, '●', p.Bright.Mix(p.Amber, 0.5), true)
	case k < 0.78:
		c.Set(cx, cy, '•', p.Amber.Mix(p.Faint, 0.5), false)
	case k < 0.94:
		c.Set(cx, cy, '·', p.Faint.Mix(p.Ink, (k-0.78)/0.16), false)
	}
	return c.Lines()
}

func shiftLine(line string, shift, w int) string {
	if shift == 0 {
		return fx.PadRight(line, w)
	}
	if shift > 0 {
		return fx.PadRight(strings.Repeat(" ", shift)+line, w)
	}
	return fx.PadRight(ansi.TruncateLeft(line, -shift, ""), w)
}
