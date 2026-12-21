// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package cli

import (
	"bufio"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/Abdiel130/sqlark/internal/config"
	"github.com/Abdiel130/sqlark/internal/vault"
)

func newVaultCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "vault",
		Short: "Administra la bóveda local cifrada de contraseñas",
		Long: `Guarda de forma cifrada (Argon2id + XChaCha20-Poly1305) las contraseñas
de tus conexiones locales y mantiene la llave en memoria un tiempo
configurable (8h por omisión).`,
	}
	cmd.AddCommand(
		newVaultStatusCmd(),
		newVaultUnlockCmd(),
		newVaultLockCmd(),
		newVaultPasswdCmd(),
		newVaultResetCmd(),
		newVaultAgentCmd(),
	)
	return cmd
}

func configuredVaultTTL() time.Duration {
	return config.ResolveVaultTTL(loadSettings())
}

// loadSettings lee config.toml (pasando ahí lo que quede en prefs.toml de
// versiones anteriores). Nunca falla: sin archivo, los valores por omisión.
func loadSettings() *config.Settings {
	store, err := config.OpenSettings()
	if err != nil {
		return config.DefaultSettings()
	}
	var prefs config.PrefsStore
	if ps, err := config.OpenPrefs(); err == nil {
		prefs = ps
	}
	st, _ := config.LoadSettingsMigrating(store, prefs)
	return st
}

func newVaultStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Muestra el estado actual de la bóveda",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ttl := configuredVaultTTL()
			v, err := vault.OpenDefault(ttl)
			if err != nil {
				return err
			}
			cmd.Printf("Ruta:  %s\n", config.AbbrevHome(v.Path()))
			cmd.Printf("TTL:   %s\n", ttl)
			if !v.Exists() {
				cmd.Println("Estado: no inicializada (ejecuta `sqlark vault unlock` o abre sqlark)")
				return nil
			}
			if !v.UnlockFromCache() {
				cmd.Println("Estado: bloqueada")
				return nil
			}
			if exp, ok := v.ExpiresAt(); ok {
				cmd.Printf("Estado: desbloqueada hasta las %s (%s restantes)\n",
					exp.Local().Format("15:04"), time.Until(exp).Round(time.Minute))
			} else {
				cmd.Println("Estado: desbloqueada")
			}
			cmd.Printf("Conexiones con secreto guardado: %d\n", v.Count())
			return nil
		},
	}
}

func newVaultUnlockCmd() *cobra.Command {
	var ttl time.Duration
	cmd := &cobra.Command{
		Use:   "unlock",
		Short: "Desbloquea la bóveda (o la crea si aún no existe)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if ttl <= 0 {
				ttl = configuredVaultTTL()
			}
			v, err := vault.OpenDefault(ttl)
			if err != nil {
				return err
			}
			if !v.Exists() {
				if !isTerminal(cmd.InOrStdin()) {
					return vault.ErrNotInitialized
				}
				cmd.PrintErrln("Aún no existe una bóveda local. Se creará una nueva en", config.AbbrevHome(v.Path()))
				pw, err := askNewMaster(cmd, "Nueva contraseña maestra")
				if err != nil {
					return err
				}
				if err := v.Create(pw); err != nil {
					return err
				}
				cmd.Printf("Bóveda creada y desbloqueada por %s.\n", ttl)
				return nil
			}
			if v.UnlockFromCache() {
				if exp, ok := v.ExpiresAt(); ok {
					cmd.Printf("La bóveda ya está desbloqueada hasta las %s.\n", exp.Local().Format("15:04"))
				} else {
					cmd.Println("La bóveda ya está desbloqueada.")
				}
				return nil
			}
			for attempt := 1; attempt <= 3; attempt++ {
				pw, err := askSecret(cmd, "Contraseña maestra de la bóveda: ")
				if err != nil {
					return err
				}
				err = v.UnlockWithMaster(pw)
				if err == nil {
					if exp, ok := v.ExpiresAt(); ok {
						cmd.Printf("Bóveda desbloqueada hasta las %s.\n", exp.Local().Format("15:04"))
					} else {
						cmd.Println("Bóveda desbloqueada (sin agente en segundo plano).")
					}
					return nil
				}
				if !errors.Is(err, vault.ErrWrongPassword) {
					return err
				}
				cmd.PrintErrf("Contraseña incorrecta (%d/3).\n", attempt)
			}
			return vault.ErrWrongPassword
		},
	}
	cmd.Flags().DurationVar(&ttl, "ttl", 0, "tiempo que permanecerá desbloqueada (ej. 8h, 30m)")
	return cmd
}

func newVaultLockCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "lock",
		Short: "Bloquea la bóveda inmediatamente y limpia el agente",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			v, err := vault.OpenDefault(0)
			if err != nil {
				return err
			}
			if err := v.Lock(); err != nil {
				return err
			}
			cmd.Println("Bóveda bloqueada.")
			return nil
		},
	}
}

func newVaultPasswdCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "passwd",
		Short: "Cambia la contraseña maestra de la bóveda",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			v, err := vault.OpenDefault(configuredVaultTTL())
			if err != nil {
				return err
			}
			if !v.Exists() {
				return vault.ErrNotInitialized
			}
			cur, err := askSecret(cmd, "Contraseña maestra actual: ")
			if err != nil {
				return err
			}
			if err := v.VerifyMaster(cur); err != nil {
				return err
			}
			if err := v.UnlockWithMaster(cur); err != nil {
				return err
			}
			next, err := askNewMaster(cmd, "Nueva contraseña maestra")
			if err != nil {
				return err
			}
			if err := v.ChangeMaster(next); err != nil {
				return err
			}
			cmd.Println("Contraseña maestra actualizada (la bóveda se volvió a cifrar).")
			return nil
		},
	}
}

func newVaultResetCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "reset",
		Short: "Elimina la bóveda local y todas las contraseñas guardadas",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			v, err := vault.OpenDefault(0)
			if err != nil {
				return err
			}
			if !v.Exists() {
				cmd.Println("No existe ninguna bóveda.")
				return nil
			}
			if !isTerminal(cmd.InOrStdin()) {
				return errors.New("se requiere una terminal interactiva para confirmar el borrado")
			}
			cmd.PrintErrf("Esto borrará %s y todas las contraseñas guardadas.\nEscribe BORRAR para confirmar: ", config.AbbrevHome(v.Path()))
			line, err := bufio.NewReader(cmd.InOrStdin()).ReadString('\n')
			if err != nil && line == "" {
				return errors.New("operación cancelada")
			}
			if strings.TrimSpace(line) != "BORRAR" {
				return errors.New("operación cancelada")
			}
			if err := v.Reset(); err != nil {
				return err
			}
			cmd.Println("Bóveda eliminada.")
			return nil
		},
	}
}

func newVaultAgentCmd() *cobra.Command {
	return &cobra.Command{
		Use:    "_agent",
		Short:  "Agente en memoria de la bóveda (interno)",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			sock, err := config.AgentSockPath()
			if err != nil {
				return err
			}
			return vault.ServeAgent(sock)
		},
	}
}

func askNewMaster(cmd *cobra.Command, label string) (string, error) {
	pw, err := askSecret(cmd, fmt.Sprintf("%s (mínimo %d caracteres): ", label, vault.MinPasswordLen))
	if err != nil {
		return "", err
	}
	if len([]rune(pw)) < vault.MinPasswordLen {
		return "", fmt.Errorf("%w: mínimo %d caracteres", vault.ErrPasswordTooShort, vault.MinPasswordLen)
	}
	confirm, err := askSecret(cmd, "Confirma la contraseña maestra: ")
	if err != nil {
		return "", err
	}
	if pw != confirm {
		return "", errors.New("las contraseñas no coinciden")
	}
	return pw, nil
}
