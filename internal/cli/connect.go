// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package cli

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/Abdiel130/sqlark/internal/config"
	"github.com/Abdiel130/sqlark/internal/driver"
	"github.com/Abdiel130/sqlark/internal/session"
)

// connectOpts son las opciones comunes a los comandos que conectan.
type connectOpts struct {
	prompt   bool
	create   bool
	readOnly bool
}

func (o *connectOpts) bind(cmd *cobra.Command) {
	cmd.Flags().BoolVarP(&o.prompt, "password", "p", false, "pedir la contraseña al conectar")
	cmd.Flags().BoolVar(&o.create, "create", false, "crear el archivo si no existe (SQLite)")
	cmd.Flags().BoolVar(&o.readOnly, "read-only", false, "abrir en solo lectura cuando el motor lo soporte")
}

// resolve interpreta el argumento (nombre guardado, URL o archivo) y aplica
// las opciones de la línea de comandos.
func resolve(ctx context.Context, cmd *cobra.Command, arg string, o *connectOpts) (*session.Target, error) {
	conns, err := config.LoadConnections()
	if err != nil {
		return nil, err
	}
	t, err := session.FromArg(conns, arg)
	if err != nil {
		return nil, err
	}
	for _, w := range t.Warnings {
		cmd.PrintErrln("aviso: " + w)
	}
	t.Config.Create = t.Config.Create || o.create
	t.Config.ReadOnly = t.Config.ReadOnly || o.readOnly
	if o.prompt && !t.HasPassword() {
		pw, err := askPassword(ctx, cmd, t)
		if err != nil {
			return nil, err
		}
		t.SetPassword(pw)
	}
	return t, nil
}

// open conecta; si el servidor rechaza credenciales vacías y hay terminal,
// pide la contraseña y reintenta una vez.
func open(ctx context.Context, cmd *cobra.Command, t *session.Target, g *globalOpts) (driver.Conn, error) {
	o := session.Options{Timeout: g.timeout, Stdin: cmd.InOrStdin()}
	if isTerminal(cmd.InOrStdin()) {
		o.Prompt = func(ctx context.Context, t *session.Target) (string, error) { return askPassword(ctx, cmd, t) }
	}
	c, err := session.Open(ctx, t, o)
	if err != nil {
		return nil, explain(t, err)
	}
	return c, nil
}

func askPassword(_ context.Context, cmd *cobra.Command, t *session.Target) (string, error) {
	in, ok := cmd.InOrStdin().(*os.File)
	if !ok || !term.IsTerminal(int(in.Fd())) {
		return "", errors.New("no hay terminal para pedir la contraseña; usa password_env o password_cmd")
	}
	who := t.Config.User
	if who == "" {
		who = "usuario"
	}
	fmt.Fprintf(cmd.ErrOrStderr(), "Contraseña de %s en %s: ", who, t.Label)
	pw, err := term.ReadPassword(int(in.Fd()))
	fmt.Fprintln(cmd.ErrOrStderr())
	return string(pw), err
}

// explain agrega al error una sugerencia según su categoría. El error ya
// trae lo que se intentaba abrir y la versión del adaptador.
func explain(t *session.Target, err error) error {
	switch {
	case errors.Is(err, driver.ErrNotImplemented):
		return fmt.Errorf("%s: %w (ver `sqlark drivers`)", t.Info().DisplayName, err)
	case errors.Is(err, driver.ErrAuth) && t.PasswordSource() == "" && t.Config.Path == "":
		return fmt.Errorf("%w (%s; -p para escribirla)", err, t.Hint(err))
	case t.Hint(err) != "" && !errors.Is(err, driver.ErrCanceled):
		return fmt.Errorf("%w (%s)", err, t.Hint(err))
	default:
		return err
	}
}
