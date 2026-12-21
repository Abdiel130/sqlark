// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package cli

import (
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/Abdiel130/sqlark/internal/config/golden"
)

// Los comandos y opciones de la línea de comandos están congelados desde la
// 1.0: los usan guiones de los usuarios. Se pueden agregar; los que existen
// no se renombran, no se quitan ni cambian su valor por omisión.
func TestFormatoLineaDeComandos(t *testing.T) {
	var b strings.Builder
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		if c.Hidden || c.Name() == "help" || c.Name() == "completion" {
			return
		}
		b.WriteString(c.CommandPath() + "\n")
		flags := func(fs *pflag.FlagSet, kind string) {
			fs.VisitAll(func(f *pflag.Flag) {
				if f.Name == "help" {
					return
				}
				short := ""
				if f.Shorthand != "" {
					short = " -" + f.Shorthand
				}
				fmt.Fprintf(&b, "  --%s%s %s=%q (%s)\n", f.Name, short, f.Value.Type(), f.DefValue, kind)
			})
		}
		flags(c.LocalNonPersistentFlags(), "local")
		flags(c.PersistentFlags(), "persistente")
		for _, sub := range c.Commands() {
			walk(sub)
		}
	}
	root := NewRoot(strings.NewReader(""), io.Discard, io.Discard)
	root.InitDefaultHelpCmd()
	walk(root)
	golden.Check(t, "cli.txt", b.String())
}
