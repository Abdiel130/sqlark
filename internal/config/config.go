// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

// Package config resuelve las rutas de configuración (XDG) y carga las
// conexiones guardadas en connections.toml.
//
// Las contraseñas nunca se guardan en texto plano: cada conexión indica de
// dónde obtenerla (password_env o password_cmd) o se pide al conectar.
package config

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/Abdiel130/sqlark/internal/driver"
	"github.com/Abdiel130/sqlark/internal/dsn"
)

// AppName es el nombre de la carpeta de configuración.
const AppName = "sqlark"

// Dir devuelve la carpeta de configuración: $XDG_CONFIG_HOME/sqlark o
// ~/.config/sqlark.
func Dir() (string, error) {
	if x := os.Getenv("XDG_CONFIG_HOME"); x != "" {
		return filepath.Join(x, AppName), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", AppName), nil
}

// ConnectionsPath devuelve la ruta de connections.toml.
func ConnectionsPath() (string, error) {
	d, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "connections.toml"), nil
}

// Connection es una conexión guardada.
type Connection struct {
	Name string `toml:"name"`
	// URL es la forma corta; si se usa, los campos sueltos la complementan.
	URL      string            `toml:"url"`
	Driver   string            `toml:"driver"`
	Host     string            `toml:"host"`
	Port     int               `toml:"port"`
	User     string            `toml:"user"`
	Database string            `toml:"database"`
	Path     string            `toml:"path"`
	Params   map[string]string `toml:"params"`
	ReadOnly bool              `toml:"read_only"`
	// PasswordEnv es el nombre de la variable de entorno con la contraseña.
	PasswordEnv string `toml:"password_env"`
	// PasswordCmd es un comando cuya salida es la contraseña (p. ej. `pass show db/prod`).
	PasswordCmd string `toml:"password_cmd"`
}

type file struct {
	Connections []Connection `toml:"connection"`
}

// LoadConnections lee connections.toml. Si no existe devuelve lista vacía.
func LoadConnections() ([]Connection, error) {
	p, err := ConnectionsPath()
	if err != nil {
		return nil, err
	}
	return LoadConnectionsFrom(p)
}

// LoadConnectionsFrom lee un archivo de conexiones concreto.
func LoadConnectionsFrom(path string) ([]Connection, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var f file
	md, err := toml.Decode(string(data), &f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if undecoded := md.Undecoded(); len(undecoded) > 0 {
		k := undecoded[0]
		if k[len(k)-1] == "password" {
			return nil, fmt.Errorf("%s: no se permiten contraseñas en texto plano (%s); usa password_env o password_cmd", path, k)
		}
		return nil, fmt.Errorf("%s: clave desconocida %q", path, k.String())
	}
	seen := map[string]bool{}
	for i, c := range f.Connections {
		if c.Name == "" {
			return nil, fmt.Errorf("%s: la conexión #%d no tiene name", path, i+1)
		}
		if seen[c.Name] {
			return nil, fmt.Errorf("%s: conexión duplicada %q", path, c.Name)
		}
		seen[c.Name] = true
		if c.URL != "" && dsn.HasPassword(c.URL) {
			return nil, fmt.Errorf("%s: la conexión %q trae contraseña en la URL; usa password_env o password_cmd", path, c.Name)
		}
	}
	return f.Connections, nil
}

// Find busca una conexión por nombre.
func Find(conns []Connection, name string) (Connection, bool) {
	for _, c := range conns {
		if c.Name == name {
			return c, true
		}
	}
	return Connection{}, false
}

// Config convierte la conexión guardada en una driver.ConnConfig, sin la
// contraseña (ver ResolvePassword).
func (c Connection) Config() (driver.ConnConfig, error) {
	var cfg driver.ConnConfig
	if c.URL != "" {
		var err error
		if cfg, err = dsn.Parse(c.URL); err != nil {
			return cfg, fmt.Errorf("conexión %q: %w", c.Name, err)
		}
	}
	if c.Driver != "" {
		d, err := driver.Lookup(c.Driver)
		if err != nil {
			return cfg, fmt.Errorf("conexión %q: %w", c.Name, err)
		}
		cfg.Driver = d.Info().Name
		if cfg.Port == 0 && c.Port == 0 {
			cfg.Port = d.Info().DefaultPort
		}
	}
	if cfg.Driver == "" && c.Path != "" {
		d, err := driver.ByPath(c.Path)
		if err != nil {
			return cfg, fmt.Errorf("conexión %q: %w", c.Name, err)
		}
		cfg.Driver = d.Info().Name
	}
	if cfg.Driver == "" {
		return cfg, fmt.Errorf("conexión %q: indica url, driver o path", c.Name)
	}
	override(&cfg.Host, c.Host)
	override(&cfg.User, c.User)
	override(&cfg.Database, c.Database)
	override(&cfg.Path, c.Path)
	cfg.Path = expandHome(cfg.Path)
	if c.Port != 0 {
		cfg.Port = c.Port
	}
	if len(c.Params) > 0 {
		if cfg.Params == nil {
			cfg.Params = map[string]string{}
		}
		for k, v := range c.Params {
			cfg.Params[k] = v
		}
	}
	cfg.ReadOnly = cfg.ReadOnly || c.ReadOnly
	return cfg, nil
}

// expandHome cambia un "~/" inicial por la carpeta del usuario.
func expandHome(p string) string {
	if p != "~" && !strings.HasPrefix(p, "~/") {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return p
	}
	return filepath.Join(home, strings.TrimPrefix(p, "~"))
}

func override(dst *string, v string) {
	if v != "" {
		*dst = v
	}
}

// ResolvePassword obtiene la contraseña desde la variable de entorno o el
// comando configurados. Devuelve "" si la conexión no define ninguno.
func (c Connection) ResolvePassword(ctx context.Context) (string, error) {
	if c.PasswordEnv != "" {
		v, ok := os.LookupEnv(c.PasswordEnv)
		if !ok {
			return "", fmt.Errorf("conexión %q: la variable %s no está definida", c.Name, c.PasswordEnv)
		}
		return v, nil
	}
	if c.PasswordCmd != "" {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "sh", "-c", c.PasswordCmd)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		cmd.Stdin = os.Stdin // permite comandos que piden PIN (gpg, pass)
		out, err := cmd.Output()
		if err != nil {
			return "", fmt.Errorf("conexión %q: password_cmd falló: %w %s", c.Name, err, strings.TrimSpace(stderr.String()))
		}
		return strings.TrimRight(string(out), "\r\n"), nil
	}
	return "", nil
}
