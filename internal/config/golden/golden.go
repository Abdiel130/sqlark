// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

// Package golden congela formatos para las pruebas: describe los campos que
// se guardan en disco (o las opciones de la línea de comandos) como texto y
// lo compara con un archivo de testdata. Si algo cambia, la prueba falla y
// dice qué; si el cambio es a propósito y compatible (solo agrega), se
// regenera con SQLARK_UPDATE_GOLDEN=1 y se documenta.
package golden

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Schema describe, una por renglón, las claves que el codificador escribe
// para cada tipo: «Tipo.clave tipo». Recorre los structs anidados, slices y
// mapas. tag es la etiqueta a leer: "toml" o "json".
func Schema(tag string, values ...any) string {
	var b strings.Builder
	seen := map[reflect.Type]bool{}
	for _, v := range values {
		walk(&b, tag, reflect.TypeOf(v), seen)
	}
	return b.String()
}

func walk(b *strings.Builder, tag string, t reflect.Type, seen map[reflect.Type]bool) {
	t = elem(t)
	if t.Kind() != reflect.Struct || seen[t] || t.PkgPath() == "time" {
		return
	}
	seen[t] = true
	var nested []reflect.Type
	for f := range t.Fields() {
		if !f.IsExported() {
			continue
		}
		name, opts, _ := strings.Cut(f.Tag.Get(tag), ",")
		if name == "-" {
			continue
		}
		if name == "" {
			name = f.Name
		}
		extra := ""
		if strings.Contains(opts, "omitempty") {
			extra = " (opcional)"
		}
		fmt.Fprintf(b, "%s.%s %s%s\n", t.Name(), name, f.Type, extra)
		nested = append(nested, f.Type)
	}
	for _, n := range nested {
		walk(b, tag, n, seen)
	}
}

// elem quita punteros, slices y mapas hasta el tipo de los elementos.
func elem(t reflect.Type) reflect.Type {
	for {
		switch t.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Array, reflect.Map:
			t = t.Elem()
		default:
			return t
		}
	}
}

// Check compara got con testdata/<name>. Con SQLARK_UPDATE_GOLDEN=1 lo
// reescribe.
func Check(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if os.Getenv("SQLARK_UPDATE_GOLDEN") == "1" {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (se crea con SQLARK_UPDATE_GOLDEN=1)", err)
	}
	if string(want) == got {
		return
	}
	wl, gl := lines(string(want)), lines(got)
	var diff []string
	for _, l := range strings.Split(strings.TrimSpace(string(want)), "\n") {
		if !gl[l] {
			diff = append(diff, "  − "+l)
		}
	}
	for _, l := range strings.Split(strings.TrimSpace(got), "\n") {
		if !wl[l] {
			diff = append(diff, "  + "+l)
		}
	}
	t.Fatalf("el formato congelado de %s cambió:\n%s\n"+
		"Quitar o renombrar rompe a quien ya lo usa. Si solo se agrega, regenerar con "+
		"SQLARK_UPDATE_GOLDEN=1 y documentarlo.", name, strings.Join(diff, "\n"))
}

func lines(s string) map[string]bool {
	m := map[string]bool{}
	for _, l := range strings.Split(strings.TrimSpace(s), "\n") {
		m[l] = true
	}
	return m
}
