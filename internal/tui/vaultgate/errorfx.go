// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package vaultgate

import (
	"math"
	"time"

	"github.com/Abdiel130/sqlark/internal/theme"
	"github.com/Abdiel130/sqlark/internal/tui/fx"
)

type errorAnim int

const (
	animHoop errorAnim = iota
	animLark
	animEclipse
	animSparks
	animQuake
	animTumbleweed
	animCount
)

func animDuration(a errorAnim) time.Duration {
	switch a {
	case animHoop:
		return 1700 * time.Millisecond
	case animLark:
		return 1850 * time.Millisecond
	case animEclipse:
		return 1500 * time.Millisecond
	case animSparks:
		return 1600 * time.Millisecond
	case animQuake:
		return 1400 * time.Millisecond
	case animTumbleweed:
		return 1900 * time.Millisecond
	default:
		return 1500 * time.Millisecond
	}
}

type safeRect struct {
	x1, y1, x2, y2 int
}

func (s safeRect) contains(x, y int) bool {
	return x >= s.x1 && x <= s.x2 && y >= s.y1 && y <= s.y2
}

func setSafe(c *fx.Canvas, safe safeRect, x, y int, r rune, fg theme.RGB, bold bool) {
	if safe.contains(x, y) {
		return
	}
	c.Set(x, y, r, fg, bold)
}

func drawHorizonErrorAnim(c *fx.Canvas, a errorAnim, elapsed time.Duration, horizonY int, p theme.Palette) bool {
	dur := animDuration(a)
	if elapsed < 0 || elapsed >= dur || c.W <= 0 {
		return false
	}
	k := fx.Progress(elapsed, 0, dur)
	switch a {
	case animEclipse:
		drawEclipse(c, k, horizonY, p)
		return true
	case animQuake:
		drawQuake(c, k, horizonY, p)
		return true
	}
	return false
}

func drawPeripheralErrorAnim(c *fx.Canvas, a errorAnim, elapsed time.Duration, horizonY int, safe safeRect, p theme.Palette) {
	dur := animDuration(a)
	if elapsed < 0 || elapsed >= dur || c.W <= 0 || c.H <= 0 {
		return
	}
	k := fx.Progress(elapsed, 0, dur)
	switch a {
	case animHoop:
		drawHoop(c, k, horizonY, safe, p)
	case animLark:
		drawOffendedLark(c, k, safe, p)
	case animSparks:
		drawSparks(c, k, horizonY, safe, p)
	case animTumbleweed:
		drawTumbleweed(c, k, horizonY, safe, p)
	}
}

// 1. Aro rodando por la franja inferior debajo del input con leve rebote.
func drawHoop(c *fx.Canvas, k float64, horizonY int, safe safeRect, p theme.Palette) {
	floorY := min(max(horizonY+5, safe.y2+3), c.H-3)
	if floorY <= safe.y2+1 {
		return
	}
	cx := fx.Lerp(-3, float64(c.W+3), k)
	bounce := math.Abs(math.Sin(k * math.Pi * 3))
	cy := int(math.Round(float64(floorY-1) - bounce*1.6))

	// Estela de chispas detrás del aro.
	for i := 1; i <= 6; i++ {
		tx := int(math.Round(cx)) - i*2
		fade := 1 - float64(i)/7
		ch := '·'
		if i <= 2 {
			ch = '▪'
		}
		setSafe(c, safe, tx, floorY, ch, p.Ink.Mix(p.Coral, fade*0.8), false)
	}

	spokes := []rune{'─', '\\', '│', '/'}
	spoke := spokes[int(k*20)%len(spokes)]
	col := p.Red.Mix(p.Amber, 0.35+0.3*bounce)
	ix := int(math.Round(cx))

	ring := [3][3]rune{
		{'╭', '─', '╮'},
		{'│', spoke, '│'},
		{'╰', '─', '╯'},
	}
	for dy := -1; dy <= 1; dy++ {
		for dx := -1; dx <= 1; dx++ {
			setSafe(c, safe, ix+dx, cy+dy, ring[dy+1][dx+1], col, dx == 0 && dy == 0)
		}
	}
}

// 2. Alondra ofendida: cruza arriba del input, frena, suelta !/? y se va en picada.
func drawOffendedLark(c *fx.Canvas, k float64, safe safeRect, p theme.Palette) {
	baseY := max(safe.y1-2, 1)
	if baseY >= safe.y1 {
		return
	}
	frames := []string{`\v/`, `-v-`, `/v\`, `-v-`}
	var x, y float64
	frame := frames[int(k*22)%len(frames)]

	switch {
	case k < 0.36:
		u := fx.OutCubic(k / 0.36)
		x = fx.Lerp(-4, float64(c.W)/2-1, u)
		y = float64(baseY) - math.Sin(u*math.Pi)*1.2
	case k < 0.66:
		// Se detiene y aletea nerviosa mirando hacia abajo.
		x = float64(c.W)/2 - 1 + math.Sin((k-0.36)*45)*0.6
		y = float64(baseY)
		frame = frames[int(k*40)%len(frames)]
	default:
		u := fx.InCubic((k - 0.66) / 0.34)
		x = fx.Lerp(float64(c.W)/2-1, float64(c.W+4), u)
		y = float64(baseY) + u*2.2
	}

	// Signo de exclamación que cae y se apaga junto al centro.
	if k >= 0.34 && k < 0.85 {
		uk := (k - 0.34) / 0.51
		sx := int(math.Round(float64(c.W)/2 + 3 + uk*2))
		sy := int(math.Round(float64(baseY) + uk*uk*2.0))
		col := p.Red.Mix(p.Ink, uk)
		ch := '!'
		if uk > 0.55 {
			ch = '?'
		}
		setSafe(c, safe, sx, sy, ch, col, true)
	}

	ix, iy := int(math.Round(x)), int(math.Round(y))
	for i, r := range frame {
		setSafe(c, safe, ix+i, iy, r, p.Coral.Mix(p.Bright, 0.4), true)
	}
}

// 3. Eclipse carmesí sobre el horizonte.
func drawEclipse(c *fx.Canvas, k float64, horizonY int, p theme.Palette) {
	w := c.W
	cx := fx.Lerp(-2, float64(w+2), fx.InOutCubic(k))
	pulse := math.Sin(k * math.Pi)

	for x := range w {
		d := math.Abs(float64(x) - cx)
		wave := math.Max(0, 1-d/math.Max(float64(w)*0.22, 4))
		base := p.Line.Mix(p.Amber, 0.35*(1-pulse))
		col := base.Mix(p.Red, wave*0.95)
		r := '─'
		if wave > 0.45 {
			r = '━'
		}
		c.Set(x, horizonY, r, col, wave > 0.7)
	}
	moon := '●'
	switch int(k*16) % 4 {
	case 1:
		moon = '◐'
	case 2:
		moon = '○'
	case 3:
		moon = '◑'
	}
	c.Set(int(math.Round(cx)), horizonY, moon, p.Red.Mix(p.Bright, 0.25), true)
}

// 4. Lluvia de chispas con rebote desde los costados del input.
func drawSparks(c *fx.Canvas, k float64, horizonY int, safe safeRect, p theme.Palette) {
	floorY := float64(min(max(horizonY+5, safe.y2+3), c.H-3))
	if int(floorY) <= safe.y2 {
		return
	}
	leftX := float64(max(safe.x1, 2))
	rightX := float64(min(safe.x2, c.W-3))
	startY := float64(max(horizonY-2, 1))

	for i := range 14 {
		side := -1.0
		sx := leftX
		if i%2 == 1 {
			side = 1.0
			sx = rightX
		}
		speed := 6.0 + float64(i%5)*2.6
		delay := float64(i%4) * 0.05
		u := fx.Clamp((k - delay) / (1 - delay))
		if u <= 0 || u >= 1 {
			continue
		}
		x := sx + side*speed*u
		// Caída parabólica con un rebote en el suelo.
		var y float64
		if u < 0.6 {
			v := u / 0.6
			y = fx.Lerp(startY, floorY, v*v)
		} else {
			v := (u - 0.6) / 0.4
			bounceH := 2.4 * (1 - float64(i%3)*0.2)
			y = floorY - math.Sin(v*math.Pi)*bounceH
		}
		col := p.Bright.Mix(p.Coral, fx.Clamp(u*1.4)).Mix(p.Red, fx.Clamp((u-0.3)*1.3)).Mix(p.Ink, fx.Clamp((u-0.7)/0.3))
		ch := '▪'
		if u > 0.72 {
			ch = '·'
		} else if u > 0.35 {
			ch = '•'
		}
		setSafe(c, safe, int(math.Round(x)), int(math.Round(y)), ch, col, u < 0.35)
	}
}

// 5. Onda sísmica en el horizonte.
func drawQuake(c *fx.Canvas, k float64, horizonY int, p theme.Palette) {
	w := c.W
	amp := math.Sin(k*math.Pi) * (1 - k*0.4)
	mid := float64(w-1) / 2
	glyphs := []rune{'‾', '─', '━', '~', '_'}

	for x := range w {
		d := math.Abs(float64(x)-mid) / math.Max(mid, 1)
		phase := float64(x)*0.55 - k*24
		v := math.Sin(phase) * amp * (1 - d*0.55)
		idx := 1
		switch {
		case v > 0.45:
			idx = 0
		case v > 0.15:
			idx = 3
		case v < -0.45:
			idx = 4
		case math.Abs(v) > 0.05:
			idx = 2
		}
		col := p.Amber.Mix(p.Red, fx.Clamp(math.Abs(v)*1.4+amp*0.5))
		c.Set(x, horizonY, glyphs[idx], col, math.Abs(v) > 0.5)
	}
}

// 6. Planta rodadora (tumbleweed) con ráfagas de viento debajo del input.
func drawTumbleweed(c *fx.Canvas, k float64, horizonY int, safe safeRect, p theme.Palette) {
	floorY := min(max(horizonY+5, safe.y2+3), c.H-3)
	if floorY <= safe.y2+1 {
		return
	}
	cx := fx.Lerp(-3, float64(c.W+3), k)
	hop := math.Abs(math.Sin(k * math.Pi * 4))
	cy := int(math.Round(float64(floorY-1) - hop*1.4))

	// Ráfagas de viento.
	for i := range 5 {
		wx := int(math.Round(math.Mod(cx+float64(i*13), float64(c.W+8)))) - 4
		wy := floorY - (i % 2)
		setSafe(c, safe, wx, wy, '╌', p.Faint.Mix(p.Ink, 0.35), false)
		setSafe(c, safe, wx+1, wy, '─', p.Faint.Mix(p.Ink, 0.55), false)
	}

	cores := []rune{'*', '+', '×', '·'}
	core := cores[int(k*18)%len(cores)]
	col := p.Gold.Mix(p.Muted, 0.35)
	ix := int(math.Round(cx))

	setSafe(c, safe, ix, cy, core, p.Gold, true)
	setSafe(c, safe, ix-1, cy-1, '╭', col, false)
	setSafe(c, safe, ix+1, cy-1, '╮', col, false)
	setSafe(c, safe, ix-1, cy+1, '╰', col, false)
	setSafe(c, safe, ix+1, cy+1, '╯', col, false)
}
