// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package splash

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/Abdiel130/sqlark/internal/theme"
)

func homeLines(w, h int) []string {
	out := make([]string, h)
	for i := range out {
		out[i] = strings.Repeat("h", w)
	}
	return out
}

func TestLogotipoTieneTodasLasLetras(t *testing.T) {
	px, w := logoPixels("sqlark")
	if w != 31 {
		t.Errorf("ancho = %d, se esperaba 31", w)
	}
	if len(px) < 60 {
		t.Errorf("muy pocos píxeles: %d", len(px))
	}
	for _, p := range px {
		if p.y < 0 || p.y >= logoRows || p.x < 0 || p.x >= w {
			t.Fatalf("píxel fuera de la rejilla: %+v", p)
		}
	}
}

// TestCuadrosMidenLaPantalla: en cualquier tamaño y momento, el cuadro mide
// exactamente la terminal y no entra en pánico.
func TestCuadrosMidenLaPantalla(t *testing.T) {
	sizes := [][2]int{{20, 6}, {40, 12}, {60, 14}, {80, 24}, {200, 60}}
	for _, sz := range sizes {
		w, h := sz[0], sz[1]
		s := New(theme.Default(), "0.0.0")
		s.Resize(w, h)
		for ms := 0; ms <= 2600; ms += 50 {
			s.Advance(time.Duration(ms) * time.Millisecond)
			lines := strings.Split(s.Render(homeLines(w, h)), "\n")
			if len(lines) != h {
				t.Fatalf("%dx%d @%dms: %d filas", w, h, ms, len(lines))
			}
			for i, l := range lines {
				if got := ansi.StringWidth(l); got != w {
					t.Fatalf("%dx%d @%dms fila %d mide %d", w, h, ms, i, got)
				}
			}
		}
		if !s.Done() {
			t.Errorf("%dx%d: el splash no terminó solo", w, h)
		}
	}
}

func TestLogoCompletoAntesDeSalir(t *testing.T) {
	s := New(theme.Default(), "0.0.0")
	s.Resize(100, 30)
	s.Advance(1600 * time.Millisecond)
	out := ansi.Strip(s.Render(homeLines(100, 30)))
	if n := strings.Count(out, "█"); n != 2*len(s.parts) {
		t.Errorf("a los 1.6 s todas las letras deben estar en su lugar: %d bloques de %d", n, 2*len(s.parts))
	}
	if !strings.Contains(out, Tagline) {
		t.Error("falta el lema")
	}
}

func TestTeclaAdelantaLaSalida(t *testing.T) {
	s := New(theme.Default(), "0.0.0")
	s.Resize(100, 30)
	s.Advance(300 * time.Millisecond)
	s.Skip()
	s.Advance(300*time.Millisecond + skipExitDur)
	if !s.Done() {
		t.Error("tras saltar, el splash debe terminar en skipExitDur")
	}
}

// TestSalidaTerminaEnElEncabezado: al final de la salida, el horizonte está
// en la fila del encabezado y la pantalla principal se ve debajo.
func TestSalidaTerminaEnElEncabezado(t *testing.T) {
	s := New(theme.Default(), "0.0.0")
	s.Resize(100, 30)
	s.Advance(autoExit + exitDur - time.Millisecond)
	lines := strings.Split(ansi.Strip(s.Render(homeLines(100, 30))), "\n")
	if !strings.Contains(lines[HeaderRow], "─") {
		t.Errorf("fila %d = %q: debe ser el horizonte", HeaderRow, lines[HeaderRow])
	}
	if lines[HeaderRow+1] != strings.Repeat("h", 100) {
		t.Error("debajo del horizonte debe verse la pantalla principal")
	}
}

func TestTerminalDiminutaNoMuestraSplash(t *testing.T) {
	s := New(theme.Default(), "0.0.0")
	s.Resize(20, 6)
	if !s.Done() {
		t.Error("en 20x6 no hay espacio para el splash")
	}
}

func TestHorizonRowYArranqueDesdeHorizonte(t *testing.T) {
	for _, sz := range [][2]int{{100, 30}, {50, 14}, {20, 6}} {
		s := NewFromHorizon(theme.Default(), "0.0.0")
		s.Resize(sz[0], sz[1])
		if s.mode != modeNone && s.horizon != HorizonRow(sz[0], sz[1]) {
			t.Errorf("%dx%d: horizon=%d != HorizonRow=%d", sz[0], sz[1], s.horizon, HorizonRow(sz[0], sz[1]))
		}
	}
	s := NewFromHorizon(theme.Default(), "0.0.0")
	s.Resize(100, 30)
	s.Advance(0)
	lines := strings.Split(ansi.Strip(s.Render(homeLines(100, 30))), "\n")
	row := HorizonRow(100, 30)
	if !strings.Contains(lines[row], "─") {
		t.Errorf("en t=0 de NewFromHorizon el horizonte ya debe estar trazado en fila %d: %q", row, lines[row])
	}
}
