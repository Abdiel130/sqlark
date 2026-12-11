// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/Abdiel130/sqlark/internal/config"
	"github.com/Abdiel130/sqlark/internal/driver"
	"github.com/Abdiel130/sqlark/internal/session"
	"github.com/Abdiel130/sqlark/internal/tunnel"
	"github.com/Abdiel130/sqlark/internal/vault"
)

// connectOpts son las opciones comunes a los comandos que conectan.
type connectOpts struct {
	prompt    bool
	create    bool
	readOnly  bool
	ssh       string
	sshKey    string
	sshPrompt bool
}

func (o *connectOpts) bind(cmd *cobra.Command) {
	cmd.Flags().BoolVarP(&o.prompt, "password", "p", false, "pedir la contraseña al conectar")
	cmd.Flags().BoolVar(&o.create, "create", false, "crear el archivo si no existe (SQLite)")
	cmd.Flags().BoolVar(&o.readOnly, "read-only", false, "abrir en solo lectura cuando el motor lo soporte")
	cmd.Flags().StringVar(&o.ssh, "ssh", "", "llegar a la base por un túnel SSH: [usuario@]servidor[:puerto]")
	cmd.Flags().StringVar(&o.sshKey, "ssh-key", "", "llave privada para el túnel SSH")
	cmd.Flags().BoolVar(&o.sshPrompt, "ssh-password", false, "pedir la contraseña SSH (o la frase de la llave) al conectar")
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
	if o.ssh != "" {
		sc, err := session.ParseSSH(o.ssh)
		if err != nil {
			return nil, err
		}
		sc.KeyFile = config.ExpandHome(o.sshKey)
		if err := t.UseSSH(sc); err != nil {
			return nil, err
		}
	} else if o.sshKey != "" {
		if t.SSH == nil {
			return nil, errors.New("--ssh-key necesita un túnel: usa --ssh o una conexión guardada con [connection.ssh]")
		}
		t.SSH.KeyFile = config.ExpandHome(o.sshKey)
	}
	if o.sshPrompt {
		if t.SSH == nil {
			return nil, errors.New("--ssh-password necesita un túnel: usa --ssh o una conexión guardada con [connection.ssh]")
		}
		pw, err := askSecret(cmd, "Contraseña SSH (o frase de la llave) de "+t.SSH.String()+": ")
		if err != nil {
			return nil, err
		}
		t.SetSSHPassword(pw)
	}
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
// pide la contraseña y reintenta una vez. Si la bóveda ya está desbloqueada
// en el agente, usa y actualiza sus secretos sin pedir contraseña maestra.
func open(ctx context.Context, cmd *cobra.Command, t *session.Target, g *globalOpts) (driver.Conn, error) {
	o := session.Options{Timeout: g.timeout, Stdin: cmd.InOrStdin(), Secrets: openUnlockedVault()}
	if isTerminal(cmd.InOrStdin()) {
		o.Prompt = func(ctx context.Context, t *session.Target) (string, error) { return askPassword(ctx, cmd, t) }
		o.SSHPrompt = func(_ context.Context, t *session.Target) (string, error) {
			return askSecret(cmd, "Contraseña SSH (o frase de la llave) de "+t.SSH.String()+": ")
		}
		o.TrustHost = func(_ context.Context, _ *session.Target, hk *tunnel.HostKeyError) (bool, error) {
			return askTrust(cmd, hk)
		}
	}
	c, err := session.Open(ctx, t, o)
	if err != nil {
		return nil, explain(t, err)
	}
	return c, nil
}

func openUnlockedVault() session.SecretStore {
	v, err := vault.OpenDefault(configuredVaultTTL())
	if err != nil || !v.UnlockFromCache() {
		return nil
	}
	return v
}

func askPassword(_ context.Context, cmd *cobra.Command, t *session.Target) (string, error) {
	who := t.Config.User
	if who == "" {
		who = "usuario"
	}
	return askSecret(cmd, fmt.Sprintf("Contraseña de %s en %s: ", who, t.Label))
}

// askSecret pide un secreto en la terminal sin mostrarlo.
func askSecret(cmd *cobra.Command, prompt string) (string, error) {
	in, ok := cmd.InOrStdin().(*os.File)
	if !ok || !term.IsTerminal(int(in.Fd())) {
		return "", errors.New("no hay terminal para pedir la contraseña; usa password_env o password_cmd")
	}
	fmt.Fprint(cmd.ErrOrStderr(), prompt)
	pw, err := term.ReadPassword(int(in.Fd()))
	fmt.Fprintln(cmd.ErrOrStderr())
	return string(pw), err
}

// askTrust muestra la huella de un servidor SSH nuevo y pregunta si se
// confía en él. Solo «s» o «si» confían.
func askTrust(cmd *cobra.Command, hk *tunnel.HostKeyError) (bool, error) {
	w := cmd.ErrOrStderr()
	fmt.Fprintf(w, "El servidor SSH %s no es conocido.\n  Huella %s: %s\n", hk.Address, hk.KeyType(), hk.Fingerprint())
	fmt.Fprint(w, "Confírmala con quien administra el servidor. ¿Confiar y guardarlo en known_hosts? [s/N] ")
	line, err := bufio.NewReader(cmd.InOrStdin()).ReadString('\n')
	if err != nil && line == "" {
		return false, nil
	}
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "s", "si", "sí", "y", "yes":
		return true, nil
	}
	return false, nil
}

// explain agrega al error una sugerencia según su categoría. El error ya
// trae lo que se intentaba abrir y la versión del adaptador.
func explain(t *session.Target, err error) error {
	switch {
	case errors.Is(err, driver.ErrNotImplemented):
		return fmt.Errorf("%s: %w (ver `sqlark drivers`)", t.Info().DisplayName, err)
	case session.NeedsSSHPassword(err):
		return fmt.Errorf("%w (--ssh-password para escribirla, o password_env/password_cmd en [connection.ssh])", err)
	case errors.Is(err, driver.ErrAuth) && !session.IsTunnelError(err) && t.PasswordSource() == "" && t.Config.Path == "":
		return fmt.Errorf("%w (%s; -p para escribirla)", err, t.Hint(err))
	case t.Hint(err) != "" && !errors.Is(err, driver.ErrCanceled):
		return fmt.Errorf("%w (%s)", err, t.Hint(err))
	default:
		return err
	}
}
