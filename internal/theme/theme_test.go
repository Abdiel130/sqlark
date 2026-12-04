// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package theme

import (
	"math"
	"reflect"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestHexYMezcla(t *testing.T) {
	c := Hex("#ff8000")
	if c != (RGB{255, 128, 0}) {
		t.Fatalf("Hex = %v", c)
	}
	if c.String() != "#ff8000" {
		t.Errorf("String = %s", c)
	}
	a, b := RGB{0, 0, 0}, RGB{200, 100, 50}
	if got := a.Mix(b, 0.5); got != (RGB{100, 50, 25}) {
		t.Errorf("Mix 0.5 = %v", got)
	}
	if a.Mix(b, -1) != a || a.Mix(b, 2) != b {
		t.Error("Mix debe limitar t a 0..1")
	}
	if Ramp(1, a, b) != b || Ramp(0, a, b) != a {
		t.Error("Ramp debe devolver los extremos")
	}
}

func TestHexInvalidoEntraEnPanico(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("se esperaba pánico")
		}
	}()
	Hex("rojo")
}

// luminancia relativa (WCAG) para revisar contraste.
func lum(c RGB) float64 {
	ch := func(v uint8) float64 {
		x := float64(v) / 255
		if x <= 0.03928 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	return 0.2126*ch(c.R) + 0.7152*ch(c.G) + 0.0722*ch(c.B)
}

func contrast(a, b RGB) float64 {
	la, lb := lum(a), lum(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// TestContrasteDeLasPaletas: el texto y los acentos se leen bien sobre el
// fondo y sobre la fila seleccionada, en las dos variantes.
func TestContrasteDeLasPaletas(t *testing.T) {
	for _, p := range []Palette{Alba, AlbaClara} {
		for _, bg := range []struct {
			name string
			c    RGB
		}{{"Ink", p.Ink}, {"Surface", p.Surface}} {
			checks := map[string]struct {
				c   RGB
				min float64
			}{
				"Text": {p.Text, 7}, "Bright": {p.Bright, 7}, "Muted": {p.Muted, 3.5},
				"Amber": {p.Amber, 3}, "Sage": {p.Sage, 3}, "Sky": {p.Sky, 3}, "Red": {p.Red, 3},
			}
			for name, ck := range checks {
				if got := contrast(ck.c, bg.c); got < ck.min {
					t.Errorf("%s: %s sobre %s tiene contraste %.2f (mínimo %.1f)", p.Name, name, bg.name, got, ck.min)
				}
			}
		}
		for _, e := range []string{"mysql", "mariadb", "sqlite", "postgres", "mssql"} {
			if got := contrast(p.Engine(e), p.Ink); got < 3 {
				t.Errorf("%s: color del motor %s con contraste %.2f", p.Name, e, got)
			}
		}
	}
}

// TestPaletasCompletas: ningún color quedó sin definir (negro puro).
func TestPaletasCompletas(t *testing.T) {
	for _, p := range []Palette{Alba, AlbaClara} {
		v := reflect.ValueOf(p)
		for i := range v.NumField() {
			if c, ok := v.Field(i).Interface().(RGB); ok && c == (RGB{}) {
				t.Errorf("%s: %s sin color", p.Name, v.Type().Field(i).Name)
			}
		}
	}
}

func TestMotorDesconocidoUsaColorApagado(t *testing.T) {
	if Alba.Engine("oracle") != Alba.Muted {
		t.Error("un motor desconocido debe usar Muted")
	}
}

func TestWordmarkYPistas(t *testing.T) {
	th := Default()
	if got := ansi.Strip(th.Wordmark()); got != "sqlark" {
		t.Errorf("Wordmark = %q", got)
	}
	if got := ansi.Strip(th.Hints("a", "agregar", "?", "ayuda")); got != "a agregar   ? ayuda" {
		t.Errorf("Hints = %q", got)
	}
}
