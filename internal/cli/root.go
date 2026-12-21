// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

// Package cli define los comandos de línea de sqlark.
package cli

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/Abdiel130/sqlark/internal/buildinfo"
	"github.com/Abdiel130/sqlark/internal/config"
	"github.com/Abdiel130/sqlark/internal/driver"
	_ "github.com/Abdiel130/sqlark/internal/drivers/all" // registra los motores
	"github.com/Abdiel130/sqlark/internal/dsn"
	"github.com/Abdiel130/sqlark/internal/session"
	"github.com/Abdiel130/sqlark/internal/theme"
	"github.com/Abdiel130/sqlark/internal/tui"
	"github.com/Abdiel130/sqlark/internal/vault"
)

type globalOpts struct {
	timeout  time.Duration
	debug    bool
	noSplash bool
	demo     bool
}

// Execute corre la CLI y devuelve el código de salida.
func Execute(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	root := NewRoot(stdin, stdout, stderr)
	root.SetArgs(args)
	if err := root.ExecuteContext(ctx); err != nil {
		printErr(stderr, err)
		return 1
	}
	return 0
}

// NewRoot construye el árbol de comandos.
func NewRoot(stdin io.Reader, stdout, stderr io.Writer) *cobra.Command {
	g := &globalOpts{}
	root := &cobra.Command{
		Use:   "sqlark [conexión]",
		Short: "TUI rápida para bases de datos (MySQL, MariaDB, SQLite)",
		Long: `sqlark es un cliente de bases de datos para la terminal: rápido de abrir,
con edición directa de celdas y guardado transaccional.

Sin argumentos abre la interfaz interactiva: tus conexiones guardadas, sus
bases y sus tablas. Los subcomandos conectan e inspeccionan desde la línea
de comandos.`,
		Version:       buildinfo.Version,
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 && isTerminal(stdin) && isTerminalW(stdout) {
				// Sin --timeout manda el ajuste de la interfaz (config.toml).
				timeout := g.timeout
				if !cmd.Flags().Changed("timeout") {
					timeout = 0
				}
				return tui.Run(cmd.Context(), tui.Options{
					Version:  buildinfo.Version,
					NoSplash: g.noSplash || os.Getenv("SQLARK_NO_SPLASH") != "",
					Demo:     g.demo,
					Timeout:  timeout,
					In:       stdin,
					Out:      stdout,
				})
			}
			if len(args) > 0 {
				cmd.PrintErrln("La interfaz interactiva aún no está disponible; prueba: sqlark ping", args[0])
			}
			return cmd.Help()
		},
		PersistentPreRun: func(_ *cobra.Command, _ []string) {
			level := slog.LevelWarn
			if g.debug {
				level = slog.LevelDebug
			}
			slog.SetDefault(slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: level})))
			slog.Debug("sqlark", "version", buildinfo.Version, "cli", EngineVersion(), "driver", driver.EngineVersion(),
				"config", config.EngineVersion(), "dsn", dsn.EngineVersion(), "session", session.EngineVersion(),
				"theme", theme.EngineVersion(), "vault", vault.EngineVersion(), "tui", tui.EngineVersion())
		},
	}
	root.SetIn(stdin)
	root.SetOut(stdout)
	root.SetErr(stderr)
	root.SetVersionTemplate(buildinfo.String() + "\n")
	root.PersistentFlags().DurationVar(&g.timeout, "timeout", 10*time.Second, "tiempo máximo para conectar y consultar")
	root.PersistentFlags().BoolVar(&g.debug, "debug", false, "mostrar mensajes de diagnóstico")
	root.Flags().BoolVar(&g.noSplash, "no-splash", false, "abrir sin la animación de arranque (también SQLARK_NO_SPLASH=1)")
	root.Flags().BoolVar(&g.demo, "demo", false, "abrir con conexiones de demostración, sin tocar tu configuración")

	root.AddCommand(
		newVersionCmd(),
		newDriversCmd(),
		newPingCmd(g),
		newLsCmd(g),
		newImportCmd(g),
		newExportCmd(g),
		newConnCmd(),
		newVaultCmd(),
	)
	return root
}

func newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Muestra la versión de sqlark y de cada motor",
		Args:  cobra.NoArgs,
		Run: func(cmd *cobra.Command, _ []string) {
			cmd.Println(buildinfo.String())
			cmd.Println()
			w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
			fmt.Fprintln(w, "MOTOR\tVERSIÓN\tQUÉ HACE")
			for _, e := range engines {
				fmt.Fprintf(w, "%s\t%s\t%s\n", e.dir, e.version(), e.what)
			}
			for _, d := range driver.All() {
				i := d.Info()
				fmt.Fprintf(w, "drivers/%s\t%s\tadaptador %s (%s)\n", i.Name, i.Version, i.DisplayName, i.Status)
			}
			_ = w.Flush()
		},
	}
}

func printErr(w io.Writer, err error) {
	_, _ = io.WriteString(w, "sqlark: "+err.Error()+"\n")
}

// isTerminalW indica si w es una terminal interactiva.
func isTerminalW(w io.Writer) bool {
	f, ok := w.(*os.File)
	return ok && term.IsTerminal(int(f.Fd()))
}

// isTerminal indica si r es una terminal interactiva.
func isTerminal(r io.Reader) bool {
	f, ok := r.(*os.File)
	return ok && term.IsTerminal(int(f.Fd()))
}
