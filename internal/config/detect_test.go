// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package config_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Abdiel130/sqlark/internal/config"
	"github.com/Abdiel130/sqlark/internal/config/envfile"
)

func env(t *testing.T, src string) *envfile.Env {
	t.Helper()
	e, err := envfile.Parse(strings.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestDetectaConexionesDelEnv(t *testing.T) {
	src := `
APP_NAME=x
REDIS_HOST=127.0.0.1
REPORTS_DB_HOST=10.0.0.5
REPORTS_DB_DATABASE=reportes
REPORTS_DB_USERNAME=lectura
DB_CONNECTION=mariadb
DB_HOST=127.0.0.1
DB_PORT=3307
DB_DATABASE=plazas
DB_USERNAME=root
DB_PASSWORD=secreta
MONGO_DB_HOST=x
`
	got := config.DetectEnv(env(t, src), "/p/hotel")
	if len(got) != 2 {
		t.Fatalf("esperaba 2 conexiones (sin redis ni mongo), hubo %d: %+v", len(got), got)
	}
	main := got[0]
	if main.Prefix != "" || main.Name != "plazas" || main.Config.Driver != "mysql" || main.Config.Port != 3307 ||
		main.Config.User != "root" || !main.HasPassword || main.Config.Password != "" {
		t.Errorf("principal: %+v", main)
	}
	if main.Vars.Password != "DB_PASSWORD" || main.Vars.Driver != "DB_CONNECTION" {
		t.Errorf("variables: %+v", main.Vars)
	}
	rep := got[1]
	if rep.Prefix != "REPORTS_" || rep.Name != "reportes" || rep.Config.Port != 3306 || rep.HasPassword {
		t.Errorf("reportes: %+v", rep)
	}
}

func TestDetectaURLYSQLite(t *testing.T) {
	got := config.DetectEnv(env(t, "DATABASE_URL=mysql://app:x@db.local/tienda\n"), "/p/tienda")
	if len(got) != 1 || got[0].Config.Driver != "mysql" || got[0].Config.Host != "db.local" || !got[0].HasPassword || got[0].Vars.URL != "DATABASE_URL" {
		t.Fatalf("URL: %+v", got)
	}
	got = config.DetectEnv(env(t, "DB_CONNECTION=sqlite\n# DB_DATABASE=\n"), "/p/blog")
	if len(got) != 1 || got[0].Config.Path != "/p/blog/database/database.sqlite" || got[0].Name != "blog" {
		t.Fatalf("SQLite por defecto: %+v", got)
	}
	got = config.DetectEnv(env(t, "DB_CONNECTION=sqlite\nDB_DATABASE=data/app.db\n"), "/p/blog")
	if len(got) != 1 || got[0].Config.Path != "/p/blog/data/app.db" || got[0].Name != "app" {
		t.Fatalf("SQLite relativa: %+v", got)
	}
	// PostgreSQL no viene en el binario de la 1.0: su .env se omite.
	if got := config.DetectEnv(env(t, "DB_CONNECTION=pgsql\nDB_HOST=h\nDB_DATABASE=x\n"), "/p"); len(got) != 0 {
		t.Errorf("pgsql se omite: %+v", got)
	}
	if got := config.DetectEnv(env(t, "DB_CONNECTION=mongodb\nDB_HOST=h\n"), "/p"); len(got) != 0 {
		t.Errorf("un motor desconocido se omite: %+v", got)
	}
}

// proyectos arma una carpeta de proyectos de prueba.
func proyectos(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"hotel/.env":       "DB_CONNECTION=mysql\nDB_HOST=127.0.0.1\nDB_DATABASE=plazas\nDB_USERNAME=root\nDB_PASSWORD=s3\n",
		"tienda/.env":      "DATABASE_URL=mysql://app@db/tienda\n",
		"diseno/README.md": "sin .env",
		"notas/.env":       "APP_NAME=notas\n",
		".oculta/.env":     "DB_HOST=x\nDB_DATABASE=y\n",
	}
	for name, body := range files {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestRevisarCarpeta(t *testing.T) {
	root := proyectos(t)
	ps, err := config.ScanFolder(root)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]int{}
	for _, p := range ps {
		names[p.Name] = len(p.Conns)
	}
	want := map[string]int{"diseno": 0, "hotel": 1, "notas": 0, "tienda": 1}
	if len(names) != len(want) {
		t.Fatalf("proyectos: %v", names)
	}
	for k, v := range want {
		if names[k] != v {
			t.Errorf("%s: %d conexiones, esperaba %d", k, names[k], v)
		}
	}

	f := &config.File{}
	now := time.Now()
	res := f.ApplyScan(root, ps, nil, now)
	if res.Projects != 2 || res.Connections != 2 || len(f.Folders) != 1 || len(f.Folders[0].Omitted) != 2 {
		t.Fatalf("primera revisión: %+v %+v", res, f.Folders)
	}
	// Revisar de nuevo no duplica.
	if res := f.ApplyScan(root, ps, nil, now); res.Connections != 0 || len(f.Connections) != 2 {
		t.Fatalf("segunda revisión: %+v", res)
	}
	// La conexión sale del .env: se lee al conectar, con su contraseña.
	c, _ := f.Connection("plazas")
	cfg, err := c.Config()
	if err != nil || cfg.Database != "plazas" || cfg.Password != "" {
		t.Fatalf("Config: %+v %v", cfg, err)
	}
	if pw, err := c.ResolvePassword(context.Background(), nil); err != nil || pw != "s3" {
		t.Errorf("contraseña del .env: %q %v", pw, err)
	}
	if c.PasswordSource() != "variable DB_PASSWORD del .env" {
		t.Errorf("PasswordSource = %q", c.PasswordSource())
	}
	// Si el .env cambia, la conexión lo sigue.
	if err := os.WriteFile(filepath.Join(root, "hotel/.env"), []byte("DB_HOST=10.1.1.1\nDB_DATABASE=plazas\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, _ = c.Config()
	if cfg.Host != "10.1.1.1" || cfg.Driver != "mysql" {
		t.Errorf("no siguió al .env: %+v", cfg)
	}
	// Quitar un proyecto lo recuerda: revisar de nuevo no lo agrega.
	if err := f.RemoveProject(root, "hotel"); err != nil {
		t.Fatal(err)
	}
	if res := f.ApplyScan(root, ps, nil, now); res.Connections != 0 {
		t.Errorf("un proyecto quitado no vuelve: %+v", res)
	}
}

func TestNombresRepetidosSeDistinguenConElProyecto(t *testing.T) {
	f := &config.File{}
	if err := f.AddConnection(config.Connection{Name: "plazas", Driver: "mysql"}); err != nil {
		t.Fatal(err)
	}
	ps := []config.Project{{Name: "hotel", EnvFile: "/p/hotel/.env", Conns: []config.Detected{{Name: "plazas", Vars: config.EnvVars{Database: "DB_DATABASE"}}}}}
	f.ApplyScan("/p", ps, nil, time.Now())
	if _, ok := f.Connection("hotel-plazas"); !ok {
		t.Errorf("esperaba hotel-plazas: %+v", f.Connections)
	}
}
