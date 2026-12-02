// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

// Package cli define los comandos de línea de sqlark.
package cli

import (
	"context"
	"io"
	"log/slog"
	"os"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/Abdiel130/sqlark/internal/buildinfo"
	_ "github.com/Abdiel130/sqlark/internal/drivers/all" // registra los motores
)

type globalOpts struct {
	timeout time.Duration
	debug   bool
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

Fase actual: conexión e introspección básica. La interfaz interactiva
(TUI) llega en la fase 1; mientras tanto usa los subcomandos.`,
		Version:       buildinfo.Version,
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				cmd.PrintErrln("La interfaz interactiva aún no está disponible; prueba: sqlark ping", args[0])
			}
			return cmd.Help()
		},
		PersistentPreRun: func(cmd *cobra.Command, _ []string) {
			level := slog.LevelWarn
			if g.debug {
				level = slog.LevelDebug
			}
			slog.SetDefault(slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: level})))
		},
	}
	root.SetIn(stdin)
	root.SetOut(stdout)
	root.SetErr(stderr)
	root.SetVersionTemplate(buildinfo.String() + "\n")
	root.PersistentFlags().DurationVar(&g.timeout, "timeout", 10*time.Second, "tiempo máximo para conectar y consultar")
	root.PersistentFlags().BoolVar(&g.debug, "debug", false, "mostrar mensajes de diagnóstico")

	root.AddCommand(
		newVersionCmd(),
		newDriversCmd(),
		newPingCmd(g),
		newLsCmd(g),
		newConnCmd(),
	)
	return root
}

func newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Muestra la versión",
		Args:  cobra.NoArgs,
		Run: func(cmd *cobra.Command, _ []string) {
			cmd.Println(buildinfo.String())
		},
	}
}

func printErr(w io.Writer, err error) {
	_, _ = io.WriteString(w, "sqlark: "+err.Error()+"\n")
}

// isTerminal indica si r es una terminal interactiva.
func isTerminal(r io.Reader) bool {
	f, ok := r.(*os.File)
	return ok && term.IsTerminal(int(f.Fd()))
}
