// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

// Package splash es la pantalla de arranque de sqlark: «amanecer».
//
// Guion (ver docs/identidad.md):
//  1. Un horizonte se traza desde el centro hacia los lados.
//  2. Las letras del logotipo nacen del horizonte como chispas y suben hasta
//     su lugar, con un pequeño rebote; toman el degradado del alba.
//  3. Un destello cruza el logotipo, la alondra vuela por encima y se escribe
//     el lema.
//  4. Salida: las letras se hunden en el horizonte y la línea sube hasta el
//     encabezado, descubriendo la pantalla principal debajo de ella.
//
// Cualquier tecla adelanta la salida. Todo se calcula a partir del tiempo
// transcurrido, sin estado entre cuadros.
package splash

import (
	"math"
	"math/rand/v2"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/Abdiel130/sqlark/internal/theme"
	"github.com/Abdiel130/sqlark/internal/tui/fx"
)

// Tiempos del guion.
const (
	horizonDur   = 420 * time.Millisecond
	riseStart    = 200 * time.Millisecond
	riseSpread   = 520 * time.Millisecond // retraso máximo entre la primera y la última chispa
	riseDur      = 560 * time.Millisecond
	shimmerStart = 1000 * time.Millisecond
	shimmerDur   = 480 * time.Millisecond
	birdStart    = 600 * time.Millisecond
	birdDur      = 1150 * time.Millisecond
	tagStart     = 900 * time.Millisecond
	tagDur       = 420 * time.Millisecond
	autoExit     = 1750 * time.Millisecond
	exitDur      = 650 * time.Millisecond
	skipExitDur  = 450 * time.Millisecond
)

// Tagline es el lema bajo el horizonte.
const Tagline = "bases de datos al ritmo de tu teclado"

// HeaderRow es la fila de la pantalla principal donde vive el horizonte: la
// salida del splash termina exactamente ahí.
const HeaderRow = 1

type mode int

const (
	modeNone    mode = iota // terminal demasiado pequeña: sin splash
	modeCompact             // un píxel = media celda (▀ ▄ █)
	modeLarge               // un píxel = dos celdas (██)
)

type particle struct {
	px, py     int     // píxel del logotipo
	tx, ty     float64 // celda destino
	sx, sy     float64 // celda de salida, sobre el horizonte
	delay, dur time.Duration
	sink       float64 // desfase al hundirse (0..0.15)
}

// Splash es el estado del arranque.
type Splash struct {
	th      theme.Theme
	version string
	w, h    int
	mode    mode
	ox, oy  int // esquina superior izquierda del logotipo, en celdas
	logoW   int // ancho del logotipo en celdas
	horizon int // fila del horizonte
	parts   []particle

	t       time.Duration
	exitAt  time.Duration // -1 mientras no empieza la salida
	exitDur time.Duration
	prelit  bool // el horizonte ya viene trazado desde la pantalla previa
}

// New crea el splash; hay que llamar a Resize antes de dibujar.
func New(th theme.Theme, version string) *Splash {
	return &Splash{th: th, version: version, exitAt: -1, exitDur: exitDur}
}

// NewFromHorizon crea el splash partiendo del horizonte ya trazado (tras
// desbloquear la bóveda), para que las chispas nazcan sin corte.
func NewFromHorizon(th theme.Theme, version string) *Splash {
	return &Splash{th: th, version: version, exitAt: -1, exitDur: exitDur, prelit: true}
}

// HorizonRow devuelve la fila del horizonte para w×h, para que la pantalla de
// bóveda alinee su horizonte en la misma fila exacta.
func HorizonRow(w, h int) int {
	_, pw := logoPixels("sqlark")
	switch {
	case w >= pw*2+6 && h >= logoRows+8:
		oy := max((h-(logoRows+4))/2, 1)
		return oy + logoRows + 1
	case w >= pw+4 && h >= 12:
		rows := (logoRows + 1) / 2
		oy := max((h-(rows+4))/2, 1)
		return oy + rows + 1
	default:
		return max(h/2+1, 1)
	}
}

// SetTheme cambia la paleta (por ejemplo, al detectar un fondo claro).
func (s *Splash) SetTheme(th theme.Theme) { s.th = th }

// Resize recalcula la composición para el tamaño de la terminal.
func (s *Splash) Resize(w, h int) {
	if w == s.w && h == s.h {
		return
	}
	s.w, s.h = w, h
	pixels, pw := logoPixels("sqlark")
	switch {
	case w >= pw*2+6 && h >= logoRows+8:
		s.mode = modeLarge
	case w >= pw+4 && h >= 12:
		s.mode = modeCompact
	default:
		s.mode = modeNone
		s.parts = nil
		return
	}
	scale, rows := 2, logoRows
	if s.mode == modeCompact {
		scale, rows = 1, (logoRows+1)/2
	}
	s.logoW = pw * scale
	block := rows + 4 // logotipo, espacio, horizonte, espacio, lema
	s.ox = (w - s.logoW) / 2
	s.oy = max((h-block)/2, 1)
	s.horizon = s.oy + rows + 1

	rng := rand.New(rand.NewPCG(19, 83)) // fijo: el arranque siempre es el mismo
	cx := float64(w) / 2
	s.parts = make([]particle, len(pixels))
	for i, p := range pixels {
		tx := float64(s.ox + p.x*scale)
		ty := float64(s.oy + p.y)
		if s.mode == modeCompact {
			ty = float64(s.oy + p.y/2)
		}
		// Nacen cerca del centro del horizonte (el sol) y se abren en abanico.
		dist := math.Abs(tx-cx) / math.Max(float64(s.logoW)/2, 1)
		s.parts[i] = particle{
			px: p.x, py: p.y, tx: tx, ty: ty,
			sx:    cx + (tx-cx)*0.25 + (rng.Float64()-0.5)*4,
			sy:    float64(s.horizon),
			delay: riseStart + time.Duration(dist*float64(riseSpread)) + time.Duration(rng.IntN(90))*time.Millisecond,
			dur:   riseDur + time.Duration(rng.IntN(140))*time.Millisecond,
			sink:  0.12 * (1 - float64(p.y)/float64(logoRows-1)),
		}
	}
}

// Advance fija el tiempo transcurrido desde que empezó el arranque.
func (s *Splash) Advance(t time.Duration) {
	if s.prelit {
		t += riseStart
	}
	s.t = t
	if s.exitAt < 0 && t >= autoExit {
		s.exitAt = autoExit
	}
}

// Skip adelanta la salida (cualquier tecla).
func (s *Splash) Skip() {
	if s.exitAt < 0 {
		s.exitAt, s.exitDur = s.t, skipExitDur
	}
}

// Done indica que terminó y ya se puede mostrar la pantalla principal.
func (s *Splash) Done() bool {
	return s.mode == modeNone || (s.exitAt >= 0 && s.t >= s.exitAt+s.exitDur)
}

// Render dibuja el cuadro actual. home son las líneas de la pantalla
// principal (w×h), que la salida va descubriendo bajo el horizonte.
func (s *Splash) Render(home []string) string {
	c := fx.NewCanvas(s.w, s.h)
	if s.mode == modeNone {
		return c.String()
	}
	p := s.th.P
	exiting := s.exitAt >= 0
	e := 0.0
	if exiting {
		e = fx.Progress(s.t, s.exitAt, s.exitDur)
	}
	rise := fx.InOutCubic((e - 0.4) / 0.6)

	if rise <= 0 {
		s.drawLogo(c, e)
		if !exiting || e < 0.1 {
			s.drawBird(c)
			s.drawTagline(c)
		}
		h := fx.SplashHorizon
		if s.prelit {
			h.Reach = 1
			pulse := 1 - fx.OutCubic(fx.Progress(s.t, riseStart, 220*time.Millisecond))
			h.Spread = fx.Lerp(h.Spread, 0.48, pulse) + 0.1*e
		} else {
			h.Reach = fx.OutCubic(fx.Progress(s.t, 0, horizonDur))
			h.Spread = fx.Lerp(0.05, h.Spread, h.Reach) + 0.1*e // el horizonte absorbe la luz al hundirse
		}
		h.Draw(c, s.horizon, p)
		return c.String()
	}

	// Subida: el horizonte va del centro de la pantalla al encabezado y,
	// debajo de él, aparece la pantalla principal.
	lineY := int(math.Round(fx.Lerp(float64(s.horizon), HeaderRow, rise)))
	fx.MixHorizon(fx.SplashHorizon, fx.HeaderHorizon, rise).Draw(c, lineY, p)
	lines := c.Lines()
	for y := lineY + 1; y < s.h && y < len(home); y++ {
		lines[y] = home[y]
	}
	return joinLines(lines)
}

// pos devuelve dónde está la partícula y cuánto avanzó en su subida.
func (pt particle) pos(t time.Duration) (x, y, prog float64) {
	prog = fx.Progress(t, pt.delay, pt.dur)
	x = fx.Lerp(pt.sx, pt.tx, fx.OutCubic(prog))
	y = fx.Lerp(pt.sy, pt.ty, fx.OutBack(prog))
	return x, y, prog
}

func (s *Splash) drawLogo(c *fx.Canvas, exit float64) {
	p := s.th.P
	shimmer := fx.Progress(s.t, shimmerStart, shimmerDur)
	band := fx.Lerp(-12, float64(s.logoW)+12, fx.InOutCubic(shimmer))

	type landed struct {
		x, y int
		half int // en modo compacto: 0 arriba, 1 abajo
		col  theme.RGB
	}
	var settled []landed

	for _, pt := range s.parts {
		base := p.Dawn(0.3 + 0.7*float64(pt.py)/float64(logoRows-1))
		var x, y, prog float64
		if s.exitAt >= 0 {
			// Se hunde desde donde estaba al empezar la salida.
			x, y, prog = pt.pos(s.exitAt)
			k := fx.InCubic((exit - pt.sink) / 0.4)
			if k >= 1 || prog <= 0 {
				continue
			}
			cx := float64(s.w) / 2
			x = fx.Lerp(x, x+(cx-x)*0.3, k)
			y = fx.Lerp(y, float64(s.horizon), k)
			prog = 1 - k*0.9 // se encoge mientras baja
			base = base.Mix(p.Amber, k)
		} else {
			x, y, prog = pt.pos(s.t)
			if prog <= 0 {
				continue
			}
		}
		ix, iy := int(math.Round(x)), int(math.Round(y))
		if prog >= 1 && s.exitAt < 0 {
			// Destello diagonal.
			d := float64(int(pt.tx)-s.ox) + float64(int(pt.ty)-s.oy)*2
			glow := math.Max(0, 1-math.Abs(d-band)/5)
			if shimmer > 0 && shimmer < 1 {
				base = base.Mix(p.Bright, glow*0.85)
			}
			settled = append(settled, landed{ix, iy, pt.py % 2, base})
			continue
		}
		// En vuelo: chispa que crece y se enciende al acercarse.
		r := '·'
		switch {
		case prog > 0.75:
			r = '▪'
		case prog > 0.4:
			r = '•'
		}
		c.Set(ix, iy, r, p.Faint.Mix(base, 0.35+0.65*prog), true)
	}

	if s.mode == modeLarge {
		for _, l := range settled {
			c.Set(l.x, l.y, '█', l.col, false)
			c.Set(l.x+1, l.y, '█', l.col, false)
		}
		return
	}
	// Compacto: cada celda junta el píxel de arriba y el de abajo.
	for _, l := range settled {
		cur := c.At(l.x, l.y).Rune
		r := '▀'
		if l.half == 1 {
			r = '▄'
		}
		if (cur == '▀' && r == '▄') || (cur == '▄' && r == '▀') || cur == '█' {
			r = '█'
		}
		c.Set(l.x, l.y, r, l.col, false)
	}
}

// Fotogramas de la alondra: alas abajo, extendidas, arriba.
var birdFrames = []string{`\v/`, `-v-`, `/v\`, `-v-`}

func (s *Splash) drawBird(c *fx.Canvas) {
	if s.oy < 3 {
		return
	}
	p := s.th.P
	at := func(t time.Duration) (int, int, bool) {
		k := fx.Progress(t, birdStart, birdDur)
		if k <= 0 || k >= 1 {
			return 0, 0, false
		}
		x := fx.Lerp(-4, float64(s.w+1), k)
		y := float64(s.oy-2) - math.Sin(k*math.Pi)*math.Min(2, float64(s.oy-2))
		return int(math.Round(x)), int(math.Round(y)), true
	}
	for i := 6; i >= 1; i-- { // estela que se apaga
		if x, y, ok := at(s.t - time.Duration(i)*40*time.Millisecond); ok && c.At(x+1, y).Rune == 0 {
			c.Set(x+1, y, '·', p.Faint.Mix(p.Ink, float64(i)/7), false)
		}
	}
	if x, y, ok := at(s.t); ok {
		frame := birdFrames[int(s.t/(85*time.Millisecond))%len(birdFrames)]
		c.Text(x, y, frame, p.Bright, true)
	}
}

func (s *Splash) drawTagline(c *fx.Canvas) {
	p := s.th.P
	runes := []rune(Tagline)
	k := fx.Progress(s.t, tagStart, tagDur)
	n := int(math.Round(k * float64(len(runes))))
	x := (s.w - len(runes)) / 2
	y := s.horizon + 2
	if y < s.h {
		c.Text(x, y, string(runes[:n]), p.Muted, false)
		if k > 0 && (k < 1 || (s.t/(400*time.Millisecond))%2 == 0) {
			c.Set(x+n, y, '▏', p.Amber, false)
		}
	}
	if s.t > 400*time.Millisecond && s.h > s.horizon+4 {
		hint := "cualquier tecla para continuar"
		c.Text((s.w-len([]rune(hint)))/2, s.h-2, hint, p.Faint, false)
		v := "v" + s.version
		c.Text(s.w-ansi.StringWidth(v)-2, s.h-2, v, p.Line, false)
	}
}

func joinLines(lines []string) string {
	n := 0
	for _, l := range lines {
		n += len(l) + 1
	}
	b := make([]byte, 0, n)
	for i, l := range lines {
		if i > 0 {
			b = append(b, '\n')
		}
		b = append(b, l...)
	}
	return string(b)
}
