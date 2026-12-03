// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package home

// Datos de demostración. Esta fase es solo de diseño: el árbol, la revisión de
// carpetas y los formularios trabajan sobre estos datos en memoria; no se lee
// el disco ni se guarda nada.

func envConn(name, driver, host string, port int, user, db, project, env string, keys ...string) *Node {
	return &Node{Kind: KindConn, Name: name, Conn: &Conn{
		Driver: driver, Host: host, Port: port, User: user, Database: db,
		PasswordFrom: "variable DB_PASSWORD del .env", EnvFile: env, EnvKeys: keys,
		Project: project, LastUsed: "nunca",
	}}
}

func project(name, folder string, conns ...*Node) *Node {
	path := folder + "/" + name
	for _, c := range conns {
		c.Conn.Project = name
		c.Conn.EnvFile = path + "/.env"
	}
	return &Node{Kind: KindProject, Name: name, Path: path, Children: conns}
}

// DemoWorkspace devuelve un espacio de trabajo de ejemplo con las tres secciones.
func DemoWorkspace() *Workspace {
	plazas := envConn("plazas", "mysql", "127.0.0.1", 3306, "root", "plazas", "", "",
		"DB_HOST", "DB_PORT", "DB_DATABASE", "DB_USERNAME", "DB_PASSWORD")
	plazas.Conn.LastUsed = "hace 2 horas"
	reportes := envConn("plazas_reportes", "mysql", "127.0.0.1", 3306, "reportes", "plazas_reportes", "", "",
		"REPORTS_DB_HOST", "REPORTS_DB_DATABASE", "REPORTS_DB_USERNAME", "REPORTS_DB_PASSWORD")
	reportes.Conn.PasswordFrom = "variable REPORTS_DB_PASSWORD del .env"
	reportes.Conn.ReadOnly = true

	facturas := &Node{Kind: KindConn, Name: "facturas", Conn: &Conn{
		Driver: "sqlite", File: "storage/facturas.sqlite", EnvKeys: []string{"DB_CONNECTION", "DB_DATABASE"},
		LastUsed: "ayer",
	}}

	ws := &Workspace{
		Folders: []*Node{
			{
				Kind: KindFolder, Name: "~/proyectos", Path: "~/proyectos", Open: true,
				ScannedAt: "hoy 09:41", Omitted: []string{"landing-page", "notas"},
				Children: []*Node{
					func() *Node { p := project("hotel-plazas", "~/proyectos", plazas, reportes); p.Open = true; return p }(),
					project("visitas", "~/proyectos",
						envConn("visitas", "mariadb", "10.0.0.12", 3306, "app", "visitas", "", "",
							"DB_HOST", "DB_PORT", "DB_DATABASE", "DB_USERNAME", "DB_PASSWORD")),
					project("facturacion-api", "~/proyectos", facturas),
				},
			},
			{
				Kind: KindFolder, Name: "~/trabajo/clientes", Path: "~/trabajo/clientes",
				ScannedAt: "ayer 18:02", Omitted: []string{"docs"},
				Children: []*Node{
					project("portal-clientes", "~/trabajo/clientes",
						envConn("portal", "mysql", "db.interna", 3306, "portal", "portal", "", "", "DATABASE_URL")),
					project("inventario-api", "~/trabajo/clientes",
						envConn("inventario", "mariadb", "db.interna", 3307, "inv", "inventario", "", "", "DATABASE_URL")),
				},
			},
		},
		Groups: []*Node{
			{
				Kind: KindGroup, Name: "Producción", Open: true,
				Children: []*Node{
					{Kind: KindConn, Name: "ventas", Conn: &Conn{
						Driver: "mariadb", Host: "db.ejemplo.com", Port: 3306, User: "lectura", Database: "ventas",
						ReadOnly: true, PasswordFrom: "comando pass show bd/ventas", LastUsed: "hace 3 días",
					}},
					{Kind: KindConn, Name: "nomina", Conn: &Conn{
						Driver: "mysql", Host: "db.ejemplo.com", Port: 3306, User: "lectura", Database: "nomina",
						ReadOnly: true, PasswordFrom: "variable NOMINA_DB_PASSWORD", LastUsed: "la semana pasada",
					}},
				},
			},
			{
				Kind: KindGroup, Name: "Pruebas locales",
				Children: []*Node{
					{Kind: KindConn, Name: "mysql-docker", Conn: &Conn{
						Driver: "mysql", Host: "127.0.0.1", Port: 13306, User: "root", Database: "sqlark",
						PasswordFrom: "variable SQLARK_TEST_PASSWORD", LastUsed: "hoy",
					}},
					{Kind: KindConn, Name: "mariadb-docker", Conn: &Conn{
						Driver: "mariadb", Host: "127.0.0.1", Port: 13307, User: "root", Database: "sqlark",
						PasswordFrom: "variable SQLARK_TEST_PASSWORD", LastUsed: "hoy",
					}},
				},
			},
		},
		Loose: []*Node{
			{Kind: KindConn, Name: "inventario-casa", Conn: &Conn{Driver: "sqlite", File: "~/datos/inventario.sqlite", LastUsed: "hace 5 días"}},
		},
	}
	ws.link()
	return ws
}

// scanEntry es una subcarpeta encontrada al revisar una carpeta de proyectos.
type scanEntry struct {
	name    string
	conns   []*Node // vacío: sin .env
	already bool    // ya está en sqlark: se omite para no duplicar
}

// demoScan simula la revisión de una carpeta nueva.
func demoScan(folder string) []scanEntry {
	return []scanEntry{
		{name: "tienda-online", conns: []*Node{
			envConn("tienda", "mysql", "127.0.0.1", 3306, "tienda", "tienda", "", "", "DB_HOST", "DB_DATABASE", "DB_USERNAME", "DB_PASSWORD"),
			envConn("tienda_colas", "mysql", "127.0.0.1", 3306, "tienda", "tienda_colas", "", "", "QUEUE_DB_HOST", "QUEUE_DB_DATABASE"),
		}},
		{name: "crm-interno", conns: []*Node{
			envConn("crm", "mariadb", "10.0.0.20", 3306, "crm", "crm", "", "", "DATABASE_URL"),
		}},
		{name: "bitacora", conns: []*Node{
			{Kind: KindConn, Name: "bitacora", Conn: &Conn{Driver: "sqlite", File: "data/bitacora.db", EnvKeys: []string{"DB_DATABASE"}, LastUsed: "nunca"}},
		}},
		{name: "diseno-ui"},
		{name: "scripts"},
		{name: "hotel-plazas", already: true, conns: []*Node{{Kind: KindConn, Name: "plazas"}}},
	}
}
