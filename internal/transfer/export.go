// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package transfer

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Abdiel130/sqlark/internal/driver"
)

// Exportar escribe las filas de una tabla o de una consulta, con los valores
// exactos (sin recortes), a CSV, JSON o XLSX.

// Format es el formato de una exportación.
type Format string

// Formatos.
const (
	FormatSQL  Format = "sql"
	FormatCSV  Format = "csv"
	FormatJSON Format = "json"
	FormatXLSX Format = "xlsx"
)

// FormatOf deduce el formato por la extensión del archivo ("" si no la
// reconoce). Un .gz se mira por la extensión de antes.
func FormatOf(path string) Format {
	p := strings.TrimSuffix(strings.ToLower(path), ".gz")
	switch filepath.Ext(p) {
	case ".sql":
		return FormatSQL
	case ".csv":
		return FormatCSV
	case ".json":
		return FormatJSON
	case ".xlsx":
		if strings.HasSuffix(strings.ToLower(path), ".gz") {
			return "" // un XLSX ya va comprimido
		}
		return FormatXLSX
	}
	return ""
}

// ParseFormat lee el nombre de un formato.
func ParseFormat(s string) (Format, error) {
	switch f := Format(strings.ToLower(strings.TrimSpace(s))); f {
	case FormatSQL, FormatCSV, FormatJSON, FormatXLSX:
		return f, nil
	}
	return "", fmt.Errorf("formato %q desconocido (sql, csv, json o xlsx)", s)
}

// ExportTable escribe en w las filas de una tabla o vista.
func ExportTable(ctx context.Context, c driver.Conn, info driver.Info, database, table string, f Format, w io.Writer) (int64, error) {
	dumper, err := driver.DumperOf(c, info.Name)
	if err != nil {
		return 0, err
	}
	s, err := driver.SessionOf(ctx, c, info.Name, database)
	if err != nil {
		return 0, err
	}
	defer func() { _ = s.Close() }()
	plan, err := dumper.Dump(ctx, s, database, []string{table})
	if err != nil {
		return 0, err
	}
	sel := ""
	for _, o := range plan.Objects {
		if (o.Kind == driver.DumpTable || o.Kind == driver.DumpView) && o.Name == table {
			sel = o.Select
			if sel == "" { // vista o tabla sin columnas que insertar
				sel = "SELECT * FROM " + c.Dialect().QuoteIdent(table)
			}
		}
	}
	if sel == "" {
		return 0, fmt.Errorf("%w: no existe la tabla %q", driver.ErrNoTable, table)
	}
	rows, err := s.Query(ctx, sel)
	if err != nil {
		return 0, err
	}
	return WriteRows(ctx, rows, f, w, nil)
}

// ExportQuery escribe en w las filas de una consulta corrida en database.
// cols elige las columnas del resultado (por posición, en ese orden); vacío:
// todas.
func ExportQuery(ctx context.Context, c driver.Conn, info driver.Info, database, query string, cols []int, f Format, w io.Writer) (int64, error) {
	s, err := driver.SessionOf(ctx, c, info.Name, database)
	if err != nil {
		return 0, err
	}
	defer func() { _ = s.Close() }()
	rows, err := s.Query(ctx, query)
	if err != nil {
		return 0, err
	}
	return WriteRows(ctx, rows, f, w, cols)
}

// ExportFile abre path para escribir (a un temporal que toma el nombre al
// terminar bien) y le pasa el escritor a write. Si path termina en .gz, lo
// escrito se comprime.
func ExportFile(path string, write func(w io.Writer) error) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	var w io.Writer = tmp
	var z *gzip.Writer
	if strings.HasSuffix(strings.ToLower(path), ".gz") {
		z = gzip.NewWriter(tmp)
		w = z
	}
	err = write(w)
	if err == nil && z != nil {
		err = z.Close()
	}
	if err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// WriteRows escribe todas las filas de rows (y las cierra). pick elige las
// columnas por posición, en ese orden (vacío: todas).
func WriteRows(ctx context.Context, rows driver.Rows, f Format, w io.Writer, pick []int) (int64, error) {
	defer func() { _ = rows.Close() }()
	cols := rows.Columns()
	if len(pick) > 0 {
		sel := make([]driver.ResultColumn, len(pick))
		for i, c := range pick {
			if c < 0 || c >= len(cols) {
				return 0, fmt.Errorf("el resultado no tiene la columna %d", c+1)
			}
			sel[i] = cols[c]
		}
		cols = sel
	}
	var out rowWriter
	bw := bufio.NewWriterSize(w, 256<<10)
	switch f {
	case FormatCSV:
		out = newCSVWriter(bw, cols)
	case FormatJSON:
		out = newJSONWriter(bw, cols)
	case FormatXLSX:
		out = newXLSXWriter(bw, cols)
	default:
		return 0, fmt.Errorf("formato %q no sirve para filas (csv, json o xlsx)", f)
	}
	var picked []driver.Value
	if len(pick) > 0 {
		picked = make([]driver.Value, len(pick))
	}
	var n int64
	for {
		if err := ctx.Err(); err != nil {
			return n, err
		}
		batch, err := rows.Fetch(512)
		if err != nil {
			return n, err
		}
		for _, row := range batch {
			if picked != nil {
				for i, c := range pick {
					picked[i] = driver.Value{Null: true}
					if c < len(row) {
						picked[i] = row[c]
					}
				}
				row = picked
			}
			if err := out.row(row); err != nil {
				return n, err
			}
			n++
		}
		if len(batch) < 512 {
			break
		}
	}
	if err := out.end(); err != nil {
		return n, err
	}
	return n, bw.Flush()
}

type rowWriter interface {
	row([]driver.Value) error
	end() error
}

// hexText escribe bytes como 0x… completos.
func hexText(s string) string { return "0x" + hex.EncodeToString([]byte(s)) }

func isBinary(v driver.Value, col driver.ResultColumn) bool {
	return col.Family == driver.FamilyBinary || !utf8.ValidString(v.S)
}

// --- CSV ----------------------------------------------------------------------

// csvWriter escribe un encabezado con los nombres y una fila por registro;
// NULL queda vacío y los bytes en 0x….
type csvWriter struct {
	w      *csv.Writer
	cols   []driver.ResultColumn
	header bool
	rec    []string
}

func newCSVWriter(w io.Writer, cols []driver.ResultColumn) *csvWriter {
	return &csvWriter{w: csv.NewWriter(w), cols: cols, rec: make([]string, len(cols))}
}

func (c *csvWriter) writeHeader() error {
	c.header = true
	names := make([]string, len(c.cols))
	for i, col := range c.cols {
		names[i] = col.Name
	}
	return c.w.Write(names)
}

func (c *csvWriter) row(r []driver.Value) error {
	if !c.header {
		if err := c.writeHeader(); err != nil {
			return err
		}
	}
	for i, v := range r {
		switch {
		case v.Null:
			c.rec[i] = ""
		case i < len(c.cols) && isBinary(v, c.cols[i]):
			c.rec[i] = hexText(v.S)
		default:
			c.rec[i] = v.S
		}
	}
	return c.w.Write(c.rec)
}

func (c *csvWriter) end() error {
	if !c.header {
		if err := c.writeHeader(); err != nil {
			return err
		}
	}
	c.w.Flush()
	return c.w.Error()
}

// --- JSON ---------------------------------------------------------------------

// jsonWriter escribe un arreglo de objetos con las columnas en su orden:
// NULL es null, los números van como números, el JSON va tal cual y los
// bytes en 0x….
type jsonWriter struct {
	w     *bufio.Writer
	cols  []driver.ResultColumn
	keys  []string
	count int
}

func newJSONWriter(w *bufio.Writer, cols []driver.ResultColumn) *jsonWriter {
	j := &jsonWriter{w: w, cols: cols, keys: make([]string, len(cols))}
	seen := map[string]int{}
	for i, c := range cols {
		name := c.Name
		if n := seen[name]; n > 0 {
			name += "_" + strconv.Itoa(n+1)
		}
		seen[c.Name]++
		k, _ := json.Marshal(name)
		j.keys[i] = string(k)
	}
	return j
}

func (j *jsonWriter) row(r []driver.Value) error {
	// bufio.Writer guarda el primer error y lo repite en las escrituras
	// siguientes: basta revisar la última de la fila.
	if j.count == 0 {
		_, _ = j.w.WriteString("[\n  {")
	} else {
		_, _ = j.w.WriteString(",\n  {")
	}
	j.count++
	for i, v := range r {
		if i > 0 {
			_, _ = j.w.WriteString(", ")
		}
		var col driver.ResultColumn
		if i < len(j.cols) {
			col = j.cols[i]
		}
		_, _ = j.w.WriteString(j.keys[i])
		_, _ = j.w.WriteString(": ")
		_, _ = j.w.WriteString(jsonValue(v, col))
	}
	_, err := j.w.WriteString("}")
	return err
}

func (j *jsonWriter) end() error {
	var err error
	if j.count == 0 {
		_, err = j.w.WriteString("[]\n")
	} else {
		_, err = j.w.WriteString("\n]\n")
	}
	return err
}

func jsonValue(v driver.Value, col driver.ResultColumn) string {
	switch {
	case v.Null:
		return "null"
	case isBinary(v, col):
		return `"` + hexText(v.S) + `"`
	// Sin tipo (una expresión de la consulta) un número también va como número.
	case (col.Family == driver.FamilyNumber || col.Type == "") && driver.IsNumber(v.S) && json.Valid([]byte(v.S)):
		return v.S
	case col.Family == driver.FamilyJSON && json.Valid([]byte(v.S)):
		return v.S
	}
	b, _ := json.Marshal(v.S)
	return string(b)
}
