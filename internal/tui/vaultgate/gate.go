// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

// Package vaultgate implementa la pantalla previa al arranque para crear o
// desbloquear la bóveda local cifrada, siguiendo la identidad «Alba»:
//
//   - Al acertar, las letras/puntos del campo se disuelven en chispas hacia el
//     horizonte central para dar paso al nacimiento de sqlark.
//   - Al equivocarse (intentos 1 y 2), el campo se marca en rojo con aviso y
//     alrededor se ejecuta al azar una de 6 animaciones sin tapar el input.
//   - Al 3er error consecutivo, la pantalla se apaga como un televisor CRT y
//     cierra sqlark.
package vaultgate

import (
	"fmt"
	"math"
	"math/rand/v2"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Abdiel130/sqlark/internal/theme"
	"github.com/Abdiel130/sqlark/internal/tui/fx"
	"github.com/Abdiel130/sqlark/internal/tui/splash"
	"github.com/Abdiel130/sqlark/internal/vault"
)

// Store es el contrato mínimo de la bóveda para el gate.
type Store interface {
	Exists() bool
	TTL() time.Duration
	UnlockWithMaster(master string) error
	Create(master string) error
}

// Mode indica si la bóveda se desbloquea o se crea por primera vez.
type Mode int

const (
	ModeUnlock Mode = iota
	ModeSetup
)

// Outcome indica cómo terminó la pantalla de bóveda.
type Outcome int

const (
	OutcomeNone Outcome = iota
	OutcomeUnlocked
	OutcomeCreated
	OutcomeSkipped
	OutcomeLockedOut
	OutcomeQuit
)

// Options configura el comportamiento de Gate.
type Options struct {
	Store       Store
	QuickReveal bool // tras desbloquear, sube el horizonte directo a home (sin splash)
	AllowSkip   bool // en ModeSetup permite entrar sin bóveda con Esc
	Seed        uint64
}

type phase int

const (
	phaseInput phase = iota
	phaseChecking
	phaseDissolve
	phaseReveal
	phaseCRT
	phaseDone
)

const (
	maxAttempts = 3
	dissolveDur = 420 * time.Millisecond
	revealDur   = 280 * time.Millisecond
	crtTotalDur = 900 * time.Millisecond
)

type checkResultMsg struct {
	err     error
	created bool
}

type spark struct {
	sx, sy float64
	delay  time.Duration
	dur    time.Duration
}

// Gate es el modelo de la pantalla previa de bóveda.
type Gate struct {
	th      theme.Theme
	version string
	store   Store
	mode    Mode
	opts    Options

	w, h int
	now  time.Time
	rng  *rand.Rand

	phase      phase
	phaseStart time.Time
	outcome    Outcome

	setupStep int // 0 = nueva, 1 = confirmar
	firstPW   string
	pw        string
	attempts  int
	errText   string
	errAt     time.Time

	lastAnim   errorAnim
	hasLast    bool
	activeAnim errorAnim
	animStart  time.Time

	sparks []spark
	frozen []string
}

// New crea la pantalla de desbloqueo o creación de bóveda.
func New(th theme.Theme, version string, o Options) *Gate {
	mode := ModeUnlock
	if o.Store != nil && !o.Store.Exists() {
		mode = ModeSetup
	}
	seed := o.Seed
	if seed == 0 {
		seed = uint64(time.Now().UnixNano())
	}
	return &Gate{
		th:      th,
		version: version,
		store:   o.Store,
		mode:    mode,
		opts:    o,
		now:     time.Now(),
		rng:     rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15)),
	}
}

// Resize actualiza las dimensiones de la terminal.
func (g *Gate) Resize(w, h int) { g.w, g.h = w, h }

// SetTheme actualiza la paleta (clara/oscura).
func (g *Gate) SetTheme(th theme.Theme) { g.th = th }

// Outcome indica el resultado final una vez Done() es true.
func (g *Gate) Outcome() Outcome { return g.outcome }

// Done indica que el gate terminó su ciclo y sus animaciones.
func (g *Gate) Done() bool { return g.phase == phaseDone }

// Animating indica si hace falta seguir pidiendo cuadros a 60 fps.
func (g *Gate) Animating() bool {
	switch g.phase {
	case phaseChecking, phaseDissolve, phaseReveal, phaseCRT:
		return true
	case phaseDone:
		return false
	}
	return !g.animStart.IsZero() && g.now.Sub(g.animStart) < animDuration(g.activeAnim)
}

// Tick avanza el reloj de animaciones y transiciona fases temporizadas.
func (g *Gate) Tick(now time.Time) {
	g.now = now
	if !g.animStart.IsZero() && now.Sub(g.animStart) >= animDuration(g.activeAnim) {
		g.animStart = time.Time{}
	}
	switch g.phase {
	case phaseDissolve:
		if now.Sub(g.phaseStart) >= dissolveDur {
			if g.opts.QuickReveal {
				g.phase = phaseReveal
				g.phaseStart = now
			} else {
				g.phase = phaseDone
			}
		}
	case phaseReveal:
		if now.Sub(g.phaseStart) >= revealDur {
			g.phase = phaseDone
		}
	case phaseCRT:
		if now.Sub(g.phaseStart) >= crtTotalDur {
			g.outcome = OutcomeLockedOut
			g.phase = phaseDone
		}
	}
}

// Update procesa teclado y resultados de verificación asíncrona.
func (g *Gate) Update(msg tea.Msg) tea.Cmd {
	g.now = time.Now()
	switch msg := msg.(type) {
	case checkResultMsg:
		return g.onCheckResult(msg)
	case tea.KeyPressMsg:
		return g.onKey(msg)
	}
	return nil
}

func (g *Gate) onKey(k tea.KeyPressMsg) tea.Cmd {
	key := k.String()
	if key == "ctrl+c" {
		g.outcome = OutcomeQuit
		g.phase = phaseDone
		return nil
	}
	if g.phase != phaseInput {
		return nil
	}
	switch key {
	case "esc":
		if g.mode == ModeSetup {
			if g.setupStep == 1 {
				g.setupStep = 0
				g.pw, g.firstPW, g.errText = "", "", ""
				return nil
			}
			if g.opts.AllowSkip {
				g.outcome = OutcomeSkipped
				g.phase = phaseDone
				return nil
			}
		}
		g.pw, g.errText = "", ""
		return nil
	case "enter":
		return g.submit()
	case "backspace":
		if r := []rune(g.pw); len(r) > 0 {
			g.pw = string(r[:len(r)-1])
		}
		g.errText = ""
		return nil
	case "ctrl+u":
		g.pw, g.errText = "", ""
		return nil
	}
	if k.Text != "" && (k.Mod == 0 || key == k.Text) {
		g.pw += k.Text
		g.errText = ""
	}
	return nil
}

func (g *Gate) submit() tea.Cmd {
	if g.mode == ModeSetup {
		if g.setupStep == 0 {
			if len([]rune(g.pw)) < vault.MinPasswordLen {
				g.triggerSoftError(fmt.Sprintf("Mínimo %d caracteres", vault.MinPasswordLen))
				return nil
			}
			g.firstPW = g.pw
			g.pw = ""
			g.setupStep = 1
			g.errText = ""
			return nil
		}
		if g.pw != g.firstPW {
			g.pw = ""
			g.triggerSoftError("Las contraseñas no coinciden")
			return nil
		}
		pw := g.pw
		g.phase = phaseChecking
		g.phaseStart = g.now
		g.errText = ""
		store := g.store
		return func() tea.Msg {
			return checkResultMsg{err: store.Create(pw), created: true}
		}
	}

	if g.pw == "" {
		return nil
	}
	pw := g.pw
	g.phase = phaseChecking
	g.phaseStart = g.now
	g.errText = ""
	store := g.store
	return func() tea.Msg {
		return checkResultMsg{err: store.UnlockWithMaster(pw)}
	}
}

func (g *Gate) onCheckResult(res checkResultMsg) tea.Cmd {
	if res.err == nil {
		if res.created {
			g.outcome = OutcomeCreated
		} else {
			g.outcome = OutcomeUnlocked
		}
		g.startDissolve()
		return nil
	}
	g.pw = ""
	g.firstPW = ""
	if g.mode == ModeSetup {
		g.setupStep = 0
		g.phase = phaseInput
		g.triggerSoftError(res.err.Error())
		return nil
	}

	g.attempts++
	if g.attempts >= maxAttempts {
		g.errText = fmt.Sprintf("Contraseña incorrecta · intento %d de %d", g.attempts, maxAttempts)
		g.errAt = g.now
		g.animStart = time.Time{}
		g.frozen = g.renderStaticLines()
		g.phase = phaseCRT
		g.phaseStart = g.now
		return nil
	}
	g.phase = phaseInput
	g.triggerSoftError(fmt.Sprintf("Contraseña incorrecta · intento %d de %d", g.attempts, maxAttempts))
	return nil
}

func (g *Gate) triggerSoftError(msg string) {
	g.errText = msg
	g.errAt = g.now
	g.activeAnim = g.pickNextAnim()
	g.animStart = g.now
}

func (g *Gate) pickNextAnim() errorAnim {
	n := int(animCount)
	if !g.hasLast {
		g.hasLast = true
		g.lastAnim = errorAnim(g.rng.IntN(n))
		return g.lastAnim
	}
	idx := g.rng.IntN(n - 1)
	if errorAnim(idx) >= g.lastAnim {
		idx++
	}
	g.lastAnim = errorAnim(idx)
	return g.lastAnim
}

func (g *Gate) startDissolve() {
	_, boxX, boxW, inputY, _ := g.geometry()
	dots := len([]rune(g.pw))
	count := max(dots, 6)
	maxDots := max(boxW-4, 4)
	if count > maxDots {
		count = maxDots
	}
	g.sparks = make([]spark, count)
	for i := range count {
		x := float64(boxX + 2 + i)
		if dots == 0 {
			// Si venía vacía o en pruebas: repartir a lo ancho del campo.
			x = fx.Lerp(float64(boxX+3), float64(boxX+boxW-4), float64(i)/float64(max(count-1, 1)))
		}
		g.sparks[i] = spark{
			sx:    x,
			sy:    float64(inputY),
			delay: time.Duration(i*18) * time.Millisecond,
			dur:   280 * time.Millisecond,
		}
	}
	g.pw = ""
	g.firstPW = ""
	g.animStart = time.Time{}
	g.phase = phaseDissolve
	g.phaseStart = g.now
}

func (g *Gate) geometry() (horizonY, boxX, boxW, inputY, titleY int) {
	horizonY = splash.HorizonRow(g.w, g.h)
	boxW = min(max(g.w-8, 20), 42)
	boxX = max((g.w-boxW)/2, 0)
	inputY = max(horizonY-2, 0)
	titleY = max(horizonY-4, 0)
	return
}

// Render dibuja el cuadro actual de w×h. home son las líneas de la pantalla
// principal usadas únicamente cuando QuickReveal descubre el inicio.
func (g *Gate) Render(home []string) string {
	if g.w <= 0 || g.h <= 0 {
		return ""
	}
	switch g.phase {
	case phaseCRT:
		return strings.Join(renderCRT(g.frozen, g.w, g.h, g.now.Sub(g.phaseStart), g.th.P), "\n")
	case phaseReveal:
		return strings.Join(g.renderReveal(home), "\n")
	case phaseDissolve:
		return strings.Join(g.renderDissolve(), "\n")
	default:
		return strings.Join(g.renderStaticLines(), "\n")
	}
}

func (g *Gate) renderStaticLines() []string {
	c := fx.NewCanvas(g.w, g.h)
	p := g.th.P
	horizonY, boxX, boxW, inputY, titleY := g.geometry()
	hasErr := g.errText != ""

	// Horizonte central (eclipse/sismo pueden reemplazar o teñir el horizonte).
	horizonHandled := false
	if !g.animStart.IsZero() {
		elapsed := g.now.Sub(g.animStart)
		if g.activeAnim == animEclipse || g.activeAnim == animQuake {
			horizonHandled = drawHorizonErrorAnim(c, g.activeAnim, elapsed, horizonY, p)
		}
	}
	if !horizonHandled {
		h := fx.SplashHorizon
		if hasErr {
			drawTintedHorizon(c, horizonY, p, p.Red, 0.55)
		} else {
			h.Draw(c, horizonY, p)
		}
	}

	// Título.
	title := g.titleText()
	titleX := max((g.w-ansi.StringWidth(title)-2)/2, 0)
	if titleY < inputY {
		c.Text(titleX, titleY, "◓ ", p.Amber, true)
		c.Text(titleX+2, titleY, title, p.Bright, true)
	}

	// Mensaje bajo el horizonte.
	msg, msgColor := g.statusMessage()
	msgY := horizonY + 2
	msgX := max((g.w-ansi.StringWidth(msg))/2, 0)
	if msgY < g.h-1 && msg != "" {
		c.Text(msgX, msgY, msg, msgColor, hasErr)
	}

	// Pistas al pie.
	footer := g.footerPlain()
	if g.h >= 6 {
		fx := max((g.w-ansi.StringWidth(footer))/2, 0)
		c.Text(fx, g.h-2, footer, p.Faint, false)
	}

	// Animaciones periféricas fuera del área protegida del input y sus textos.
	if !g.animStart.IsZero() && g.activeAnim != animEclipse && g.activeAnim != animQuake {
		safe := safeRect{
			x1: max(min(boxX, msgX)-2, 0),
			y1: max(titleY, 0),
			x2: min(max(boxX+boxW, msgX+ansi.StringWidth(msg))+2, g.w-1),
			y2: min(msgY, g.h-1),
		}
		drawPeripheralErrorAnim(c, g.activeAnim, g.now.Sub(g.animStart), horizonY, safe, p)
	}

	lines := c.Lines()

	// Caja del input (sobre la línea inputY con fondo sólido Raised o teñido rojo).
	inputLine := g.renderInputBox(boxW)
	if inputY >= 0 && inputY < len(lines) {
		lines = fx.Overlay(lines, inputLine, boxX, inputY)
	}
	return lines
}

func (g *Gate) renderInputBox(w int) string {
	t := g.th
	p := t.P
	hasErr := g.errText != ""
	bg := p.Raised
	if hasErr {
		bg = p.Ink.Mix(p.Red, 0.28)
	}

	var content string
	switch {
	case g.phase == phaseChecking:
		spin := theme.Fg(p.Amber).Render(theme.Spin(g.now.Sub(g.phaseStart)))
		dots := strings.Repeat("•", min(len([]rune(g.pw)), max(w-6, 4)))
		content = " " + spin + " " + t.Bright.Render(dots)
	case g.pw == "":
		bar := t.Accent.Render(theme.GlyphCaret)
		if hasErr {
			bar = theme.Fg(p.Red).Bold(true).Render(theme.GlyphCursor) + " "
		}
		ph := g.placeholder()
		if maxPH := max(w-4, 4); ansi.StringWidth(ph) > maxPH {
			ph = ansi.Truncate(ph, maxPH, "…")
		}
		content = " " + bar + t.Faint.Render(ph)
	default:
		n := len([]rune(g.pw))
		maxDots := max(w-4, 4)
		if n > maxDots {
			n = maxDots
		}
		dots := strings.Repeat("•", n)
		content = " " + t.Bright.Render(dots) + t.Accent.Render(theme.GlyphCaret)
	}
	return fx.Fill(content, bg, w)
}

func (g *Gate) renderDissolve() []string {
	c := fx.NewCanvas(g.w, g.h)
	p := g.th.P
	elapsed := g.now.Sub(g.phaseStart)
	k := fx.Progress(elapsed, 0, dissolveDur)
	horizonY, boxX, boxW, inputY, titleY := g.geometry()

	// El título y el pie se desvanecen al fondo.
	fade := 1 - fx.OutCubic(fx.Progress(elapsed, 0, 200*time.Millisecond))
	if fade > 0.05 && titleY < inputY {
		title := g.titleText()
		titleX := max((g.w-ansi.StringWidth(title)-2)/2, 0)
		c.Text(titleX, titleY, "◓ ", p.Ink.Mix(p.Amber, fade), true)
		c.Text(titleX+2, titleY, title, p.Ink.Mix(p.Bright, fade), true)
	}

	// El horizonte recibe la energía de las chispas.
	h := fx.SplashHorizon
	h.Spread = fx.Lerp(h.Spread, 0.48, fx.InOutCubic(k))
	h.Draw(c, horizonY, p)

	// Las chispas viajan del input hacia el centro del horizonte.
	cx := float64(g.w) / 2
	cy := float64(horizonY)
	for _, sp := range g.sparks {
		prog := fx.Progress(elapsed, sp.delay, sp.dur)
		if prog >= 1 {
			continue
		}
		t := fx.InOutCubic(prog)
		x := fx.Lerp(sp.sx, cx, t)
		y := fx.Lerp(sp.sy, cy, fx.InCubic(prog))
		r := '•'
		col := p.Bright.Mix(p.Amber, t)
		if prog > 0.65 {
			r = '·'
			col = p.Amber.Mix(p.Coral, (prog-0.65)/0.35)
		} else if prog > 0.35 {
			r = '▪'
		}
		c.Set(int(math.Round(x)), int(math.Round(y)), r, col, true)
	}

	lines := c.Lines()
	// La caja del input se contrae hacia el centro en los primeros 220ms.
	shrink := fx.InCubic(fx.Progress(elapsed, 0, 220*time.Millisecond))
	curW := int(math.Round(fx.Lerp(float64(boxW), 0, shrink)))
	if curW >= 2 && inputY >= 0 && inputY < len(lines) {
		curX := boxX + (boxW-curW)/2
		bar := fx.Fill("", p.Ink.Mix(p.Raised, 1-shrink), curW)
		lines = fx.Overlay(lines, bar, curX, inputY)
	}
	return lines
}

func (g *Gate) renderReveal(home []string) []string {
	c := fx.NewCanvas(g.w, g.h)
	p := g.th.P
	horizonY := splash.HorizonRow(g.w, g.h)
	k := fx.InOutCubic(fx.Progress(g.now.Sub(g.phaseStart), 0, revealDur))
	lineY := int(math.Round(fx.Lerp(float64(horizonY), splash.HeaderRow, k)))
	fx.MixHorizon(fx.SplashHorizon, fx.HeaderHorizon, k).Draw(c, lineY, p)
	lines := c.Lines()
	for y := lineY + 1; y < g.h && y < len(home); y++ {
		lines[y] = home[y]
	}
	return lines
}

func (g *Gate) titleText() string {
	if g.mode == ModeSetup {
		if g.setupStep == 1 {
			return "sqlark  " + theme.GlyphDot + "  confirma tu contraseña"
		}
		return "sqlark  " + theme.GlyphDot + "  nueva bóveda"
	}
	return "sqlark  " + theme.GlyphDot + "  bóveda"
}

func (g *Gate) placeholder() string {
	if g.mode == ModeSetup {
		if g.setupStep == 1 {
			return "repite la contraseña maestra"
		}
		return fmt.Sprintf("nueva contraseña (mín. %d)", vault.MinPasswordLen)
	}
	return "contraseña maestra"
}

func (g *Gate) statusMessage() (string, theme.RGB) {
	p := g.th.P
	if g.errText != "" {
		return theme.GlyphError + " " + g.errText, p.Red
	}
	if g.mode == ModeSetup {
		if g.setupStep == 1 {
			return "escribe la misma contraseña para confirmar", p.Muted
		}
		return "las contraseñas se cifran en tu equipo · si la olvidas no se recupera", p.Faint
	}
	ttl := vault.DefaultTTL
	if g.store != nil && g.store.TTL() > 0 {
		ttl = g.store.TTL()
	}
	return fmt.Sprintf("permanecerá abierta %s", formatTTL(ttl)), p.Faint
}

func (g *Gate) footerPlain() string {
	if g.mode == ModeSetup {
		if g.setupStep == 1 {
			return "⏎ crear bóveda   esc volver   ctrl+c salir"
		}
		if g.opts.AllowSkip {
			return "⏎ continuar   esc entrar sin bóveda   ctrl+c salir"
		}
		return "⏎ continuar   ctrl+c salir"
	}
	return "⏎ abrir   ctrl+c salir"
}

func formatTTL(d time.Duration) string {
	if d%time.Hour == 0 {
		h := int(d / time.Hour)
		if h == 1 {
			return "1 hora"
		}
		return fmt.Sprintf("%d horas", h)
	}
	if d%time.Minute == 0 {
		return fmt.Sprintf("%d min", int(d/time.Minute))
	}
	return d.Round(time.Second).String()
}

func drawTintedHorizon(c *fx.Canvas, y int, p theme.Palette, tint theme.RGB, strength float64) {
	w := c.W
	if w <= 0 {
		return
	}
	ax := 0.5 * float64(w-1)
	spread := math.Max(0.35*float64(w), 1)
	for x := range w {
		d := math.Abs(float64(x) - ax)
		u := fx.Clamp(d / spread)
		glow := 1 - u*u*(3-2*u)
		col := p.Line.Mix(tint, glow*strength+0.25)
		r := []rune(theme.GlyphHorizon)[0]
		if glow > 0.65 {
			r = []rune(theme.GlyphHorizonHi)[0]
		}
		c.Set(x, y, r, col, false)
	}
}
