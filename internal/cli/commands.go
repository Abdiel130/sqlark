// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package cli

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/Abdiel130/sqlark/internal/config"
	"github.com/Abdiel130/sqlark/internal/driver"
)

func newDriversCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "drivers",
		Short: "Lista los motores de base de datos y su estado",
		Args:  cobra.NoArgs,
		Run: func(cmd *cobra.Command, _ []string) {
			w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
			fmt.Fprintln(w, "MOTOR\tNOMBRE\tVERSIÓN\tESTADO\tESQUEMAS / ARCHIVOS\tCAPACIDADES")
			for _, d := range driver.All() {
				i := d.Info()
				names := append([]string{i.Name}, i.Aliases...)
				targets := make([]string, 0, len(i.Schemes)+len(i.FileExtensions))
				for _, s := range i.Schemes {
					targets = append(targets, s+"://")
				}
				targets = append(targets, i.FileExtensions...)
				caps := make([]string, len(i.Capabilities))
				for k, c := range i.Capabilities {
					caps[k] = string(c)
				}
				fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", i.DisplayName, strings.Join(names, ", "),
					i.Version, i.Status, strings.Join(targets, " "), orDash(strings.Join(caps, ", ")))
			}
			_ = w.Flush()
		},
	}
}

func newPingCmd(g *globalOpts) *cobra.Command {
	o := &connectOpts{}
	cmd := &cobra.Command{
		Use:   "ping <conexión|url|archivo>",
		Short: "Prueba la conexión y muestra el servidor",
		Example: `  sqlark ping mysql://root@127.0.0.1:3306/app -p
  sqlark ping ./datos.sqlite
  sqlark ping local            # conexión guardada en connections.toml`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, cancel := context.WithTimeout(cmd.Context(), g.timeout)
			defer cancel()
			t, err := resolve(ctx, cmd, args[0], o)
			if err != nil {
				return err
			}
			start := time.Now()
			c, err := open(ctx, cmd, t, g)
			if err != nil {
				return err
			}
			defer c.Close()
			elapsed := time.Since(start)
			s, err := c.Server(ctx)
			if err != nil {
				return err
			}
			cmd.Printf("ok  %s %s  (%.1f ms)  · adaptador %s\n", s.Flavor, s.Version,
				float64(elapsed.Microseconds())/1000, t.driver.Info().Label())
			if s.Database != "" {
				cmd.Printf("    base: %s\n", s.Database)
			}
			return nil
		},
	}
	o.bind(cmd)
	return cmd
}

func newLsCmd(g *globalOpts) *cobra.Command {
	o := &connectOpts{}
	cmd := &cobra.Command{
		Use:   "ls <conexión|url|archivo> [base]",
		Short: "Lista las bases de datos o, si se indica una base, sus tablas",
		Args:  cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, cancel := context.WithTimeout(cmd.Context(), g.timeout)
			defer cancel()
			t, err := resolve(ctx, cmd, args[0], o)
			if err != nil {
				return err
			}
			c, err := open(ctx, cmd, t, g)
			if err != nil {
				return err
			}
			defer c.Close()

			// Sin base explícita: si la conexión ya trae una (o es un archivo),
			// se listan sus tablas; si no, las bases.
			db := ""
			if len(args) == 2 {
				db = args[1]
			} else if t.cfg.Database == "" && t.cfg.Path == "" {
				dbs, err := driver.ListDatabases(ctx, c, t.cfg.Driver)
				if err != nil {
					return err
				}
				for _, d := range dbs {
					cmd.Println(d)
				}
				return nil
			}

			tables, err := driver.ListTables(ctx, c, t.cfg.Driver, db)
			if err != nil {
				return err
			}
			w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
			for _, tb := range tables {
				kind := ""
				if tb.Kind == driver.KindView {
					kind = "vista"
				}
				fmt.Fprintf(w, "%s\t%s\n", tb.Name, kind)
			}
			return w.Flush()
		},
	}
	o.bind(cmd)
	return cmd
}

func newConnCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "conn",
		Short: "Administra las conexiones guardadas",
	}
	cmd.AddCommand(
		&cobra.Command{
			Use:   "list",
			Short: "Lista las conexiones de connections.toml",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				conns, err := config.LoadConnections()
				if err != nil {
					return err
				}
				if len(conns) == 0 {
					p, _ := config.ConnectionsPath()
					cmd.Printf("No hay conexiones guardadas. Créalas en %s (ver docs/configuracion.md).\n", p)
					return nil
				}
				w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
				fmt.Fprintln(w, "NOMBRE\tMOTOR\tDESTINO\tCONTRASEÑA")
				for _, c := range conns {
					cfg, err := c.Config()
					if err != nil {
						fmt.Fprintf(w, "%s\t?\t%v\t\n", c.Name, err)
						continue
					}
					fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", c.Name, cfg.Driver, destination(cfg), passwordSource(c))
				}
				return w.Flush()
			},
		},
		&cobra.Command{
			Use:   "path",
			Short: "Muestra la ruta de connections.toml",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				p, err := config.ConnectionsPath()
				if err != nil {
					return err
				}
				cmd.Println(p)
				return nil
			},
		},
	)
	return cmd
}

func destination(cfg driver.ConnConfig) string {
	if cfg.Path != "" {
		return cfg.Path
	}
	s := cfg.Host
	if cfg.Port != 0 {
		s += ":" + strconv.Itoa(cfg.Port)
	}
	if cfg.User != "" {
		s = cfg.User + "@" + s
	}
	if cfg.Database != "" {
		s += "/" + cfg.Database
	}
	return s
}

func passwordSource(c config.Connection) string {
	switch {
	case c.PasswordEnv != "":
		return "env " + c.PasswordEnv
	case c.PasswordCmd != "":
		return "comando"
	default:
		return "-"
	}
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
