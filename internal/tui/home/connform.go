// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package home

import (
	"context"
	"errors"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Abdiel130/sqlark/internal/config"
	"github.com/Abdiel130/sqlark/internal/driver"
	"github.com/Abdiel130/sqlark/internal/session"
	"github.com/Abdiel130/sqlark/internal/theme"
	"github.com/Abdiel130/sqlark/internal/tui/fx"
	"github.com/Abdiel130/sqlark/internal/tunnel"
)

// Conexión manual: un formulario por campos (motor, servidor, puerto,
// usuario, base, archivo…) para no tener que recordar cómo se arma una URL.
// Los campos cambian según el motor: los de archivo piden la ruta; los de
// servidor, dónde está y con qué usuario. ctrl+t prueba antes de guardar.
// El mismo formulario edita una conexión guardada (e); si la conexión sale
// de un .env, sus datos se editan en el archivo y aquí solo cambian el
// nombre, el túnel SSH, el modo y el grupo.
//
// Túnel SSH: si se activa, la base se busca desde el servidor SSH (servidor
// y puerto de la base son los que ve ese servidor) y la conexión pasa a modo
// producción, porque así se suele llegar a las bases de producción. El modo
// se puede cambiar.

// Campos del formulario.
const (
	fName = iota
	fEngine
	fHost
	fPort
	fUser
	fDatabase
	fFile
	fPwMode
	fPwValue
	fSSH
	fSSHHost
	fSSHPort
	fSSHUser
	fSSHKey
	fSSHPwMode
	fSSHPwValue
	fMode
	fGroup
)

// Formas de obtener la contraseña.
const (
	pwAsk = iota // se pide al conectar (solo vive en memoria)
	pwEnv        // variable de entorno
	pwCmd        // comando
)

var pwModes = []string{"Pedir al conectar", "Variable de entorno", "Comando"}

// sshPwModes son las formas de entrar al servidor SSH (mismo orden que
// pwModes): sin origen se usan la llave y el agente, y si el servidor pide
// contraseña se pregunta al conectar.
var sshPwModes = []string{"Llave o agente; si no, pedir", "Variable de entorno", "Comando"}

// Modos de trabajo de la conexión.
const (
	modeWrite      = iota // lectura y escritura: ctrl+s guarda directo
	modeProduction        // se edita, pero cada guardado se revisa y confirma
	modeReadOnly          // no se escribe en la base
)

var connModes = []string{"Lectura y escritura", "Producción", "Solo lectura"}

// connModeHelp explica cada modo bajo el selector.
var connModeHelp = []string{
	"Se edita libremente: ctrl+s guarda sin preguntar.",
	"Se edita, pero ctrl+s muestra los cambios y pide confirmarlos.",
	"Impide escribir en la base.",
}

// modeOf es el modo de una conexión guardada.
func modeOf(c config.Connection) int {
	switch {
	case c.ReadOnly:
		return modeReadOnly
	case c.IsProduction():
		return modeProduction
	}
	return modeWrite
}

// defaultHost es el servidor cuando no se escribe ninguno.
const defaultHost = "127.0.0.1"

var envNameRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

type connForm struct {
	engines []driver.Info
	engine  int

	name, host, port, user, database, file, pwValue field
	pwMode                                          int
	mode                                            int // modeWrite, modeProduction o modeReadOnly
	group                                           int // índice en los grupos (0 = sin grupo)

	// Túnel SSH.
	ssh                                           bool
	sshHost, sshPort, sshUser, sshKey, sshPwValue field
	sshPwMode                                     int
	// modeAuto: el modo producción lo puso el túnel (no el usuario); si se
	// quita el túnel, vuelve a lectura y escritura.
	modeAuto bool

	focus int // índice en fields()
	err   string

	// Edición: nombre original y la conexión tal como estaba.
	editing string
	orig    config.Connection
	fromEnv bool

	// Prueba de conexión (ctrl+t).
	testing  bool
	testFrom time.Time
	testGen  int
	testOK   bool
	testText string
	// hostKey es el servidor SSH nuevo que encontró la prueba: ctrl+y
	// confía en él y vuelve a probar.
	hostKey *tunnel.HostKeyError
}

// testedMsg es el resultado de probar la conexión del formulario.
type testedMsg struct {
	gen     int
	ok      bool
	text    string
	hostKey *tunnel.HostKeyError
}

func newConnForm(m *Model) *connForm {
	f := &connForm{
		name:     field{placeholder: "por ejemplo: ventas-local"},
		host:     field{placeholder: defaultHost},
		user:     field{placeholder: "usuario"},
		database: field{placeholder: "vacío: se listan todas"},
		file:     field{placeholder: "~/datos/app.sqlite"},
		sshHost:  field{placeholder: "servidor o alias de ~/.ssh/config"},
		sshPort:  field{placeholder: "22"},
		sshUser:  field{placeholder: "el del archivo SSH o el tuyo"},
		sshKey:   field{placeholder: "vacío: agente y llaves de ~/.ssh"},
	}
	for _, d := range driver.All() {
		f.engines = append(f.engines, d.Info())
	}
	f.engineChanged()
	// Si se abre sobre un grupo (o una conexión de un grupo), lo propone.
	if n := m.Selected(); n != nil {
		for x := n; x != nil; x = x.parent {
			if x.Kind != KindGroup {
				continue
			}
			for i, g := range m.ws.Groups {
				if g.ID == x.ID {
					f.group = i + 1
				}
			}
		}
	}
	return f
}

func (f *connForm) info() driver.Info {
	if len(f.engines) == 0 {
		return driver.Info{}
	}
	return f.engines[f.engine]
}

// engineChanged ajusta los campos al motor elegido.
func (f *connForm) engineChanged() {
	i := f.info()
	f.port.placeholder = ""
	if i.DefaultPort != 0 {
		f.port.placeholder = strconv.Itoa(i.DefaultPort) + " (por defecto)"
	}
	if len(i.FileExtensions) > 0 {
		f.file.placeholder = "~/datos/app" + i.FileExtensions[0]
	}
	f.testText = ""
}

// newEditForm abre el formulario con los datos de una conexión guardada.
func newEditForm(m *Model, c config.Connection) *connForm {
	f := newConnForm(m)
	f.editing, f.orig, f.fromEnv = c.Name, c, c.FromEnv()
	f.name.value = c.Name
	f.mode = modeOf(c)
	if c.SSH != nil {
		f.ssh = true
		f.sshHost.value, f.sshUser.value, f.sshKey.value = c.SSH.Host, c.SSH.User, c.SSH.Key
		if c.SSH.Port != 0 {
			f.sshPort.value = strconv.Itoa(c.SSH.Port)
		}
		switch {
		case c.SSH.PasswordEnv != "":
			f.sshPwMode, f.sshPwValue.value = pwEnv, c.SSH.PasswordEnv
		case c.SSH.PasswordCmd != "":
			f.sshPwMode, f.sshPwValue.value = pwCmd, c.SSH.PasswordCmd
		}
	}
	f.sshPwPlaceholder()
	f.group = 0
	for i, g := range m.ws.Groups {
		if g.Name == c.Group {
			f.group = i + 1
		}
	}
	if f.fromEnv {
		return f
	}
	// Una URL escrita a mano se reparte en sus campos; al guardar queda por
	// campos.
	cfg, err := c.Config()
	if err != nil {
		cfg = driver.ConnConfig{Driver: c.Driver, Host: c.Host, Port: c.Port, User: c.User, Database: c.Database, Path: c.Path}
	}
	for i, e := range f.engines {
		if e.Name == cfg.Driver {
			f.engine = i
		}
	}
	f.engineChanged()
	info := f.info()
	f.host.value, f.user.value, f.database.value = cfg.Host, cfg.User, cfg.Database
	if cfg.Port != 0 && cfg.Port != info.DefaultPort {
		f.port.value = strconv.Itoa(cfg.Port)
	}
	f.file.value = display(cfg.Path)
	switch {
	case c.PasswordEnv != "":
		f.pwMode, f.pwValue.value = pwEnv, c.PasswordEnv
	case c.PasswordCmd != "":
		f.pwMode, f.pwValue.value = pwCmd, c.PasswordCmd
	}
	f.pwPlaceholder()
	return f
}

// sshPwPlaceholder pone el ejemplo del campo de contraseña SSH según el modo.
func (f *connForm) sshPwPlaceholder() {
	f.sshPwValue.placeholder = "nombre de la variable, p. ej. PROD_SSH_PASSWORD"
	if f.sshPwMode == pwCmd {
		f.sshPwValue.placeholder = "por ejemplo: pass show ssh/prod"
	}
}

// toggleSSH activa o quita el túnel. Al activarlo, una conexión de lectura y
// escritura pasa a producción; al quitarlo, vuelve si el cambio lo hizo el
// túnel.
func (f *connForm) toggleSSH() {
	f.ssh = !f.ssh
	switch {
	case f.ssh && f.mode == modeWrite:
		f.mode, f.modeAuto = modeProduction, true
	case !f.ssh && f.modeAuto:
		f.mode, f.modeAuto = modeWrite, false
	}
	f.testText, f.hostKey = "", nil
}

// sshFields son los campos del túnel visibles.
func (f *connForm) sshFields() []int {
	out := []int{fSSH}
	if !f.ssh {
		return out
	}
	out = append(out, fSSHHost, fSSHPort, fSSHUser, fSSHKey, fSSHPwMode)
	if f.sshPwMode != pwAsk {
		out = append(out, fSSHPwValue)
	}
	return out
}

// pwPlaceholder pone el ejemplo del campo de contraseña según el modo.
func (f *connForm) pwPlaceholder() {
	f.pwValue.placeholder = "nombre de la variable, p. ej. VENTAS_DB_PASSWORD"
	if f.pwMode == pwCmd {
		f.pwValue.placeholder = "por ejemplo: pass show bd/ventas"
	}
}

// fields son los campos visibles, en orden, según el motor y la contraseña.
func (f *connForm) fields() []int {
	if f.fromEnv {
		out := append([]int{fName}, f.sshFields()...)
		return append(out, fMode, fGroup)
	}
	out := []int{fName, fEngine}
	if f.info().FileBased() {
		out = append(out, fFile)
	} else {
		out = append(out, fHost, fPort, fUser, fDatabase, fPwMode)
		if f.pwMode != pwAsk {
			out = append(out, fPwValue)
		}
		out = append(out, f.sshFields()...)
	}
	return append(out, fMode, fGroup)
}

func (f *connForm) cur() int {
	fs := f.fields()
	f.focus = min(max(f.focus, 0), len(fs)-1)
	return fs[f.focus]
}

func (f *connForm) focusOn(id int) {
	for i, x := range f.fields() {
		if x == id {
			f.focus = i
		}
	}
}

func (f *connForm) next(d int) {
	n := len(f.fields())
	f.focus = (f.focus + d + n) % n
}

func (f *connForm) text(id int) *field {
	switch id {
	case fName:
		return &f.name
	case fHost:
		return &f.host
	case fPort:
		return &f.port
	case fUser:
		return &f.user
	case fDatabase:
		return &f.database
	case fFile:
		return &f.file
	case fPwValue:
		return &f.pwValue
	case fSSHHost:
		return &f.sshHost
	case fSSHPort:
		return &f.sshPort
	case fSSHUser:
		return &f.sshUser
	case fSSHKey:
		return &f.sshKey
	case fSSHPwValue:
		return &f.sshPwValue
	}
	return nil
}

func (f *connForm) update(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	cur := f.cur()
	switch k.String() {
	case "esc":
		return true, nil
	case "tab", "down":
		f.next(1)
		return false, nil
	case "shift+tab", "up":
		f.next(-1)
		return false, nil
	case "ctrl+s":
		return f.save(m)
	case "ctrl+t":
		return false, f.test(m)
	case "ctrl+y":
		return false, f.trustHost(m)
	case "enter":
		if f.focus == len(f.fields())-1 {
			return f.save(m)
		}
		f.next(1)
		return false, nil
	case "left", "right", "space":
		d := 1
		if k.String() == "left" {
			d = -1
		}
		switch cur {
		case fEngine:
			n := len(f.engines)
			f.engine = (f.engine + d + n) % n
			f.engineChanged()
			f.focusOn(fEngine)
			return false, nil
		case fPwMode:
			n := len(pwModes)
			f.pwMode = (f.pwMode + d + n) % n
			f.pwValue = field{}
			f.pwPlaceholder()
			f.testText = ""
			return false, nil
		case fGroup:
			n := len(m.ws.Groups) + 1
			f.group = (f.group + d + n) % n
			return false, nil
		case fMode:
			n := len(connModes)
			f.mode = (f.mode + d + n) % n
			f.modeAuto = false
			return false, nil
		case fSSH:
			f.toggleSSH()
			return false, nil
		case fSSHPwMode:
			n := len(sshPwModes)
			f.sshPwMode = (f.sshPwMode + d + n) % n
			f.sshPwValue = field{}
			f.sshPwPlaceholder()
			f.testText = ""
			return false, nil
		}
		if k.String() != "space" {
			return false, nil
		}
	}
	tf := f.text(cur)
	if tf == nil {
		return false, nil
	}
	if (cur == fPort || cur == fSSHPort) && k.Text != "" && strings.Trim(k.Text, "0123456789") != "" {
		return false, nil // el puerto solo lleva dígitos
	}
	if tf.edit(k) {
		f.err, f.testText, f.hostKey = "", "", nil
	}
	return false, nil
}

// build arma la conexión con lo escrito. Devuelve el campo con el error para
// llevar ahí el cursor.
func (f *connForm) build(m *Model, forSave bool) (config.Connection, int, error) {
	info := f.info()
	ro := f.mode == modeReadOnly
	c := config.Connection{Name: strings.TrimSpace(f.name.value), Driver: info.Name, ReadOnly: ro}
	if f.fromEnv {
		c = f.orig
		c.Name, c.ReadOnly, c.Group = strings.TrimSpace(f.name.value), ro, ""
	} else if f.editing != "" && f.orig.Driver == info.Name {
		c.Params = f.orig.Params // parámetros escritos a mano (tls…)
	}
	if forSave {
		if c.Name == "" {
			return c, fName, errors.New("ponle un nombre a la conexión")
		}
		if _, taken := m.file.Connection(c.Name); taken && c.Name != f.editing {
			return c, fName, errors.New("ya hay una conexión con ese nombre")
		}
	}
	if c.Name == "" {
		c.Name = "prueba"
	}
	switch {
	case f.fromEnv:
	case info.FileBased():
		path := strings.TrimSpace(f.file.value)
		if path == "" {
			return c, fFile, errors.New("indica la ruta del archivo")
		}
		full := config.ExpandHome(path)
		st, err := os.Stat(full)
		switch {
		case err != nil:
			return c, fFile, errors.New("no se encontró el archivo " + display(full))
		case st.IsDir():
			return c, fFile, errors.New(display(full) + " es una carpeta, no un archivo")
		}
		c.Path = display(full)
	default:
		c.Host = strings.TrimSpace(f.host.value)
		if c.Host == "" {
			c.Host = defaultHost
		}
		if p := strings.TrimSpace(f.port.value); p != "" {
			port, err := strconv.Atoi(p)
			if err != nil || port < 1 || port > 65535 {
				return c, fPort, errors.New("el puerto va de 1 a 65535")
			}
			c.Port = port
		}
		c.User = strings.TrimSpace(f.user.value)
		c.Database = strings.TrimSpace(f.database.value)
		v := strings.TrimSpace(f.pwValue.value)
		switch f.pwMode {
		case pwEnv:
			if !envNameRE.MatchString(v) {
				return c, fPwValue, errors.New("escribe el nombre de la variable (letras, números y _), no la contraseña")
			}
			c.PasswordEnv = v
		case pwCmd:
			if v == "" {
				return c, fPwValue, errors.New("escribe el comando que imprime la contraseña")
			}
			c.PasswordCmd = v
		}
	}
	c.Production = f.production()
	c.SSH = nil
	if f.ssh && (f.fromEnv || !info.FileBased()) {
		tun, at, err := f.buildSSH()
		if err != nil {
			return c, at, err
		}
		c.SSH = tun
	}
	if f.group > 0 && f.group <= len(m.ws.Groups) {
		c.Group = m.ws.Groups[f.group-1].Name
	}
	return c, -1, nil
}

// production es lo que se guarda en production: explícito cuando hace
// falta, para que el archivo diga lo que se eligió (una conexión por túnel
// es de producción si no dice lo contrario).
func (f *connForm) production() *bool {
	switch {
	case f.mode == modeProduction:
		return new(true)
	case f.mode == modeWrite && f.ssh:
		return new(false)
	}
	return nil
}

// buildSSH arma el túnel con lo escrito.
func (f *connForm) buildSSH() (*config.SSHTunnel, int, error) {
	t := &config.SSHTunnel{
		Host: strings.TrimSpace(f.sshHost.value),
		User: strings.TrimSpace(f.sshUser.value),
	}
	if t.Host == "" {
		return nil, fSSHHost, errors.New("indica el servidor SSH")
	}
	if p := strings.TrimSpace(f.sshPort.value); p != "" {
		port, err := strconv.Atoi(p)
		if err != nil || port < 1 || port > 65535 {
			return nil, fSSHPort, errors.New("el puerto SSH va de 1 a 65535")
		}
		t.Port = port
	}
	if k := strings.TrimSpace(f.sshKey.value); k != "" {
		full := config.ExpandHome(k)
		st, err := os.Stat(full)
		switch {
		case err != nil:
			return nil, fSSHKey, errors.New("no se encontró la llave " + display(full))
		case st.IsDir():
			return nil, fSSHKey, errors.New(display(full) + " es una carpeta, no una llave")
		}
		t.Key = display(full)
	}
	v := strings.TrimSpace(f.sshPwValue.value)
	switch f.sshPwMode {
	case pwEnv:
		if !envNameRE.MatchString(v) {
			return nil, fSSHPwValue, errors.New("escribe el nombre de la variable (letras, números y _), no la contraseña SSH")
		}
		t.PasswordEnv = v
	case pwCmd:
		if v == "" {
			return nil, fSSHPwValue, errors.New("escribe el comando que imprime la contraseña SSH")
		}
		t.PasswordCmd = v
	}
	if f.editing != "" && f.orig.SSH != nil {
		t.KnownHosts = f.orig.SSH.KnownHosts // escrito a mano
	}
	return t, -1, nil
}

func (f *connForm) save(m *Model) (bool, tea.Cmd) {
	c, at, err := f.build(m, true)
	if err != nil {
		f.err = upperFirst(err.Error())
		f.focusOn(at)
		return false, nil
	}
	if f.editing != "" {
		return f.saveEdit(m, c)
	}
	if !m.save(func(file *config.File) error { return file.AddConnection(c) }) {
		return false, nil
	}
	m.glow(connID(c.Name))
	if c.Group != "" {
		m.open[groupID(c.Group)] = true
	}
	m.rebuild(connID(c.Name))
	m.notify("Conexión "+c.Name+" agregada · "+theme.GlyphEnter+" para conectar", toastOK)
	return true, nil
}

// saveEdit guarda los cambios de una conexión. Si estaba abierta se cierra:
// la próxima vez conecta con los datos nuevos.
func (f *connForm) saveEdit(m *Model, c config.Connection) (bool, tea.Cmd) {
	old := f.editing
	if !m.save(func(file *config.File) error { return file.UpdateConnection(old, c) }) {
		return false, nil
	}
	m.disconnect(old, false)
	_ = m.mgr.Forget(old)
	delete(m.conns, old)
	if c.Name != old {
		m.updateFavorites(func(p *config.Prefs) { p.RenameFavorites(old, c.Name) })
		if at, ok := m.used[old]; ok && m.store.Touch(c.Name, at) == nil {
			m.used[c.Name] = at
		}
		if m.vault != nil && m.vault.IsUnlocked() {
			_ = m.vault.Rename(old, c.Name)
		}
	}
	if c.Group != "" {
		m.open[groupID(c.Group)] = true
	}
	m.glow(connID(c.Name))
	m.rebuild(connID(c.Name))
	m.notify("Conexión "+c.Name+" actualizada", toastOK)
	return true, nil
}

// test prueba la conexión sin guardarla: conecta, pregunta la versión y cierra.
func (f *connForm) test(m *Model) tea.Cmd {
	if f.testing {
		return nil
	}
	c, at, err := f.build(m, false)
	if err != nil {
		f.err = upperFirst(err.Error())
		f.focusOn(at)
		return nil
	}
	t, err := session.FromSaved(c)
	if err != nil {
		f.err = errText(err)
		return nil
	}
	f.err, f.testing, f.testFrom, f.testText, f.hostKey = "", true, m.now, "", nil
	f.testGen++
	gen, timeout, ask, sshAsk := f.testGen, m.timeout, f.pwMode == pwAsk, f.sshPwMode == pwAsk
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		start := time.Now()
		conn, err := session.Open(ctx, t, session.Options{})
		if err != nil {
			if hk, ok := session.HostKey(err); ok && !hk.Changed {
				return testedMsg{gen: gen, hostKey: hk}
			}
			if sshAsk && session.NeedsSSHPassword(err) {
				return testedMsg{gen: gen, ok: true, text: "El servidor SSH responde y pide contraseña: se pedirá al conectar"}
			}
			if ask && session.NeedsPassword(err) {
				via := ""
				if t.SSH != nil {
					via = " por el túnel SSH"
				}
				return testedMsg{gen: gen, ok: true, text: "La base responde" + via + " y pide contraseña: se pedirá al conectar"}
			}
			text := errText(err)
			if h := t.Hint(err); h != "" {
				text += " · " + h
			}
			return testedMsg{gen: gen, text: text}
		}
		defer conn.Close()
		elapsed := time.Since(start)
		srv, err := conn.Server(ctx)
		if err != nil {
			return testedMsg{gen: gen, text: errText(err)}
		}
		via := "Conectó: "
		if t.SSH != nil {
			via = "Conectó por el túnel SSH: "
		}
		return testedMsg{gen: gen, ok: true, text: via + srv.Flavor + " " + srv.Version + " · " + latency(elapsed)}
	}
}

func (f *connForm) tested(msg testedMsg) {
	if msg.gen != f.testGen {
		return
	}
	f.testing, f.testOK, f.testText, f.hostKey = false, msg.ok, msg.text, msg.hostKey
}

// trustHost confía en el servidor SSH nuevo que encontró la prueba (lo
// agrega a known_hosts) y vuelve a probar.
func (f *connForm) trustHost(m *Model) tea.Cmd {
	if f.hostKey == nil || f.testing {
		return nil
	}
	if err := f.hostKey.Trust(); err != nil {
		f.err = "No se pudo guardar el servidor en " + display(f.hostKey.File) + ": " + err.Error()
		return nil
	}
	m.notify("Servidor SSH "+f.hostKey.Address+" agregado a "+display(f.hostKey.File), toastOK)
	f.hostKey = nil
	return f.test(m)
}

func (f *connForm) view(m *Model) (string, []string, int) {
	t := m.th
	const w = 76
	inner := w - 4
	cur := f.cur()
	label := func(id int, s string) string {
		if cur == id {
			return t.Accent.Render(s)
		}
		return t.Muted.Render(s)
	}
	input := func(id, width int) string { return f.text(id).view(m, cur == id, width) }
	choice := func(id int, val string, col theme.RGB) string {
		arrows := t.Faint
		if cur == id {
			arrows = t.Accent
		}
		return arrows.Render("‹ ") + theme.Fg(col).Bold(cur == id).Render(val) + arrows.Render(" ›")
	}
	// Dos campos lado a lado.
	pair := func(a, b int, la, lb string, wa int) []string {
		wb := inner - wa - 2
		return []string{
			fx.PadRight(label(a, la), wa+2) + label(b, lb),
			input(a, wa) + "  " + input(b, wb),
		}
	}

	info := f.info()
	engine := choice(fEngine, info.DisplayName, t.P.Engine(info.Name))
	if info.Status == driver.StatusPlanned {
		engine += t.Warn.Render("  todavía no conecta")
	}
	title := "Nueva conexión"
	if f.editing != "" {
		title = "Editar conexión"
	}
	body := []string{label(fName, "Nombre"), input(fName, inner), ""}
	switch {
	case f.fromEnv:
		body = append(body, wrap(t.Muted.Render, "Servidor, usuario, base y contraseña salen de "+display(f.orig.EnvFile)+": se cambian en ese archivo.", inner)...)
		body = append(body, "")
		body = append(body, f.sshView(m, label, input, choice, inner)...)
	case info.FileBased():
		body = append(body, label(fEngine, "Motor")+"     "+engine, "")
		body = append(body, label(fFile, "Archivo"), input(fFile, inner), "")
	default:
		body = append(body, label(fEngine, "Motor")+"     "+engine, "")
		body = append(body, pair(fHost, fPort, "Servidor", "Puerto", inner-22)...)
		body = append(body, "")
		body = append(body, pair(fUser, fDatabase, "Usuario", "Base de datos (opcional)", inner/2-1)...)
		body = append(body, "")
		body = append(body, label(fPwMode, "Contraseña")+"  "+choice(fPwMode, pwModes[f.pwMode], t.P.Text))
		switch f.pwMode {
		case pwAsk:
			body = append(body, t.Faint.Render("Se pide al conectar y solo se recuerda mientras sqlark esté abierto."))
		case pwEnv:
			body = append(body, input(fPwValue, inner), t.Faint.Render("El nombre de la variable, no la contraseña: sqlark nunca la guarda."))
		case pwCmd:
			body = append(body, input(fPwValue, inner), t.Faint.Render("Un comando que imprime la contraseña (gestor de contraseñas, llavero…)."))
		}
		body = append(body, "")
		body = append(body, f.sshView(m, label, input, choice, inner)...)
	}
	modeCol := t.P.Text
	switch f.mode {
	case modeProduction:
		modeCol = t.P.Red
	case modeReadOnly:
		modeCol = t.P.Gold
	}
	group := "Sin grupo"
	if f.group > 0 && f.group <= len(m.ws.Groups) {
		group = m.ws.Groups[f.group-1].Name
	}
	body = append(body,
		label(fMode, "Modo")+"      "+choice(fMode, connModes[f.mode], modeCol),
		t.Faint.Render(connModeHelp[f.mode]),
		"",
		label(fGroup, "Grupo")+"     "+choice(fGroup, group, t.P.Text))

	switch {
	case f.err != "":
		body = append(body, "")
		body = append(body, wrap(t.Danger.Render, f.err, inner)...)
	case f.hostKey != nil:
		body = append(body, "", t.Warn.Render(theme.GlyphWarn+" Servidor SSH nuevo: "+f.hostKey.Address))
		body = append(body, t.Muted.Render("Huella ")+t.Text.Render(f.hostKey.KeyType()+" "+f.hostKey.Fingerprint()))
		body = append(body, wrap(t.Faint.Render, "Confírmala con quien administra el servidor. ctrl+y confía en él (se guarda en "+display(f.hostKey.File)+") y vuelve a probar.", inner)...)
	case f.testing:
		body = append(body, "", t.Accent.Render(theme.Spin(m.now.Sub(f.testFrom)))+t.Text.Render(" Probando la conexión…"))
	case f.testText != "" && f.testOK:
		body = append(body, "")
		body = append(body, wrap(t.Success.Render, theme.GlyphCheck+" "+f.testText, inner)...)
	case f.testText != "":
		body = append(body, "")
		body = append(body, wrap(t.Danger.Render, theme.GlyphError+" "+f.testText, inner)...)
	}
	return title, body, w
}

func (f *connForm) hints(m *Model) string {
	if f.hostKey != nil {
		return m.th.Hints("ctrl+y", "confiar y probar", "ctrl+t", "probar", "ctrl+s", "guardar", "esc", "cancelar")
	}
	switch f.cur() {
	case fEngine, fPwMode, fGroup, fMode, fSSH, fSSHPwMode:
		return m.th.Hints("←→", "elegir", "tab", "siguiente", "ctrl+t", "probar", "ctrl+s", "guardar", "esc", "cancelar")
	}
	return m.th.Hints("tab", "siguiente", "ctrl+t", "probar", "ctrl+s", "guardar", "esc", "cancelar")
}

func (f *connForm) animating(*Model) bool { return f.testing }

// upperFirst pone en mayúscula la primera letra (mensajes del formulario).
func upperFirst(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return s
	}
	return strings.ToUpper(string(r[0])) + string(r[1:])
}

// sshView dibuja la sección del túnel SSH del formulario.
func (f *connForm) sshView(m *Model, label func(int, string) string, input func(int, int) string,
	choice func(int, string, theme.RGB) string, inner int) []string {
	t := m.th
	onOff := "No"
	col := t.P.Text
	if f.ssh {
		onOff, col = "Sí", t.P.Red
	}
	out := []string{label(fSSH, "Túnel SSH") + "  " + choice(fSSH, onOff, col)}
	if !f.ssh {
		return append(out, t.Faint.Render("Para bases que solo se alcanzan desde un servidor."), "")
	}
	out = append(out, wrap(t.Faint.Render, "La base se busca desde el servidor SSH: 127.0.0.1 si está en el mismo servidor.", inner)...)
	wHost, wPort := inner-34, 7
	wUser := inner - wHost - wPort - 4
	out = append(out,
		fx.PadRight(label(fSSHHost, "Servidor SSH"), wHost+2)+fx.PadRight(label(fSSHPort, "Puerto"), wPort+2)+label(fSSHUser, "Usuario SSH"),
		input(fSSHHost, wHost)+"  "+input(fSSHPort, wPort)+"  "+input(fSSHUser, wUser),
		label(fSSHKey, "Llave privada (opcional)"), input(fSSHKey, inner),
		label(fSSHPwMode, "Contraseña SSH")+"  "+choice(fSSHPwMode, sshPwModes[f.sshPwMode], t.P.Text))
	switch f.sshPwMode {
	case pwEnv:
		out = append(out, input(fSSHPwValue, inner), t.Faint.Render("El nombre de la variable con la contraseña SSH o la frase de la llave."))
	case pwCmd:
		out = append(out, input(fSSHPwValue, inner), t.Faint.Render("Un comando que imprime la contraseña SSH o la frase de la llave."))
	}
	return append(out, "")
}
