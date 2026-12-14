// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package cli

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/Abdiel130/sqlark/internal/data"
	"github.com/Abdiel130/sqlark/internal/schema"
	"github.com/Abdiel130/sqlark/internal/session"
	"github.com/Abdiel130/sqlark/internal/transfer"
)

// csvFlags son las opciones de «sqlark import» para cargar un CSV a una
// tabla.
type csvFlags struct {
	table, delimiter, header, null string
	latin1, upsert                 bool
	mapping                        []string
}

func (o *csvFlags) bind(cmd *cobra.Command) {
	f := cmd.Flags()
	f.StringVar(&o.table, "table", "", "CSV: tabla donde cargar las filas")
	f.StringVar(&o.delimiter, "delimiter", "", "CSV: separador (, ; | o tab; vacío: se detecta)")
	f.StringVar(&o.header, "header", "auto", "CSV: la primera fila trae los nombres (auto, si o no)")
	f.StringVar(&o.null, "null", "vacio", `CSV: qué se lee como NULL (vacio, null, \N o ninguno)`)
	f.BoolVar(&o.latin1, "latin1", false, "CSV: el archivo está en Windows-1252 (se detecta si no es UTF-8)")
	f.BoolVar(&o.upsert, "upsert", false, "CSV: si la llave primaria ya existe, actualizar la fila en lugar de fallar")
	f.StringSliceVar(&o.mapping, "map", nil, "CSV: columna=campo (nombre del encabezado o número desde 1); sin --map se emparejan por nombre")
}

// set dice si se usó alguna opción de CSV.
func (o *csvFlags) set(cmd *cobra.Command) bool {
	for _, n := range []string{"table", "delimiter", "header", "null", "latin1", "upsert", "map"} {
		if cmd.Flags().Changed(n) {
			return true
		}
	}
	return false
}

// options lee el archivo con las opciones y arma lo que se carga.
func (o *csvFlags) options(fi transfer.FileInfo, columns []string) (transfer.CSVImportOptions, error) {
	var out transfer.CSVImportOptions
	comma, err := transfer.ParseComma(o.delimiter)
	if err != nil {
		return out, err
	}
	null, err := transfer.ParseNullRule(o.null)
	if err != nil {
		return out, err
	}
	p, err := transfer.PeekCSV(fi, transfer.CSVOptions{Comma: comma, Null: null, Latin1: o.latin1}, 2)
	if err != nil {
		return out, err
	}
	opts := p.Options
	switch strings.ToLower(o.header) {
	case "auto", "":
		opts.Header = p.LooksLikeHeader
	case "si", "sí", "yes", "true", "1":
		opts.Header = true
	case "no", "false", "0":
	default:
		return out, fmt.Errorf("--header %q: usa auto, si o no", o.header)
	}
	if opts.Header && len(p.Rows) > 0 {
		p.Header, p.Rows = p.Rows[0], p.Rows[1:]
	}
	out.CSVOptions = opts
	if o.upsert {
		out.Mode = data.LoadUpsert
	}
	if len(o.mapping) == 0 {
		for i, f := range transfer.MatchColumns(columns, p, opts.Header) {
			if f >= 0 {
				out.Columns = append(out.Columns, transfer.CSVColumn{Column: columns[i], Field: f})
			}
		}
		if len(out.Columns) == 0 {
			return out, fmt.Errorf("ningún campo del archivo coincide con una columna: indícalos con --map columna=campo")
		}
		return out, nil
	}
	for _, m := range o.mapping {
		col, field, ok := strings.Cut(m, "=")
		col, field = strings.TrimSpace(col), strings.TrimSpace(field)
		if !ok || col == "" || field == "" {
			return out, fmt.Errorf("--map %q: escribe columna=campo", m)
		}
		i := -1
		if n, err := strconv.Atoi(field); err == nil && n >= 1 {
			i = n - 1
		} else {
			for j, h := range p.Header {
				if strings.EqualFold(strings.TrimSpace(h), field) {
					i = j
					break
				}
			}
		}
		if i < 0 || i >= p.Fields {
			return out, fmt.Errorf("--map %q: el archivo no tiene el campo %q", m, field)
		}
		out.Columns = append(out.Columns, transfer.CSVColumn{Column: col, Field: i})
	}
	return out, nil
}

// runCSVImport carga un CSV en la tabla de --table: lee la estructura y las
// primeras filas, pide la confirmación y carga.
func runCSVImport(cmd *cobra.Command, g *globalOpts, t *session.Target, fi transfer.FileInfo, db, confirm string, yes bool, o *csvFlags) error {
	ctx := cmd.Context()
	if transfer.FormatOf(fi.Path) != transfer.FormatCSV {
		return fmt.Errorf("--table y las opciones de CSV son para un .csv o .csv.gz, no para %s", fi.Path)
	}
	if o.table == "" {
		return errors.New("un CSV se carga en una tabla: indícala con --table")
	}
	mode := modeOf(t)
	if transfer.ImportConfirm(mode) == schema.ConfirmBlocked {
		return transfer.ErrReadOnly
	}
	c, err := open(ctx, cmd, t, g)
	if err != nil {
		return err
	}
	defer c.Close()
	info := t.Info()
	d, err := data.Open(c, info, db, false)
	if err != nil {
		return err
	}
	s, err := d.Describe(ctx, o.table)
	if err != nil {
		return err
	}
	var columns []string
	for _, col := range s.Columns {
		if !col.Generated {
			columns = append(columns, col.Name)
		}
	}
	opts, err := o.options(fi, columns)
	if err != nil {
		return err
	}
	var names []string
	for _, m := range opts.Columns {
		names = append(names, m.Column)
	}
	where := "la tabla " + o.table
	if db != "" {
		where += " de la base " + db
	}
	what := fmt.Sprintf("se cargarán las filas de %s (%s) en %s, columnas %s", fi.Path, transfer.HumanSize(fi.Size), where, strings.Join(names, ", "))
	if err := confirmImport(cmd, mode, transfer.ImportTarget(db, t.Label), confirm, yes, what); err != nil {
		return err
	}
	return importCSV(cmd, func(opts transfer.CSVImportOptions) (transfer.CSVResult, error) {
		return transfer.ImportCSVFile(ctx, c, info, db, o.table, fi, opts)
	}, opts)
}

// importCSV carga el CSV ya confirmado.
func importCSV(cmd *cobra.Command, run func(transfer.CSVImportOptions) (transfer.CSVResult, error), o transfer.CSVImportOptions) error {
	progress := isTerminalW(cmd.ErrOrStderr())
	o.Progress = func(p transfer.CSVProgress) {
		if progress {
			fmt.Fprintf(cmd.ErrOrStderr(), "\r%3d%%  %d filas ", max(p.Percent(), 0), p.Rows)
		}
	}
	res, err := run(o)
	if progress {
		fmt.Fprintln(cmd.ErrOrStderr())
	}
	if err != nil {
		return fmt.Errorf("no se cargó ninguna fila: %w", err)
	}
	line := fmt.Sprintf("%d filas nuevas", res.Inserted)
	if o.Mode == data.LoadUpsert {
		line += fmt.Sprintf(", %d actualizadas", res.Updated)
	}
	cmd.Printf("%s de %d leídas en %s (%s)\n", line, res.Rows, res.Elapsed.Round(time.Millisecond), transfer.HumanSize(res.Bytes))
	return nil
}
