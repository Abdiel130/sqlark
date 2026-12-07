// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package home

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/Abdiel130/sqlark/internal/config"
	"github.com/Abdiel130/sqlark/internal/driver"
)

// Demostración: arma en root unas carpetas de proyectos con .env de verdad y
// archivos SQLite, y devuelve las conexiones como si el usuario las hubiera
// agregado. Sirve para probar la interfaz sin tocar la configuración real
// (con un almacén en memoria) y para las pruebas.

// demoFiles son los archivos de la demostración, relativos a root.
var demoFiles = map[string]string{
	"proyectos/hotel-plazas/.env": `APP_NAME="Hotel Plazas"
DB_CONNECTION=mysql
DB_HOST=127.0.0.1
DB_PORT=3306
DB_DATABASE=plazas
DB_USERNAME=root
DB_PASSWORD=

REPORTS_DB_HOST=127.0.0.1
REPORTS_DB_DATABASE=plazas_reportes
REPORTS_DB_USERNAME=reportes
REPORTS_DB_PASSWORD=
`,
	"proyectos/visitas/.env": `DB_CONNECTION=mariadb
DB_HOST=10.0.0.12
DB_PORT=3306
DB_DATABASE=visitas
DB_USERNAME=app
DB_PASSWORD=
`,
	"proyectos/facturacion-api/.env": `DB_CONNECTION=sqlite
DB_DATABASE=storage/facturas.sqlite
`,
	"proyectos/nuevo-servicio/.env": `DB_HOST=127.0.0.1
DB_DATABASE=servicio
DB_USERNAME=app
`,
	"proyectos/landing-page/index.html": "<!doctype html>",
	"proyectos/notas/LEEME.md":          "notas",
	"trabajo/clientes/portal-clientes/.env": `DATABASE_URL=mysql://portal@db.interna:3306/portal
`,
	"trabajo/clientes/inventario-api/.env": `DATABASE_URL=mariadb://inv@db.interna:3307/inventario
`,
	"trabajo/clientes/docs/LEEME.md": "docs",
}

// demoSQLite son los archivos SQLite (vacíos) de la demostración.
var demoSQLite = []string{
	"proyectos/facturacion-api/storage/facturas.sqlite",
	"datos/inventario.sqlite",
}

// Demo crea los archivos de la demostración en root y devuelve sus conexiones.
func Demo(root string, now time.Time) (*config.File, error) {
	for name, body := range demoFiles {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			return nil, err
		}
	}
	if err := createSQLite(root); err != nil {
		return nil, err
	}

	f := &config.File{}
	for _, d := range []struct {
		dir  string
		skip string // se deja fuera para que «revisar de nuevo» lo encuentre
		ago  time.Duration
	}{
		{"proyectos", "nuevo-servicio", 2 * time.Hour},
		{"trabajo/clientes", "", 26 * time.Hour},
	} {
		dir := filepath.Join(root, d.dir)
		ps, err := config.ScanFolder(dir)
		if err != nil {
			return nil, err
		}
		f.ApplyScan(dir, ps, func(p config.Project) bool { return p.Name != d.skip }, now.Add(-d.ago))
	}
	if c, ok := f.Connection("plazas_reportes"); ok {
		c.ReadOnly = true
	}

	manual := []config.Connection{
		{Name: "ventas", URL: "mariadb://lectura@db.ejemplo.com:3306/ventas", ReadOnly: true,
			PasswordCmd: "pass show bd/ventas", Group: "Producción"},
		{Name: "nomina", URL: "mysql://lectura@db.ejemplo.com:3306/nomina", ReadOnly: true,
			PasswordEnv: "NOMINA_DB_PASSWORD", Group: "Producción"},
		{Name: "mysql-docker", URL: "mysql://root@127.0.0.1:13306/sqlark",
			PasswordEnv: "SQLARK_TEST_PASSWORD", Group: "Pruebas locales"},
		{Name: "mariadb-docker", URL: "mariadb://root@127.0.0.1:13307/sqlark",
			PasswordEnv: "SQLARK_TEST_PASSWORD", Group: "Pruebas locales"},
		// Modo producción: se edita, pero cada guardado se revisa y confirma.
		{Name: "mariadb-produccion", URL: "mariadb://root@127.0.0.1:13307/hotel_produccion", Production: new(true),
			PasswordEnv: "SQLARK_TEST_PASSWORD", Group: "Pruebas locales"},
		{Name: "inventario-casa", Path: filepath.Join(root, "datos/inventario.sqlite")},
	}
	for _, c := range manual {
		if err := f.AddConnection(c); err != nil {
			return nil, err
		}
	}
	return f, f.Validate()
}

// DemoUsage es el historial de uso de la demostración.
func DemoUsage(now time.Time) map[string]time.Time {
	return map[string]time.Time{
		"plazas":          now.Add(-2 * time.Hour),
		"facturas":        now.Add(-26 * time.Hour),
		"ventas":          now.Add(-3 * 24 * time.Hour),
		"nomina":          now.Add(-9 * 24 * time.Hour),
		"mysql-docker":    now.Add(-30 * time.Minute),
		"inventario-casa": now.Add(-5 * 24 * time.Hour),
	}
}

// createSQLite crea los archivos SQLite con el adaptador registrado, sin
// conocer el motor: se le pide por su extensión.
func createSQLite(root string) error {
	for _, rel := range demoSQLite {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		d, err := driver.ByPath(p)
		if err != nil {
			return err
		}
		c, err := driver.Open(context.Background(), d, driver.ConnConfig{Path: p, Create: true})
		if err != nil {
			return err
		}
		_ = c.Close()
	}
	return nil
}
