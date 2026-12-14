// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/Abdiel130/sqlark/internal/data"
	"github.com/Abdiel130/sqlark/internal/schema"
	"github.com/Abdiel130/sqlark/internal/session"
	"github.com/Abdiel130/sqlark/internal/transfer"
)

// modeOf es el modo de trabajo de la conexión: el mismo que usa la interfaz.
func modeOf(t *session.Target) schema.Mode {
	production := t.SSH != nil
	if t.Saved != nil {
		production = t.Saved.IsProduction()
	}
	return schema.ModeOf(t.Config.ReadOnly, production)
}

func newImportCmd(g *globalOpts) *cobra.Command {
	o := &connectOpts{}
	var (
		db, confirm string
		keepGoing   bool
		yes         bool
		csv         csvFlags
	)
	cmd := &cobra.Command{
		Use:   "import <conexión|url|archivo> <guion.sql[.gz]|datos.csv[.gz]>",
		Short: "Corre un guion .sql o carga un CSV en una tabla",
		Long: `Corre un guion .sql (o .sql.gz) sentencia por sentencia, como lo haría el
cliente del motor: entiende DELIMITER, rutinas y comentarios. Sin --db corre
en la raíz del servidor (el guion elige su base con CREATE DATABASE/USE); con
--db corre dentro de esa base.

En modo producción se confirma escribiendo el nombre de la base (o de la
conexión, si es en la raíz); en modo normal se pregunta (o --yes); en solo
lectura no se importa.

Un .csv (o .csv.gz) se carga en la tabla de --table: el separador, la
codificación y el encabezado se detectan; los campos van a las columnas del
mismo nombre (o en orden, sin encabezado) o como diga --map. Todo va en una
transacción: si una fila falla se dice su línea y no queda ninguna. Con
--upsert, la fila cuya llave primaria ya existe se actualiza.

  sqlark import local datos.csv --db tienda --table productos
  sqlark import local datos.csv --db tienda --table productos --upsert \
    --map id=1 --map nombre=Descripción --null null`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			fi, err := transfer.Stat(args[1])
			if err != nil {
				return err
			}
			t, err := resolve(ctx, cmd, args[0], o)
			if err != nil {
				return err
			}
			if transfer.FormatOf(fi.Path) == transfer.FormatCSV || csv.set(cmd) {
				return runCSVImport(cmd, g, t, fi, db, confirm, yes, &csv)
			}
			mode := modeOf(t)
			target := transfer.ImportTarget(db, t.Label)
			where := "la raíz del servidor " + t.Label
			if db != "" {
				where = "la base " + db + " de " + t.Label
			}
			if err := confirmImport(cmd, mode, target, confirm, yes,
				fmt.Sprintf("se correrá %s (%s) en %s", fi.Path, transfer.HumanSize(fi.Size), where)); err != nil {
				return err
			}

			c, err := open(ctx, cmd, t, g)
			if err != nil {
				return err
			}
			defer c.Close()

			progress := isTerminalW(cmd.ErrOrStderr())
			res, err := transfer.ImportFile(ctx, c, t.Info(), fi.Path, transfer.ImportOptions{
				Database:        db,
				ContinueOnError: keepGoing,
				Progress: func(p transfer.Progress) {
					if progress {
						fmt.Fprintf(cmd.ErrOrStderr(), "\r%3d%%  %d sentencias, línea %d, %d errores ",
							p.Percent(), p.Statements, p.Line, p.Errors)
					}
				},
			})
			if progress {
				fmt.Fprintln(cmd.ErrOrStderr())
			}
			for _, f := range res.Failures {
				cmd.PrintErrln("error: " + f.Error())
			}
			cmd.Printf("%d sentencias en %s (%s), %d errores\n",
				res.Statements, res.Elapsed.Round(time.Millisecond), transfer.HumanSize(res.Bytes), res.Errors)
			if err != nil && keepGoing && res.Errors > 0 {
				return fmt.Errorf("la importación terminó con %d errores", res.Errors)
			}
			return err
		},
	}
	o.bind(cmd)
	cmd.Flags().StringVar(&db, "db", "", "base donde correr el guion (vacío: la raíz del servidor)")
	cmd.Flags().BoolVar(&keepGoing, "continue", false, "seguir aunque una sentencia falle")
	csv.bind(cmd)
	cmd.Flags().StringVar(&confirm, "confirm", "", "en producción: el nombre de la base (o de la conexión) para confirmar")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "en modo normal: no preguntar")
	return cmd
}

// confirmImport pide la confirmación según el modo: en producción el nombre
// (target), en modo normal sí o no (o yes), en solo lectura nunca. what dice
// lo que se hará, en minúsculas.
func confirmImport(cmd *cobra.Command, mode schema.Mode, target, confirm string, yes bool, what string) error {
	switch transfer.ImportConfirm(mode) {
	case schema.ConfirmBlocked:
		return transfer.ErrReadOnly
	case schema.ConfirmName:
		if confirm == "" {
			if !isTerminal(cmd.InOrStdin()) {
				return fmt.Errorf("la conexión es de producción: confirma con --confirm %q", target)
			}
			var err error
			confirm, err = ask(cmd, fmt.Sprintf("PRODUCCIÓN: %s.\nEscribe «%s» para confirmar: ", what, target))
			if err != nil {
				return err
			}
		}
		return transfer.Authorize(mode, target, confirm)
	case schema.ConfirmYesNo:
		if yes {
			return nil
		}
		if !isTerminal(cmd.InOrStdin()) {
			return errors.New("confirma la importación con --yes")
		}
		a, err := ask(cmd, fmt.Sprintf("%s%s. ¿Continuar? [s/N] ", strings.ToUpper(what[:1]), what[1:]))
		if err != nil {
			return err
		}
		if a = strings.ToLower(strings.TrimSpace(a)); a != "s" && a != "si" && a != "sí" {
			return errors.New("importación cancelada")
		}
	}
	return nil
}

func newExportCmd(g *globalOpts) *cobra.Command {
	o := &connectOpts{}
	var (
		db, out, format, query string
		where, order           string
		tables, columns        []string
		noData, noStructure    bool
		createDB               bool
	)
	cmd := &cobra.Command{
		Use:   "export <conexión|url|archivo>",
		Short: "Respalda una base en .sql o exporta una tabla o consulta a CSV, JSON o XLSX",
		Long: `Sin --format, el formato sale de la extensión de -o (.sql, .sql.gz, .csv,
.json o .xlsx); sin -o se escribe en la salida estándar en SQL.

SQL respalda la base (o las --tables) con su estructura y datos, en orden
para volver a cargarse con «sqlark import». CSV, JSON y XLSX exportan una
tabla (--tables con una sola) o el resultado de --query. De una tabla se
pueden elegir las --columns, un filtro (--where) y un orden (--order).`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			f := transfer.FormatOf(out)
			if format != "" {
				var err error
				if f, err = transfer.ParseFormat(format); err != nil {
					return err
				}
			}
			if f == "" {
				f = transfer.FormatSQL
			}
			if f != transfer.FormatSQL && query == "" && len(tables) != 1 {
				return fmt.Errorf("%s exporta una tabla (--tables con una sola) o una consulta (--query)", f)
			}
			if f == transfer.FormatSQL && query != "" {
				return errors.New("--query exporta a CSV, JSON o XLSX, no a SQL")
			}
			picked := len(columns) > 0 || where != "" || order != ""
			if picked && (f == transfer.FormatSQL || query != "") {
				return errors.New("--columns, --where y --order eligen lo que se exporta de una tabla a CSV, JSON o XLSX")
			}

			t, err := resolve(ctx, cmd, args[0], o)
			if err != nil {
				return err
			}
			c, err := open(ctx, cmd, t, g)
			if err != nil {
				return err
			}
			defer c.Close()
			info := t.Info()
			if db == "" {
				db = t.Config.Database
			}

			if f == transfer.FormatSQL {
				do := transfer.DumpOptions{Tables: tables, NoData: noData, NoStructure: noStructure, CreateDatabase: createDB}
				if isTerminalW(cmd.ErrOrStderr()) && out != "" {
					do.Progress = func(p transfer.DumpProgress) {
						fmt.Fprintf(cmd.ErrOrStderr(), "\r%d/%d  %-40.40s %d filas ", p.Done, p.Total, p.Object, p.Rows)
					}
				}
				var res transfer.DumpResult
				if out == "" {
					w := bufio.NewWriterSize(cmd.OutOrStdout(), 256<<10)
					if res, err = transfer.Dump(ctx, c, info, db, w, do); err == nil {
						err = w.Flush()
					}
				} else {
					res, err = transfer.DumpFile(ctx, c, info, db, out, do)
				}
				if do.Progress != nil {
					fmt.Fprintln(cmd.ErrOrStderr())
				}
				if err != nil {
					return err
				}
				if out != "" {
					cmd.PrintErrf("%d objetos y %d filas en %s (%s)\n", res.Objects, res.Rows, out, transfer.HumanSize(res.Bytes))
				}
				return nil
			}

			if picked {
				d, err := data.Open(c, info, db, true)
				if err != nil {
					return err
				}
				ts, err := d.Describe(ctx, tables[0])
				if err != nil {
					return err
				}
				if query, err = d.SelectQuery(ts, columns, where, order); err != nil {
					return err
				}
			}
			export := func(w io.Writer) (int64, error) {
				if query != "" {
					return transfer.ExportQuery(ctx, c, info, db, query, nil, f, w)
				}
				return transfer.ExportTable(ctx, c, info, db, tables[0], f, w)
			}
			var n int64
			if out == "" {
				w := bufio.NewWriterSize(cmd.OutOrStdout(), 256<<10)
				if n, err = export(w); err == nil {
					err = w.Flush()
				}
			} else {
				err = transfer.ExportFile(out, func(w io.Writer) error {
					var err error
					n, err = export(w)
					return err
				})
			}
			if err != nil {
				return err
			}
			if out != "" {
				cmd.PrintErrf("%d filas en %s\n", n, out)
			}
			return nil
		},
	}
	o.bind(cmd)
	cmd.Flags().StringVar(&db, "db", "", "base a exportar (vacío: la de la conexión)")
	cmd.Flags().StringVarP(&out, "output", "o", "", "archivo de salida (vacío: salida estándar)")
	cmd.Flags().StringVarP(&format, "format", "f", "", "sql, csv, json o xlsx (vacío: según la extensión de -o)")
	cmd.Flags().StringSliceVarP(&tables, "tables", "t", nil, "solo estas tablas o vistas, separadas por coma")
	cmd.Flags().StringVarP(&query, "query", "q", "", "exportar el resultado de esta consulta (CSV, JSON o XLSX)")
	cmd.Flags().StringSliceVar(&columns, "columns", nil, "CSV, JSON o XLSX de una tabla: solo estas columnas, en este orden")
	cmd.Flags().StringVar(&where, "where", "", "CSV, JSON o XLSX de una tabla: solo las filas que cumplen esta condición")
	cmd.Flags().StringVar(&order, "order", "", "CSV, JSON o XLSX de una tabla: en este orden (p. ej. «nombre DESC»)")
	cmd.Flags().BoolVar(&noData, "no-data", false, "SQL: solo la estructura")
	cmd.Flags().BoolVar(&noStructure, "no-structure", false, "SQL: solo los datos")
	cmd.Flags().BoolVar(&createDB, "create-db", false, "SQL: incluir crear la base y entrar a ella")
	return cmd
}

// ask pide una línea en la terminal.
func ask(cmd *cobra.Command, prompt string) (string, error) {
	fmt.Fprint(cmd.ErrOrStderr(), prompt)
	line, err := bufio.NewReader(cmd.InOrStdin()).ReadString('\n')
	if err != nil && line == "" {
		return "", errors.New("no se recibió confirmación")
	}
	return strings.TrimRight(line, "\r\n"), nil
}
