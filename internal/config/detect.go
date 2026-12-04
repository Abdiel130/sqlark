// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/Abdiel130/sqlark/internal/config/envfile"
	"github.com/Abdiel130/sqlark/internal/driver"
	"github.com/Abdiel130/sqlark/internal/dsn"
)

// DefaultSQLitePath es la base SQLite que usan los proyectos cuando el .env
// indica SQLite sin ruta (relativa a la carpeta del proyecto).
const DefaultSQLitePath = "database/database.sqlite"

// EnvFileName es el archivo que se busca en cada proyecto.
const EnvFileName = ".env"

// envDriverAliases traduce los nombres de motor que usan los .env de los
// frameworks a los del registro de adaptadores.
var envDriverAliases = map[string]string{
	"pgsql":  "postgres",
	"sqlsrv": "mssql",
}

// EnvDriverName normaliza el motor escrito en un .env («pgsql» → «postgres»).
func EnvDriverName(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	if a, ok := envDriverAliases[v]; ok {
		return a
	}
	return v
}

// envSuffixes son los nombres de variable reconocidos y el dato que dan. Una
// conexión puede llevar un prefijo («REPORTS_DB_HOST»): las variables con el
// mismo prefijo forman una conexión.
var envSuffixes = []struct{ suffix, field string }{
	{"DATABASE_URL", "url"},
	{"DB_URL", "url"},
	{"DB_CONNECTION", "driver"},
	{"DB_DRIVER", "driver"},
	{"DB_HOST", "host"},
	{"DB_PORT", "port"},
	{"DB_DATABASE", "database"},
	{"DB_NAME", "database"},
	{"DB_USERNAME", "user"},
	{"DB_USER", "user"},
	{"DB_PASSWORD", "password"},
	{"DB_PASS", "password"},
	{"DB_SOCKET", "socket"},
}

// Detected es una conexión encontrada en un .env.
type Detected struct {
	// Name es el nombre sugerido: la base de datos o el archivo.
	Name string
	// Prefix es el prefijo de sus variables ("" para DB_HOST…).
	Prefix string
	Vars   EnvVars
	// Config es la configuración que resulta hoy, sin contraseña.
	Config      driver.ConnConfig
	HasPassword bool
}

// Connection convierte lo detectado en una conexión guardable.
func (d Detected) Connection(folder string, p Project) Connection {
	c := Connection{
		Name:    d.Name,
		Folder:  folder,
		Project: p.Name,
		EnvFile: AbbrevHome(p.EnvFile),
		Env:     d.Vars,
	}
	if d.Vars.URL == "" {
		// Respaldo por si el .env deja de decir el motor: manda el del .env.
		c.Driver = d.Config.Driver
	}
	return c
}

// DetectEnv busca conexiones en las variables de un .env. dir es la carpeta
// del proyecto (para las rutas relativas de SQLite).
func DetectEnv(env *envfile.Env, dir string) []Detected {
	groups := map[string]*EnvVars{}
	var order []string
	for _, key := range env.Keys {
		for _, s := range envSuffixes {
			prefix, ok := strings.CutSuffix(key, s.suffix)
			if !ok || (prefix != "" && !strings.HasSuffix(prefix, "_")) {
				continue
			}
			v, ok := groups[prefix]
			if !ok {
				v = &EnvVars{}
				groups[prefix] = v
				order = append(order, prefix)
			}
			setField(v, s.field, key)
			break
		}
	}
	// La conexión principal (sin prefijo) va primero.
	for i, p := range order {
		if p == "" && i > 0 {
			order = append([]string{""}, append(order[:i:i], order[i+1:]...)...)
			break
		}
	}

	var out []Detected
	mainDriver := ""
	for _, prefix := range order {
		if d, ok := detect(env, prefix, *groups[prefix], dir, mainDriver); ok {
			out = append(out, d)
			if prefix == "" {
				mainDriver = d.Config.Driver
			}
		}
	}
	return out
}

func setField(v *EnvVars, field, key string) {
	dst := map[string]*string{
		"driver": &v.Driver, "url": &v.URL, "host": &v.Host, "port": &v.Port,
		"database": &v.Database, "user": &v.User, "password": &v.Password, "socket": &v.Socket,
	}[field]
	if *dst == "" {
		*dst = key
	}
}

// detect arma la conexión de un grupo de variables. mainDriver es el motor
// de la conexión principal: las conexiones con prefijo que no dicen su
// motor suelen ser del mismo.
func detect(env *envfile.Env, prefix string, v EnvVars, dir, mainDriver string) (Detected, bool) {
	url := env.Lookup(v.URL)
	fileDriver := v.Driver != "" && isFileDriver(EnvDriverName(env.Lookup(v.Driver)))
	switch {
	case url != "" || fileDriver:
	case prefix != "" && env.Lookup(v.Database) == "":
		return Detected{}, false // «MONGO_DB_HOST» sola no es una conexión
	case env.Lookup(v.Database) == "" && env.Lookup(v.Host) == "" && env.Lookup(v.Socket) == "":
		return Detected{}, false
	}

	name := ""
	switch {
	case v.Driver != "" && env.Lookup(v.Driver) != "":
		name = EnvDriverName(env.Lookup(v.Driver))
	case url != "":
		u, err := dsn.Parse(url)
		if err != nil {
			return Detected{}, false
		}
		name = u.Driver
	default:
		name = driverByPort(env.Lookup(v.Port))
		switch {
		case name != "":
		case prefix == "":
			name = "mysql" // el motor más común cuando el .env no lo dice
		default:
			name = mainDriver
		}
	}
	d, err := driver.Lookup(name)
	if err != nil {
		return Detected{}, false // p. ej. un .env de otra cosa (mongodb, redis…)
	}
	name = d.Info().Name

	cfg, drv, err := fromEnv(env, v, dir)
	if err != nil {
		return Detected{}, false
	}
	if drv == "" {
		drv = name
	}
	if dd, err := driver.Lookup(drv); err == nil {
		cfg.Driver = dd.Info().Name
		if cfg.Port == 0 && cfg.Path == "" {
			cfg.Port = dd.Info().DefaultPort
		}
	}
	if isFileDriver(cfg.Driver) && cfg.Path == "" {
		cfg.Path = filepath.Join(dir, DefaultSQLitePath)
	}
	hasPw := env.Lookup(v.Password) != "" || cfg.Password != ""
	cfg.Password = ""

	return Detected{
		Name:        suggestName(cfg, prefix, filepath.Base(dir)),
		Prefix:      prefix,
		Vars:        v,
		Config:      cfg,
		HasPassword: hasPw,
	}, true
}

// driverByPort deduce el motor por su puerto por defecto.
func driverByPort(p string) string {
	if p == "" {
		return ""
	}
	for _, d := range driver.All() {
		if i := d.Info(); i.DefaultPort != 0 && fmt.Sprint(i.DefaultPort) == p {
			return i.Name
		}
	}
	return ""
}

func suggestName(cfg driver.ConnConfig, prefix, project string) string {
	switch {
	case cfg.Database != "":
		return cfg.Database
	case cfg.Path != "" && cfg.Path != ":memory:":
		base := filepath.Base(cfg.Path)
		if base == filepath.Base(DefaultSQLitePath) {
			return project
		}
		return strings.TrimSuffix(base, filepath.Ext(base))
	case prefix != "":
		return strings.ToLower(strings.TrimSuffix(prefix, "_"))
	}
	return project
}

// Project es una subcarpeta revisada de una carpeta de proyectos.
type Project struct {
	Name    string
	Dir     string
	EnvFile string // "" si no tiene .env
	Conns   []Detected
	// Err es el error al leer su .env (se muestra; no detiene la revisión).
	Err error
}

// HasEnv indica si la subcarpeta tiene .env.
func (p Project) HasEnv() bool { return p.EnvFile != "" }

// ScanFolder revisa cada subcarpeta de dir (un nivel, sin las ocultas) y
// detecta las conexiones de su .env. Solo lee: nunca escribe en el disco.
func ScanFolder(dir string) ([]Project, error) {
	dir = ExpandHome(strings.TrimSpace(dir))
	st, err := os.Stat(dir)
	if err != nil {
		return nil, fmt.Errorf("no se pudo abrir %s: %w", AbbrevHome(dir), unwrapPath(err))
	}
	if !st.IsDir() {
		return nil, fmt.Errorf("%s no es una carpeta", AbbrevHome(dir))
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("no se pudo leer %s: %w", AbbrevHome(dir), unwrapPath(err))
	}
	var out []Project
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		path := filepath.Join(dir, name)
		if st, err := os.Stat(path); err != nil || !st.IsDir() { // sigue enlaces simbólicos
			continue
		}
		p := Project{Name: name, Dir: path}
		envPath := filepath.Join(path, EnvFileName)
		switch env, err := envfile.ReadFile(envPath); {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			p.EnvFile, p.Err = envPath, err
		default:
			p.EnvFile = envPath
			p.Conns = DetectEnv(env, path)
		}
		out = append(out, p)
	}
	return out, nil
}
