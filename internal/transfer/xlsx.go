// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package transfer

import (
	"archive/zip"
	"bufio"
	"errors"
	"io"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Abdiel130/sqlark/internal/driver"
)

// XLSX: un libro con una hoja, escrito por partes (la hoja se va comprimiendo
// mientras llegan las filas, sin cargarlas en memoria). Los números van como
// números, las fechas como fechas de la hoja de cálculo con su formato, NULL
// como celda vacía y los bytes en 0x…. El encabezado queda fijo y con filtro.

// Límites del formato.
const (
	// XLSXMaxRows son las filas de datos que caben en una hoja (más el
	// encabezado).
	XLSXMaxRows = 1_048_575
	// xlsxMaxText es lo más que guarda una celda: un texto más largo se
	// recorta (la hoja de cálculo no abre el archivo si se pasa).
	xlsxMaxText = 32_767
	// xlsxMaxDigits: un número con más cifras pierde precisión en la hoja de
	// cálculo; se escribe como texto para no cambiarlo.
	xlsxMaxDigits = 15
)

// ErrXLSXRows: el resultado no cabe en una hoja.
var ErrXLSXRows = errors.New("el resultado pasa de 1,048,575 filas, lo más que cabe en una hoja XLSX: exporta a CSV o filtra las filas")

// Estilos de celda (posición en cellXfs).
const (
	styleNone = iota
	styleHeader
	styleDateTime
	styleDate
	styleTime
)

type xlsxWriter struct {
	z     *zip.Writer
	w     *bufio.Writer
	cols  []driver.ResultColumn
	refs  []string // letras de cada columna
	rowN  int      // renglón de la hoja en que va (1: encabezado)
	num   []byte
	start bool
}

func newXLSXWriter(w io.Writer, cols []driver.ResultColumn) *xlsxWriter {
	x := &xlsxWriter{z: zip.NewWriter(w), cols: cols, refs: make([]string, len(cols))}
	for i := range cols {
		x.refs[i] = colRef(i)
	}
	return x
}

// colRef es el nombre de la columna i (desde 0): A, B, …, Z, AA, AB…
func colRef(i int) string {
	var b []byte
	for i++; i > 0; i = (i - 1) / 26 {
		b = append([]byte{byte('A' + (i-1)%26)}, b...)
	}
	return string(b)
}

// begin escribe las partes fijas del libro y abre la hoja.
func (x *xlsxWriter) begin() error {
	x.start = true
	for _, p := range [...]struct{ name, body string }{
		{"[Content_Types].xml", xlsxContentTypes},
		{"_rels/.rels", xlsxRels},
		{"docProps/app.xml", xlsxApp},
		{"xl/workbook.xml", xlsxWorkbook},
		{"xl/_rels/workbook.xml.rels", xlsxWorkbookRels},
		{"xl/styles.xml", xlsxStyles},
	} {
		f, err := x.z.Create(p.name)
		if err != nil {
			return err
		}
		if _, err := io.WriteString(f, p.body); err != nil {
			return err
		}
	}
	f, err := x.z.Create("xl/worksheets/sheet1.xml")
	if err != nil {
		return err
	}
	x.w = bufio.NewWriterSize(f, 64<<10)
	_, _ = x.w.WriteString(xml1 + `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">`)
	if len(x.cols) > 0 {
		_, _ = x.w.WriteString(`<sheetViews><sheetView workbookViewId="0"><pane ySplit="1" topLeftCell="A2" activePane="bottomLeft" state="frozen"/></sheetView></sheetViews>`)
		_, _ = x.w.WriteString(`<cols>`)
		for i, c := range x.cols {
			w := min(max(utf8.RuneCountInString(c.Name)+4, 10), 60)
			if c.Family == driver.FamilyTime {
				w = max(w, 20)
			}
			n := strconv.Itoa(i + 1)
			_, _ = x.w.WriteString(`<col min="` + n + `" max="` + n + `" width="` + strconv.Itoa(w) + `" customWidth="1"/>`)
		}
		_, _ = x.w.WriteString(`</cols>`)
	}
	_, _ = x.w.WriteString(`<sheetData>`)
	x.rowN = 1
	_, _ = x.w.WriteString(`<row r="1">`)
	for i, c := range x.cols {
		x.text(i, c.Name, styleHeader)
	}
	_, err = x.w.WriteString(`</row>`)
	return err
}

func (x *xlsxWriter) row(r []driver.Value) error {
	if !x.start {
		if err := x.begin(); err != nil {
			return err
		}
	}
	if x.rowN > XLSXMaxRows {
		return ErrXLSXRows
	}
	x.rowN++
	_, _ = x.w.WriteString(`<row r="` + strconv.Itoa(x.rowN) + `">`)
	for i, v := range r {
		if v.Null || i >= len(x.cols) {
			continue
		}
		x.cell(i, v, x.cols[i])
	}
	_, err := x.w.WriteString(`</row>`)
	return err
}

// cell escribe un valor según su tipo.
func (x *xlsxWriter) cell(i int, v driver.Value, col driver.ResultColumn) {
	switch {
	case isBinary(v, col):
		x.text(i, hexText(v.S), styleNone)
	case (col.Family == driver.FamilyNumber || col.Family == driver.FamilyBool || col.Type == "") && xlsxNumber(v.S):
		x.number(i, strings.TrimPrefix(v.S, "+"), styleNone)
	// Sin tipo (una expresión de la consulta) una fecha también va como fecha.
	case col.Family == driver.FamilyTime || col.Type == "":
		if serial, style, ok := xlsxTime(v.S); ok {
			x.num = strconv.AppendFloat(x.num[:0], serial, 'f', -1, 64)
			x.number(i, string(x.num), style)
			return
		}
		x.text(i, v.S, styleNone)
	default:
		x.text(i, v.S, styleNone)
	}
}

func (x *xlsxWriter) ref(i int) string { return x.refs[i] + strconv.Itoa(x.rowN) }

func (x *xlsxWriter) number(i int, s string, style int) {
	_, _ = x.w.WriteString(`<c r="` + x.ref(i) + `"`)
	if style != styleNone {
		_, _ = x.w.WriteString(` s="` + strconv.Itoa(style) + `"`)
	}
	_, _ = x.w.WriteString(`><v>` + s + `</v></c>`)
}

func (x *xlsxWriter) text(i int, s string, style int) {
	_, _ = x.w.WriteString(`<c r="` + x.ref(i) + `" t="inlineStr"`)
	if style != styleNone {
		_, _ = x.w.WriteString(` s="` + strconv.Itoa(style) + `"`)
	}
	_, _ = x.w.WriteString(`><is><t xml:space="preserve">`)
	xmlText(x.w, s)
	_, _ = x.w.WriteString(`</t></is></c>`)
}

func (x *xlsxWriter) end() error {
	if !x.start {
		if err := x.begin(); err != nil {
			return err
		}
	}
	_, _ = x.w.WriteString(`</sheetData>`)
	if len(x.cols) > 0 {
		_, _ = x.w.WriteString(`<autoFilter ref="A1:` + x.refs[len(x.refs)-1] + strconv.Itoa(x.rowN) + `"/>`)
	}
	_, _ = x.w.WriteString(`</worksheet>`)
	if err := x.w.Flush(); err != nil {
		return err
	}
	return x.z.Close()
}

// xmlText escapa un texto para XML: quita los caracteres que XML no admite
// y lo recorta al máximo de una celda.
func xmlText(w *bufio.Writer, s string) {
	n := 0
	for _, r := range s {
		if n >= xlsxMaxText {
			return
		}
		n++
		switch {
		case r == '&':
			_, _ = w.WriteString("&amp;")
		case r == '<':
			_, _ = w.WriteString("&lt;")
		case r == '>':
			_, _ = w.WriteString("&gt;")
		case r == '\t' || r == '\n' || r == '\r':
			_, _ = w.WriteRune(r)
		case r < 0x20 || r == 0xFFFE || r == 0xFFFF || r == utf8.RuneError:
			_, _ = w.WriteRune('�')
		default:
			_, _ = w.WriteRune(r)
		}
	}
}

// xlsxNumber dice si s se escribe como número sin perder nada: un número
// válido, sin ceros a la izquierda (un código como 007 se queda texto) y con
// a lo más 15 cifras.
func xlsxNumber(s string) bool {
	if !driver.IsNumber(s) {
		return false
	}
	t := strings.TrimLeft(s, "+-")
	if len(t) > 1 && t[0] == '0' && t[1] != '.' {
		return false
	}
	digits := 0
	for i := 0; i < len(t); i++ {
		if t[i] == 'e' || t[i] == 'E' {
			break
		}
		if t[i] >= '0' && t[i] <= '9' {
			digits++
		}
	}
	if digits > xlsxMaxDigits {
		return false
	}
	f, err := strconv.ParseFloat(s, 64)
	return err == nil && !math.IsInf(f, 0)
}

// excelEpoch es el día 0 de las fechas de la hoja de cálculo.
var excelEpoch = time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)

// xlsxTime convierte una fecha, una fecha y hora o una hora en el número de
// días de la hoja de cálculo, con el estilo que la muestra. ok es false si no
// se reconoce (o es una fecha cero, o una hora fuera del día): va como texto.
func xlsxTime(s string) (serial float64, style int, ok bool) {
	s = strings.TrimSpace(s)
	for _, l := range [...]struct {
		layout string
		style  int
	}{
		{"2006-01-02 15:04:05.999999999", styleDateTime},
		{"2006-01-02T15:04:05.999999999", styleDateTime},
		{"2006-01-02T15:04:05.999999999Z07:00", styleDateTime},
		{"2006-01-02 15:04:05.999999999Z07:00", styleDateTime},
		{"2006-01-02 15:04:05.999999999 -0700 MST", styleDateTime},
		{"2006-01-02 15:04", styleDateTime},
		{"2006-01-02", styleDate},
		{"15:04:05.999999999", styleTime},
	} {
		t, err := time.Parse(l.layout, s)
		if err != nil {
			continue
		}
		if l.style == styleTime {
			d := time.Duration(t.Hour())*time.Hour + time.Duration(t.Minute())*time.Minute +
				time.Duration(t.Second())*time.Second + time.Duration(t.Nanosecond())
			return d.Hours() / 24, styleTime, true
		}
		// La hora tal como se escribió, sin cambiarla de zona.
		t = time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), time.UTC)
		if t.Year() < 1900 {
			return 0, 0, false
		}
		return t.Sub(excelEpoch).Hours() / 24, l.style, true
	}
	return 0, 0, false
}

const xml1 = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n"

const xlsxContentTypes = xml1 + `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
	`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
	`<Default Extension="xml" ContentType="application/xml"/>` +
	`<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>` +
	`<Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>` +
	`<Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/>` +
	`<Override PartName="/docProps/app.xml" ContentType="application/vnd.openxmlformats-officedocument.extended-properties+xml"/>` +
	`</Types>`

const xlsxRels = xml1 + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
	`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/>` +
	`<Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/extended-properties" Target="docProps/app.xml"/>` +
	`</Relationships>`

const xlsxApp = xml1 + `<Properties xmlns="http://schemas.openxmlformats.org/officeDocument/2006/extended-properties"><Application>sqlark</Application></Properties>`

const xlsxWorkbook = xml1 + `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">` +
	`<sheets><sheet name="Datos" sheetId="1" r:id="rId1"/></sheets>` +
	`</workbook>`

const xlsxWorkbookRels = xml1 + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
	`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/>` +
	`<Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>` +
	`</Relationships>`

// Estilos: 0 normal, 1 encabezado en negritas, 2 fecha y hora, 3 fecha,
// 4 hora (el orden de cellXfs es el de las constantes style…).
const xlsxStyles = xml1 + `<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">` +
	`<numFmts count="3">` +
	`<numFmt numFmtId="164" formatCode="yyyy\-mm\-dd\ hh:mm:ss"/>` +
	`<numFmt numFmtId="165" formatCode="yyyy\-mm\-dd"/>` +
	`<numFmt numFmtId="166" formatCode="hh:mm:ss"/>` +
	`</numFmts>` +
	`<fonts count="2"><font><sz val="11"/><name val="Calibri"/></font><font><b/><sz val="11"/><name val="Calibri"/></font></fonts>` +
	`<fills count="2"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill></fills>` +
	`<borders count="1"><border><left/><right/><top/><bottom/><diagonal/></border></borders>` +
	`<cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs>` +
	`<cellXfs count="5">` +
	`<xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/>` +
	`<xf numFmtId="0" fontId="1" fillId="0" borderId="0" xfId="0" applyFont="1"/>` +
	`<xf numFmtId="164" fontId="0" fillId="0" borderId="0" xfId="0" applyNumberFormat="1"/>` +
	`<xf numFmtId="165" fontId="0" fillId="0" borderId="0" xfId="0" applyNumberFormat="1"/>` +
	`<xf numFmtId="166" fontId="0" fillId="0" borderId="0" xfId="0" applyNumberFormat="1"/>` +
	`</cellXfs>` +
	`<cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles>` +
	`</styleSheet>`
