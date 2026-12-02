// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package cli

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/Abdiel130/sqlark/internal/config"
	"github.com/Abdiel130/sqlark/internal/driver"
	"github.com/Abdiel130/sqlark/internal/dsn"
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

// target es lo que el usuario pidió abrir, ya resuelto.
type target struct {
	label  string // cómo mostrarlo (sin contraseña)
	cfg    driver.ConnConfig
	driver driver.Driver
}

// resolve interpreta el argumento: nombre guardado, URL o archivo.
func resolve(ctx context.Context, cmd *cobra.Command, arg string, o *connectOpts) (*target, error) {
	conns, err := config.LoadConnections()
	if err != nil {
		return nil, err
	}

	t := &target{label: arg}
	if saved, ok := config.Find(conns, arg); ok {
		if t.cfg, err = saved.Config(); err != nil {
			return nil, err
		}
		if t.cfg.Password, err = saved.ResolvePassword(ctx); err != nil {
			return nil, err
		}
	} else {
		if t.cfg, err = dsn.Parse(arg); err != nil {
			return nil, err
		}
		if dsn.HasPassword(arg) {
			t.label = dsn.Redact(arg)
			cmd.PrintErrln("aviso: la contraseña en la URL queda en el historial del shell; mejor usa -p o una conexión guardada con password_env")
		}
	}

	if t.driver, err = driver.Lookup(t.cfg.Driver); err != nil {
		return nil, err
	}
	t.cfg.Create = t.cfg.Create || o.create
	t.cfg.ReadOnly = t.cfg.ReadOnly || o.readOnly

	if o.prompt && t.cfg.Password == "" {
		if t.cfg.Password, err = askPassword(cmd, t); err != nil {
			return nil, err
		}
	}
	return t, nil
}

// open conecta; si el servidor rechaza credenciales vacías y hay terminal,
// pide la contraseña y reintenta una vez.
func open(ctx context.Context, cmd *cobra.Command, t *target, g *globalOpts) (driver.Conn, error) {
	t.cfg.Timeout = g.timeout
	slog.Debug("conectando", "driver", t.cfg.Driver, "host", t.cfg.Host, "port", t.cfg.Port, "path", t.cfg.Path)

	c, err := t.driver.Open(ctx, t.cfg)
	if errors.Is(err, driver.ErrAuth) && t.cfg.Password == "" && isTerminal(cmd.InOrStdin()) {
		if t.cfg.Password, err = askPassword(cmd, t); err != nil {
			return nil, err
		}
		c, err = t.driver.Open(ctx, t.cfg)
	}
	if err != nil {
		return nil, explain(t, err)
	}
	return c, nil
}

func askPassword(cmd *cobra.Command, t *target) (string, error) {
	in, ok := cmd.InOrStdin().(*os.File)
	if !ok || !term.IsTerminal(int(in.Fd())) {
		return "", errors.New("no hay terminal para pedir la contraseña; usa password_env o password_cmd")
	}
	who := t.cfg.User
	if who == "" {
		who = "usuario"
	}
	fmt.Fprintf(cmd.ErrOrStderr(), "Contraseña de %s en %s: ", who, t.label)
	pw, err := term.ReadPassword(int(in.Fd()))
	fmt.Fprintln(cmd.ErrOrStderr())
	return string(pw), err
}

// explain agrega contexto útil a los errores de conexión, incluida la
// versión del adaptador para saber de dónde viene la falla.
func explain(t *target, err error) error {
	err = fmt.Errorf("%w [adaptador %s]", err, t.driver.Info().Label())
	switch {
	case errors.Is(err, driver.ErrNotImplemented):
		return fmt.Errorf("%s: %w (ver `sqlark drivers`)", t.driver.Info().DisplayName, err)
	case errors.Is(err, driver.ErrAuth):
		return fmt.Errorf("%s: %w (revisa usuario y contraseña; -p para escribirla)", t.label, err)
	default:
		return fmt.Errorf("%s: %w", t.label, err)
	}
}
