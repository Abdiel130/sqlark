// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package home

import (
	"errors"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Abdiel130/sqlark/internal/config"
	"github.com/Abdiel130/sqlark/internal/session"
	"github.com/Abdiel130/sqlark/internal/theme"
	"github.com/Abdiel130/sqlark/internal/tui/fx"
	"github.com/Abdiel130/sqlark/internal/tunnel"
)

// modal es una ventana flotante. update devuelve true cuando la ventana se
// cierra (y una tarea, si hay); para pasar a otra ventana basta con asignar
// m.modal.
type modal interface {
	update(m *Model, k tea.KeyPressMsg) (done bool, cmd tea.Cmd)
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
	value, placeholder string
	secret             bool // contraseña: se muestran puntos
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
	shown := f.value
	if f.secret {
		shown = strings.Repeat("•", len([]rune(f.value)))
	}
	var s string
	switch {
	case f.value == "" && focused:
		s = t.Accent.Render(theme.GlyphCaret) + t.Faint.Render(f.placeholder)
	case f.value == "":
		s = t.Faint.Render(f.placeholder)
	case focused:
		s = t.Bright.Render(shown) + t.Accent.Render(theme.GlyphCaret)
	default:
		s = t.Text.Render(shown)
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
	{"n", "Conexión manual", "motor, servidor, usuario… campo por campo"},
	{"g", "Grupo", "para ordenar conexiones a tu manera"},
}

type addMenu struct{ cur int }

func newAddMenu() *addMenu { return &addMenu{} }

func (a *addMenu) update(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	key := k.String()
	switch key {
	case "esc", "q":
		return true, nil
	case "up", "k":
		a.cur = (a.cur + len(addOptions) - 1) % len(addOptions)
		return false, nil
	case "down", "j", "tab":
		a.cur = (a.cur + 1) % len(addOptions)
		return false, nil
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
	return false, nil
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

const scanStep = 90 * time.Millisecond

// scanEntry es una subcarpeta encontrada al revisar una carpeta de proyectos.
type scanEntry struct {
	project config.Project
	fresh   int  // conexiones que aún no están en sqlark
	already bool // todas sus conexiones ya están: se omite para no duplicar
	ignored bool // el usuario la quitó antes
}

type scanModal struct {
	path    field
	started time.Time // cero: todavía se escribe la ruta
	waiting bool      // la revisión corre en segundo plano
	err     string
	entries []scanEntry
	pick    map[int]bool
	cur     int
	result  scannedMsg
}

func newScanModal() *scanModal {
	return &scanModal{path: field{placeholder: "~/ruta/a/tus/proyectos"}}
}

func (s *scanModal) revealing(m *Model) bool {
	return !s.started.IsZero() && !s.waiting &&
		m.now.Sub(s.started) < time.Duration(len(s.entries))*scanStep+200*time.Millisecond
}

// selectable son las subcarpetas que se pueden agregar.
func (s *scanModal) selectable() []int {
	var out []int
	for i, e := range s.entries {
		if e.fresh > 0 && !e.ignored {
			out = append(out, i)
		}
	}
	return out
}

func (s *scanModal) update(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	if k.String() == "esc" {
		return true, nil
	}
	if s.started.IsZero() || s.err != "" {
		if k.String() == "enter" && strings.TrimSpace(s.path.value) != "" {
			path := strings.TrimSpace(s.path.value)
			if i := m.file.FolderIndex(path); i >= 0 {
				s.err = "Esa carpeta ya está en sqlark: usa r sobre ella para revisarla de nuevo"
				return false, nil
			}
			s.started, s.waiting, s.err = m.now, true, ""
			return false, scanCmd(path, false)
		}
		if s.path.edit(k) {
			s.err, s.started = "", time.Time{}
		}
		return false, nil
	}
	if s.waiting || s.revealing(m) {
		return false, nil
	}
	sel := s.selectable()
	switch k.String() {
	case "up", "k":
		s.cur = max(s.cur-1, 0)
	case "down", "j":
		s.cur = min(s.cur+1, max(len(sel)-1, 0))
	case "space":
		if len(sel) > 0 {
			s.pick[sel[s.cur]] = !s.pick[sel[s.cur]]
		}
	case "enter":
		s.commit(m)
		return true, nil
	}
	return false, nil
}

// done recibe el resultado de la revisión.
func (s *scanModal) done(m *Model, msg scannedMsg) {
	s.waiting = false
	s.started = m.now
	if msg.err != nil {
		s.err = msg.err.Error()
		return
	}
	s.result = msg
	known := map[string]bool{}
	for _, c := range m.file.Connections {
		if k := c.EnvKey(); k != "" {
			known[k] = true
		}
	}
	s.entries = s.entries[:0]
	s.pick = map[int]bool{}
	for _, p := range msg.projects {
		e := scanEntry{project: p}
		for _, d := range p.Conns {
			if !known[d.Connection(msg.path, p).EnvKey()] {
				e.fresh++
			}
		}
		e.already = len(p.Conns) > 0 && e.fresh == 0
		s.entries = append(s.entries, e)
	}
	for _, i := range s.selectable() {
		s.pick[i] = true
	}
}

func (s *scanModal) commit(m *Model) {
	picked := map[string]bool{}
	for i, e := range s.entries {
		if s.pick[i] {
			picked[e.project.Name] = true
		}
	}
	if len(picked) == 0 {
		m.notify("No se agregó nada", toastWarn)
		return
	}
	var res config.ScanResult
	before := m.connNames()
	path := s.result.path
	ok := m.save(func(f *config.File) error {
		res = f.ApplyScan(path, s.result.projects, func(p config.Project) bool { return picked[p.Name] }, m.now)
		return nil
	})
	if !ok {
		return
	}
	id := folderID(path)
	m.open[id] = true
	m.glow(id)
	m.glowNew(before)
	m.rebuild(id)
	m.notify("Se agregaron "+plural(res.Projects, "proyecto", "proyectos")+" y "+
		plural(res.Connections, "conexión", "conexiones"), toastOK)
}

func (s *scanModal) view(m *Model) (string, []string, int) {
	t := m.th
	const w = 74
	inner := w - 4
	const title = "Agregar carpeta de proyectos"
	if s.started.IsZero() || s.err != "" {
		body := []string{
			t.Muted.Render("Ruta de la carpeta"),
			s.path.view(m, true, inner),
			"",
			t.Faint.Render("Se revisa cada subcarpeta (un nivel). Las que tienen .env se"),
			t.Faint.Render("agregan como proyecto con sus conexiones; las demás se omiten."),
		}
		if s.err != "" {
			body = append(body, "")
			body = append(body, wrap(t.Danger.Render, s.err, inner)...)
		}
		return title, body, w
	}

	var body []string
	switch {
	case s.waiting:
		k := fx.Clamp(float64(m.now.Sub(s.started)%time.Second) / float64(time.Second))
		bar := fx.Horizon{Anchor: k, Spread: 0.12, Reach: 1}.Line(inner, t.P)
		return title, []string{t.Muted.Render("Revisando ") + t.Text.Render(s.path.value) + t.Muted.Render("…"), bar}, w
	case len(s.entries) == 0:
		return title, []string{t.Text.Render("La carpeta no tiene subcarpetas"), t.Faint.Render(s.path.value)}, w
	}
	elapsed := m.now.Sub(s.started)
	shown := min(int(elapsed/scanStep)+1, len(s.entries))
	found := len(s.selectable())
	body = append(body,
		t.Text.Render(strconv.Itoa(found)+" de "+strconv.Itoa(len(s.entries))+" subcarpetas tienen conexiones nuevas"),
		t.Faint.Render(display(s.result.path)), "")

	// Solo se ven las que caben: la lista se desplaza con el cursor.
	maxRows := max(m.h-16, 4)
	sel := s.selectable()
	focusIdx := -1
	if len(sel) > 0 && !s.revealing(m) {
		focusIdx = sel[min(s.cur, len(sel)-1)]
	}
	first := 0
	if focusIdx >= maxRows {
		first = focusIdx - maxRows + 1
	}
	for i := first; i < min(shown, first+maxRows); i++ {
		body = append(body, s.entryLine(m, i, s.entries[i], i == focusIdx, inner))
	}
	if rest := len(s.entries) - (first + maxRows); rest > 0 && shown == len(s.entries) {
		body = append(body, t.Faint.Render("   … y "+plural(rest, "subcarpeta más", "subcarpetas más")))
	}
	body = append(body, "", t.Faint.Render("Solo agrega: nunca modifica ni borra tus carpetas o archivos."))
	return title, body, w
}

func (s *scanModal) entryLine(m *Model, i int, e scanEntry, focused bool, w int) string {
	t := m.th
	p := t.P
	cursor := " "
	if focused {
		cursor = t.Accent.Render(theme.GlyphCursor)
	}
	name := fx.PadRight(e.project.Name, 20)
	switch {
	case e.project.Err != nil:
		return cursor + "  " + t.Faint.Render(name) + t.Danger.Render(".env con errores "+theme.GlyphDot+" se omite")
	case e.ignored:
		return cursor + "  " + t.Faint.Render(name+"quitado antes "+theme.GlyphDot+" se omite")
	case e.already:
		return cursor + "  " + t.Faint.Render(name+"ya está en sqlark "+theme.GlyphDot+" se omite")
	case !e.project.HasEnv():
		return cursor + "  " + t.Faint.Render(name+"sin .env "+theme.GlyphDot+" se omite")
	case len(e.project.Conns) == 0:
		return cursor + "  " + t.Faint.Render(name+"sin conexiones en .env "+theme.GlyphDot+" se omite")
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
	for _, c := range e.project.Conns {
		dots += theme.Fg(p.Engine(c.Config.Driver)).Render(theme.GlyphConn)
	}
	line := cursor + box + " " + nameSt.Render(name) + t.Muted.Render(fx.PadRight(plural(e.fresh, "conexión", "conexiones"), 14)) + dots
	if focused {
		return fx.Fill(line, p.Raised, w)
	}
	return line
}

func (s *scanModal) hints(m *Model) string {
	switch {
	case s.started.IsZero() || s.err != "":
		return m.th.Hints(theme.GlyphEnter, "revisar", "esc", "cancelar")
	case s.waiting || s.revealing(m):
		return m.th.Hints("esc", "cancelar")
	}
	return m.th.Hints("space", "marcar", theme.GlyphEnter, "agregar las marcadas", "esc", "cancelar")
}

func (s *scanModal) animating(m *Model) bool { return s.waiting || s.revealing(m) }

// --- Contraseña --------------------------------------------------------------

// passwordModal pide la contraseña cuando el servidor rechaza la conexión, o
// la del servidor SSH cuando el túnel la pide. Solo vive en memoria mientras
// sqlark está abierto.
type passwordModal struct {
	conn  string
	pw    field
	wrong bool
	asked bool // se pide antes de conectar (no hubo rechazo)
	ssh   bool // es la contraseña SSH (o la frase de la llave)
	cr    creds
}

func newPasswordModal(conn string, err error, cr creds) *passwordModal {
	return &passwordModal{
		conn:  conn,
		pw:    field{secret: true, placeholder: "contraseña"},
		wrong: session.WrongPassword(err),
		asked: err == nil,
		cr:    cr,
	}
}

// newSSHPasswordModal pide la contraseña del servidor SSH o la frase de la
// llave.
func newSSHPasswordModal(conn string, err error, cr creds) *passwordModal {
	return &passwordModal{
		conn:  conn,
		pw:    field{secret: true, placeholder: "contraseña SSH o frase de la llave"},
		wrong: session.WrongSSHPassword(err),
		ssh:   true,
		cr:    cr,
	}
}

func (p *passwordModal) update(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	switch k.String() {
	case "esc":
		return true, nil
	case "enter":
		cr := p.cr
		if p.ssh {
			cr.sshPw, cr.hasSSHPw = p.pw.value, true
		} else {
			cr.pw, cr.hasPw = p.pw.value, true
		}
		return true, m.connect(p.conn, cr)
	}
	p.pw.edit(k)
	return false, nil
}

func (p *passwordModal) view(m *Model) (string, []string, int) {
	t := m.th
	const w = 62
	if p.ssh {
		return p.sshView(m, w)
	}
	var body []string
	who := ""
	if c, ok := m.file.Connection(p.conn); ok {
		if cfg, err := c.Config(); err == nil && cfg.User != "" {
			who = cfg.User + " en "
		}
	}
	body = append(body, t.Muted.Render("Contraseña de ")+t.Text.Render(who+p.conn), p.pw.view(m, true, w-4), "")
	vaultHint := "Se recuerda solo mientras sqlark esté abierto; nunca se guarda."
	vaultSaveHint := "Se recuerda solo mientras sqlark esté abierto; para no escribirla cada vez, indica en la conexión una variable o un comando."
	if m.vault != nil && m.vault.IsUnlocked() {
		vaultHint = "Al conectar se guardará cifrada en tu bóveda local."
		vaultSaveHint = "Al conectar se guardará cifrada en tu bóveda local para no pedirla de nuevo."
	}
	switch {
	case p.wrong:
		body = append(body, t.Danger.Render("El servidor rechazó la contraseña. Intenta de nuevo."))
	case p.asked:
		body = append(body, wrap(t.Faint.Render, "Déjala vacía si el usuario no tiene contraseña. "+vaultHint, w-4)...)
	default:
		body = append(body, wrap(t.Faint.Render, "El servidor pide contraseña. "+vaultSaveHint, w-4)...)
	}
	return "Contraseña", body, w
}

func (p *passwordModal) sshView(m *Model, w int) (string, []string, int) {
	t := m.th
	server := p.conn
	if c, ok := m.file.Connection(p.conn); ok && c.SSH != nil {
		server = c.SSH.String()
	}
	body := []string{
		t.Muted.Render("Contraseña SSH de ") + t.Text.Render(server) + t.Faint.Render("  "+theme.GlyphDot+"  "+p.conn),
		p.pw.view(m, true, w-4), "",
	}
	switch {
	case p.wrong:
		body = append(body, t.Danger.Render("El servidor SSH la rechazó. Intenta de nuevo."))
	case m.vault != nil && m.vault.IsUnlocked():
		body = append(body, wrap(t.Faint.Render, "El servidor SSH pide contraseña, o tu llave está cifrada y falta su frase. Al conectar se guardará cifrada en tu bóveda local.", w-4)...)
	default:
		body = append(body, wrap(t.Faint.Render, "El servidor SSH pide contraseña, o tu llave está cifrada y falta su frase. Se recuerda solo mientras sqlark esté abierto; para no escribirla, indica en la conexión una variable o un comando, o carga la llave en el agente.", w-4)...)
	}
	return "Túnel SSH", body, w
}

func (p *passwordModal) hints(m *Model) string {
	return m.th.Hints(theme.GlyphEnter, "conectar", "esc", "cancelar")
}

func (p *passwordModal) animating(*Model) bool { return false }

// --- Servidor SSH nuevo ------------------------------------------------------

// trustModal muestra la huella de un servidor SSH que sqlark no conoce y
// pregunta si se confía en él. Nunca se confía sin preguntar: un servidor
// desconocido puede ser alguien haciéndose pasar por el de verdad.
type trustModal struct {
	conn string
	hk   *tunnel.HostKeyError
	cr   creds
}

func newTrustModal(conn string, hk *tunnel.HostKeyError, cr creds) *trustModal {
	return &trustModal{conn: conn, hk: hk, cr: cr}
}

func (r *trustModal) update(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	switch k.String() {
	case "esc", "n":
		m.notify(r.conn+": no se conectó; el servidor SSH no es de confianza", toastInfo)
		return true, nil
	case "s", "y":
		if err := r.hk.Trust(); err != nil {
			m.fail(r.conn, errors.New("no se pudo guardar el servidor en "+display(r.hk.File)+": "+err.Error()))
			return true, nil
		}
		m.notify("Servidor SSH "+r.hk.Address+" agregado a "+display(r.hk.File), toastOK)
		return true, m.connect(r.conn, r.cr)
	}
	return false, nil
}

func (r *trustModal) view(m *Model) (string, []string, int) {
	t := m.th
	const w = 70
	body := []string{
		t.Muted.Render("sqlark no conoce el servidor SSH de ") + t.Text.Render(r.conn) + t.Muted.Render(":"),
		t.Text.Render(r.hk.Address), "",
		m.kv("Llave", t.Text.Render(r.hk.KeyType())),
		m.kv("Huella", t.Warn.Render(r.hk.Fingerprint())), "",
	}
	body = append(body, wrap(t.Faint.Render, "Compárala con la que te dé quien administra el servidor. Si no coincide, alguien podría estar haciéndose pasar por él: no confíes. Al confiar se guarda en "+display(r.hk.File)+".", w-4)...)
	return theme.GlyphWarn + " Servidor SSH nuevo", body, w
}

func (r *trustModal) hints(m *Model) string {
	return m.th.Hints("s", "confiar y conectar", "esc", "cancelar")
}

func (r *trustModal) animating(*Model) bool { return false }

// --- Quitar ------------------------------------------------------------------

// removeConfirm pide confirmar antes de quitar algo de sqlark. Nunca borra
// bases de datos ni archivos.
type removeConfirm struct {
	title string
	lines []string
	apply func(f *config.File) error
	after func(m *Model)
}

func newRemoveConfirm(n *Node) modal {
	r := &removeConfirm{}
	switch n.Kind {
	case KindConn:
		name := n.Name
		r.title = "Quitar " + name
		r.lines = []string{"La conexión se quita de sqlark.", "La base de datos y sus archivos no se tocan."}
		if n.Conn != nil && n.Conn.EnvFile != "" {
			r.lines = append(r.lines, "", "Sale de "+n.Conn.EnvFile+": revisar la carpeta de nuevo puede volver a agregarla.")
		}
		r.apply = func(f *config.File) error { return f.RemoveConnection(name) }
		r.after = func(m *Model) {
			_ = m.mgr.Forget(name)
			delete(m.conns, name)
			m.updateFavorites(func(p *config.Prefs) { delete(p.Favorites, name) })
			if m.vault != nil && m.vault.IsUnlocked() {
				_ = m.vault.Delete(name)
			}
		}
	case KindGroup:
		name := n.Name
		r.title = "Quitar el grupo " + name
		r.lines = []string{"Sus " + plural(n.Conns(), "conexión pasa", "conexiones pasan") + " a «Sin grupo»; no se borra ninguna."}
		r.apply = func(f *config.File) error { return f.RemoveGroup(name) }
	case KindFolder:
		path := n.FolderPath
		r.title = "Quitar " + n.Name
		r.lines = []string{
			"La carpeta y las conexiones de sus proyectos se quitan de sqlark.",
			"Las que moviste a un grupo se quedan. Tus archivos no se tocan.",
		}
		r.apply = func(f *config.File) error { return f.RemoveFolder(path) }
	case KindProject:
		folder, project := n.parent.FolderPath, n.Name
		r.title = "Quitar el proyecto " + project
		r.lines = []string{
			"Sus conexiones se quitan de sqlark y revisar la carpeta de nuevo",
			"ya no lo agregará. El proyecto y su .env no se tocan.",
		}
		r.apply = func(f *config.File) error { return f.RemoveProject(folder, project) }
	default:
		return nil
	}
	return r
}

func (r *removeConfirm) update(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	switch k.String() {
	case "esc", "n", "q":
		return true, nil
	case "enter", "s", "y":
		if m.save(r.apply) {
			if r.after != nil {
				r.after(m)
			}
			m.rebuild("")
			m.notify(strings.TrimPrefix(r.title, "Quitar ")+" se quitó de sqlark", toastOK)
		}
		return true, nil
	}
	return false, nil
}

func (r *removeConfirm) view(m *Model) (string, []string, int) {
	var body []string
	for _, l := range r.lines {
		body = append(body, m.th.Text.Render(l))
	}
	return r.title, body, 74
}

func (r *removeConfirm) hints(m *Model) string {
	return m.th.Hints(theme.GlyphEnter, "quitar", "esc", "cancelar")
}

func (r *removeConfirm) animating(*Model) bool { return false }

// --- Grupo -------------------------------------------------------------------

type groupForm struct {
	name field
	then string // conexión que se mueve al grupo nuevo, si se abrió desde «mover»
	err  string
}

func newGroupForm() *groupForm {
	return &groupForm{name: field{placeholder: "por ejemplo: Producción"}}
}

func (g *groupForm) update(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	switch k.String() {
	case "esc":
		return true, nil
	case "enter":
		name := strings.TrimSpace(g.name.value)
		if name == "" {
			g.err = "Escribe un nombre"
			return false, nil
		}
		if m.file.GroupIndex(name) >= 0 {
			g.err = "Ya hay un grupo con ese nombre"
			return false, nil
		}
		then := g.then
		ok := m.save(func(f *config.File) error {
			if err := f.AddGroup(name); err != nil {
				return err
			}
			if then != "" {
				return f.MoveConnection(then, name)
			}
			return nil
		})
		if !ok {
			return true, nil
		}
		m.open[groupID(name)] = true
		m.glow(groupID(name))
		if then != "" {
			m.glow(connID(then))
			m.rebuild(connID(then))
			m.notify(then+" "+theme.GlyphArrow+" "+name, toastOK)
			return true, nil
		}
		m.rebuild(groupID(name))
		m.notify("Grupo "+name+" creado · usa m sobre una conexión para moverla aquí", toastOK)
		return true, nil
	}
	g.name.edit(k)
	g.err = ""
	return false, nil
}

func (g *groupForm) view(m *Model) (string, []string, int) {
	t := m.th
	body := []string{t.Muted.Render("Nombre"), g.name.view(m, true, 46)}
	if g.then != "" {
		body = append(body, "", t.Faint.Render(g.then+" se moverá a este grupo."))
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
	conn    string
	current string // grupo actual ("" = ninguno)
	fromEnv bool
	cur     int // 0..len(grupos)-1 grupos, luego «sin grupo» y «nuevo grupo»
}

func newMovePicker(n *Node) *movePicker {
	p := &movePicker{conn: n.Name, fromEnv: n.Conn != nil && n.Conn.EnvFile != ""}
	if n.parent != nil && n.parent.Kind == KindGroup {
		p.current = n.parent.Name
	}
	return p
}

func (p *movePicker) options(m *Model) int { return len(m.ws.Groups) + 2 }

func (p *movePicker) update(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	n := p.options(m)
	switch k.String() {
	case "esc", "q":
		return true, nil
	case "up", "k":
		p.cur = (p.cur + n - 1) % n
	case "down", "j", "tab":
		p.cur = (p.cur + 1) % n
	case "enter":
		target := ""
		switch {
		case p.cur < len(m.ws.Groups):
			target = m.ws.Groups[p.cur].Name
		case p.cur == len(m.ws.Groups):
		default:
			g := newGroupForm()
			g.then = p.conn
			m.modal = g
			return false, nil
		}
		if strings.EqualFold(target, p.current) {
			return true, nil
		}
		if !m.save(func(f *config.File) error { return f.MoveConnection(p.conn, target) }) {
			return true, nil
		}
		dest := "sin grupo"
		if target != "" {
			dest = target
			m.open[groupID(target)] = true
		}
		m.glow(connID(p.conn))
		m.rebuild(connID(p.conn))
		m.notify(p.conn+" "+theme.GlyphArrow+" "+dest, toastOK)
		return true, nil
	}
	return false, nil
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
		if strings.EqualFold(g.Name, p.current) {
			note += "  " + theme.GlyphDot + " aquí está"
		}
		item(i, g.Name, note)
	}
	body = append(body, "")
	note := ""
	if p.current == "" {
		note = "  " + theme.GlyphDot + " aquí está"
	}
	item(len(m.ws.Groups), "Sin grupo", note)
	item(len(m.ws.Groups)+1, "+ Nuevo grupo…", "")
	if p.fromEnv {
		body = append(body, "", t.Faint.Render("Sale de su proyecto; su origen (.env) se conserva."))
	}
	return "Mover " + p.conn + " a…", body, 54
}

func (p *movePicker) hints(m *Model) string {
	return m.th.Hints("↑↓", "elegir", theme.GlyphEnter, "mover", "esc", "cancelar")
}

func (p *movePicker) animating(*Model) bool { return false }

// --- Ayuda -------------------------------------------------------------------

type helpModal struct{}

func (helpModal) update(_ *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	switch k.String() {
	case "esc", "?", "q", "enter":
		return true, nil
	}
	return false, nil
}

func (helpModal) view(m *Model) (string, []string, int) {
	t := m.th
	sec := func(s string) string { return t.Section.Render(s) }
	// «@ámbito.acción» es la tecla en uso de esa acción (se pueden cambiar).
	row := func(k, d string) string { return t.Key.Render(fx.PadRight(m.o.Keys.Expand(k), 10)) + t.Muted.Render(d) }
	left := []string{
		sec("MOVERSE"),
		row("↑↓ jk", "subir y bajar"),
		row("→ l", "abrir / entrar"),
		row("← h", "cerrar / ir al padre"),
		row("inicio fin", "primera / última"),
		row("@conexiones.search", "buscar (letras en orden)"),
		row("esc", "limpiar la búsqueda"),
		"",
		sec("CONEXIÓN"),
		row(theme.GlyphEnter, "conectar / abrir"),
		row("@conexiones.disconnect", "desconectar"),
		row("@conexiones.reload", "recargar bases y tablas"),
		"",
		sec("BASES Y TABLAS"),
		row("@conexiones.favorite", "base favorita (arriba)"),
		row("@conexiones.create_here", "crear (base o tabla)"),
		row("@conexiones.create_database", "crear base"),
		row("@conexiones.edit", "editar la base o tabla"),
		row("@conexiones.delete", "eliminar la base o tabla"),
		"",
		sec("IMPORTAR Y EXPORTAR"),
		row("@conexiones.import", "correr un .sql (conexión: en la raíz; tabla: cargar un CSV)"),
		row("@conexiones.export", "exportar la base o tabla"),
	}
	right := []string{
		sec("ORGANIZAR"),
		row("@conexiones.add", "agregar…"),
		row("@conexiones.scan", "carpeta de proyectos"),
		row("@conexiones.new_connection", "conexión manual"),
		row("@conexiones.new_group", "grupo nuevo"),
		row("@conexiones.edit", "editar la conexión"),
		row("@conexiones.move", "mover a grupo"),
		row("@conexiones.reload", "revisar carpeta de nuevo"),
		row("@conexiones.delete", "quitar de sqlark"),
		"",
		sec("BÓVEDA"),
		row("@conexiones.lock_vault", "bloquear / abrir bóveda"),
		"",
		sec("SQLARK"),
		row("@global.palette", "paleta: comandos, ajustes, atajos"),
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
		body = append(body, fx.PadRight(l, 36)+r)
	}
	body = append(body, "", row("@conexiones.help", "esta ayuda")+"      "+row("@conexiones.quit", "salir"))
	return "Atajos", body, 78
}

func (helpModal) hints(m *Model) string { return m.th.Hints("esc", "cerrar") }

func (helpModal) animating(*Model) bool { return false }
