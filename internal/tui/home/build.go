// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package home

import (
	"cmp"
	"fmt"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Abdiel130/sqlark/internal/config"
	"github.com/Abdiel130/sqlark/internal/driver"
)

// IDs estables de los nodos: sobreviven a cada reconstrucción del árbol.
func folderID(path string) string { return "folder:" + config.ExpandHome(path) }
func projectID(folder, name string) string {
	return "project:" + config.ExpandHome(folder) + "/" + name
}
func groupID(name string) string        { return "group:" + strings.ToLower(name) }
func connID(name string) string         { return "conn:" + name }
func dbID(conn, db string) string       { return "db:" + conn + "\x00" + db }
func tableID(conn, db, t string) string { return "table:" + conn + "\x00" + db + "\x00" + t }

// buildWorkspace arma el árbol a partir de connections.toml: carpetas con sus
// proyectos, grupos y conexiones sueltas. Las conexiones de una carpeta que
// el usuario movió a un grupo aparecen en el grupo.
func buildWorkspace(f *config.File, used map[string]time.Time, now time.Time) *Workspace {
	ws := &Workspace{}
	folders := map[string]*Node{}
	for _, d := range f.Folders {
		n := &Node{
			ID: folderID(d.Path), Kind: KindFolder, Name: display(d.Path), Path: display(d.Path),
			FolderPath: d.Path, Omitted: slices.Clone(d.Omitted), ScannedAt: when(d.ScannedAt, now),
		}
		folders[d.Path] = n
		ws.Folders = append(ws.Folders, n)
	}

	groups := map[string]*Node{}
	addGroup := func(name string) *Node {
		key := strings.ToLower(name)
		if g, ok := groups[key]; ok {
			return g
		}
		g := &Node{ID: groupID(name), Kind: KindGroup, Name: name}
		groups[key] = g
		ws.Groups = append(ws.Groups, g)
		return g
	}
	for _, g := range f.Groups {
		addGroup(g.Name)
	}

	projects := map[string]*Node{}
	for _, c := range f.Connections {
		n := connNode(c, used, now)
		folder := folders[c.Folder]
		switch {
		case c.Group != "":
			g := addGroup(c.Group)
			g.Children = append(g.Children, n)
		case folder != nil && c.Project != "":
			id := projectID(c.Folder, c.Project)
			p, ok := projects[id]
			if !ok {
				dir := filepath.Join(config.ExpandHome(c.Folder), c.Project)
				if c.EnvFile != "" {
					dir = filepath.Dir(config.ExpandHome(c.EnvFile))
				}
				p = &Node{ID: id, Kind: KindProject, Name: c.Project, Path: display(dir)}
				projects[id] = p
				folder.Children = append(folder.Children, p)
			}
			p.Children = append(p.Children, n)
		default:
			ws.Loose = append(ws.Loose, n)
		}
	}
	for _, d := range ws.Folders {
		slices.SortFunc(d.Children, func(a, b *Node) int { return cmp.Compare(a.Name, b.Name) })
	}
	ws.link()
	return ws
}

// connNode convierte una conexión guardada en nodo. Si su configuración no
// se puede leer (p. ej., el .env ya no existe) se muestra igual, con el error.
func connNode(c config.Connection, used map[string]time.Time, now time.Time) *Node {
	cfg, err := c.Config()
	v := &Conn{
		Driver: engineHint(c, cfg), Host: cfg.Host, Port: cfg.Port, User: cfg.User, Database: cfg.Database,
		ReadOnly: cfg.ReadOnly || c.ReadOnly, Production: c.IsProduction() && !cfg.ReadOnly, PasswordFrom: c.PasswordSource(),
		EnvFile: display(c.EnvFile), EnvKeys: c.Env.Keys(), Project: c.Project,
		LastUsed: ago(used[c.Name], now), Err: err,
	}
	if cfg.Path != "" {
		v.File = display(cfg.Path)
	}
	if c.SSH != nil {
		v.SSH, v.SSHKey, v.SSHPasswordFrom = c.SSH.String(), display(config.ExpandHome(c.SSH.Key)), c.SSH.PasswordSource()
	}
	return &Node{ID: connID(c.Name), Kind: KindConn, Name: c.Name, Conn: v}
}

// engineHint elige con qué motor pintar la conexión antes de conectar: el
// que el usuario escribió (mariadb se distingue de mysql) o el del adaptador.
// Al conectar se usa el sabor real del servidor.
func engineHint(c config.Connection, cfg driver.ConnConfig) string {
	if c.Driver != "" && c.Env.Driver == "" {
		return strings.ToLower(c.Driver)
	}
	if c.URL != "" {
		if u, err := url.Parse(c.URL); err == nil && u.Scheme != "" {
			return strings.ToLower(u.Scheme)
		}
	}
	if cfg.Driver != "" {
		return cfg.Driver
	}
	return strings.ToLower(c.Driver)
}

// display acorta la carpeta del usuario a ~.
func display(p string) string {
	if p == "" {
		return ""
	}
	return config.AbbrevHome(config.ExpandHome(p))
}

// when describe una fecha para mostrarla: «justo ahora», «hoy 09:41»,
// «ayer 18:02» o la fecha.
func when(t, now time.Time) string {
	if t.IsZero() {
		return "nunca"
	}
	t = t.Local()
	switch d := now.Sub(t); {
	case d < time.Minute:
		return "justo ahora"
	case sameDay(t, now):
		return "hoy " + t.Format("15:04")
	case sameDay(t, now.AddDate(0, 0, -1)):
		return "ayer " + t.Format("15:04")
	}
	return t.Format("2006-01-02 15:04")
}

// ago describe cuánto pasó desde t: «hace 5 minutos», «ayer»…
func ago(t, now time.Time) string {
	if t.IsZero() {
		return "nunca"
	}
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "justo ahora"
	case d < time.Hour:
		return "hace " + plural(int(d.Minutes()), "minuto", "minutos")
	case sameDay(t.Local(), now.Local()):
		return "hace " + plural(int(d.Hours()), "hora", "horas")
	case sameDay(t.Local(), now.Local().AddDate(0, 0, -1)):
		return "ayer"
	case d < 7*24*time.Hour:
		return "hace " + plural(int(d.Hours()/24), "día", "días")
	case d < 14*24*time.Hour:
		return "la semana pasada"
	}
	return fmt.Sprintf("el %s", t.Local().Format("2006-01-02"))
}

func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}
