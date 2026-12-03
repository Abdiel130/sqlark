// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package home

import (
	"sort"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/Abdiel130/sqlark/internal/driver"
	"github.com/Abdiel130/sqlark/internal/theme"
)

// engineName es el nombre para mostrar de un motor, tomado del registro de
// adaptadores; si no está registrado, se usa su nombre interno.
func engineName(name string) string {
	if d, err := driver.Lookup(name); err == nil {
		return d.Info().DisplayName
	}
	return name
}

const labelW = 12

// kv dibuja una fila «etiqueta  valor» con la etiqueta alineada.
func (m *Model) kv(label, value string) string {
	return m.th.Muted.Render(label+strings.Repeat(" ", max(labelW-len([]rune(label)), 1))) + value
}

// detail dibuja el panel derecho para el nodo seleccionado.
func (m *Model) detail(w int) string {
	n := m.Selected()
	if n == nil {
		return ""
	}
	t := m.th
	var l []string
	switch n.Kind {
	case KindConn:
		l = m.connDetail(n, w)
	case KindFolder:
		total := len(n.Children) + len(n.Omitted)
		l = append(l,
			t.Title.Render(n.Name),
			t.Muted.Render("Carpeta de proyectos"),
			"",
			m.kv("Proyectos", t.Text.Render(plural(len(n.Children), "subcarpeta con .env", "subcarpetas con .env"))),
			m.kv("Omitidas", omitted(m, n.Omitted)),
			m.kv("Conexiones", t.Text.Render(strconv.Itoa(n.Conns()))),
			m.kv("Revisada", t.Text.Render(n.ScannedAt)),
			"",
			m.kv("", meter(m, len(n.Children), total, 24)+t.Faint.Render("  "+strconv.Itoa(len(n.Children))+" de "+strconv.Itoa(total))),
			"",
		)
		l = append(l, wrap(t.Faint.Render, "Cada subcarpeta con .env se agrega como proyecto con sus conexiones. "+
			"Las que no tienen .env se omiten: agrégalas como conexión manual. "+
			"Revisar de nuevo solo agrega lo nuevo; nunca quita ni cambia lo que ya está.", w)...)
		l = append(l, "", t.Hints("r", "revisar de nuevo", "p", "otra carpeta"))
	case KindProject:
		l = append(l,
			t.Title.Render(n.Name),
			t.Muted.Render("Proyecto")+t.Faint.Render("  "+theme.GlyphDot+"  "+n.Path),
			"",
			m.kv("Archivo", t.Text.Render(n.Path+"/.env")),
			m.kv("Conexiones", t.Text.Render(strconv.Itoa(n.Conns()))),
			"",
		)
		for _, c := range n.Children {
			l = append(l, m.connLine(c))
		}
		l = append(l, "")
		l = append(l, wrap(t.Faint.Render, "Las conexiones salen de las variables del .env; la contraseña se lee de ahí al conectar y sqlark no la copia.", w)...)
	case KindGroup:
		l = append(l,
			t.Title.Render(n.Name),
			t.Muted.Render("Grupo manual"),
			"",
			m.kv("Conexiones", t.Text.Render(strconv.Itoa(n.Conns()))),
			m.kv("Motores", engines(m, n)),
			"",
		)
		for _, c := range n.Children {
			l = append(l, m.connLine(c))
		}
		l = append(l, "")
		l = append(l, wrap(t.Faint.Render, "Los grupos los armas tú: sobre cualquier conexión, m la mueve a un grupo.", w)...)
	}
	return strings.Join(l, "\n")
}

func (m *Model) connDetail(n *Node, w int) []string {
	t := m.th
	c := n.Conn
	p := t.P
	pill := t.Pill(engineName(c.Driver), p.Engine(c.Driver))
	l := []string{
		t.Title.Render(n.Name) + "  " + pill,
		urlLine(m, c),
		"",
	}
	if c.File != "" {
		l = append(l, m.kv("Archivo", t.Text.Render(c.File)))
	} else {
		l = append(l,
			m.kv("Servidor", t.Text.Render(c.Host+":"+strconv.Itoa(c.Port))),
			m.kv("Base", t.Text.Render(c.Database)),
			m.kv("Usuario", t.Text.Render(c.User)),
		)
		pw := t.Muted.Render("se pedirá al conectar")
		if c.PasswordFrom != "" {
			pw = t.Text.Render(c.PasswordFrom)
		}
		l = append(l, m.kv("Contraseña", pw))
	}
	mode := t.Text.Render("lectura y escritura")
	if c.ReadOnly {
		mode = t.Warn.Render("solo lectura")
	}
	l = append(l, m.kv("Modo", mode), m.kv("Último uso", t.Text.Render(c.LastUsed)), "")

	l = append(l, t.Section.Render("ORIGEN"))
	if c.EnvFile != "" {
		l = append(l,
			m.kv("Proyecto", t.Text.Render(c.Project)),
			m.kv("Archivo", t.Text.Render(c.EnvFile)),
		)
		vars := make([]string, len(c.EnvKeys))
		for i, k := range c.EnvKeys {
			vars[i] = t.Info.Render(k)
		}
		l = append(l, wrapItems(m.kv("Variables", ""), vars, w)...)
	} else {
		l = append(l, t.Muted.Render("Agregada a mano"))
	}
	if c.PasswordFrom != "" || c.EnvFile != "" {
		l = append(l, "", t.Faint.Render("sqlark nunca guarda contraseñas: solo de dónde leerlas."))
	}
	l = append(l, "", t.Hints(theme.GlyphEnter, "conectar", "m", "mover a grupo"))
	return l
}

// urlLine muestra la URL sin contraseña, con el esquema apagado.
func urlLine(m *Model, c *Conn) string {
	u := c.URL()
	scheme, rest, ok := strings.Cut(u, "://")
	if !ok {
		scheme, rest, _ = strings.Cut(u, ":")
		return m.th.Faint.Render(scheme+":") + m.th.Muted.Render(rest)
	}
	return m.th.Faint.Render(scheme+"://") + m.th.Muted.Render(rest)
}

func (m *Model) connLine(c *Node) string {
	p := m.th.P
	if c.Conn == nil {
		return ""
	}
	return "  " + theme.Fg(p.Engine(c.Conn.Driver)).Render(theme.GlyphConn) + " " + m.th.Text.Render(c.Name) +
		m.th.Faint.Render("  "+c.Conn.URL())
}

func omitted(m *Model, names []string) string {
	if len(names) == 0 {
		return m.th.Text.Render("ninguna")
	}
	return m.th.Text.Render(strconv.Itoa(len(names))+" sin .env") + m.th.Faint.Render("  "+strings.Join(names, ", "))
}

func engines(m *Model, n *Node) string {
	count := map[string]int{}
	for _, c := range n.Children {
		if c.Conn != nil {
			count[c.Conn.Driver]++
		}
	}
	names := make([]string, 0, len(count))
	for k := range count {
		names = append(names, k)
	}
	sort.Strings(names)
	parts := make([]string, len(names))
	for i, k := range names {
		parts[i] = theme.Fg(m.th.P.Engine(k)).Render(k) + m.th.Faint.Render(" "+strconv.Itoa(count[k]))
	}
	if len(parts) == 0 {
		return m.th.Muted.Render("vacío")
	}
	return strings.Join(parts, m.th.Faint.Render("  "+theme.GlyphDot+"  "))
}

// meter es una barra de proporción con segmentos.
func meter(m *Model, n, total, w int) string {
	if total == 0 {
		return ""
	}
	on := n * w / total
	return theme.Fg(m.th.P.Amber).Render(strings.Repeat("▰", on)) + theme.Fg(m.th.P.Line).Render(strings.Repeat("▱", w-on))
}

// wrap corta un párrafo en renglones de hasta w columnas y aplica render a cada uno.
func wrap(render func(...string) string, s string, w int) []string {
	var out []string
	line := ""
	for _, word := range strings.Fields(s) {
		if line != "" && len([]rune(line))+1+len([]rune(word)) > w {
			out = append(out, render(line))
			line = word
			continue
		}
		if line != "" {
			line += " "
		}
		line += word
	}
	if line != "" {
		out = append(out, render(line))
	}
	return out
}

// wrapItems acomoda elementos ya pintados tras un prefijo, en varias líneas si hace falta.
func wrapItems(prefix string, items []string, w int) []string {
	indent := strings.Repeat(" ", labelW)
	var out []string
	line, lw := prefix, labelW
	for i, it := range items {
		iw := ansi.StringWidth(it)
		if i > 0 && lw+3+iw > w {
			out = append(out, line)
			line, lw = indent, labelW
		} else if i > 0 {
			line += "   "
			lw += 3
		}
		line += it
		lw += iw
	}
	return append(out, line)
}
