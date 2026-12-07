// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package home

import (
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Kind es el tipo de un nodo del árbol de conexiones.
type Kind int

// Tipos de nodo.
const (
	// KindFolder es una carpeta de proyectos: se revisan sus subcarpetas y las
	// que tienen .env se agregan como proyecto. Revisarla solo agrega.
	KindFolder Kind = iota
	// KindProject es una subcarpeta con .env; sus conexiones salen del .env.
	KindProject
	// KindGroup es un grupo manual: lo arma el usuario moviendo conexiones.
	KindGroup
	// KindConn es una conexión a una base de datos.
	KindConn
	// KindDatabase es una base de datos de una conexión abierta.
	KindDatabase
	// KindTable es una tabla o vista de una base.
	KindTable
)

// Conn describe una conexión para mostrarla. Nunca guarda la contraseña:
// solo de dónde leerla.
type Conn struct {
	Driver   string // adaptador o sabor (mysql, mariadb, sqlite…): da el color
	Host     string
	Port     int
	User     string
	Database string
	File     string // SQLite
	ReadOnly bool
	// Production: se edita, pero cada guardado se revisa y confirma.
	Production bool

	PasswordFrom string // de dónde sale la contraseña (variable, comando)
	// SSH es el servidor SSH por el que pasa (usuario@host:puerto); vacío
	// si conecta directo. SSHPasswordFrom, de dónde sale su contraseña.
	SSH             string
	SSHKey          string
	SSHPasswordFrom string
	EnvFile         string   // .env de donde se detectó; vacío si es manual
	EnvKeys         []string // variables del .env que se usaron
	Project         string   // proyecto de origen, si se detectó en una carpeta
	LastUsed        string

	// Err es el error al leer su configuración (por ejemplo, el .env ya no
	// existe). La conexión se muestra igual para poder corregirla o quitarla.
	Err error
}

// URL arma la URL de la conexión, sin contraseña.
func (c *Conn) URL() string {
	if c.File != "" {
		return c.Driver + ":" + c.File
	}
	var b strings.Builder
	b.WriteString(c.Driver + "://")
	if c.User != "" {
		b.WriteString(c.User + "@")
	}
	b.WriteString(c.Host)
	if c.Port != 0 {
		b.WriteString(":" + strconv.Itoa(c.Port))
	}
	if c.Database != "" {
		b.WriteString("/" + c.Database)
	}
	return b.String()
}

// Node es un nodo del árbol.
type Node struct {
	// ID identifica al nodo entre reconstrucciones del árbol (cursor,
	// abierto/cerrado, brillo).
	ID       string
	Kind     Kind
	Name     string
	Path     string // carpeta o proyecto
	Open     bool
	Children []*Node
	Conn     *Conn

	// Carpeta de proyectos.
	FolderPath string // como está guardada (clave en connections.toml)
	Omitted    []string
	ScannedAt  string

	// Base o tabla: a qué conexión y base pertenece.
	ConnName string
	Database string
	View     bool

	Added time.Time // cuándo se agregó: brilla un momento al aparecer

	parent *Node
}

// Conns cuenta las conexiones bajo el nodo (incluido él mismo).
func (n *Node) Conns() int {
	if n.Kind == KindConn {
		return 1
	}
	total := 0
	for _, c := range n.Children {
		total += c.Conns()
	}
	return total
}

// Workspace es todo lo que muestra el árbol, en tres secciones.
type Workspace struct {
	Folders []*Node // carpetas de proyectos (detectadas)
	Groups  []*Node // grupos manuales
	Loose   []*Node // conexiones manuales sin grupo
}

// Empty indica que todavía no hay nada configurado (primer arranque).
func (w *Workspace) Empty() bool {
	return len(w.Folders) == 0 && len(w.Groups) == 0 && len(w.Loose) == 0
}

// Conns cuenta todas las conexiones.
func (w *Workspace) Conns() int {
	total := 0
	for _, list := range [][]*Node{w.Folders, w.Groups, w.Loose} {
		for _, n := range list {
			total += n.Conns()
		}
	}
	return total
}

// walk recorre todos los nodos.
func (w *Workspace) walk(fn func(n *Node)) {
	var visit func(n *Node)
	visit = func(n *Node) {
		fn(n)
		for _, c := range n.Children {
			visit(c)
		}
	}
	for _, list := range [][]*Node{w.Folders, w.Groups, w.Loose} {
		for _, n := range list {
			visit(n)
		}
	}
}

// link recalcula los padres después de cambiar el árbol.
func (w *Workspace) link() {
	var walk func(n, parent *Node)
	walk = func(n, parent *Node) {
		n.parent = parent
		for _, c := range n.Children {
			walk(c, n)
		}
	}
	for _, list := range [][]*Node{w.Folders, w.Groups, w.Loose} {
		for _, n := range list {
			walk(n, nil)
		}
	}
}

// find busca un nodo por ID.
func (w *Workspace) find(id string) *Node {
	var out *Node
	w.walk(func(n *Node) {
		if out == nil && n.ID == id {
			out = n
		}
	})
	return out
}

// --- Filas visibles ------------------------------------------------------------

// rowKind distingue los renglones del árbol.
type rowKind int

const (
	rowNode rowKind = iota
	rowSection
	rowSpacer
)

type row struct {
	kind  rowKind
	node  *Node
	depth int
	title string // sección
	count int    // sección: cuántos elementos tiene
	match []int  // posiciones del nombre que coinciden con la búsqueda
	hit   bool   // el nombre coincide con la búsqueda (no solo un descendiente)
}

func (r row) selectable() bool { return r.kind == rowNode }

// Títulos de las secciones del árbol.
const (
	SectionFolders = "CARPETAS DE PROYECTOS"
	SectionGroups  = "GRUPOS"
	SectionLoose   = "SIN GRUPO"
)

// flatten convierte el árbol en renglones visibles. Con una búsqueda, solo
// quedan los nodos que coinciden y sus ancestros (abiertos).
func (w *Workspace) flatten(query string) []row {
	var rows []row
	sections := []struct {
		title string
		nodes []*Node
	}{{SectionFolders, w.Folders}, {SectionGroups, w.Groups}, {SectionLoose, w.Loose}}

	var visit func(n *Node, depth int) []row
	visit = func(n *Node, depth int) []row {
		match, ok := fuzzy(query, n.Name)
		var kids []row
		open := n.Open || query != ""
		for _, c := range n.Children {
			sub := visit(c, depth+1)
			if query == "" || len(sub) > 0 {
				kids = append(kids, sub...)
			}
		}
		if query != "" && !ok && len(kids) == 0 {
			return nil
		}
		out := []row{{kind: rowNode, node: n, depth: depth, match: match, hit: query != "" && ok}}
		if open {
			out = append(out, kids...)
		}
		return out
	}

	for _, s := range sections {
		var body []row
		for _, n := range s.nodes {
			body = append(body, visit(n, 0)...)
		}
		if query != "" && len(body) == 0 {
			continue
		}
		if len(s.nodes) == 0 {
			continue
		}
		if len(rows) > 0 {
			rows = append(rows, row{kind: rowSpacer})
		}
		rows = append(rows, row{kind: rowSection, title: s.title, count: len(s.nodes)})
		rows = append(rows, body...)
	}
	return rows
}

// fuzzy busca las letras de q en orden dentro de s, sin distinguir mayúsculas.
// Devuelve las posiciones (en runas) que coinciden.
func fuzzy(q, s string) ([]int, bool) {
	if q == "" {
		return nil, true
	}
	qr := []rune(strings.ToLower(q))
	var pos []int
	i := 0
	for j, r := range []rune(s) {
		if i < len(qr) && unicode.ToLower(r) == qr[i] {
			pos = append(pos, j)
			i++
		}
	}
	if i < len(qr) {
		return nil, false
	}
	return pos, true
}
