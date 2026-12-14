// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package transfer

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"math"
	"strings"
	"testing"

	"github.com/Abdiel130/sqlark/internal/driver"
)

// xlsxCell es una celda leída de la hoja.
type xlsxCell struct {
	Ref    string `xml:"r,attr"`
	Type   string `xml:"t,attr"`
	Style  string `xml:"s,attr"`
	Value  string `xml:"v"`
	Inline string `xml:"is>t"`
}

// readXLSX abre el libro, revisa que sus partes sean XML válido y devuelve
// las celdas de la hoja por referencia (A1, B2…).
func readXLSX(t *testing.T, b []byte) map[string]xlsxCell {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatalf("no es un zip: %v", err)
	}
	var sheet []byte
	names := map[string]bool{}
	for _, f := range z.File {
		names[f.Name] = true
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(r)
		_ = r.Close()
		d := xml.NewDecoder(bytes.NewReader(body))
		for {
			if _, err := d.Token(); errors.Is(err, io.EOF) {
				break
			} else if err != nil {
				t.Fatalf("%s no es XML válido: %v", f.Name, err)
			}
		}
		if f.Name == "xl/worksheets/sheet1.xml" {
			sheet = body
		}
	}
	for _, n := range []string{"[Content_Types].xml", "_rels/.rels", "xl/workbook.xml", "xl/_rels/workbook.xml.rels", "xl/styles.xml"} {
		if !names[n] {
			t.Errorf("falta %s", n)
		}
	}
	var ws struct {
		Rows []struct {
			Cells []xlsxCell `xml:"c"`
		} `xml:"sheetData>row"`
	}
	if err := xml.Unmarshal(sheet, &ws); err != nil {
		t.Fatal(err)
	}
	out := map[string]xlsxCell{}
	for _, r := range ws.Rows {
		for _, c := range r.Cells {
			out[c.Ref] = c
		}
	}
	return out
}

func TestExportarTablaAXLSX(t *testing.T) {
	c, info := openMemory(t)
	load(t, c, info, seed)
	var b bytes.Buffer
	n, err := ExportTable(context.Background(), c, info, "", "clientes", FormatXLSX, &b)
	if err != nil || n != 2 {
		t.Fatalf("XLSX: %d %v", n, err)
	}
	cells := readXLSX(t, b.Bytes())
	check := func(ref, typ, val string) {
		t.Helper()
		got := cells[ref]
		v := got.Value
		if got.Type == "inlineStr" {
			v = got.Inline
		}
		if got.Type != typ || v != val {
			t.Errorf("%s = %q (%s), quería %q (%s)", ref, v, got.Type, val, typ)
		}
	}
	check("A1", "inlineStr", "id")
	check("E1", "inlineStr", "saldo")
	check("A2", "", "1")
	check("B2", "inlineStr", "Ana; O'Neil")
	check("D2", "inlineStr", "0x00ff10")
	check("E3", "", "-0.25")
	if cells["A1"].Style != "1" {
		t.Errorf("el encabezado va en negritas: %+v", cells["A1"])
	}
	if _, ok := cells["D3"]; ok {
		t.Error("NULL debe quedar como celda vacía")
	}
	// La fecha va como número de días con su formato.
	if a := cells["C2"]; a.Type != "" || a.Style != "2" || !strings.HasPrefix(a.Value, "45293.12") {
		t.Errorf("fecha: %+v", a)
	}
}

func TestExportarColumnasElegidas(t *testing.T) {
	c, info := openMemory(t)
	load(t, c, info, seed)
	var b bytes.Buffer
	if _, err := ExportQuery(context.Background(), c, info, "", "SELECT id, nombre, saldo FROM clientes", []int{2, 0}, FormatCSV, &b); err != nil {
		t.Fatal(err)
	}
	if want := "saldo,id\n1.5,1\n-0.25,2\n"; b.String() != want {
		t.Errorf("CSV:\n%s\nquería:\n%s", b.String(), want)
	}
	if _, err := ExportQuery(context.Background(), c, info, "", "SELECT id FROM clientes", []int{3}, FormatCSV, io.Discard); err == nil {
		t.Error("una columna que no existe debe fallar")
	}
}

func TestXLSXVacio(t *testing.T) {
	c, info := openMemory(t)
	load(t, c, info, seed)
	var b bytes.Buffer
	if _, err := ExportQuery(context.Background(), c, info, "", "SELECT * FROM clientes WHERE 0", nil, FormatXLSX, &b); err != nil {
		t.Fatal(err)
	}
	if cells := readXLSX(t, b.Bytes()); len(cells) != 6 {
		t.Errorf("solo el encabezado: %v", cells)
	}
}

func TestXLSXNumeros(t *testing.T) {
	for s, want := range map[string]bool{
		"0": true, "-12": true, "3.25": true, "0.5": true, "1e10": true,
		"007": false, "123456789012345": true, "1234567890123456": false,
		"12345678901234567890": false, "abc": false, "": false, "1e999": false,
	} {
		if got := xlsxNumber(s); got != want {
			t.Errorf("xlsxNumber(%q) = %v", s, got)
		}
	}
}

func TestXLSXFechas(t *testing.T) {
	for s, want := range map[string]struct {
		serial float64
		style  int
		ok     bool
	}{
		"2024-01-02":          {45293, styleDate, true},
		"2024-01-02 12:00:00": {45293.5, styleDateTime, true},
		"2024-01-02T06:00:00": {45293.25, styleDateTime, true},
		"18:00:00":            {0.75, styleTime, true},
		"0000-00-00 00:00:00": {0, 0, false},
		"-838:59:59":          {0, 0, false},
		"ayer":                {0, 0, false},
	} {
		serial, style, ok := xlsxTime(s)
		if ok != want.ok || style != want.style || math.Abs(serial-want.serial) > 1e-9 {
			t.Errorf("xlsxTime(%q) = %v %v %v", s, serial, style, ok)
		}
	}
}

func TestXLSXTextos(t *testing.T) {
	var b bytes.Buffer
	w := newXLSXWriter(&b, []driver.ResultColumn{{Name: "t"}})
	long := strings.Repeat("x", xlsxMaxText+10)
	for _, s := range []string{"a<b>&c\x01", long} {
		if err := w.row([]driver.Value{{S: s}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.end(); err != nil {
		t.Fatal(err)
	}
	cells := readXLSX(t, b.Bytes())
	if got := cells["A2"].Inline; got != "a<b>&c\uFFFD" {
		t.Errorf("escape: %q", got)
	}
	if got := len(cells["A3"].Inline); got != xlsxMaxText {
		t.Errorf("recorte: %d", got)
	}
}

func TestColRef(t *testing.T) {
	for i, want := range map[int]string{0: "A", 25: "Z", 26: "AA", 27: "AB", 701: "ZZ", 702: "AAA"} {
		if got := colRef(i); got != want {
			t.Errorf("colRef(%d) = %s", i, got)
		}
	}
}
