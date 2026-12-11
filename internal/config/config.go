// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

// Package config resuelve las rutas de configuración (XDG), lee y guarda las
// conexiones de connections.toml (con sus grupos y carpetas de proyectos) y
// detecta conexiones en los .env de los proyectos.
//
// Las contraseñas nunca se guardan en texto plano: cada conexión indica de
// dónde obtenerla (password_env, password_cmd o una variable de su .env) o se
// pide al conectar.
package config

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Abdiel130/sqlark/internal/config/envfile"
	"github.com/Abdiel130/sqlark/internal/driver"
	"github.com/Abdiel130/sqlark/internal/dsn"
)

// AppName es el nombre de la carpeta de configuración.
const AppName = "sqlark"

// passwordCmdTimeout limita lo que puede tardar un password_cmd.
const passwordCmdTimeout = 30 * time.Second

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

// StateDir devuelve la carpeta de estado (historial de uso):
// $XDG_STATE_HOME/sqlark o ~/.local/state/sqlark.
func StateDir() (string, error) {
	if x := os.Getenv("XDG_STATE_HOME"); x != "" {
		return filepath.Join(x, AppName), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "state", AppName), nil
}

// ConnectionsPath devuelve la ruta de connections.toml.
func ConnectionsPath() (string, error) {
	d, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "connections.toml"), nil
}

// VaultPath devuelve la ruta de la bóveda local cifrada (vault.enc).
func VaultPath() (string, error) {
	d, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "vault.enc"), nil
}

// AgentSockPath devuelve la ruta del socket Unix del agente de la bóveda.
// Prefiere $XDG_RUNTIME_DIR/sqlark/agent.sock si existe y es un directorio;
// si no, usa la carpeta de estado.
func AgentSockPath() (string, error) {
	if rt := os.Getenv("XDG_RUNTIME_DIR"); rt != "" {
		if st, err := os.Stat(rt); err == nil && st.IsDir() {
			return filepath.Join(rt, AppName, "agent.sock"), nil
		}
	}
	sd, err := StateDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(sd, "agent.sock"), nil
}

// Connection es una conexión guardada.
type Connection struct {
	Name string `toml:"name"`
	// URL es la forma corta; si se usa, los campos sueltos la complementan.
	URL      string            `toml:"url,omitempty"`
	Driver   string            `toml:"driver,omitempty"`
	Host     string            `toml:"host,omitempty"`
	Port     int               `toml:"port,omitzero"`
	User     string            `toml:"user,omitempty"`
	Database string            `toml:"database,omitempty"`
	Path     string            `toml:"path,omitempty"`
	Params   map[string]string `toml:"params,omitempty"`
	ReadOnly bool              `toml:"read_only,omitempty"`
	// Production marca una base de producción: se puede editar, pero antes
	// de guardar se revisan y confirman los cambios. Solo lectura manda
	// sobre ella. Sin indicarlo (nil), una conexión por túnel SSH es de
	// producción: a esos servidores normalmente solo se llega así.
	Production *bool `toml:"production,omitempty"`
	// PasswordEnv es el nombre de la variable de entorno con la contraseña.
	PasswordEnv string `toml:"password_env,omitempty"`
	// PasswordCmd es un comando cuya salida es la contraseña (p. ej. `pass show db/prod`).
	PasswordCmd string `toml:"password_cmd,omitempty"`

	// SSH es el túnel por el que se llega a la base (nil: conexión directa).
	SSH *SSHTunnel `toml:"ssh,omitempty"`

	// Group es el grupo manual donde el usuario la puso ("" = sin grupo).
	Group string `toml:"group,omitempty"`
	// Folder y Project indican la carpeta de proyectos y la subcarpeta donde
	// se detectó (vacíos si se agregó a mano). Se conservan aunque se mueva
	// a un grupo.
	Folder  string `toml:"folder,omitempty"`
	Project string `toml:"project,omitempty"`
	// EnvFile es el .env de donde salen sus datos; Env dice qué variable da
	// cada dato. Se leen al conectar, así la conexión sigue al .env.
	EnvFile string  `toml:"env_file,omitempty"`
	Env     EnvVars `toml:"env,omitempty"`
}

// IsProduction dice si la conexión trabaja en modo producción (editable con
// confirmación). Una conexión de solo lectura nunca lo está; una por túnel
// SSH lo está salvo que diga production = false.
func (c Connection) IsProduction() bool {
	switch {
	case c.ReadOnly:
		return false
	case c.Production != nil:
		return *c.Production
	}
	return c.SSH != nil
}

// SSHTunnel es el servidor SSH por el que pasa la conexión. Como las
// conexiones, nunca guarda la contraseña: solo de dónde leerla.
type SSHTunnel struct {
	// Host es el servidor SSH: nombre, IP o alias del archivo SSH del usuario.
	Host string `toml:"host"`
	Port int    `toml:"port,omitzero"`
	// User SSH; vacío usa el del archivo SSH o el del sistema.
	User string `toml:"user,omitempty"`
	// Key es la llave privada; vacío usa el agente y las llaves de siempre.
	Key string `toml:"key,omitempty"`
	// PasswordEnv y PasswordCmd dan la contraseña SSH o la frase de la llave.
	PasswordEnv string `toml:"password_env,omitempty"`
	PasswordCmd string `toml:"password_cmd,omitempty"`
	// KnownHosts es el archivo de servidores conocidos; vacío usa
	// ~/.ssh/known_hosts.
	KnownHosts string `toml:"known_hosts,omitempty"`
}

// String describe el servidor SSH: usuario@host:puerto.
func (s SSHTunnel) String() string {
	out := s.Host
	if s.Port != 0 {
		out += ":" + strconv.Itoa(s.Port)
	}
	if s.User != "" {
		out = s.User + "@" + out
	}
	return out
}

// PasswordSource describe de dónde sale la contraseña SSH ("" si de
// ninguna parte: llave, agente o se pide).
func (s SSHTunnel) PasswordSource() string {
	switch {
	case s.PasswordEnv != "":
		return "variable " + s.PasswordEnv
	case s.PasswordCmd != "":
		return "comando " + s.PasswordCmd
	}
	return ""
}

// ResolvePassword obtiene la contraseña SSH (o la frase de la llave) de su
// variable o comando. ok es false si no se indicó ninguno.
func (s SSHTunnel) ResolvePassword(ctx context.Context, conn string, stdin io.Reader) (pw string, ok bool, err error) {
	switch {
	case s.PasswordEnv != "":
		v, found := os.LookupEnv(s.PasswordEnv)
		if !found {
			return "", false, driver.Errorf(driver.ErrConfig, "conexión %q: la variable %s (contraseña SSH) no está definida", conn, s.PasswordEnv)
		}
		return v, true, nil
	case s.PasswordCmd != "":
		v, err := runPasswordCmd(ctx, s.PasswordCmd, stdin)
		if err != nil {
			return "", false, driver.Errorf(driver.ErrConfig, "conexión %q: password_cmd del túnel SSH falló: %w", conn, err)
		}
		return v, true, nil
	}
	return "", false, nil
}

// EnvVars dice qué variable del .env da cada dato de la conexión.
type EnvVars struct {
	Driver   string `toml:"driver,omitempty"`
	URL      string `toml:"url,omitempty"`
	Host     string `toml:"host,omitempty"`
	Port     string `toml:"port,omitempty"`
	User     string `toml:"user,omitempty"`
	Password string `toml:"password,omitempty"`
	Database string `toml:"database,omitempty"`
	Socket   string `toml:"socket,omitempty"`
}

// Keys devuelve las variables usadas, en orden.
func (e EnvVars) Keys() []string {
	var out []string
	for _, k := range []string{e.Driver, e.URL, e.Host, e.Port, e.Database, e.User, e.Password, e.Socket} {
		if k != "" {
			out = append(out, k)
		}
	}
	return out
}

// FromEnv indica si la conexión sale de un .env.
func (c Connection) FromEnv() bool { return c.EnvFile != "" }

// EnvKey identifica una conexión detectada: su .env y la variable principal.
// Sirve para no agregar dos veces la misma al revisar una carpeta.
func (c Connection) EnvKey() string {
	if !c.FromEnv() {
		return ""
	}
	main := c.Env.URL
	if main == "" {
		main = c.Env.Database
	}
	if main == "" {
		main = c.Env.Host
	}
	return ExpandHome(c.EnvFile) + "|" + main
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
// contraseña (ver ResolvePassword). Si sale de un .env, lo lee en este
// momento: así siempre refleja el archivo actual.
func (c Connection) Config() (driver.ConnConfig, error) {
	cfg, err := c.config()
	if err != nil {
		return cfg, fmt.Errorf("conexión %q: %w", c.Name, err)
	}
	cfg.Password = ""
	return cfg, nil
}

func (c Connection) config() (driver.ConnConfig, error) {
	var cfg driver.ConnConfig
	var envDriver string
	if c.FromEnv() {
		env, err := c.readEnv()
		if err != nil {
			return cfg, err
		}
		if cfg, envDriver, err = fromEnv(env, c.Env, filepath.Dir(ExpandHome(c.EnvFile))); err != nil {
			return cfg, err
		}
	}
	if c.URL != "" {
		u, err := dsn.Parse(c.URL)
		if err != nil {
			return cfg, err
		}
		cfg = merge(cfg, u)
	}

	// En una conexión de .env manda el motor del .env; driver es el respaldo.
	name := envDriver
	if name == "" {
		name = c.Driver
	}
	if name != "" {
		d, err := driver.Lookup(name)
		if err != nil {
			return cfg, err
		}
		cfg.Driver = d.Info().Name
	}
	if cfg.Driver == "" && c.Path != "" {
		d, err := driver.ByPath(c.Path)
		if err != nil {
			return cfg, err
		}
		cfg.Driver = d.Info().Name
	}
	if cfg.Driver == "" {
		return cfg, driver.Errorf(driver.ErrConfig, "indica url, driver o path")
	}
	override(&cfg.Host, c.Host)
	override(&cfg.User, c.User)
	override(&cfg.Database, c.Database)
	override(&cfg.Path, c.Path)
	cfg.Path = ExpandHome(cfg.Path)
	if c.Port != 0 {
		cfg.Port = c.Port
	}
	if cfg.Port == 0 && cfg.Path == "" {
		if d, err := driver.Lookup(cfg.Driver); err == nil {
			cfg.Port = d.Info().DefaultPort
		}
	}
	if len(c.Params) > 0 {
		if cfg.Params == nil {
			cfg.Params = map[string]string{}
		}
		maps.Copy(cfg.Params, c.Params)
	}
	cfg.ReadOnly = cfg.ReadOnly || c.ReadOnly
	return cfg, nil
}

// merge completa base con los campos no vacíos de over.
func merge(base, over driver.ConnConfig) driver.ConnConfig {
	override(&base.Driver, over.Driver)
	override(&base.Host, over.Host)
	override(&base.User, over.User)
	override(&base.Password, over.Password)
	override(&base.Database, over.Database)
	override(&base.Path, over.Path)
	if over.Port != 0 {
		base.Port = over.Port
	}
	if len(over.Params) > 0 {
		if base.Params == nil {
			base.Params = map[string]string{}
		}
		maps.Copy(base.Params, over.Params)
	}
	base.ReadOnly = base.ReadOnly || over.ReadOnly
	return base
}

func (c Connection) readEnv() (*envfile.Env, error) {
	env, err := envfile.ReadFile(ExpandHome(c.EnvFile))
	if err != nil {
		return nil, driver.Errorf(driver.ErrConfig, "no se pudo leer %s: %w", c.EnvFile, unwrapPath(err))
	}
	return env, nil
}

// unwrapPath quita la ruta repetida de los errores de os.
func unwrapPath(err error) error {
	var pe *os.PathError
	if errors.As(err, &pe) {
		return pe.Err
	}
	return err
}

// fromEnv arma la configuración con las variables de un .env. dir es la
// carpeta del .env: las rutas relativas de SQLite se toman desde ahí.
func fromEnv(env *envfile.Env, v EnvVars, dir string) (driver.ConnConfig, string, error) {
	var cfg driver.ConnConfig
	if v.URL != "" {
		if raw := env.Lookup(v.URL); raw != "" {
			u, err := dsn.Parse(raw)
			if err != nil {
				return cfg, "", fmt.Errorf("variable %s: %w", v.URL, err)
			}
			cfg = u
		}
	}
	drv := ""
	if v.Driver != "" {
		drv = EnvDriverName(env.Lookup(v.Driver))
	}
	override(&cfg.Host, env.Lookup(v.Host))
	override(&cfg.User, env.Lookup(v.User))
	if s := env.Lookup(v.Socket); s != "" {
		cfg.Host = s
	}
	if p := env.Lookup(v.Port); p != "" {
		port, err := strconv.Atoi(p)
		if err != nil || port < 1 || port > 65535 {
			return cfg, "", driver.Errorf(driver.ErrConfig, "variable %s: puerto inválido %q", v.Port, p)
		}
		cfg.Port = port
	}
	db := env.Lookup(v.Database)
	if isFileDriver(firstNonEmpty(drv, cfg.Driver)) {
		switch {
		case db != "":
			cfg.Path = resolvePath(db, dir)
		case cfg.Path != "":
			cfg.Path = resolvePath(cfg.Path, dir)
		default:
			cfg.Path = filepath.Join(dir, DefaultSQLitePath)
		}
	} else {
		override(&cfg.Database, db)
	}
	return cfg, drv, nil
}

func resolvePath(p, dir string) string {
	p = ExpandHome(p)
	if p == ":memory:" || filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(dir, p)
}

// isFileDriver indica si el motor abre archivos (SQLite) en lugar de servidores.
func isFileDriver(name string) bool {
	if name == "" {
		return false
	}
	d, err := driver.Lookup(name)
	if err != nil {
		return false
	}
	return d.Info().FileBased()
}

func firstNonEmpty(s ...string) string {
	for _, x := range s {
		if x != "" {
			return x
		}
	}
	return ""
}

// ExpandHome cambia un "~/" inicial por la carpeta del usuario.
func ExpandHome(p string) string {
	if p != "~" && !strings.HasPrefix(p, "~/") {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return p
	}
	return filepath.Join(home, strings.TrimPrefix(p, "~"))
}

// AbbrevHome cambia la carpeta del usuario al inicio de p por "~", para
// guardar y mostrar rutas cortas y portables.
func AbbrevHome(p string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return p
	}
	if p == home {
		return "~"
	}
	if rest, ok := strings.CutPrefix(p, home+string(filepath.Separator)); ok {
		return "~/" + rest
	}
	return p
}

func override(dst *string, v string) {
	if v != "" {
		*dst = v
	}
}

// PasswordSource describe de dónde sale la contraseña, para mostrarlo sin
// mostrarla: «variable DB_PASSWORD del .env», «comando pass show …».
func (c Connection) PasswordSource() string {
	switch {
	case c.PasswordEnv != "":
		return "variable " + c.PasswordEnv
	case c.PasswordCmd != "":
		return "comando " + c.PasswordCmd
	case c.FromEnv() && c.Env.Password != "":
		return "variable " + c.Env.Password + " del .env"
	case c.FromEnv() && c.Env.URL != "":
		return "variable " + c.Env.URL + " del .env"
	}
	return ""
}

// ResolvePassword obtiene la contraseña desde la variable de entorno, el
// comando o el .env configurados. Devuelve "" si la conexión no define
// ninguno. stdin es la entrada del comando (para los que piden un PIN); nil
// lo deja sin entrada, como conviene dentro de la interfaz interactiva.
func (c Connection) ResolvePassword(ctx context.Context, stdin io.Reader) (string, error) {
	switch {
	case c.PasswordEnv != "":
		v, ok := os.LookupEnv(c.PasswordEnv)
		if !ok {
			return "", driver.Errorf(driver.ErrConfig, "conexión %q: la variable %s no está definida", c.Name, c.PasswordEnv)
		}
		return v, nil
	case c.PasswordCmd != "":
		v, err := runPasswordCmd(ctx, c.PasswordCmd, stdin)
		if err != nil {
			return "", driver.Errorf(driver.ErrConfig, "conexión %q: password_cmd falló: %w", c.Name, err)
		}
		return v, nil
	case c.FromEnv():
		env, err := c.readEnv()
		if err != nil {
			return "", fmt.Errorf("conexión %q: %w", c.Name, err)
		}
		if c.Env.Password != "" {
			if v, ok := env.Get(c.Env.Password); ok {
				return v, nil
			}
		}
		if c.Env.URL != "" {
			if u, err := dsn.Parse(env.Lookup(c.Env.URL)); err == nil {
				return u.Password, nil
			}
		}
	}
	return "", nil
}

// runPasswordCmd corre un comando de contraseña y devuelve su salida sin el
// salto de línea final.
func runPasswordCmd(ctx context.Context, command string, stdin io.Reader) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, passwordCmdTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-c", command)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	cmd.Stdin = stdin
	out, err := cmd.Output()
	if err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return "", fmt.Errorf("%w %s", err, msg)
		}
		return "", err
	}
	return strings.TrimRight(string(out), "\r\n"), nil
}

// validateSSH revisa el túnel: servidor presente, puerto válido y una base
// de servidor (un archivo no va por túnel).
func (c Connection) validateSSH() error {
	if c.SSH == nil {
		return nil
	}
	if strings.TrimSpace(c.SSH.Host) == "" {
		return fmt.Errorf("la conexión %q tiene túnel SSH sin host", c.Name)
	}
	if c.SSH.Port < 0 || c.SSH.Port > 65535 {
		return fmt.Errorf("la conexión %q tiene un puerto SSH fuera de rango: %d", c.Name, c.SSH.Port)
	}
	if c.SSH.PasswordEnv != "" && c.SSH.PasswordCmd != "" {
		return fmt.Errorf("la conexión %q: el túnel SSH usa password_env o password_cmd, no los dos", c.Name)
	}
	fileURL := false
	if c.URL != "" {
		if u, err := dsn.Parse(c.URL); err == nil && u.Path != "" {
			fileURL = true
		}
	}
	if c.Path != "" || fileURL || isFileDriver(c.Driver) {
		return fmt.Errorf("la conexión %q es a un archivo: el túnel SSH solo sirve para servidores", c.Name)
	}
	return nil
}
