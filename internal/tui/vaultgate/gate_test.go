// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package vaultgate

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Abdiel130/sqlark/internal/theme"
	"github.com/Abdiel130/sqlark/internal/vault"
)

type fakeStore struct {
	exists bool
	ttl    time.Duration
	master string
}

func (f *fakeStore) Exists() bool       { return f.exists }
func (f *fakeStore) TTL() time.Duration { return f.ttl }
func (f *fakeStore) UnlockWithMaster(m string) error {
	if m != f.master {
		return vault.ErrWrongPassword
	}
	return nil
}
func (f *fakeStore) Create(m string) error {
	if len([]rune(m)) < vault.MinPasswordLen {
		return vault.ErrPasswordTooShort
	}
	f.exists = true
	f.master = m
	return nil
}

func typeText(g *Gate, s string) {
	for _, r := range s {
		g.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

func runCmd(g *Gate, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	g.Update(cmd())
}

func checkFrameDimensions(t *testing.T, g *Gate, w, h int, home []string) {
	t.Helper()
	out := g.Render(home)
	lines := strings.Split(out, "\n")
	if len(lines) != h {
		t.Fatalf("%dx%d: esperaba %d filas, fueron %d", w, h, h, len(lines))
	}
	for i, l := range lines {
		if got := ansi.StringWidth(l); got != w {
			t.Fatalf("%dx%d fila %d mide %d (esperaba %d)", w, h, i, got, w)
		}
	}
}

func TestCuadrosMidenLaPantallaEnTodasLasFasesYAnimaciones(t *testing.T) {
	sizes := [][2]int{{20, 6}, {40, 12}, {80, 24}, {160, 48}}
	for _, sz := range sizes {
		w, h := sz[0], sz[1]
		home := make([]string, h)
		for i := range home {
			home[i] = strings.Repeat(" ", w)
		}
		g := New(theme.Default(), "0.0.0", Options{Store: &fakeStore{exists: true, ttl: 8 * time.Hour, master: "secreto-1"}, Seed: 42})
		g.Resize(w, h)
		checkFrameDimensions(t, g, w, h, home)

		// Probar las 6 animaciones de error.
		for anim := range animCount {
			g.errText = "Contraseña incorrecta · intento 1 de 3"
			g.activeAnim = anim
			g.animStart = g.now
			for ms := 0; ms <= int(animDuration(anim).Milliseconds()); ms += 120 {
				g.Tick(g.animStart.Add(time.Duration(ms) * time.Millisecond))
				checkFrameDimensions(t, g, w, h, home)
			}
		}

		// Disolución y QuickReveal.
		g.pw = "secreto-1"
		g.startDissolve()
		g.opts.QuickReveal = true
		start := g.phaseStart
		for ms := 0; ms <= int((dissolveDur + revealDur + 50*time.Millisecond).Milliseconds()); ms += 60 {
			g.Tick(start.Add(time.Duration(ms) * time.Millisecond))
			checkFrameDimensions(t, g, w, h, home)
		}

		// Apagado CRT.
		g2 := New(theme.Default(), "0.0.0", Options{Store: &fakeStore{exists: true, master: "secreto-1"}, Seed: 7})
		g2.Resize(w, h)
		g2.frozen = g2.renderStaticLines()
		g2.phase = phaseCRT
		g2.phaseStart = g2.now
		crtStart := g2.phaseStart
		for ms := 0; ms <= int(crtTotalDur.Milliseconds())+80; ms += 80 {
			g2.Tick(crtStart.Add(time.Duration(ms) * time.Millisecond))
			checkFrameDimensions(t, g2, w, h, home)
		}
		if !g2.Done() || g2.Outcome() != OutcomeLockedOut {
			t.Fatalf("%dx%d: tras CRT esperaba OutcomeLockedOut, fue done=%v outcome=%v", w, h, g2.Done(), g2.Outcome())
		}
	}
}

func TestAnimacionesNoTapanElInputNiElAviso(t *testing.T) {
	g := New(theme.Default(), "0.0.0", Options{Store: &fakeStore{exists: true, ttl: 8 * time.Hour, master: "ok"}, Seed: 1})
	g.Resize(100, 30)
	typeText(g, "abcd")
	g.errText = "Contraseña incorrecta · intento 1 de 3"

	for anim := range animCount {
		g.activeAnim = anim
		g.animStart = g.now
		for ms := 0; ms < int(animDuration(anim).Milliseconds()); ms += 100 {
			g.Tick(g.animStart.Add(time.Duration(ms) * time.Millisecond))
			plain := ansi.Strip(g.Render(nil))
			if !strings.Contains(plain, "••••") {
				t.Fatalf("anim %d @%dms pisó los puntos del input:\n%s", anim, ms, plain)
			}
			if !strings.Contains(plain, g.errText) {
				t.Fatalf("anim %d @%dms pisó el aviso de error", anim, ms)
			}
		}
	}
}

func TestTresErroresDisparanCRTYCierran(t *testing.T) {
	st := &fakeStore{exists: true, ttl: 8 * time.Hour, master: "buena-clave"}
	g := New(theme.Default(), "0.0.0", Options{Store: st, Seed: 99})
	g.Resize(80, 24)

	var seenAnims []errorAnim
	for attempt := 1; attempt <= 2; attempt++ {
		typeText(g, "mala")
		cmd := g.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		runCmd(g, cmd)
		if g.attempts != attempt || g.phase != phaseInput || g.pw != "" {
			t.Fatalf("intento %d: estado inesperado phase=%v attempts=%d", attempt, g.phase, g.attempts)
		}
		seenAnims = append(seenAnims, g.activeAnim)
	}
	if seenAnims[0] == seenAnims[1] {
		t.Errorf("dos errores seguidos repitieron la misma animación: %v", seenAnims)
	}

	// Tercer error -> CRT -> OutcomeLockedOut.
	typeText(g, "mala")
	runCmd(g, g.Update(tea.KeyPressMsg{Code: tea.KeyEnter}))
	if g.phase != phaseCRT {
		t.Fatalf("al 3er error debía entrar en phaseCRT, fue %v", g.phase)
	}
	g.Tick(g.phaseStart.Add(crtTotalDur))
	if !g.Done() || g.Outcome() != OutcomeLockedOut {
		t.Fatalf("esperaba OutcomeLockedOut, fue done=%v outcome=%v", g.Done(), g.Outcome())
	}
}

func TestFlujoCreacionYOmision(t *testing.T) {
	st := &fakeStore{exists: false, ttl: 8 * time.Hour}
	g := New(theme.Default(), "0.0.0", Options{Store: st, AllowSkip: true, Seed: 5})
	g.Resize(80, 24)

	// Contraseña corta no cuenta como intento ni cierra.
	typeText(g, "123")
	g.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if !strings.Contains(g.errText, "Mínimo") || g.attempts != 0 {
		t.Fatalf("esperaba error de longitud sin lockout: %q attempts=%d", g.errText, g.attempts)
	}

	// Paso 1 válido, paso 2 distinto.
	g.Update(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	typeText(g, "maestra-123")
	g.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if g.setupStep != 1 {
		t.Fatalf("debía avanzar al paso de confirmación")
	}
	typeText(g, "otra-cosa-1")
	g.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if !strings.Contains(g.errText, "no coinciden") || g.attempts != 0 {
		t.Fatalf("debía avisar que no coinciden: %q", g.errText)
	}

	// Confirmación correcta.
	typeText(g, "maestra-123")
	cmd := g.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	runCmd(g, cmd)
	if g.phase != phaseDissolve {
		t.Fatalf("debía iniciar disolución, fue %v (err=%q)", g.phase, g.errText)
	}
	g.Tick(g.phaseStart.Add(dissolveDur))
	if !g.Done() || g.Outcome() != OutcomeCreated || st.master != "maestra-123" {
		t.Fatalf("esperaba OutcomeCreated, fue done=%v outcome=%v", g.Done(), g.Outcome())
	}

	// Esc en modo setup con AllowSkip -> OutcomeSkipped.
	g2 := New(theme.Default(), "0.0.0", Options{Store: &fakeStore{exists: false}, AllowSkip: true})
	g2.Resize(80, 24)
	g2.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if !g2.Done() || g2.Outcome() != OutcomeSkipped {
		t.Fatalf("Esc en setup debía devolver OutcomeSkipped, fue done=%v outcome=%v", g2.Done(), g2.Outcome())
	}
}

func TestErrorDeAlmacenEnSetup(t *testing.T) {
	g := New(theme.Default(), "0.0.0", Options{Store: &errStore{}})
	g.Resize(80, 24)
	g.setupStep = 1
	g.firstPW = "maestra-123"
	typeText(g, "maestra-123")
	runCmd(g, g.Update(tea.KeyPressMsg{Code: tea.KeyEnter}))
	if g.phase != phaseInput || g.setupStep != 0 || g.errText == "" {
		t.Fatalf("error de disco debe regresar a paso 0: phase=%v step=%d err=%q", g.phase, g.setupStep, g.errText)
	}
}

type errStore struct{}

func (*errStore) Exists() bool                  { return false }
func (*errStore) TTL() time.Duration            { return 8 * time.Hour }
func (*errStore) UnlockWithMaster(string) error { return errors.New("fallo") }
func (*errStore) Create(string) error           { return errors.New("fallo de disco") }
