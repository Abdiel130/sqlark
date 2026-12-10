// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package transfer

import (
	"bufio"
	"cmp"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Abdiel130/sqlark/internal/driver"
)

// Respaldar escribe un guion .sql que recrea la base: sus tablas con los
// datos, índices, rutinas, vistas, disparadores y eventos. Todo se lee en una
// sesión con una foto consistente de los datos, y el guion lo puede correr
// Import (o la consola del motor).

// DumpOptions configura un respaldo.
type DumpOptions struct {
	// Tables limita a esas tablas o vistas (vacío: toda la base, con
	// rutinas y eventos).
	Tables []string
	// NoData: solo la estructura. NoStructure: solo los datos.
	NoData, NoStructure bool
	// CreateDatabase agrega al guion crear la base y entrar a ella, para
	// importarlo en la raíz del servidor.
	CreateDatabase bool
	// BatchBytes es el tamaño aproximado de cada INSERT (por omisión 1 MiB).
	BatchBytes int
	// Progress recibe el avance (unas cinco veces por segundo y al final).
	Progress func(DumpProgress)
}

// DumpProgress es el avance de un respaldo.
type DumpProgress struct {
	// Object es el objeto que se escribe; Done de Total objetos.
	Object      string
	Done, Total int
	Rows        int64
}

// DumpResult es lo que dejó un respaldo.
type DumpResult struct {
	Objects int
	Rows    int64
	Bytes   int64
	Elapsed time.Duration
}

const defaultBatch = 1 << 20

// Dump escribe en w el respaldo de database.
func Dump(ctx context.Context, c driver.Conn, info driver.Info, database string, w io.Writer, o DumpOptions) (DumpResult, error) {
	start := time.Now()
	var res DumpResult
	if o.NoData && o.NoStructure {
		return res, errors.New("no hay nada que respaldar: sin estructura y sin datos")
	}
	dumper, err := driver.DumperOf(c, info.Name)
	if err != nil {
		return res, err
	}
	s, err := driver.SessionOf(ctx, c, info.Name, database)
	if err != nil {
		return res, err
	}
	defer func() { _ = s.Close() }()

	d := &dumpWriter{ctx: ctx, s: s, d: c.Dialect(), o: o, w: &countWriter{w: w}}
	if d.o.BatchBytes <= 0 {
		d.o.BatchBytes = defaultBatch
	}
	bw := bufio.NewWriterSize(d.w, 256<<10)
	d.bw = bw

	plan, err := d.begin(dumper, database)
	if err != nil {
		return res, err
	}
	d.total = len(plan.Objects)
	d.header(info, database, plan)
	for _, obj := range plan.Objects {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		if err := d.object(plan, obj); err != nil {
			return res, fmt.Errorf("%s: %w", obj.Name, err)
		}
		d.done++
		d.report(obj.Name, true)
	}
	d.statements(plan.Footer)
	if err := bw.Flush(); err != nil {
		return res, err
	}
	res = DumpResult{Objects: d.done, Rows: d.rows, Bytes: d.w.n, Elapsed: time.Since(start)}
	return res, d.err
}

// DumpFile escribe el respaldo en path (comprimido si termina en .gz). Se
// escribe a un archivo temporal junto al destino y solo al terminar bien
// toma su nombre: un respaldo a medias nunca queda como si estuviera
// completo.
func DumpFile(ctx context.Context, c driver.Conn, info driver.Info, database, path string, o DumpOptions) (DumpResult, error) {
	if st, err := os.Stat(path); err == nil && st.IsDir() {
		return DumpResult{}, fmt.Errorf("%q es una carpeta, no un archivo", path)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return DumpResult{}, err
	}
	ok := false
	defer func() {
		if !ok {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()
	var w io.Writer = tmp
	var gz *gzip.Writer
	if strings.HasSuffix(strings.ToLower(path), ".gz") {
		gz = gzip.NewWriter(tmp)
		w = gz
	}
	res, err := Dump(ctx, c, info, database, w, o)
	if err != nil {
		return res, err
	}
	if gz != nil {
		if err := gz.Close(); err != nil {
			return res, err
		}
	}
	if err := tmp.Close(); err != nil {
		return res, err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return res, err
	}
	ok = true
	if st, err := os.Stat(path); err == nil {
		res.Bytes = st.Size()
	}
	return res, nil
}

type countWriter struct {
	w io.Writer
	n int64
}

func (c *countWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}

type dumpWriter struct {
	ctx  context.Context
	s    driver.Session
	d    driver.Dialect
	o    DumpOptions
	w    *countWriter
	bw   *bufio.Writer
	err  error
	rows int64

	done, total int
	last        time.Time
}

func (d *dumpWriter) report(object string, force bool) {
	if d.o.Progress == nil || !force && time.Since(d.last) < 200*time.Millisecond {
		return
	}
	d.last = time.Now()
	d.o.Progress(DumpProgress{Object: object, Done: d.done, Total: d.total, Rows: d.rows})
}

func (d *dumpWriter) write(s ...string) {
	if d.err != nil {
		return
	}
	for _, p := range s {
		if _, err := d.bw.WriteString(p); err != nil {
			d.err = err
			return
		}
	}
}

func (d *dumpWriter) statements(sts []string) {
	for _, st := range sts {
		d.write(st, ";\n")
	}
}

// begin toma la foto de los datos y pide al adaptador los objetos.
func (d *dumpWriter) begin(dumper driver.Dumper, database string) (*driver.DumpScript, error) {
	// La foto va primero: lo que el adaptador lea después ya la ve.
	for _, st := range dumper.Snapshot() {
		if _, err := d.s.Exec(d.ctx, st); err != nil {
			return nil, fmt.Errorf("al empezar el respaldo (%s): %w", excerpt(st, 60), err)
		}
	}
	plan, err := dumper.Dump(d.ctx, d.s, database, d.o.Tables)
	if err != nil {
		return nil, err
	}
	if len(d.o.Tables) > 0 {
		if err := missing(plan, d.o.Tables); err != nil {
			return nil, err
		}
	}
	order(plan.Objects)
	return plan, nil
}

// missing revisa que existan las tablas pedidas.
func missing(plan *driver.DumpScript, tables []string) error {
	for _, t := range tables {
		found := slices.ContainsFunc(plan.Objects, func(o driver.DumpObject) bool {
			return (o.Kind == driver.DumpTable || o.Kind == driver.DumpView) && o.Name == t
		})
		if !found {
			return fmt.Errorf("%w: no existe la tabla %q", driver.ErrNoTable, t)
		}
	}
	return nil
}

// order acomoda los objetos en el orden en que se recrean (ver
// driver.DumpKind) y las vistas de modo que cada una vaya después de las
// vistas que usa.
func order(objs []driver.DumpObject) {
	slices.SortStableFunc(objs, func(a, b driver.DumpObject) int { return cmp.Compare(a.Kind, b.Kind) })
	i := slices.IndexFunc(objs, func(o driver.DumpObject) bool { return o.Kind == driver.DumpView })
	if i < 0 {
		return
	}
	j := i
	for j < len(objs) && objs[j].Kind == driver.DumpView {
		j++
	}
	views := objs[i:j]
	sorted := make([]driver.DumpObject, 0, len(views))
	placed := make([]bool, len(views))
	for len(sorted) < len(views) {
		progress := false
		for k, v := range views {
			if placed[k] {
				continue
			}
			ready := true
			for m, other := range views {
				if m != k && !placed[m] && mentions(v.Create, other.Name) {
					ready = false
					break
				}
			}
			if ready {
				sorted, placed[k], progress = append(sorted, v), true, true
			}
		}
		if !progress { // referencias en círculo: se dejan como vinieron
			for k, v := range views {
				if !placed[k] {
					sorted, placed[k] = append(sorted, v), true
				}
			}
		}
	}
	copy(views, sorted)
}

// mentions indica si sql nombra a name como palabra completa.
func mentions(sql, name string) bool {
	low, n := strings.ToLower(sql), strings.ToLower(name)
	for from := 0; ; {
		i := strings.Index(low[from:], n)
		if i < 0 {
			return false
		}
		i += from
		end := i + len(n)
		if (i == 0 || !identByte(low[i-1])) && (end == len(low) || !identByte(low[end])) {
			return true
		}
		from = i + 1
	}
}

func identByte(c byte) bool {
	return c == '_' || c == '$' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 0x80
}

func (d *dumpWriter) header(info driver.Info, database string, plan *driver.DumpScript) {
	what := "Respaldo de la base " + database
	if database == "" {
		what = "Respaldo"
	}
	d.write("-- ", what, " (", info.DisplayName, ")\n",
		"-- Hecho con sqlark el ", time.Now().Format("2006-01-02 15:04:05 -0700"), "\n")
	switch {
	case len(d.o.Tables) > 0:
		d.write("-- Tablas: ", strings.Join(d.o.Tables, ", "), "\n")
	}
	if d.o.NoData {
		d.write("-- Solo la estructura, sin datos\n")
	}
	if d.o.NoStructure {
		d.write("-- Solo los datos, sin la estructura\n")
	}
	d.write("\n")
	d.statements(plan.Header)
	if d.o.CreateDatabase && len(plan.CreateDatabase) > 0 {
		d.write("\n")
		d.statements(plan.CreateDatabase)
	}
}

var kindNames = map[driver.DumpKind]string{
	driver.DumpTable: "Tabla", driver.DumpIndex: "Índice", driver.DumpRoutine: "Rutina",
	driver.DumpView: "Vista", driver.DumpTrigger: "Disparador", driver.DumpEvent: "Evento",
}

func (d *dumpWriter) object(plan *driver.DumpScript, obj driver.DumpObject) error {
	d.report(obj.Name, false)
	if !d.o.NoStructure && obj.Create != "" {
		d.write("\n-- ", kindNames[obj.Kind], " ", obj.Name, "\n")
		if obj.Drop != "" {
			d.write(obj.Drop, ";\n")
		}
		if plan.Delimiter && strings.Contains(obj.Create, ";") {
			d.write("DELIMITER ;;\n", obj.Create, ";;\nDELIMITER ;\n")
		} else {
			d.write(obj.Create, ";\n")
		}
	}
	if d.o.NoData || obj.Kind != driver.DumpTable || obj.Select == "" {
		return d.err
	}
	return d.data(obj)
}

// data escribe las filas de una tabla en INSERT de varias filas.
func (d *dumpWriter) data(obj driver.DumpObject) error {
	rows, err := d.s.Query(d.ctx, obj.Select)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	cols := rows.Columns()
	quoted := make([]string, len(obj.Columns))
	for i, c := range obj.Columns {
		quoted[i] = d.d.QuoteIdent(c)
	}
	head := "INSERT INTO " + d.d.QuoteIdent(obj.Name) + " (" + strings.Join(quoted, ", ") + ") VALUES\n"
	var b strings.Builder
	open := false
	flush := func() {
		if open {
			d.write(b.String(), ";\n")
			b.Reset()
			open = false
		}
	}
	first := true
	for {
		batch, err := rows.Fetch(512)
		if err != nil {
			return err
		}
		for _, row := range batch {
			if first && !d.o.NoStructure {
				d.write("\n")
			}
			first = false
			if !open {
				b.WriteString(head)
				open = true
			} else {
				b.WriteString(",\n")
			}
			b.WriteByte('(')
			for i, v := range row {
				if i > 0 {
					b.WriteByte(',')
				}
				var col driver.ResultColumn
				if i < len(cols) {
					col = cols[i]
				}
				b.WriteString(driver.Literal(d.d, v, col))
			}
			b.WriteByte(')')
			d.rows++
			if b.Len() >= d.o.BatchBytes {
				flush()
			}
		}
		if d.err != nil {
			return d.err
		}
		d.report(obj.Name, false)
		if len(batch) < 512 {
			break
		}
		if err := d.ctx.Err(); err != nil {
			return err
		}
	}
	flush()
	return d.err
}
