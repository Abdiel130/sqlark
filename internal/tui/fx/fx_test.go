// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package fx

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/Abdiel130/sqlark/internal/theme"
)

func TestCurvasRespetanExtremos(t *testing.T) {
	for name, f := range map[string]func(float64) float64{
		"OutCubic": OutCubic, "InCubic": InCubic, "InOutCubic": InOutCubic, "OutBack": OutBack,
	} {
		if v := f(0); v > 1e-9 || v < -1e-9 {
			t.Errorf("%s(0) = %v", name, v)
		}
		if v := f(1); v < 1-1e-9 || v > 1+1e-9 {
			t.Errorf("%s(1) = %v", name, v)
		}
	}
	if OutBack(0.8) <= 1 {
		t.Error("OutBack debe pasarse de 1 antes de asentarse")
	}
	if Progress(50*time.Millisecond, 0, 100*time.Millisecond) != 0.5 {
		t.Error("Progress a la mitad")
	}
	if Progress(0, time.Second, 0) != 0 || Progress(time.Second, time.Second, 0) != 1 {
		t.Error("Progress con duración cero")
	}
}

func TestLienzoAgrupaEstilos(t *testing.T) {
	c := NewCanvas(5, 1)
	red := theme.RGB{R: 255}
	c.Text(0, 0, "ab", red, false)
	c.Set(4, 0, 'z', red, true)
	c.Set(9, 9, 'x', red, false) // fuera: se ignora
	line := c.Lines()[0]
	if got := ansi.Strip(line); got != "ab  z" {
		t.Fatalf("texto = %q", got)
	}
	if n := strings.Count(line, "38;2;255;0;0"); n != 2 {
		t.Errorf("se esperaban 2 secuencias de color (ab y z), hubo %d", n)
	}
	if c.At(-1, 0) != (Cell{}) {
		t.Error("At fuera de límites")
	}
}

func TestHorizonteCubreElAnchoYBrillaEnElAncla(t *testing.T) {
	p := theme.Alba
	for _, w := range []int{1, 7, 80, 213} {
		line := SplashHorizon.Line(w, p)
		if got := ansi.StringWidth(line); got != w {
			t.Errorf("ancho %d: la línea mide %d", w, got)
		}
		if strings.Contains(ansi.Strip(line), " ") {
			t.Errorf("ancho %d: el horizonte completo no debe tener huecos", w)
		}
	}
	c := NewCanvas(81, 1)
	SplashHorizon.Draw(c, 0, p)
	if c.At(40, 0).Rune != '━' || c.At(0, 0).Rune != '─' {
		t.Error("el centro debe ser el trazo grueso y los extremos el fino")
	}
	half := Horizon{Anchor: 0.5, Spread: 0.3, Reach: 0.5}
	c = NewCanvas(81, 1)
	half.Draw(c, 0, p)
	if c.At(0, 0).Rune != 0 || c.At(40, 0).Rune == 0 {
		t.Error("con Reach 0.5 la línea solo cubre la mitad central")
	}
}

func TestOverlayYFit(t *testing.T) {
	bg := Fit("0123456789\nabcdefghij", 10, 3)
	if len(bg) != 3 || ansi.StringWidth(bg[2]) != 10 {
		t.Fatalf("Fit = %q", bg)
	}
	out := Overlay(bg, "XY\nZW", 3, 1)
	if got := ansi.Strip(out[1]); got != "abcXYfghij" {
		t.Errorf("fila 1 = %q", got)
	}
	if got := ansi.Strip(out[2]); got != "   ZW     " {
		t.Errorf("fila 2 = %q", got)
	}
	if ansi.Strip(out[0]) != "0123456789" {
		t.Error("la fila 0 no debe cambiar")
	}
	if got := PadRight("abcdef", 3); got != "abc" {
		t.Errorf("PadRight recorta = %q", got)
	}
	d := Dim([]string{theme.Fg(theme.Alba.Amber).Render("hola")}, theme.Alba.Faint)
	if ansi.Strip(d[0]) != "hola" {
		t.Error("Dim conserva el texto")
	}
}

func TestFillMantieneElFondo(t *testing.T) {
	bg := theme.RGB{R: 1, G: 2, B: 3}
	in := "a" + theme.Fg(theme.Alba.Amber).Render("b") + "c"
	out := Fill(in, bg, 6)
	if ansi.Strip(out) != "abc   " {
		t.Fatalf("texto = %q", ansi.Strip(out))
	}
	if n := strings.Count(out, "48;2;1;2;3"); n < 2 {
		t.Errorf("el fondo debe reponerse tras cada reinicio: %q", out)
	}
	c := NewCanvas(2, 1)
	c.Set(0, 0, 'x', theme.Alba.Amber, false)
	if !strings.Contains(Fill(c.Lines()[0], bg, 2), "\x1b[0;48;2;1;2;3;38;2;") {
		t.Error("las secuencias del lienzo también conservan el fondo")
	}
}

func TestTelonAbreDesdeLaFilaYTermina(t *testing.T) {
	from := make([]string, 10)
	to := make([]string, 10)
	for i := range from {
		from[i] = strings.Repeat("a", 20)
		to[i] = strings.Repeat("b", 20)
	}
	if got := Split(from, to, 6, 0.3, 0, theme.Alba); ansi.Strip(strings.Join(got, "")) != strings.Repeat("a", 200) {
		t.Error("al inicio se ve la pantalla de origen")
	}
	if got := Split(from, to, 6, 0.3, 1, theme.Alba); strings.Join(got, "") != strings.Repeat("b", 200) {
		t.Error("al final se ve la pantalla nueva")
	}
	mid := Split(from, to, 6, 0.3, 0.5, theme.Alba)
	if len(mid) != 10 {
		t.Fatalf("mide lo mismo: %d", len(mid))
	}
	var rows []string
	for _, l := range mid {
		if w := ansi.StringWidth(l); w != 20 {
			t.Fatalf("cada línea mide el ancho: %d", w)
		}
		rows = append(rows, ansi.Strip(l)[:1])
	}
	got := strings.Join(rows, "")
	// Arriba lo viejo, en medio lo nuevo enmarcado por horizontes, abajo lo viejo.
	if !strings.HasPrefix(got, "a") || !strings.HasSuffix(got, "a") || !strings.Contains(got, "b") || strings.Count(got, "a") < 2 {
		t.Errorf("a media transición el telón está abierto en medio: %q", got)
	}
}
