// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package home

import (
	"errors"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/Abdiel130/sqlark/internal/driver"
	"github.com/Abdiel130/sqlark/internal/session"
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
		l = append(l, "", t.Hints("r", "revisar de nuevo", "p", "otra carpeta", "d", "quitar"))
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
	case KindDatabase:
		l = m.dbDetail(n, w)
	case KindTable:
		kind := "Tabla"
		if n.View {
			kind = "Vista"
		}
		where := n.ConnName
		if n.Database != "" {
			where += " " + theme.GlyphArrow + " " + n.Database
		}
		l = append(l,
			t.Title.Render(n.Name),
			t.Muted.Render(kind)+t.Faint.Render("  "+theme.GlyphDot+"  "+where),
			"",
		)
		help := theme.GlyphEnter + " abre sus filas; e edita su estructura (columnas, índices y relaciones)."
		if n.View {
			help = theme.GlyphEnter + " abre sus filas."
		}
		l = append(l, wrap(t.Faint.Render, help, w)...)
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
	l = append(l, m.statusLines(n.Name, c, w)...)
	l = append(l, "")
	if c.File != "" {
		l = append(l, m.kv("Archivo", t.Text.Render(c.File)))
	} else {
		server := c.Host
		if c.Port != 0 {
			server += ":" + strconv.Itoa(c.Port)
		}
		l = append(l,
			m.kv("Servidor", orMuted(m, server, "sin indicar")),
			m.kv("Base", orMuted(m, c.Database, "ninguna: se listan todas")),
			m.kv("Usuario", orMuted(m, c.User, "sin indicar")),
		)
		pw := t.Muted.Render("se pedirá al conectar")
		if c.PasswordFrom != "" {
			pw = t.Text.Render(c.PasswordFrom)
		} else if m.vault != nil {
			if hasDB, _ := m.vault.Has(n.Name); hasDB {
				pw = t.Success.Render("guardada en la bóveda")
			}
		}
		l = append(l, m.kv("Contraseña", pw))
	}
	if c.SSH != "" {
		l = append(l, m.kv("Túnel SSH", t.Info.Render(theme.GlyphTunnel+" ")+t.Text.Render(c.SSH)))
		key := t.Muted.Render("agente o llaves de ~/.ssh")
		if c.SSHKey != "" {
			key = t.Text.Render(c.SSHKey)
		}
		l = append(l, m.kv("Llave SSH", key))
		pw := t.Muted.Render("se pide si el servidor la necesita")
		if c.SSHPasswordFrom != "" {
			pw = t.Text.Render(c.SSHPasswordFrom)
		} else if m.vault != nil {
			if _, hasSSH := m.vault.Has(n.Name); hasSSH {
				pw = t.Success.Render("guardada en la bóveda")
			}
		}
		l = append(l, m.kv("Clave SSH", pw))
	}
	mode := t.Text.Render("lectura y escritura")
	switch {
	case c.ReadOnly:
		mode = t.Warn.Render("solo lectura")
	case c.Production:
		mode = t.Danger.Render("producción") + t.Muted.Render(" · confirma antes de guardar")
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
	return l
}

// statusLines describe el estado de la conexión: sin conectar, conectando,
// conectada (servidor, versión, tiempo) o el error con una sugerencia.
func (m *Model) statusLines(name string, c *Conn, w int) []string {
	t := m.th
	st, ok := m.conns[name]
	if c.Err != nil && (!ok || st.status != statusConnected) {
		out := []string{t.Danger.Render(theme.GlyphError + " No se puede leer su configuración")}
		return append(out, wrap(t.Muted.Render, errText(c.Err), w)...)
	}
	if !ok {
		return []string{t.Faint.Render(theme.GlyphConnOff + " Sin conectar")}
	}
	switch st.status {
	case statusConnecting:
		return []string{t.Accent.Render(theme.Spin(m.now.Sub(st.since))) + t.Text.Render(" Conectando…")}
	case statusConnected:
		s := st.sess
		out := []string{
			t.Success.Render(theme.GlyphConn+" Conectada") + t.Faint.Render("  "+theme.GlyphDot+"  ") +
				t.Text.Render(s.Server.Flavor+" "+s.Server.Version) +
				t.Faint.Render("  "+theme.GlyphDot+"  "+latency(s.Latency)),
		}
		if s.Tunnel != nil {
			out = append(out, t.Info.Render(theme.GlyphTunnel)+t.Faint.Render(" por túnel SSH "+theme.GlyphDot+" "+s.Tunnel.Server()+" "+theme.GlyphLink+" "+s.Tunnel.Remote()))
		}
		if st.dbs != nil {
			out = append(out, t.Faint.Render(plural(len(st.dbs), "base", "bases")+" "+theme.GlyphDot+" abierta "+ago(s.OpenedAt, m.now)))
		}
		return out
	case statusFailed:
		out := []string{t.Danger.Render(theme.GlyphError + " No se pudo conectar")}
		out = append(out, wrap(t.Muted.Render, errText(st.err), w)...)
		if h := hintOf(st.err); h != "" {
			out = append(out, wrap(t.Info.Render, h, w)...)
		}
		return out
	}
	return []string{t.Faint.Render(theme.GlyphConnOff + " Sin conectar")}
}

func (m *Model) dbDetail(n *Node, w int) []string {
	t := m.th
	l := []string{
		t.Title.Render(n.Name),
		t.Muted.Render("Base de datos") + t.Faint.Render("  "+theme.GlyphDot+"  "+n.ConnName),
		"",
	}
	st := m.state(n.ConnName)
	switch {
	case st.loading[n.Database]:
		l = append(l, t.Accent.Render(theme.Spin(m.now.Sub(st.since)))+t.Text.Render(" Leyendo tablas…"))
	case st.tableErr[n.Database] != nil:
		l = append(l, t.Danger.Render(theme.GlyphError+" No se pudieron leer las tablas"))
		l = append(l, wrap(t.Muted.Render, errText(st.tableErr[n.Database]), w)...)
	case st.tables[n.Database] != nil:
		tables, views := 0, 0
		for _, x := range st.tables[n.Database] {
			if x.Kind == driver.KindView {
				views++
			} else {
				tables++
			}
		}
		l = append(l, m.kv("Tablas", t.Text.Render(strconv.Itoa(tables))), m.kv("Vistas", t.Text.Render(strconv.Itoa(views))))
	default:
		l = append(l, t.Faint.Render(theme.GlyphEnter+" para ver sus tablas"))
	}
	if st.sess != nil && st.sess.DefaultDatabase() == n.Database {
		l = append(l, "", t.Faint.Render("Es la base con la que se abre la conexión."))
	}
	return l
}

func orMuted(m *Model, v, empty string) string {
	if v == "" {
		return m.th.Muted.Render(empty)
	}
	return m.th.Text.Render(v)
}

func latency(d time.Duration) string {
	if d < time.Millisecond {
		return "<1 ms"
	}
	return strconv.FormatFloat(float64(d.Microseconds())/1000, 'f', 1, 64) + " ms"
}

// hintOf sugiere qué revisar según el error.
func hintOf(err error) string {
	var se *session.Error
	if errors.As(err, &se) {
		return se.Target.Hint(err)
	}
	return session.Hint(err)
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
