// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

// Package session es el motor de sesiones: convierte lo que el usuario pide
// abrir (una conexión guardada, una URL o un archivo) en una conexión viva,
// resuelve la contraseña sin guardarla, explica los errores y mantiene las
// conexiones abiertas para reutilizarlas.
//
// La CLI y la TUI conectan solo a través de este paquete: así las dos se
// comportan igual y ninguna conoce un motor concreto.
package session

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"

	"github.com/Abdiel130/sqlark/internal/config"
	"github.com/Abdiel130/sqlark/internal/driver"
	"github.com/Abdiel130/sqlark/internal/dsn"
	"github.com/Abdiel130/sqlark/internal/tunnel"
)

// Target es una conexión resuelta, lista para abrirse. Nunca expone la
// contraseña: la obtiene al abrir.
type Target struct {
	// Key identifica la sesión: el nombre guardado, o la URL/ruta sin contraseña.
	Key string
	// Label es cómo mostrarla, sin contraseña.
	Label string
	// Saved es la conexión guardada de la que sale (nil si vino de URL o archivo).
	Saved *config.Connection
	// Config es la configuración sin contraseña.
	Config driver.ConnConfig
	Driver driver.Driver
	// SSH es el túnel por el que se llega a la base (nil: directo). No
	// lleva la contraseña SSH: se resuelve al abrir.
	SSH *tunnel.Config
	// Warnings son avisos para el usuario (p. ej., contraseña en la URL).
	Warnings []string

	password    string
	hasPassword bool

	sshPassword    string
	hasSSHPassword bool
}

// FromSaved resuelve una conexión guardada. Si sale de un .env, lo lee ahora.
func FromSaved(c config.Connection) (*Target, error) {
	cfg, err := c.Config()
	if err != nil {
		return nil, err
	}
	d, err := driver.Lookup(cfg.Driver)
	if err != nil {
		return nil, err
	}
	saved := c
	t := &Target{Key: c.Name, Label: c.Name, Saved: &saved, Config: cfg, Driver: d}
	if c.SSH != nil {
		if err := t.UseSSH(tunnelConfig(*c.SSH)); err != nil {
			return nil, fmt.Errorf("conexión %q: %w", c.Name, err)
		}
	}
	return t, nil
}

// FromArg interpreta lo que escribió el usuario: el nombre de una conexión
// guardada, una URL o la ruta de un archivo.
func FromArg(conns []config.Connection, arg string) (*Target, error) {
	if saved, ok := config.Find(conns, arg); ok {
		return FromSaved(saved)
	}
	cfg, err := dsn.Parse(arg)
	if err != nil {
		return nil, err
	}
	d, err := driver.Lookup(cfg.Driver)
	if err != nil {
		return nil, err
	}
	t := &Target{Key: dsn.Redact(arg), Label: arg, Config: cfg, Driver: d}
	if cfg.Password != "" {
		t.SetPassword(cfg.Password)
		t.Config.Password = ""
		t.Label = dsn.Redact(arg)
		t.Warnings = append(t.Warnings, "la contraseña en la URL queda en el historial del shell; mejor usa -p o una conexión guardada con password_env")
	}
	return t, nil
}

// Info describe el adaptador que abrirá la conexión.
func (t *Target) Info() driver.Info { return t.Driver.Info() }

// SetPassword fija la contraseña a usar (la que escribió el usuario). Vive
// solo en memoria.
func (t *Target) SetPassword(pw string) { t.password, t.hasPassword = pw, true }

// HasPassword indica si ya se fijó una contraseña a mano.
func (t *Target) HasPassword() bool { return t.hasPassword }

// PasswordSource describe de dónde saldrá la contraseña, sin mostrarla.
func (t *Target) PasswordSource() string {
	if t.Saved != nil {
		return t.Saved.PasswordSource()
	}
	return ""
}

// AsksPassword indica que la contraseña se pide al usuario: es un servidor
// (no un archivo), no se fijó una a mano y la conexión no dice de dónde
// leerla (variable, comando o .env).
func (t *Target) AsksPassword() bool {
	return !t.hasPassword && !t.Info().FileBased() && t.PasswordSource() == ""
}

// resolvePassword devuelve la contraseña fijada a mano o la del origen
// configurado (variable, comando o .env).
func (t *Target) resolvePassword(ctx context.Context, stdin io.Reader) (string, error) {
	if t.hasPassword {
		return t.password, nil
	}
	if t.Saved != nil {
		return t.Saved.ResolvePassword(ctx, stdin)
	}
	return "", nil
}

// Error es un error al abrir una conexión, con lo que se intentaba abrir.
type Error struct {
	Target *Target
	Err    error
	// emptyPassword: se intentó sin contraseña.
	emptyPassword bool
	// typedPassword: se intentó con una contraseña escrita por el usuario.
	typedPassword bool
	// typedSSH: el túnel se intentó con una contraseña SSH escrita por el
	// usuario.
	typedSSH bool
}

func (e *Error) Error() string { return fmt.Sprintf("%s: %v", e.Target.Label, e.Err) }

// Unwrap conserva la categoría (driver.ErrAuth…) y la causa.
func (e *Error) Unwrap() error { return e.Err }

// NeedsPassword indica que el servidor rechazó la conexión sin contraseña o
// con una escrita por el usuario: conviene pedirla (de nuevo). Si la
// contraseña salió de una variable, comando o .env, no se pide: hay que
// corregir el origen.
func NeedsPassword(err error) bool {
	var se *Error
	return errors.Is(err, driver.ErrAuth) && !IsTunnelError(err) && errors.As(err, &se) && (se.emptyPassword || se.typedPassword)
}

// WrongPassword indica que el servidor rechazó una contraseña escrita por el
// usuario.
func WrongPassword(err error) bool {
	var se *Error
	return errors.Is(err, driver.ErrAuth) && !IsTunnelError(err) && errors.As(err, &se) && se.typedPassword && !se.emptyPassword
}

// Hint sugiere qué revisar según la categoría del error, teniendo en cuenta
// si la conexión es a un archivo o a un servidor.
func (t *Target) Hint(err error) string {
	if IsTunnelError(err) {
		return tunnelHint(err)
	}
	if t.SSH != nil && errors.Is(err, driver.ErrTLS) {
		return "por el túnel SSH la conexión ya va cifrada y el certificado no coincide con el puerto local: usa tls=preferred o skip-verify"
	}
	if t.Config.Path != "" {
		switch {
		case errors.Is(err, driver.ErrUnreachable), errors.Is(err, driver.ErrConfig):
			return "revisa la ruta del archivo"
		case errors.Is(err, driver.ErrAuth):
			return "revisa los permisos del archivo"
		}
	}
	return Hint(err)
}

// hints son las sugerencias por categoría, en el orden en que se revisan.
var hints = []struct {
	kind error
	text string
}{
	{driver.ErrNotImplemented, "este motor todavía no conecta"},
	{driver.ErrCanceled, ""},
	{driver.ErrTimeout, "el servidor no respondió a tiempo; revisa el host, el puerto y la red"},
	{driver.ErrAuth, "revisa el usuario y la contraseña"},
	{driver.ErrNotFound, "revisa el nombre de la base de datos"},
	{driver.ErrTLS, "revisa el certificado o el parámetro tls (true, skip-verify, preferred)"},
	{driver.ErrConfig, "revisa los datos de la conexión"},
	{driver.ErrUnreachable, "revisa que el servidor esté encendido y que el host y el puerto sean correctos"},
}

// Hint sugiere qué revisar según la categoría del error ("" si no hay nada
// útil que decir).
func Hint(err error) string {
	if IsTunnelError(err) {
		return tunnelHint(err)
	}
	if dns, ok := errors.AsType[*net.DNSError](err); ok && dns.IsNotFound {
		return "no existe el servidor «" + dns.Name + "»; si es el nombre de un contenedor, usa 127.0.0.1 y su puerto publicado"
	}
	for _, h := range hints {
		if errors.Is(err, h.kind) {
			return h.text
		}
	}
	return ""
}
