// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

// Comando sqlark: cliente de bases de datos para la terminal.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/Abdiel130/sqlark/internal/cli"
)

func main() {
	// Ctrl+C cancela la operación en curso (conexión o consulta larga).
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := cli.Execute(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}
