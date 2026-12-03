// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package home

import (
	"net/url"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Abdiel130/sqlark/internal/theme"
	"github.com/Abdiel130/sqlark/internal/tui/fx"
)

// modal es una ventana flotante. update devuelve true cuando la ventana se
// cierra; para pasar a otra ventana basta con asignar m.modal.
type modal interface {
	update(m *Model, k tea.KeyPressMsg) (done bool)
	view(m *Model) (title string, body []string, width int)
	hints(m *Model) string
	animating(m *Model) bool
}

// overlay apaga la pantalla y pone encima la ventana como tarjeta: fondo
// elevado, el horizonte de marca como borde superior y sin marcos laterales.
func (m *Model) overlay(bg []string) []string {
	title, body, cw := m.modal.view(m)
	cw = min(cw, m.w-4)
	p := m.th.P
	inner := cw - 4
	var lines []string
	lines = append(lines,
		fx.HeaderHorizon.Line(cw, p),
		"",
		"  "+m.th.Title.Render(title),
		"",
	)
	for _, l := range body {
		lines = append(lines, "  "+fx.PadRight(l, inner))
	}
	lines = append(lines, "", "  "+m.modal.hints(m), "")
	for i, l := range lines {
		lines[i] = fx.Fill(l, p.Surface, cw)
	}
	x := (m.w - cw) / 2
	y := max((m.h-len(lines))/2-1, 2)
	return fx.Overlay(fx.Dim(bg, p.Line), strings.Join(lines, "\n"), x, y)
}

// --- Campo de texto ----------------------------------------------------------

type field struct {
	label, value, placeholder string
}

// edit aplica una tecla al campo; devuelve true si la usó.
func (f *field) edit(k tea.KeyPressMsg) bool {
	switch k.String() {
	case "backspace":
		if r := []rune(f.value); len(r) > 0 {
			f.value = string(r[:len(r)-1])
		}
		return true
	case "ctrl+u":
		f.value = ""
		return true
	}
	if k.Text != "" && k.Mod == 0 || k.Text != "" && k.String() == k.Text {
		f.value += k.Text
		return true
	}
	return false
}

func (f *field) view(m *Model, focused bool, w int) string {
	t := m.th
	var s string
	switch {
	case f.value == "" && focused:
		s = t.Accent.Render(theme.GlyphCaret) + t.Faint.Render(f.placeholder)
	case f.value == "":
		s = t.Faint.Render(f.placeholder)
	case focused:
		s = t.Bright.Render(f.value) + t.Accent.Render(theme.GlyphCaret)
	default:
		s = t.Text.Render(f.value)
	}
	bg := t.P.Ink
	if focused {
		bg = t.P.Raised
	}
	return fx.Fill(" "+s, bg, w)
}

// --- Agregar -----------------------------------------------------------------

type addOption struct{ key, title, desc string }

var addOptions = []addOption{
	{"p", "Carpeta de proyectos", "detecta las conexiones del .env de cada subcarpeta"},
	{"n", "Conexión manual", "URL, archivo SQLite o datos sueltos"},
	{"g", "Grupo", "para ordenar conexiones a tu manera"},
}

type addMenu struct{ cur int }

func newAddMenu() *addMenu { return &addMenu{} }

func (a *addMenu) update(m *Model, k tea.KeyPressMsg) bool {
	key := k.String()
	switch key {
	case "esc", "q":
		return true
	case "up", "k":
		a.cur = (a.cur + len(addOptions) - 1) % len(addOptions)
		return false
	case "down", "j", "tab":
		a.cur = (a.cur + 1) % len(addOptions)
		return false
	case "enter":
		key = addOptions[a.cur].key
	}
	switch key {
	case "p":
		m.modal = newScanModal()
	case "n":
		m.modal = newConnForm(m)
	case "g":
		m.modal = newGroupForm()
	}
	return false
}

func (a *addMenu) view(m *Model) (string, []string, int) {
	t := m.th
	var body []string
	for i, o := range addOptions {
		key := t.KeyCap(o.key)
		title := t.Text.Render(o.title)
		if i == a.cur {
			key = t.Pill(o.key, t.P.Amber)
			title = t.Bright.Render(o.title)
		}
		body = append(body, key+"  "+title, "     "+t.Muted.Render(o.desc))
		if i < len(addOptions)-1 {
			body = append(body, "")
		}
	}
	return "Agregar", body, 64
}

func (a *addMenu) hints(m *Model) string {
	return m.th.Hints("↑↓", "elegir", theme.GlyphEnter, "abrir", "esc", "cerrar")
}

func (a *addMenu) animating(*Model) bool { return false }

// --- Revisar carpeta ---------------------------------------------------------

const scanStep = 140 * time.Millisecond

type scanModal struct {
	path    field
	started time.Time // cero: todavía se escribe la ruta
	entries []scanEntry
	pick    map[int]bool
	cur     int
}

func newScanModal() *scanModal {
	return &scanModal{path: field{value: "~/codigo", placeholder: "~/ruta/a/tus/proyectos"}}
}

func (s *scanModal) scanning(m *Model) bool {
	return !s.started.IsZero() && m.now.Sub(s.started) < time.Duration(len(s.entries))*scanStep+250*time.Millisecond
}

// selectable son las subcarpetas que se pueden agregar.
func (s *scanModal) selectable() []int {
	var out []int
	for i, e := range s.entries {
		if len(e.conns) > 0 && !e.already {
			out = append(out, i)
		}
	}
	return out
}

func (s *scanModal) update(m *Model, k tea.KeyPressMsg) bool {
	if k.String() == "esc" {
		return true
	}
	if s.started.IsZero() {
		if k.String() == "enter" && strings.TrimSpace(s.path.value) != "" {
			s.started = m.now
			s.entries = demoScan(s.path.value)
			s.pick = map[int]bool{}
			for _, i := range s.selectable() {
				s.pick[i] = true
			}
			return false
		}
		s.path.edit(k)
		return false
	}
	if s.scanning(m) {
		return false
	}
	sel := s.selectable()
	switch k.String() {
	case "up", "k":
		s.cur = max(s.cur-1, 0)
	case "down", "j":
		s.cur = min(s.cur+1, len(sel)-1)
	case "space":
		if len(sel) > 0 {
			s.pick[sel[s.cur]] = !s.pick[sel[s.cur]]
		}
	case "enter":
		s.commit(m)
		return true
	}
	return false
}

func (s *scanModal) commit(m *Model) {
	name := strings.TrimRight(s.path.value, "/")
	folder := &Node{Kind: KindFolder, Name: name, Path: name, Open: true, ScannedAt: "justo ahora"}
	conns := 0
	for i, e := range s.entries {
		switch {
		case e.already:
		case len(e.conns) == 0:
			folder.Omitted = append(folder.Omitted, e.name)
		case s.pick[i]:
			folder.Children = append(folder.Children, project(e.name, name, e.conns...))
			conns += len(e.conns)
		}
	}
	if len(folder.Children) == 0 {
		m.notify("No se agregó nada", toastWarn)
		return
	}
	m.ws.Folders = append(m.ws.Folders, folder)
	m.ws.link()
	m.glow(folder)
	m.refresh(folder)
	m.notify("Se agregaron "+plural(len(folder.Children), "proyecto", "proyectos")+" y "+
		plural(conns, "conexión", "conexiones"), toastOK)
}

func (s *scanModal) view(m *Model) (string, []string, int) {
	t := m.th
	const w = 72
	inner := w - 4
	if s.started.IsZero() {
		return "Agregar carpeta de proyectos", []string{
			t.Muted.Render("Ruta de la carpeta"),
			s.path.view(m, true, inner),
			"",
			t.Faint.Render("Se revisa cada subcarpeta (un nivel). Las que tienen .env se"),
			t.Faint.Render("agregan como proyecto con sus conexiones; las demás se omiten."),
		}, w
	}

	elapsed := m.now.Sub(s.started)
	shown := min(int(elapsed/scanStep)+1, len(s.entries))
	var body []string
	if s.scanning(m) {
		k := fx.Clamp(float64(elapsed) / float64(time.Duration(len(s.entries))*scanStep))
		// Barrido: el brillo del horizonte recorre la barra de izquierda a derecha.
		bar := fx.Horizon{Anchor: k, Spread: 0.12, Reach: 1}.Line(inner, t.P)
		body = append(body, t.Muted.Render("Revisando ")+t.Text.Render(s.path.value)+t.Muted.Render("…"), bar, "")
	} else {
		found := len(s.selectable())
		body = append(body,
			t.Text.Render(strconv.Itoa(found)+" de "+strconv.Itoa(len(s.entries))+" subcarpetas tienen conexiones nuevas"),
			t.Faint.Render(s.path.value), "")
	}
	sel := s.selectable()
	for i := range shown {
		e := s.entries[i]
		focused := !s.scanning(m) && len(sel) > 0 && sel[s.cur] == i
		body = append(body, s.entryLine(m, i, e, focused, inner))
	}
	for range len(s.entries) - shown {
		body = append(body, "")
	}
	body = append(body, "", t.Faint.Render("Solo agrega: nunca modifica ni borra tus carpetas o archivos."))
	return "Agregar carpeta de proyectos", body, w
}

func (s *scanModal) entryLine(m *Model, i int, e scanEntry, focused bool, w int) string {
	t := m.th
	p := t.P
	cursor := " "
	if focused {
		cursor = t.Accent.Render(theme.GlyphCursor)
	}
	name := fx.PadRight(e.name, 18)
	switch {
	case e.already:
		return cursor + "  " + t.Faint.Render(name+"ya está en sqlark "+theme.GlyphDot+" se omite")
	case len(e.conns) == 0:
		return cursor + "  " + t.Faint.Render(name+"sin .env "+theme.GlyphDot+" se omite")
	}
	box := theme.Fg(p.Faint).Render(theme.GlyphBoxOff)
	if s.pick[i] {
		box = t.Accent.Render(theme.GlyphBoxOn)
	}
	nameSt := t.Text
	if focused {
		nameSt = t.Bright
	}
	dots := ""
	for _, c := range e.conns {
		dots += theme.Fg(p.Engine(c.Conn.Driver)).Render(theme.GlyphConn)
	}
	line := cursor + box + " " + nameSt.Render(name) + t.Muted.Render(fx.PadRight(plural(len(e.conns), "conexión", "conexiones"), 14)) + dots
	if focused {
		return fx.Fill(line, p.Raised, w)
	}
	return line
}

func (s *scanModal) hints(m *Model) string {
	switch {
	case s.started.IsZero():
		return m.th.Hints(theme.GlyphEnter, "revisar", "esc", "cancelar")
	case s.scanning(m):
		return m.th.Hints("esc", "cancelar")
	}
	return m.th.Hints("space", "marcar", theme.GlyphEnter, "agregar las marcadas", "esc", "cancelar")
}

func (s *scanModal) animating(m *Model) bool { return s.scanning(m) }

// --- Conexión manual ---------------------------------------------------------

var formDrivers = []string{"mysql", "mariadb", "sqlite"}

type connForm struct {
	name, target, password field
	driver, group          int // índices de formDrivers y de los grupos (0 = sin grupo)
	focus                  int
	err                    string
}

const (
	fName = iota
	fDriver
	fTarget
	fPassword
	fGroup
	fCount
)

func newConnForm(m *Model) *connForm {
	return &connForm{
		name:     field{placeholder: "por ejemplo: ventas-local"},
		target:   field{placeholder: "mysql://usuario@host:3306/base"},
		password: field{placeholder: "nombre de la variable, p. ej. DB_PASSWORD"},
	}
}

func (f *connForm) sqlite() bool { return formDrivers[f.driver] == "sqlite" }

func (f *connForm) next(d int) {
	for {
		f.focus = (f.focus + d + fCount) % fCount
		if !(f.sqlite() && f.focus == fPassword) {
			return
		}
	}
}

func (f *connForm) update(m *Model, k tea.KeyPressMsg) bool {
	switch k.String() {
	case "esc":
		return true
	case "tab", "down":
		f.next(1)
		return false
	case "shift+tab", "up":
		f.next(-1)
		return false
	case "ctrl+s":
		return f.save(m)
	case "enter":
		if f.focus == fGroup {
			return f.save(m)
		}
		f.next(1)
		return false
	case "left", "right":
		d := 1
		if k.String() == "left" {
			d = -1
		}
		switch f.focus {
		case fDriver:
			f.driver = (f.driver + d + len(formDrivers)) % len(formDrivers)
			f.target.placeholder = "mysql://usuario@host:3306/base"
			if f.sqlite() {
				f.target.placeholder = "~/datos/app.sqlite"
			} else if formDrivers[f.driver] == "mariadb" {
				f.target.placeholder = "mariadb://usuario@host:3306/base"
			}
		case fGroup:
			n := len(m.ws.Groups) + 1
			f.group = (f.group + d + n) % n
		}
		return false
	}
	switch f.focus {
	case fName:
		f.name.edit(k)
	case fTarget:
		f.target.edit(k)
	case fPassword:
		f.password.edit(k)
	}
	return false
}

func (f *connForm) save(m *Model) bool {
	name := strings.TrimSpace(f.name.value)
	target := strings.TrimSpace(f.target.value)
	switch {
	case name == "":
		f.err, f.focus = "Ponle un nombre a la conexión", fName
		return false
	case target == "":
		f.err, f.focus = "Falta la URL o el archivo", fTarget
		return false
	}
	c := &Conn{Driver: formDrivers[f.driver], LastUsed: "nunca"}
	if f.sqlite() {
		c.File = target
	} else {
		u, err := url.Parse(target)
		if err != nil || u.Host == "" {
			f.err, f.focus = "La URL debe verse como "+f.target.placeholder, fTarget
			return false
		}
		if _, set := u.User.Password(); set {
			f.err, f.focus = "Quita la contraseña de la URL: indica abajo de dónde leerla", fTarget
			return false
		}
		c.Host, c.User, c.Database = u.Hostname(), u.User.Username(), strings.TrimPrefix(u.Path, "/")
		c.Port, _ = strconv.Atoi(u.Port())
		if c.Port == 0 {
			c.Port = 3306
		}
		if v := strings.TrimSpace(f.password.value); v != "" {
			c.PasswordFrom = "variable " + v
		}
	}
	n := &Node{Kind: KindConn, Name: name, Conn: c}
	var group *Node
	if f.group > 0 {
		group = m.ws.Groups[f.group-1]
	}
	m.ws.Move(n, group)
	m.glow(n)
	m.refresh(n)
	m.notify("Conexión "+name+" agregada", toastOK)
	return true
}

func (f *connForm) view(m *Model) (string, []string, int) {
	t := m.th
	const w = 70
	inner := w - 4
	label := func(i int, s string) string {
		if f.focus == i {
			return t.Accent.Render(s)
		}
		return t.Muted.Render(s)
	}
	choice := func(i int, val string, col theme.RGB) string {
		arrows := t.Faint
		if f.focus == i {
			arrows = t.Accent
		}
		return arrows.Render("‹ ") + theme.Fg(col).Bold(f.focus == i).Render(val) + arrows.Render(" ›")
	}
	group := "Sin grupo"
	if f.group > 0 && f.group <= len(m.ws.Groups) {
		group = m.ws.Groups[f.group-1].Name
	}
	targetLabel := "URL"
	if f.sqlite() {
		targetLabel = "Archivo"
	}
	drv := formDrivers[f.driver]
	body := []string{
		label(fName, "Nombre"), f.name.view(m, f.focus == fName, inner), "",
		label(fDriver, "Motor") + "    " + choice(fDriver, engineName(drv), t.P.Engine(drv)), "",
		label(fTarget, targetLabel), f.target.view(m, f.focus == fTarget, inner), "",
	}
	if !f.sqlite() {
		body = append(body,
			label(fPassword, "Contraseña desde")+t.Faint.Render("  variable de entorno "+theme.GlyphDot+" nunca se guarda"),
			f.password.view(m, f.focus == fPassword, inner), "")
	}
	body = append(body, label(fGroup, "Grupo")+"    "+choice(fGroup, group, t.P.Text))
	if f.err != "" {
		body = append(body, "", t.Danger.Render(f.err))
	}
	return "Nueva conexión", body, w
}

func (f *connForm) hints(m *Model) string {
	return m.th.Hints("tab", "siguiente", "←→", "elegir", "ctrl+s", "guardar", "esc", "cancelar")
}

func (f *connForm) animating(*Model) bool { return false }

// --- Grupo -------------------------------------------------------------------

type groupForm struct {
	name field
	then *Node // conexión que se mueve al grupo nuevo, si se abrió desde «mover»
	err  string
}

func newGroupForm() *groupForm {
	return &groupForm{name: field{placeholder: "por ejemplo: Producción"}}
}

func (g *groupForm) update(m *Model, k tea.KeyPressMsg) bool {
	switch k.String() {
	case "esc":
		return true
	case "enter":
		name := strings.TrimSpace(g.name.value)
		if name == "" {
			g.err = "Escribe un nombre"
			return false
		}
		for _, x := range m.ws.Groups {
			if strings.EqualFold(x.Name, name) {
				g.err = "Ya hay un grupo con ese nombre"
				return false
			}
		}
		grp := &Node{Kind: KindGroup, Name: name, Open: true}
		m.ws.Groups = append(m.ws.Groups, grp)
		m.glow(grp)
		if g.then != nil {
			m.ws.Move(g.then, grp)
			m.refresh(g.then)
			m.notify(g.then.Name+" "+theme.GlyphArrow+" "+name, toastOK)
			return true
		}
		m.ws.link()
		m.refresh(grp)
		m.notify("Grupo "+name+" creado · usa m sobre una conexión para moverla aquí", toastOK)
		return true
	}
	g.name.edit(k)
	g.err = ""
	return false
}

func (g *groupForm) view(m *Model) (string, []string, int) {
	t := m.th
	body := []string{t.Muted.Render("Nombre"), g.name.view(m, true, 46)}
	if g.then != nil {
		body = append(body, "", t.Faint.Render(g.then.Name+" se moverá a este grupo."))
	}
	if g.err != "" {
		body = append(body, "", t.Danger.Render(g.err))
	}
	return "Nuevo grupo", body, 50
}

func (g *groupForm) hints(m *Model) string {
	return m.th.Hints(theme.GlyphEnter, "crear", "esc", "cancelar")
}

func (g *groupForm) animating(*Model) bool { return false }

// --- Mover a grupo -----------------------------------------------------------

type movePicker struct {
	conn *Node
	cur  int // 0..len(grupos)-1 grupos, luego «sin grupo» y «nuevo grupo»
}

func newMovePicker(m *Model, conn *Node) *movePicker {
	return &movePicker{conn: conn}
}

func (p *movePicker) options(m *Model) int { return len(m.ws.Groups) + 2 }

func (p *movePicker) update(m *Model, k tea.KeyPressMsg) bool {
	n := p.options(m)
	switch k.String() {
	case "esc", "q":
		return true
	case "up", "k":
		p.cur = (p.cur + n - 1) % n
	case "down", "j", "tab":
		p.cur = (p.cur + 1) % n
	case "enter":
		switch {
		case p.cur < len(m.ws.Groups):
			g := m.ws.Groups[p.cur]
			if p.conn.parent == g {
				return true
			}
			m.ws.Move(p.conn, g)
			m.notify(p.conn.Name+" "+theme.GlyphArrow+" "+g.Name, toastOK)
		case p.cur == len(m.ws.Groups):
			if p.conn.parent == nil {
				return true
			}
			m.ws.Move(p.conn, nil)
			m.notify(p.conn.Name+" "+theme.GlyphArrow+" sin grupo", toastOK)
		default:
			g := newGroupForm()
			g.then = p.conn
			m.modal = g
			return false
		}
		m.glow(p.conn)
		m.refresh(p.conn)
		return true
	}
	return false
}

func (p *movePicker) view(m *Model) (string, []string, int) {
	t := m.th
	var body []string
	item := func(i int, label, note string) {
		cur := " "
		st := t.Text
		if i == p.cur {
			cur, st = t.Accent.Render(theme.GlyphCursor), t.Bright
		}
		body = append(body, cur+" "+st.Render(label)+t.Faint.Render(note))
	}
	for i, g := range m.ws.Groups {
		note := "  " + strconv.Itoa(g.Conns())
		if p.conn.parent == g {
			note += "  " + theme.GlyphDot + " aquí está"
		}
		item(i, g.Name, note)
	}
	body = append(body, "")
	note := ""
	if p.conn.parent == nil {
		note = "  " + theme.GlyphDot + " aquí está"
	}
	item(len(m.ws.Groups), "Sin grupo", note)
	item(len(m.ws.Groups)+1, "+ Nuevo grupo…", "")
	if p.conn.Conn != nil && p.conn.Conn.EnvFile != "" {
		body = append(body, "", t.Faint.Render("Sale de su proyecto; su origen (.env) se conserva."))
	}
	return "Mover " + p.conn.Name + " a…", body, 54
}

func (p *movePicker) hints(m *Model) string {
	return m.th.Hints("↑↓", "elegir", theme.GlyphEnter, "mover", "esc", "cancelar")
}

func (p *movePicker) animating(*Model) bool { return false }

// --- Ayuda -------------------------------------------------------------------

type helpModal struct{}

func (helpModal) update(_ *Model, k tea.KeyPressMsg) bool {
	switch k.String() {
	case "esc", "?", "q", "enter":
		return true
	}
	return false
}

func (helpModal) view(m *Model) (string, []string, int) {
	t := m.th
	sec := func(s string) string { return t.Section.Render(s) }
	row := func(k, d string) string { return t.Key.Render(fx.PadRight(k, 10)) + t.Muted.Render(d) }
	left := []string{
		sec("MOVERSE"),
		row("↑↓ jk", "subir y bajar"),
		row("→ l", "abrir / entrar"),
		row("← h", "cerrar / ir al padre"),
		row("inicio fin", "primera / última"),
		row("/", "buscar (letras en orden)"),
		row("esc", "limpiar la búsqueda"),
	}
	right := []string{
		sec("ACCIONES"),
		row(theme.GlyphEnter, "conectar / abrir"),
		row("a", "agregar…"),
		row("p", "carpeta de proyectos"),
		row("n", "conexión manual"),
		row("g", "grupo nuevo"),
		row("m", "mover a grupo"),
		row("r", "revisar carpeta de nuevo"),
	}
	var body []string
	for i := range max(len(left), len(right)) {
		l, r := "", ""
		if i < len(left) {
			l = left[i]
		}
		if i < len(right) {
			r = right[i]
		}
		body = append(body, fx.PadRight(l, 34)+r)
	}
	body = append(body, "", row("?", "esta ayuda")+"      "+row("q", "salir"))
	return "Atajos", body, 76
}

func (helpModal) hints(m *Model) string { return m.th.Hints("esc", "cerrar") }

func (helpModal) animating(*Model) bool { return false }
