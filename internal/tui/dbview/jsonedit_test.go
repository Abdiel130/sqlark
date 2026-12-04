// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package dbview

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Abdiel130/sqlark/internal/theme"
)

func openAjustes(t *testing.T, w, h int, o Options) (*Model, *tableView) {
	t.Helper()
	o.Table = "ajustes"
	m := open(t, w, h, o)
	v := m.mustTable(t, "ajustes")
	v.col = v.schema.Col("opciones")
	return m, v
}

func TestEditorJSONSeVeFormateado(t *testing.T) {
	for _, size := range [][2]int{{60, 16}, {100, 30}, {200, 50}} {
		m, _ := openAjustes(t, size[0], size[1], Options{})
		press(m, "enter")
		if m.edit == nil || m.edit.area == nil {
			t.Fatal("Enter en una columna JSON abre el editor de JSON")
		}
		if n := len(m.edit.area.lines); n != 6 {
			t.Fatalf("el JSON se abre con una llave por línea: %d líneas\n%s", n, m.edit.area.value())
		}
		lines := m.Lines()
		if len(lines) != size[1] {
			t.Fatalf("%dx%d: %d líneas", size[0], size[1], len(lines))
		}
		for i, l := range lines {
			if w := ansi.StringWidth(l); w != size[0] {
				t.Fatalf("%dx%d: la línea %d mide %d", size[0], size[1], i, w)
			}
		}
		if s := screen(m); !strings.Contains(s, `"impresora": "termica-80mm"`) || !strings.Contains(s, "JSON válido") {
			t.Fatalf("se ve el JSON formateado y su estado:\n%s", s)
		}
	}
}

func TestEditorJSONGuardaCompacto(t *testing.T) {
	m, v := openAjustes(t, 140, 40, Options{})
	press(m, "enter", "ctrl+s")
	if m.edit != nil || v.pend.count() != 0 {
		t.Fatal("sin cambios, ctrl+s cierra y no deja nada pendiente")
	}
	press(m, "enter", "down", "end", "enter", `"nuevo": [1, 2],`, "ctrl+s")
	if m.edit != nil {
		t.Fatal("ctrl+s deja el valor")
	}
	val, _ := v.cell(v.row, v.col)
	want := `{"recordatorio_checkout":true,"nuevo":[1,2],"minutos_tolerancia":30,"impresora":"termica-80mm","copias_ticket":2}`
	if val.S != want {
		t.Fatalf("se guarda compacto y en orden:\n%s\n%s", val.S, want)
	}
}

func TestEditorJSONNoDejaJSONInvalido(t *testing.T) {
	m, v := openAjustes(t, 140, 40, Options{})
	press(m, "enter", "ctrl+end", "backspace", "ctrl+s")
	if m.edit == nil || v.pend.count() != 0 {
		t.Fatal("un JSON sin cerrar no se acepta: el editor sigue abierto")
	}
	if s := screen(m); !strings.Contains(s, "falta cerrar") {
		t.Fatalf("dice qué falta:\n%s", s)
	}
	press(m, "esc")
	if m.edit != nil || v.pend.count() != 0 {
		t.Fatal("esc cancela sin cambios")
	}
}

func TestEditorJSONPegarYFormatear(t *testing.T) {
	m, v := openAjustes(t, 140, 40, Options{})
	press(m, "enter", "ctrl+end")
	for range 200 {
		press(m, "backspace")
	}
	run(m, m.Update(tea.PasteMsg{Content: "{\"a\":1,\n\"b\":{\"c\":[true,null]}}"}))
	if n := len(m.edit.area.lines); n != 2 {
		t.Fatalf("lo pegado conserva sus saltos de línea: %d", n)
	}
	press(m, "ctrl+f")
	if n := len(m.edit.area.lines); n != 9 {
		t.Fatalf("ctrl+f formatea: %d líneas\n%s", n, m.edit.area.value())
	}
	press(m, "ctrl+s")
	if val, _ := v.cell(v.row, v.col); val.S != `{"a":1,"b":{"c":[true,null]}}` {
		t.Fatalf("se guarda compacto: %s", val.S)
	}
}

func TestEditorJSONSangraAlAbrirLlaves(t *testing.T) {
	ta := newTextArea("")
	ta.insert("{}")
	ta.col = 1
	ta.newline()
	if got := ta.value(); got != "{\n  \n}" || ta.row != 1 || ta.col != 2 {
		t.Fatalf("Enter entre llaves sangra y baja el cierre: %q (%d,%d)", got, ta.row, ta.col)
	}
	ta.key(tea.KeyPressMsg{Code: tea.KeyBackspace}, 10)
	if ta.col != 0 {
		t.Fatalf("backspace en la sangría borra un nivel: %d", ta.col)
	}
}

func TestEditorJSONSoloLectura(t *testing.T) {
	m, v := openAjustes(t, 140, 40, Options{ReadOnly: true})
	press(m, "enter")
	if m.edit == nil || !m.edit.readOnly {
		t.Fatal("en solo lectura el JSON se abre para leerlo")
	}
	press(m, "x", "backspace", "ctrl+s")
	if m.edit != nil || v.pend.count() != 0 {
		t.Fatal("en solo lectura no se escribe y ctrl+s solo cierra")
	}
}

func TestProblemaJSONDiceDonde(t *testing.T) {
	err := jsonProblem("{\n  \"a\": 1\n  \"b\": 2\n}")
	if err == nil || !strings.Contains(err.Error(), "línea 3") || !strings.Contains(err.Error(), "coma") {
		t.Fatalf("el error dice la línea: %v", err)
	}
	if jsonProblem(`[1, 2]`) != nil {
		t.Fatal("un JSON válido no tiene problema")
	}
	if err := jsonProblem(`{} {}`); err == nil {
		t.Fatal("sobra texto después del valor")
	}
}

func TestEditorJSONColorNoCambiaConElCursor(t *testing.T) {
	th := theme.Default()
	p := th.P
	bg := p.Raised
	l := []rune(`  "impresora": "termica-80mm", "n": 30`)
	colors := jsonColors(p, l)
	paint := func(c theme.RGB, s string) string { return theme.Fg(c).Background(bg).Render(s) }
	// Cursor a media palabra del texto: lo que sigue sigue siendo texto, no número.
	at := strings.Index(string(l), "-80mm")
	out := jsonPaint(th, l, colors, 0, len(l), at, bg)
	if !strings.Contains(out, paint(p.Sage, `-80mm"`)) {
		t.Fatal("el resto del texto conserva su color con el cursor en medio")
	}
	// Cursor a media llave: sigue siendo llave.
	at = strings.Index(string(l), "presora")
	out = jsonPaint(th, l, colors, 0, len(l), at, bg)
	if !strings.Contains(out, paint(p.Sky, `presora"`)) {
		t.Fatal("el resto de la llave conserva su color con el cursor en medio")
	}
	// Recortada a lo ancho, una llave se ve como llave aunque «:» no quepa.
	out = jsonPaint(th, l, colors, 2, 8, -1, bg)
	if out != paint(p.Sky, `"impre`) {
		t.Fatal("el recorte no cambia el color")
	}
}
