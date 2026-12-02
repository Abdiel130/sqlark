// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

// Package dsn convierte lo que escribe el usuario (una URL o la ruta de un
// archivo) en una driver.ConnConfig. Solo consulta el registro de motores;
// no conoce ningún motor concreto.
//
// Formas aceptadas:
//
//	mysql://usuario@host:3306/base?tls=true
//	mariadb://usuario:clave@host/base     (la clave en la URL queda en el historial: se avisa)
//	sqlite:/ruta/absoluta.db  sqlite:relativa.db  sqlite:///ruta.db  sqlite::memory:
//	./datos.sqlite                        (archivo con extensión conocida)
package dsn

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/Abdiel130/sqlark/internal/driver"
)

// ErrUnrecognized: el texto no es URL ni archivo reconocible.
var ErrUnrecognized = errors.New("no se reconoce la conexión")

var schemeRE = regexp.MustCompile(`^([a-zA-Z][a-zA-Z0-9+.-]*):`)

// Parse acepta una URL o la ruta de un archivo.
func Parse(arg string) (driver.ConnConfig, error) {
	arg = strings.TrimSpace(arg)
	if m := schemeRE.FindStringSubmatch(arg); m != nil {
		if _, err := driver.ByScheme(m[1]); err == nil {
			return ParseURL(arg)
		}
		if strings.Contains(arg, "://") {
			return driver.ConnConfig{}, fmt.Errorf("%w: esquema %q (ver `sqlark drivers`)", driver.ErrUnknownDriver, m[1])
		}
	}
	if d, err := driver.ByPath(arg); err == nil {
		return driver.ConnConfig{Driver: d.Info().Name, Path: arg}, nil
	}
	return driver.ConnConfig{}, fmt.Errorf("%w: %q; usa una URL (mysql://…), un archivo (.db, .sqlite) o el nombre de una conexión guardada", ErrUnrecognized, arg)
}

// ParseURL interpreta una URL cuyo esquema corresponde a un motor registrado.
func ParseURL(raw string) (driver.ConnConfig, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return driver.ConnConfig{}, fmt.Errorf("URL inválida: %w", err)
	}
	d, err := driver.ByScheme(u.Scheme)
	if err != nil {
		return driver.ConnConfig{}, err
	}
	info := d.Info()
	cfg := driver.ConnConfig{Driver: info.Name}

	if q := u.Query(); len(q) > 0 {
		cfg.Params = make(map[string]string, len(q))
		for k, v := range q {
			cfg.Params[k] = v[len(v)-1]
		}
	}

	if isFileBased(info) {
		cfg.Path = filePath(u)
		if cfg.Path == "" {
			return driver.ConnConfig{}, fmt.Errorf("falta la ruta del archivo en %q", raw)
		}
		return cfg, nil
	}

	cfg.Host = u.Hostname()
	if p := u.Port(); p != "" {
		port, err := strconv.Atoi(p)
		if err != nil || port < 1 || port > 65535 {
			return driver.ConnConfig{}, fmt.Errorf("puerto inválido %q", p)
		}
		cfg.Port = port
	} else {
		cfg.Port = info.DefaultPort
	}
	if u.User != nil {
		cfg.User = u.User.Username()
		cfg.Password, _ = u.User.Password()
	}
	cfg.Database = strings.TrimPrefix(u.Path, "/")
	return cfg, nil
}

// HasPassword indica si la URL trae contraseña (para advertir al usuario).
func HasPassword(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.User == nil {
		return false
	}
	_, ok := u.User.Password()
	return ok
}

// Redact oculta la contraseña de una URL para mostrarla o registrarla.
func Redact(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.User == nil {
		return raw
	}
	return u.Redacted()
}

// isFileBased: los motores embebidos se reconocen por declarar extensiones
// de archivo y no tener puerto.
func isFileBased(info driver.Info) bool {
	return len(info.FileExtensions) > 0 && info.DefaultPort == 0
}

func filePath(u *url.URL) string {
	if u.Opaque != "" { // sqlite:relativa.db  o  sqlite::memory:
		p, err := url.PathUnescape(u.Opaque)
		if err != nil {
			return u.Opaque
		}
		return p
	}
	if u.Host != "" { // sqlite://./x.db  o  sqlite://datos.db
		return u.Host + u.Path
	}
	return u.Path // sqlite:/abs.db  o  sqlite:///abs.db
}
