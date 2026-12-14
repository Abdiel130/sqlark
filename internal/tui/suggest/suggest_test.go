// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package suggest

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/Abdiel130/sqlark/internal/complete"
	"github.com/Abdiel130/sqlark/internal/theme"
)

func items(labels ...string) []complete.Item {
	out := make([]complete.Item, len(labels))
	for i, l := range labels {
		out[i] = complete.Item{Label: l, Insert: l, Cursor: -1, Kind: complete.KindColumn}
	}
	return out
}

func TestTabAceptaYEnterSoloTrasElegir(t *testing.T) {
	var p Popup
	p.Show(complete.Result{Prefix: "no", Items: items("nombre", "nota")})
	if p.Key("tab") != Accept {
		t.Error("tab acepta la primera")
	}
	if p.Key("enter") != Pass || p.Open() {
		t.Error("enter sin elegir cierra la lista y deja pasar la tecla")
	}
	p.Show(complete.Result{Prefix: "no", Items: items("nombre", "nota")})
	if p.Key("down") != Handled || p.Key("enter") != Accept {
		t.Error("con flechas, enter acepta")
	}
	if it, _ := p.Selected(); it.Label != "nota" {
		t.Errorf("elegida = %q", it.Label)
	}
	if p.Key("down"); p.Key("esc") != Dismiss || p.Open() {
		t.Error("esc cierra")
	}
}

func TestTabConLaPalabraYaEscritaDejaPasar(t *testing.T) {
	var p Popup
	p.Show(complete.Result{Prefix: "nombre", Items: items("nombre", "nombre_corto")})
	if p.Key("tab") != Pass || p.Open() {
		t.Error("si ya está escrita, tab hace lo del campo")
	}
}

func TestFlechasDanLaVuelta(t *testing.T) {
	var p Popup
	p.Show(complete.Result{Items: items("a", "b", "c")})
	p.Key("up")
	if it, _ := p.Selected(); it.Label != "c" {
		t.Errorf("arriba desde la primera va a la última: %q", it.Label)
	}
}

func TestDibujoClicYRueda(t *testing.T) {
	var p Popup
	p.Show(complete.Result{Prefix: "c", Items: items("ciudad", "cliente_id", "codigo")})
	bg := make([]string, 20)
	for i := range bg {
		bg[i] = strings.Repeat(" ", 80)
	}
	out := p.Overlay(theme.Default(), bg, 10, 2, 0, 20)
	if !strings.Contains(ansi.Strip(out[3]), "ciudad") {
		t.Fatalf("la lista va debajo del cursor:\n%s", ansi.Strip(strings.Join(out[:6], "\n")))
	}
	x := strings.Index(ansi.Strip(out[4]), "cliente_id")
	if !p.Wheel(x, 4, 1) {
		t.Fatal("la rueda sobre la lista mueve la elección")
	}
	if p.Click(x, 5) != Accept {
		t.Fatal("clic sobre una sugerencia la acepta")
	}
	if it, _ := p.Selected(); it.Label != "codigo" {
		t.Errorf("el clic elige la de su fila: %q", it.Label)
	}
	if p.Click(79, 19) != Pass || p.Open() {
		t.Error("clic fuera cierra y deja pasar")
	}
}

func TestOverlayArribaSiNoCabe(t *testing.T) {
	var p Popup
	p.Show(complete.Result{Items: items("uno", "dos")})
	bg := make([]string, 10)
	out := p.Overlay(theme.Default(), bg, 0, 9, 0, 10)
	if !strings.Contains(ansi.Strip(strings.Join(out[:9], "\n")), "uno") {
		t.Error("sin lugar abajo, la lista va arriba")
	}
}

func TestApplyYGhost(t *testing.T) {
	it := complete.Item{Insert: "COUNT()", Cursor: 6}
	text, cur := Apply("SELECT cou FROM t", 7, 10, it)
	if text != "SELECT COUNT() FROM t" || cur != 13 {
		t.Errorf("Apply = %q, %d", text, cur)
	}
	r := complete.Result{Prefix: "cou"}
	if g := Ghost(r, it); g != "NT()" {
		t.Errorf("Ghost = %q", g)
	}
	if g := Ghost(r, complete.Item{Insert: "nombre"}); g != "" {
		t.Errorf("sin coincidir el inicio no hay fantasma: %q", g)
	}
}
