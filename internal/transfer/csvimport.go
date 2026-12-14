// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package transfer

import (
	"bufio"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Abdiel130/sqlark/internal/data"
	"github.com/Abdiel130/sqlark/internal/driver"
)

// Importar CSV: las filas de un archivo CSV (o .csv.gz) van a una tabla que
// ya existe, en una sola transacción: si una fila falla no queda ninguna y se
// dice en qué línea fue. Cada columna de la tabla toma un campo del archivo
// (se emparejan por el nombre del encabezado o por posición) o se deja con
// su valor por omisión.

// NullRule es qué texto del archivo se lee como NULL.
type NullRule int

// Reglas de NULL.
const (
	// NullEmpty: un campo vacío es NULL (así exporta sqlark).
	NullEmpty NullRule = iota
	// NullWord: el texto NULL (en mayúsculas o minúsculas).
	NullWord
	// NullBackslashN: \N, como lo escriben los respaldos de texto de los
	// motores.
	NullBackslashN
	// NullNever: nada es NULL; un campo vacío es un texto vacío.
	NullNever
)

// NullRuleNames son los nombres de las reglas para mostrarlas.
var NullRuleNames = [...]string{"campo vacío", "NULL", `\N`, "ninguno"}

// IsNull dice si el campo es NULL según la regla.
func (r NullRule) IsNull(s string) bool {
	switch r {
	case NullEmpty:
		return s == ""
	case NullWord:
		return strings.EqualFold(s, "NULL")
	case NullBackslashN:
		return s == `\N`
	}
	return false
}

// ParseNullRule lee una regla de NULL: vacio, null, \N o ninguno.
func ParseNullRule(s string) (NullRule, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "vacio", "vacío", "empty":
		return NullEmpty, nil
	case "null":
		return NullWord, nil
	case `\n`:
		return NullBackslashN, nil
	case "ninguno", "never", "none":
		return NullNever, nil
	}
	return 0, fmt.Errorf("NULL desconocido %q: usa vacio, null, \\N o ninguno", s)
}

// ParseComma lee un separador: un carácter, «tab» o vacío (se detecta).
func ParseComma(s string) (rune, error) {
	switch strings.ToLower(s) {
	case "", "auto":
		return 0, nil
	case "tab", `\t`:
		return '\t', nil
	}
	r := []rune(s)
	if len(r) != 1 || r[0] == '"' || r[0] == '\r' || r[0] == '\n' || r[0] == utf8.RuneError {
		return 0, fmt.Errorf("separador %q no válido: usa un carácter, como , ; | o tab", s)
	}
	return r[0], nil
}

// CSVOptions dice cómo leer el archivo.
type CSVOptions struct {
	// Comma es el separador (0: se detecta entre , ; tab y |).
	Comma rune
	// Header: la primera fila son los nombres de las columnas.
	Header bool
	Null   NullRule
	// Latin1: el archivo no es UTF-8 sino Windows-1252 (como lo guardan
	// muchas hojas de cálculo). PeekCSV lo detecta.
	Latin1 bool
}

// CSVPreview son las primeras filas del archivo, para elegir las columnas.
type CSVPreview struct {
	// Options son las opciones con lo detectado (separador, codificación).
	Options CSVOptions
	// Fields son los campos de la fila más ancha vista.
	Fields int
	// Header son los nombres de los campos (si el archivo los trae; si no,
	// «campo 1», «campo 2»…).
	Header []string
	Rows   [][]string
	// LooksLikeHeader: la primera fila parece encabezado (ningún campo es un
	// número ni va vacío y no se repiten).
	LooksLikeHeader bool
}

// FieldName es el nombre que se muestra del campo i (desde 0).
func (p CSVPreview) FieldName(i int) string {
	if i >= 0 && i < len(p.Header) && strings.TrimSpace(p.Header[i]) != "" {
		return p.Header[i]
	}
	return fmt.Sprintf("campo %d", i+1)
}

// CSVColumn empareja una columna de la tabla con un campo del archivo.
type CSVColumn struct {
	Column string
	// Field es la posición del campo (desde 0).
	Field int
}

// CSVImportOptions configura una importación de CSV.
type CSVImportOptions struct {
	CSVOptions
	// Columns son las columnas que se cargan, cada una con su campo. Las
	// columnas de la tabla que no están quedan con su valor por omisión.
	Columns []CSVColumn
	Mode    data.LoadMode
	// Progress recibe el avance (unas cinco veces por segundo y al final).
	Progress func(CSVProgress)
}

// CSVProgress es el avance de una importación de CSV.
type CSVProgress struct {
	// Bytes leídos del archivo de Total.
	Bytes, Total int64
	Rows         int64
}

// Percent es el avance de 0 a 100 (-1 si no se sabe el total).
func (p CSVProgress) Percent() int {
	if p.Total <= 0 {
		return -1
	}
	return int(min(p.Bytes*100/p.Total, 100))
}

// CSVResult es lo que hizo una importación de CSV.
type CSVResult struct {
	// Rows son las filas leídas del archivo (sin el encabezado).
	Rows              int64
	Inserted, Updated int64
	Bytes             int64
	Elapsed           time.Duration
}

// PeekCSV lee las primeras n filas del archivo. Con o.Comma en 0 detecta el
// separador; también detecta si no es UTF-8.
func PeekCSV(fi FileInfo, o CSVOptions, n int) (CSVPreview, error) {
	r, _, closeFn, err := openFile(fi)
	if err != nil {
		return CSVPreview{}, err
	}
	defer func() { _ = closeFn() }()
	sample := make([]byte, 64<<10)
	k, err := io.ReadFull(r, sample)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return CSVPreview{}, err
	}
	sample = trimBOM(sample[:k])
	if !o.Latin1 {
		o.Latin1 = !utf8.Valid(cutPartialRune(sample))
	}
	text := string(sample)
	if o.Latin1 {
		text = decode1252(sample)
	}
	if o.Comma == 0 {
		o.Comma = DetectComma(text)
	}
	cr := newCSVReader(strings.NewReader(text), o.Comma)
	p := CSVPreview{Options: o}
	for len(p.Rows) < n+1 {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			// La muestra puede cortar la última fila: con lo leído basta.
			if len(p.Rows) > 0 {
				break
			}
			return CSVPreview{}, csvError(err)
		}
		p.Rows = append(p.Rows, append([]string(nil), rec...))
		p.Fields = max(p.Fields, len(rec))
	}
	if len(p.Rows) == 0 {
		return p, errors.New("el archivo está vacío")
	}
	p.LooksLikeHeader = looksLikeHeader(p.Rows[0])
	if o.Header {
		p.Header, p.Rows = p.Rows[0], p.Rows[1:]
	} else if len(p.Rows) > n {
		p.Rows = p.Rows[:n]
	}
	if len(p.Rows) > n {
		p.Rows = p.Rows[:n]
	}
	return p, nil
}

// trimBOM quita la marca de UTF-8 del principio.
func trimBOM(b []byte) []byte {
	if len(b) >= 3 && b[0] == 0xEF && b[1] == 0xBB && b[2] == 0xBF {
		return b[3:]
	}
	return b
}

// cutPartialRune quita del final un carácter UTF-8 que la muestra cortó a
// la mitad.
func cutPartialRune(b []byte) []byte {
	for i := 1; i <= 3 && i <= len(b); i++ {
		if utf8.RuneStart(b[len(b)-i]) {
			if !utf8.FullRune(b[len(b)-i:]) {
				return b[:len(b)-i]
			}
			break
		}
	}
	return b
}

// DetectComma elige el separador que aparece igual de veces (y más de cero)
// en más líneas de la muestra, fuera de comillas.
func DetectComma(sample string) rune {
	lines := strings.Split(sample, "\n")
	if len(lines) > 20 {
		lines = lines[:20]
	}
	best, bestScore := ',', -1
	for _, c := range []rune{',', ';', '\t', '|'} {
		counts := map[int]int{}
		for _, l := range lines {
			if strings.TrimSpace(l) == "" {
				continue
			}
			n, quoted := 0, false
			for _, r := range l {
				switch {
				case r == '"':
					quoted = !quoted
				case r == c && !quoted:
					n++
				}
			}
			if n > 0 {
				counts[n]++
			}
		}
		score := 0
		for _, v := range counts {
			score = max(score, v)
		}
		if score > bestScore {
			best, bestScore = c, score
		}
	}
	return best
}

// looksLikeHeader: ningún campo es un número ni va vacío y no se repiten.
func looksLikeHeader(rec []string) bool {
	seen := map[string]bool{}
	for _, f := range rec {
		f = strings.ToLower(strings.TrimSpace(f))
		if f == "" || driver.IsNumber(f) || seen[f] {
			return false
		}
		seen[f] = true
	}
	return true
}

// MatchColumns empareja las columnas de la tabla con los campos del archivo:
// por nombre (sin importar mayúsculas, espacios ni guiones) si hay
// encabezado; si no, por posición. Las que no se emparejan van con -1.
func MatchColumns(columns []string, p CSVPreview, header bool) []int {
	out := make([]int, len(columns))
	norm := func(s string) string {
		s = strings.ToLower(strings.TrimSpace(s))
		return strings.NewReplacer(" ", "", "_", "", "-", "").Replace(s)
	}
	for i, c := range columns {
		out[i] = -1
		if !header {
			if i < p.Fields {
				out[i] = i
			}
			continue
		}
		for j, h := range p.Header {
			if norm(h) == norm(c) {
				out[i] = j
				break
			}
		}
	}
	return out
}

func newCSVReader(r io.Reader, comma rune) *csv.Reader {
	cr := csv.NewReader(r)
	cr.Comma = comma
	cr.FieldsPerRecord = -1
	cr.LazyQuotes = true
	cr.ReuseRecord = true
	return cr
}

// csvError explica un error de lectura del CSV con su línea.
func csvError(err error) error {
	var pe *csv.ParseError
	if errors.As(err, &pe) {
		return fmt.Errorf("línea %d: el CSV no es válido: %w", pe.StartLine, pe.Err)
	}
	return err
}

// ImportCSVFile carga el archivo en la tabla.
func ImportCSVFile(ctx context.Context, c driver.Conn, info driver.Info, database, table string, fi FileInfo, o CSVImportOptions) (CSVResult, error) {
	start := time.Now()
	res := CSVResult{}
	if len(o.Columns) == 0 {
		return res, data.ErrLoadNoColumns
	}
	db, err := data.Open(c, info, database, false)
	if err != nil {
		return res, err
	}
	s, err := db.Describe(ctx, table)
	if err != nil {
		return res, err
	}
	names := make([]string, len(o.Columns))
	for i, col := range o.Columns {
		names[i] = col.Column
		if col.Field < 0 {
			return res, fmt.Errorf("la columna «%s» no tiene campo", col.Column)
		}
	}
	r, cnt, closeFn, err := openFile(fi)
	if err != nil {
		return res, err
	}
	defer func() { _ = closeFn() }()
	br := bufio.NewReaderSize(r, 256<<10)
	if b, err := br.Peek(3); err == nil && b[0] == 0xEF && b[1] == 0xBB && b[2] == 0xBF {
		_, _ = br.Discard(3)
	}
	var in io.Reader = br
	if o.Latin1 {
		in = &reader1252{r: br}
	}
	comma := o.Comma
	if comma == 0 {
		comma = ','
	}
	cr := newCSVReader(in, comma)

	l, err := db.Load(ctx, s, names, o.Mode)
	if err != nil {
		return res, err
	}
	defer func() { _ = l.Rollback() }()

	report := func() {
		if o.Progress != nil {
			o.Progress(CSVProgress{Bytes: cnt.n, Total: fi.Size, Rows: res.Rows})
		}
	}
	last := time.Now()
	first := true
	for {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return res, csvError(err)
		}
		line, _ := cr.FieldPos(0)
		if first && o.Header {
			first = false
			continue
		}
		first = false
		if len(rec) == 1 && rec[0] == "" {
			continue // renglón en blanco
		}
		res.Rows++
		row := make([]driver.Value, len(o.Columns))
		for i, col := range o.Columns {
			if col.Field >= len(rec) {
				return res, &data.RowError{Line: line, Err: fmt.Errorf("trae %d campos y la columna «%s» toma el campo %d", len(rec), col.Column, col.Field+1)}
			}
			f := rec[col.Field]
			row[i] = driver.Value{S: f, Null: o.Null.IsNull(f)}
		}
		if err := l.Row(ctx, line, row); err != nil {
			return res, err
		}
		if time.Since(last) > 200*time.Millisecond {
			last = time.Now()
			report()
		}
	}
	if err := l.Commit(ctx); err != nil {
		return res, err
	}
	res.Inserted, res.Updated = l.Inserted, l.Updated
	res.Bytes = cnt.n
	res.Elapsed = time.Since(start)
	report()
	return res, nil
}

// --- Windows-1252 -------------------------------------------------------------

// cp1252 son los caracteres de 0x80 a 0x9F (el resto coincide con Latin-1).
var cp1252 = [32]rune{
	'€', '�', '‚', 'ƒ', '„', '…', '†', '‡', 'ˆ', '‰', 'Š', '‹', 'Œ', '�', 'Ž', '�',
	'�', '‘', '’', '“', '”', '•', '–', '—', '˜', '™', 'š', '›', 'œ', '�', 'ž', 'Ÿ',
}

func rune1252(b byte) rune {
	if b >= 0x80 && b < 0xA0 {
		return cp1252[b-0x80]
	}
	return rune(b)
}

func decode1252(b []byte) string {
	var sb strings.Builder
	sb.Grow(len(b))
	for _, c := range b {
		sb.WriteRune(rune1252(c))
	}
	return sb.String()
}

// reader1252 convierte Windows-1252 a UTF-8 al leer.
type reader1252 struct {
	r       io.Reader
	in, out []byte
	pos     int // lo que ya se entregó de out
}

func (d *reader1252) Read(p []byte) (int, error) {
	for d.pos == len(d.out) {
		if d.in == nil {
			d.in = make([]byte, 32<<10)
		}
		n, err := d.r.Read(d.in)
		d.out, d.pos = d.out[:0], 0
		for _, c := range d.in[:n] {
			d.out = utf8.AppendRune(d.out, rune1252(c))
		}
		if n == 0 && err != nil {
			return 0, err
		}
	}
	n := copy(p, d.out[d.pos:])
	d.pos += n
	return n, nil
}
