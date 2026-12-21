// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package session

import (
	"context"
	"errors"
	"net"
	"strconv"
	"strings"

	"github.com/Abdiel130/sqlark/internal/config"
	"github.com/Abdiel130/sqlark/internal/driver"
	"github.com/Abdiel130/sqlark/internal/tunnel"
)

// Túnel SSH: si la conexión lo pide, antes de abrir la base se conecta al
// servidor SSH y se abre un puerto local que lleva a la base. El adaptador
// conecta a ese puerto sin saber que hay un túnel; al cerrar la conexión se
// cierra también el túnel.

// tunnelConfig convierte el túnel guardado en la configuración del motor de
// túneles (sin secreto: se resuelve al abrir).
func tunnelConfig(s config.SSHTunnel) *tunnel.Config {
	return &tunnel.Config{
		Host: strings.TrimSpace(s.Host), Port: s.Port, User: s.User,
		KeyFile: config.ExpandHome(s.Key), KnownHosts: config.ExpandHome(s.KnownHosts),
	}
}

// ParseSSH interpreta «[usuario@]servidor[:puerto]» (como se escribe en la
// línea de comandos).
func ParseSSH(spec string) (*tunnel.Config, error) {
	spec = strings.TrimSpace(strings.TrimPrefix(spec, "ssh://"))
	if spec == "" {
		return nil, driver.Errorf(driver.ErrConfig, "indica el servidor SSH: [usuario@]servidor[:puerto]")
	}
	c := &tunnel.Config{}
	if i := strings.LastIndex(spec, "@"); i >= 0 {
		c.User, spec = spec[:i], spec[i+1:]
	}
	c.Host = spec
	if h, p, err := net.SplitHostPort(spec); err == nil {
		port, perr := strconv.Atoi(p)
		if perr != nil || port < 1 || port > 65535 {
			return nil, driver.Errorf(driver.ErrConfig, "puerto SSH inválido %q", p)
		}
		c.Host, c.Port = h, port
	}
	if c.Host == "" {
		return nil, driver.Errorf(driver.ErrConfig, "falta el servidor SSH en %q", spec)
	}
	return c, nil
}

// UseSSH hace que la conexión pase por el túnel c (para URLs y archivos de
// la línea de comandos; las guardadas lo traen de su configuración).
func (t *Target) UseSSH(c *tunnel.Config) error {
	if c != nil && t.Info().FileBased() {
		return driver.Errorf(driver.ErrConfig, "%s abre archivos: el túnel SSH solo sirve para servidores", t.Info().DisplayName)
	}
	t.SSH = c
	return nil
}

// SetSSHPassword fija la contraseña SSH (o frase de la llave) que escribió
// el usuario. Vive solo en memoria.
func (t *Target) SetSSHPassword(pw string) { t.sshPassword, t.hasSSHPassword = pw, true }

// HasSSHPassword indica si ya se fijó una contraseña SSH a mano.
func (t *Target) HasSSHPassword() bool { return t.hasSSHPassword }

// SSHPasswordSource describe de dónde sale la contraseña SSH ("" si de
// ninguna: llave, agente o se pide).
func (t *Target) SSHPasswordSource() string {
	if t.Saved != nil && t.Saved.SSH != nil {
		return t.Saved.SSH.PasswordSource()
	}
	return ""
}

// openTunnel abre el túnel hacia la base de t. Si el servidor pide una
// contraseña que no hay, o no se conoce su llave, y Options sabe preguntar,
// pregunta y reintenta.
func openTunnel(ctx context.Context, t *Target, o Options) (*tunnel.Tunnel, error) {
	cfg := *t.SSH
	if o.Timeout > 0 {
		cfg.Timeout = o.Timeout
	}
	if o.Keepalive != 0 {
		cfg.Keepalive = o.Keepalive
	}
	switch {
	case t.hasSSHPassword:
		cfg.Secret, cfg.HasSecret = t.sshPassword, true
	case t.Saved != nil && t.Saved.SSH != nil:
		pw, ok, err := t.Saved.SSH.ResolvePassword(ctx, t.Saved.Name, o.Stdin)
		if err != nil {
			return nil, &Error{Target: t, Err: err}
		}
		cfg.Secret, cfg.HasSecret = pw, ok
	}
	network, addr := t.remote()
	for attempt := 0; ; attempt++ {
		tun, err := tunnel.Open(ctx, cfg, network, addr)
		if err == nil {
			return tun, nil
		}
		serr := &Error{Target: t, Err: err, typedSSH: t.hasSSHPassword}
		if attempt >= 3 {
			return nil, serr
		}
		if hk, ok := tunnel.HostKey(err); ok && !hk.Changed && o.TrustHost != nil {
			trust, terr := o.TrustHost(ctx, t, hk)
			if terr != nil {
				return nil, &Error{Target: t, Err: terr}
			}
			if !trust {
				return nil, serr
			}
			if terr := hk.Trust(); terr != nil {
				return nil, &Error{Target: t, Err: driver.Errorf(driver.ErrConfig, "no se pudo guardar el servidor en %s: %w", hk.File, terr)}
			}
			continue
		}
		if NeedsSSHPassword(serr) && o.SSHPrompt != nil {
			pw, perr := o.SSHPrompt(ctx, t)
			if perr != nil {
				return nil, &Error{Target: t, Err: perr}
			}
			t.SetSSHPassword(pw)
			cfg.Secret, cfg.HasSecret = pw, true
			continue
		}
		return nil, serr
	}
}

// remote es a dónde debe llevar el túnel, visto desde el servidor SSH: el
// host y puerto de la base, o su socket unix.
func (t *Target) remote() (string, string) {
	if s := t.Config.Param("socket"); s != "" {
		return "unix", s
	}
	port := t.Config.Port
	if port == 0 {
		port = t.Info().DefaultPort
	}
	return tunnel.Remote(t.Config.Host, port)
}

// throughTunnel cambia la configuración para que el adaptador conecte al
// puerto local del túnel.
func throughTunnel(cfg *driver.ConnConfig, tun *tunnel.Tunnel) {
	cfg.Host = "127.0.0.1"
	cfg.Port = tun.LocalAddr().Port
	if cfg.Param("socket") != "" {
		delete(cfg.Params, "socket")
	}
}

// tunneledConn es una conexión que pasa por un túnel SSH: lo cierra al
// cerrarse. Si se corta la conexión con el servidor SSH, el túnel vuelve a
// conectar al usarse y el pool de la base abre conexiones nuevas: la sesión
// se recupera sola.
type tunneledConn struct {
	driver.Conn
	tun *tunnel.Tunnel
}

// Unwrap da la conexión del adaptador: sus capacidades se buscan ahí.
func (c *tunneledConn) Unwrap() driver.Conn { return c.Conn }

func (c *tunneledConn) Ping(ctx context.Context) error {
	if !c.tun.Alive() {
		return &tunnel.Error{Server: c.tun.Server(), Err: driver.Wrap(driver.ErrClosed, errors.New("el túnel se cerró"))}
	}
	err := c.Conn.Ping(ctx)
	if err != nil {
		// Si el problema es el servidor SSH (no vuelve, cambió su llave…),
		// se dice eso y no un error genérico de la base.
		if terr := c.tun.Check(); terr != nil {
			return terr
		}
	}
	return err
}

func (c *tunneledConn) Close() error {
	err := c.Conn.Close()
	return errors.Join(err, c.tun.Close())
}

// TunnelOf devuelve el túnel por el que pasa la conexión, si hay.
func TunnelOf(c driver.Conn) (*tunnel.Tunnel, bool) {
	if tc, ok := c.(*tunneledConn); ok {
		return tc.tun, true
	}
	return nil, false
}

// tunnelError devuelve el error del túnel dentro de err, si lo hay.
func tunnelError(err error) (*tunnel.Error, bool) { return errors.AsType[*tunnel.Error](err) }

// NeedsSSHPassword indica que el servidor SSH pide una contraseña (o la
// frase de la llave) y conviene pedirla al usuario: no se dio ninguna, o
// la que escribió no sirvió. Si salió de una variable o un comando, no se
// pide: hay que corregir el origen.
func NeedsSSHPassword(err error) bool {
	te, ok := tunnelError(err)
	if !ok {
		return false
	}
	se, _ := errors.AsType[*Error](err)
	return te.NeedsSecret || (te.WrongSecret && se != nil && se.typedSSH)
}

// WrongSSHPassword indica que el servidor SSH rechazó la contraseña (o la
// frase) que escribió el usuario.
func WrongSSHPassword(err error) bool {
	te, ok := tunnelError(err)
	se, _ := errors.AsType[*Error](err)
	return ok && te.WrongSecret && se != nil && se.typedSSH
}

// HostKey devuelve el servidor SSH cuya llave no se pudo verificar, si ese
// fue el error.
func HostKey(err error) (*tunnel.HostKeyError, bool) { return tunnel.HostKey(err) }

// IsTunnelError indica que el error vino del túnel SSH, no de la base.
func IsTunnelError(err error) bool {
	_, ok := tunnelError(err)
	return ok
}

// tunnelHint sugiere qué revisar cuando falla el túnel.
func tunnelHint(err error) string {
	te, _ := tunnelError(err)
	if hk, ok := tunnel.HostKey(err); ok {
		if hk.Changed {
			return "no se conecta hasta que se aclare por qué cambió la llave"
		}
		return "confirma la huella con quien administra el servidor antes de confiar en él"
	}
	switch {
	case te.Remote:
		return "revisa el servidor y el puerto de la base: se buscan desde el servidor SSH (127.0.0.1 si la base está en el mismo servidor)"
	case errors.Is(err, driver.ErrAuth):
		return "revisa el usuario SSH, la llave o la contraseña SSH"
	case errors.Is(err, driver.ErrTimeout), errors.Is(err, driver.ErrUnreachable):
		return "revisa el servidor y el puerto SSH, y que llegues a él desde esta red"
	case errors.Is(err, driver.ErrConfig):
		return "revisa los datos del túnel SSH"
	}
	return ""
}
