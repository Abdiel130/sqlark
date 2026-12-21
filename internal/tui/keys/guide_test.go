// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package keys

import (
	"os"
	"strings"
	"testing"
)

// La lista de atajos de docs/guia.md sale de este registro. Si se agrega o
// cambia un atajo, esta prueba falla hasta regenerarla con
// SQLARK_UPDATE_GOLDEN=1.
func TestGuiaDeAtajosAlDia(t *testing.T) {
	const (
		path  = "../../../docs/guia.md"
		start = "<!-- atajos:inicio (lo genera TestGuiaDeAtajosAlDia) -->\n"
		end   = "<!-- atajos:fin -->"
	)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	doc := string(data)
	i, j := strings.Index(doc, start), strings.Index(doc, end)
	if i < 0 || j < i {
		t.Fatalf("docs/guia.md debe tener los marcadores %q y %q", start, end)
	}
	got := doc[:i+len(start)] + guideKeys() + doc[j:]
	if got == doc {
		return
	}
	if os.Getenv("SQLARK_UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	t.Fatal("la lista de atajos de docs/guia.md no coincide con el registro: " +
		"regenerarla con SQLARK_UPDATE_GOLDEN=1 go test ./internal/tui/keys/")
}

// guideKeys es la lista de atajos predeterminados en Markdown, por pantalla.
func guideKeys() string {
	var b strings.Builder
	for _, s := range ScopeOrder {
		b.WriteString("\n### " + ScopeTitles[s] + "\n\n| Tecla | Acción |\n|---|---|\n")
		for _, a := range Actions {
			if a.Scope != s {
				continue
			}
			ks := make([]string, len(a.Keys))
			for i, k := range a.Keys {
				ks[i] = "`" + docKey(k) + "`"
			}
			label := strings.Join(ks, " ")
			if label == "" {
				label = "—"
			}
			b.WriteString("| " + strings.ReplaceAll(label, "|", `\|`) + " | " + a.Title + " |\n")
		}
		if fixed := reserved[s]; len(fixed) > 0 {
			ks := make([]string, len(fixed))
			for i, k := range fixed {
				ks[i] = "`" + docKey(k) + "`"
			}
			b.WriteString("\nTeclas fijas (no se cambian): " + strings.Join(ks, " ") + ".\n")
		}
	}
	b.WriteString("\n")
	return b.String()
}

// docKey escribe una tecla como se lee en el teclado: «ctrl+q» es «Ctrl+Q»,
// «C» es «Shift+C».
func docKey(k string) string {
	names := map[string]string{
		"ctrl": "Ctrl", "alt": "Alt", "shift": "Shift", "enter": "Enter", "esc": "Esc",
		"tab": "Tab", "space": "Espacio", "backspace": "Retroceso", "delete": "Supr",
		"up": "↑", "down": "↓", "left": "←", "right": "→", "home": "Inicio", "end": "Fin",
		"pgup": "RePág", "pgdown": "AvPág",
	}
	parts := strings.Split(k, "+")
	if k == "+" {
		parts = []string{"+"}
	}
	for i, p := range parts {
		switch {
		case names[p] != "":
			parts[i] = names[p]
		case len(p) > 1 && p[0] == 'f':
			parts[i] = strings.ToUpper(p)
		case len(p) == 1 && i == len(parts)-1 && p >= "A" && p <= "Z":
			parts[i] = "Shift+" + p
		case len(p) == 1 && i > 0:
			parts[i] = strings.ToUpper(p)
		}
	}
	return strings.Join(parts, "+")
}
