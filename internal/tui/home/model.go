// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

// Package home es la pantalla principal: el árbol de conexiones (carpetas de
// proyectos, grupos y conexiones sueltas), el detalle de lo seleccionado y las
// ventanas para agregar. Lee y guarda en connections.toml (a través de
// config.Store) y conecta con el motor de sesiones: al abrir una conexión
// muestra sus bases y, dentro de cada base, sus tablas.
package home

import (
	"errors"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Abdiel130/sqlark/internal/config"
	"github.com/Abdiel130/sqlark/internal/driver"
	"github.com/Abdiel130/sqlark/internal/schema"
	"github.com/Abdiel130/sqlark/internal/session"
	"github.com/Abdiel130/sqlark/internal/theme"
	"github.com/Abdiel130/sqlark/internal/tui/ddlform"
	"github.com/Abdiel130/sqlark/internal/tui/fx"
	"github.com/Abdiel130/sqlark/internal/tui/keys"
	"github.com/Abdiel130/sqlark/internal/tui/transferform"
	"github.com/Abdiel130/sqlark/internal/vault"
)

// Duraciones de las microanimaciones.
const (
	glowDur  = 1400 * time.Millisecond // brillo de lo recién agregado
	toastDur = 2600 * time.Millisecond
	errDur   = 6 * time.Second // los avisos de error duran más: hay que leerlos
	fadeDur  = 180 * time.Millisecond
)

// DefaultTimeout es lo que se espera al conectar o listar si no se indica otro.
const DefaultTimeout = 10 * time.Second

type toastKind int

const (
	toastInfo toastKind = iota
	toastOK
	toastWarn
	toastErr
)

type toast struct {
	text string
	kind toastKind
	at   time.Time
}

func (t toast) dur() time.Duration {
	if t.kind == toastErr || t.kind == toastWarn {
		return errDur
	}
	return toastDur
}

// Options configura la pantalla principal.
type Options struct {
	// Store es donde se leen y guardan las conexiones (en disco o en memoria).
	Store config.Store
	// Vault es la bóveda local cifrada (nil en --demo o pruebas sin bóveda).
	Vault *vault.Vault
	// Sessions abre y guarda las conexiones vivas. nil crea uno propio.
	Sessions *session.Manager
	// Timeout para conectar y listar; cero usa el de los ajustes (o
	// DefaultTimeout). Si se da, manda sobre los ajustes (--timeout).
	Timeout time.Duration
	// Settings son los ajustes de sqlark (nil: los de omisión).
	Settings *config.Settings
	// Keys son los atajos de teclado (nil: los de omisión).
	Keys *keys.Map
	// Prefs guarda las bases favoritas (nil: en memoria).
	Prefs config.PrefsStore
}

// Model es el estado de la pantalla principal.
type Model struct {
	o       Options
	th      theme.Theme
	version string
	w, h    int
	now     time.Time

	store   config.Store
	vault   *vault.Vault
	mgr     *session.Manager
	timeout time.Duration
	file    *config.File
	used    map[string]time.Time
	favs    *config.Prefs // de aquí solo se usan las bases favoritas
	loadErr error         // connections.toml no se pudo leer: no se guarda nada

	ws   *Workspace
	rows []row
	cur  int // índice en rows
	off  int // primera fila visible del árbol

	searching bool
	query     string

	modal   modal
	toast   toast
	quit    bool
	lockReq bool

	openReq   *OpenRequest    // base que se pidió abrir (la recoge quien orquesta)
	openAfter map[string]bool // conexiones pedidas con Enter: al conectar se abre su base
	last      click           // último clic (doble clic)

	open  map[string]bool      // abierto/cerrado por ID, entre reconstrucciones
	want  string               // nodo al que irá el cursor en cuanto aparezca (tras recargar)
	added map[string]time.Time // brillo de lo recién agregado, por ID
	conns map[string]*connState
}

// New crea la pantalla principal y lee las conexiones.
func New(th theme.Theme, version string, o Options) *Model {
	if o.Store == nil {
		o.Store = config.NewMemoryStore(nil)
	}
	if o.Sessions == nil {
		var secrets session.SecretStore
		if o.Vault != nil {
			secrets = o.Vault
		}
		o.Sessions = session.NewManager(session.Options{Secrets: secrets})
	}
	if o.Settings == nil {
		o.Settings = config.DefaultSettings()
	}
	if o.Keys == nil {
		o.Keys = keys.Default()
	}
	if o.Prefs == nil {
		o.Prefs = config.NewMemoryPrefs()
	}
	m := &Model{o: o,
		th: th, version: version, now: time.Now(),
		store: o.Store, vault: o.Vault, mgr: o.Sessions,
		open: map[string]bool{}, added: map[string]time.Time{}, conns: map[string]*connState{},
		openAfter: map[string]bool{},
	}
	m.ApplySettings()
	m.loadFavorites()
	m.reload()
	return m
}

// ApplySettings toma los ajustes que cambiaron: el tiempo para conectar
// (salvo que se haya fijado al abrir) y la verificación del túnel SSH.
func (m *Model) ApplySettings() {
	st := m.o.Settings
	m.timeout = m.o.Timeout
	if m.timeout <= 0 {
		m.timeout = st.Connection.ConnectTimeout.D()
	}
	if m.timeout <= 0 {
		m.timeout = DefaultTimeout
	}
	ka := st.Connection.SSHKeepalive.D()
	if ka == 0 {
		ka = -1 // apagado: no se verifica
	}
	m.mgr.SetKeepalive(ka)
}

// Commands es el ámbito de atajos que ofrece la paleta ahora ("" si hay una
// ventana abierta o se está buscando).
func (m *Model) Commands() keys.Scope {
	if m.modal != nil || m.searching {
		return ""
	}
	return keys.Home
}

// Run hace una acción pedida desde la paleta.
func (m *Model) Run(a keys.Action) tea.Cmd {
	if m.Commands() == "" {
		return nil
	}
	return m.do(a)
}

// reload vuelve a leer connections.toml y el historial de uso.
func (m *Model) reload() {
	f, err := m.store.Load()
	if err != nil {
		m.loadErr = err
		f = &config.File{}
	} else {
		m.loadErr = nil
	}
	m.file = f
	if used, err := m.store.LastUsed(); err == nil {
		m.used = used
	} else {
		m.used = map[string]time.Time{}
	}
	m.rebuild("")
}

// save aplica un cambio a connections.toml y redibuja el árbol con el
// resultado. Si falla, avisa y no cambia nada.
func (m *Model) save(fn func(*config.File) error) bool {
	if m.loadErr != nil {
		m.notify("No se guarda nada mientras connections.toml tenga un error", toastErr)
		return false
	}
	f, err := m.store.Update(fn)
	if err != nil {
		m.notify(errText(err), toastErr)
		return false
	}
	m.file = f
	return true
}

// rebuild reconstruye el árbol y deja el cursor en keepID (o lo más cerca).
func (m *Model) rebuild(keepID string) {
	if keepID == "" {
		if n := m.Selected(); n != nil {
			keepID = n.ID
		}
	}
	m.ws = buildWorkspace(m.file, m.used, m.now)
	m.decorate()
	m.refresh(keepID)
}

// decorate aplica al árbol recién armado lo que vive fuera del archivo:
// qué está abierto, qué brilla y lo que se sabe de cada conexión abierta.
func (m *Model) decorate() {
	m.ws.walk(func(n *Node) {
		if n.Kind == KindConn {
			m.attachLive(n)
		}
	})
	m.ws.walk(func(n *Node) {
		n.Open = m.isOpen(n)
		n.Added = m.added[n.ID]
	})
	m.ws.link()
}

// isOpen dice si un nodo está abierto. Por defecto las carpetas y los grupos
// empiezan abiertos; lo demás, cerrado.
func (m *Model) isOpen(n *Node) bool {
	if o, ok := m.open[n.ID]; ok {
		return o
	}
	return n.Kind == KindFolder || n.Kind == KindGroup
}

func (m *Model) setOpen(n *Node, open bool) {
	m.open[n.ID] = open
	n.Open = open
}

// SetTheme cambia la paleta.
func (m *Model) SetTheme(th theme.Theme) { m.th = th }

// Resize ajusta la pantalla al tamaño de la terminal.
func (m *Model) Resize(w, h int) { m.w, m.h = w, h; m.scroll() }

// Tick actualiza el reloj de las animaciones.
func (m *Model) Tick(now time.Time) { m.now = now }

// Quit indica que el usuario pidió salir.
func (m *Model) Quit() bool { return m.quit }

// TakeLock indica si el usuario pidió bloquear la bóveda desde la pantalla
// principal y limpia la petición.
func (m *Model) TakeLock() bool {
	if !m.lockReq {
		return false
	}
	m.lockReq = false
	return true
}

// ClearSecrets borra las contraseñas retenidas solo en memoria.
func (m *Model) ClearSecrets() { m.mgr.ClearSecrets() }

// Warn muestra un aviso (un ajuste o atajo que no se pudo leer).
func (m *Model) Warn(text string) { m.notify(text, toastWarn) }

// NotifyUnlocked muestra un aviso tras volver a abrir la bóveda.
func (m *Model) NotifyUnlocked() { m.notify("Bóveda desbloqueada", toastOK) }

// Close cierra todas las conexiones abiertas.
func (m *Model) Close() error {
	for _, st := range m.conns {
		if st.cancel != nil {
			st.cancel()
		}
	}
	return m.mgr.CloseAll()
}

// Animating indica si hay algo moviéndose y hacen falta más cuadros.
func (m *Model) Animating() bool {
	if m.toast.text != "" && m.now.Sub(m.toast.at) < m.toast.dur() {
		return true
	}
	if m.modal != nil && m.modal.animating(m) {
		return true
	}
	for _, st := range m.conns {
		if st.busy() {
			return true
		}
	}
	for _, r := range m.rows {
		if r.kind == rowNode && !r.node.Added.IsZero() && m.now.Sub(r.node.Added) < fx.Dur(glowDur) {
			return true
		}
	}
	return false
}

// Selected devuelve el nodo bajo el cursor (nil si no hay ninguno).
func (m *Model) Selected() *Node {
	if m.cur >= 0 && m.cur < len(m.rows) && m.rows[m.cur].kind == rowNode {
		return m.rows[m.cur].node
	}
	return nil
}

// refresh recalcula las filas y deja el cursor en keepID (o lo más cerca posible).
func (m *Model) refresh(keepID string) {
	m.rows = m.ws.flatten(m.query)
	if m.want != "" {
		for i, r := range m.rows {
			if r.node != nil && r.node.ID == m.want {
				m.cur, m.want = i, ""
				m.scroll()
				return
			}
		}
	}
	if keepID != "" {
		for i, r := range m.rows {
			if r.node != nil && r.node.ID == keepID {
				m.cur = i
				m.scroll()
				return
			}
		}
	}
	if m.query != "" {
		// Al buscar, el cursor va a la primera coincidencia, no a su carpeta.
		for i, r := range m.rows {
			if r.hit {
				m.cur = i
				m.scroll()
				return
			}
		}
	}
	m.cur = min(max(m.cur, 0), max(len(m.rows)-1, 0))
	if len(m.rows) > 0 && !m.rows[m.cur].selectable() {
		m.step(1)
		if !m.rows[m.cur].selectable() {
			m.step(-1)
		}
	}
	m.scroll()
}

func (m *Model) refreshKeep() {
	id := ""
	if n := m.Selected(); n != nil {
		id = n.ID
	}
	m.refresh(id)
}

// step mueve el cursor saltando secciones y espacios.
func (m *Model) step(d int) {
	for i := m.cur + d; i >= 0 && i < len(m.rows); i += d {
		if m.rows[i].selectable() {
			m.cur = i
			break
		}
	}
	m.scroll()
}

func (m *Model) treeHeight() int { return max(m.bodyHeight()-2, 1) }

func (m *Model) bodyHeight() int { return max(m.h-5, 1) }

// scroll mantiene el cursor visible, con un margen de contexto.
func (m *Model) scroll() {
	h := m.treeHeight()
	const margin = 2
	if m.cur-margin < m.off {
		m.off = max(m.cur-margin, 0)
	}
	if m.cur+margin >= m.off+h {
		m.off = m.cur + margin - h + 1
	}
	m.off = max(min(m.off, len(m.rows)-h), 0)
}

func (m *Model) notify(text string, kind toastKind) {
	m.toast = toast{text: text, kind: kind, at: m.now}
}

// glow marca nodos recién agregados (por ID) para que brillen al aparecer.
func (m *Model) glow(ids ...string) {
	for _, id := range ids {
		m.added[id] = m.now
	}
}

// glowLevel devuelve cuánto brilla un nodo (1 al aparecer, 0 en reposo).
func (m *Model) glowLevel(n *Node) float64 {
	if n.Added.IsZero() {
		return 0
	}
	return 1 - fx.OutCubic(fx.Progress(m.now.Sub(n.Added), 0, fx.Dur(glowDur)))
}

// Update procesa una tecla o el resultado de una tarea (conectar, listar,
// revisar una carpeta) y devuelve la siguiente tarea, si hay.
func (m *Model) Update(msg tea.Msg) tea.Cmd {
	m.now = time.Now()
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		return m.updateKey(msg)
	case connectedMsg:
		return m.onConnected(msg)
	case listedMsg:
		return m.onListed(msg)
	case scannedMsg:
		return m.onScanned(msg)
	case testedMsg:
		if f, ok := m.modal.(*connForm); ok {
			f.tested(msg)
		}
	case ddlform.Msg:
		return m.onDDL(msg)
	case transferform.Msg:
		return m.onTransfer(msg)
	}
	return nil
}

func (m *Model) updateKey(k tea.KeyPressMsg) tea.Cmd {
	if m.modal != nil {
		done, cmd := m.modal.update(m, k)
		if done {
			m.modal = nil
		}
		return cmd
	}
	if m.searching {
		m.updateSearch(k)
		return nil
	}
	return m.updateTree(k)
}

func (m *Model) updateSearch(k tea.KeyPressMsg) {
	switch k.String() {
	case "esc":
		m.searching, m.query = false, ""
		m.refreshKeep()
	case "enter":
		m.searching = false
	case "up", "down":
		m.updateTree(k)
	case "backspace":
		if r := []rune(m.query); len(r) > 0 {
			m.query = string(r[:len(r)-1])
			m.refreshKeep()
		}
	default:
		if k.Text != "" {
			m.query += k.Text
			m.cur = 0
			m.refresh("")
		}
	}
}

func (m *Model) updateTree(k tea.KeyPressMsg) tea.Cmd {
	m.want = "" // quien mueve el cursor manda
	n := m.Selected()
	s := k.String()
	if a, ok := m.o.Keys.Find(keys.Home, s); ok {
		return m.do(a)
	}
	switch s {
	case "up", "k":
		m.step(-1)
	case "down", "j":
		m.step(1)
	case "home":
		m.cur = 0
		m.refresh("")
	case "end":
		m.cur = len(m.rows) - 1
		m.step(-1)
		m.step(1)
	case "pgup":
		for range m.treeHeight() / 2 {
			m.step(-1)
		}
	case "pgdown":
		for range m.treeHeight() / 2 {
			m.step(1)
		}
	case "right", "l":
		return m.expand(n)
	case "left", "h":
		m.collapse(n)
	case "space":
		return m.toggle(n)
	case "enter":
		return m.activate(n)
	case "esc":
		if m.query != "" {
			m.query = ""
			m.refreshKeep()
		}
	}
	return nil
}

// do hace una acción con atajo de la pantalla principal (tecla o paleta).
func (m *Model) do(a keys.Action) tea.Cmd {
	n := m.Selected()
	switch a.ID {
	case keys.Quit:
		m.quit = true
	case "search":
		m.searching = true
	case "add":
		m.modal = newAddMenu()
	case "scan":
		m.modal = newScanModal()
	case "new_connection":
		m.modal = newConnForm(m)
	case "new_group":
		m.modal = newGroupForm()
	case "move":
		if n != nil && n.Kind == KindConn {
			m.modal = newMovePicker(n)
		}
	case "create_here":
		return m.createHere(n)
	case "create_database":
		return m.startDDL(n, ddlform.KindDatabase, schema.Create)
	case "edit":
		switch {
		case n != nil && n.Kind == KindDatabase:
			return m.startDDL(n, ddlform.KindDatabase, schema.Edit)
		case n != nil && n.Kind == KindTable:
			return m.startDDL(n, ddlform.KindTable, schema.Edit)
		case n != nil:
			if c, ok := m.file.Connection(m.connOf(n)); ok {
				m.modal = newEditForm(m, *c)
			}
		}
	case "import":
		return m.startTransfer(n, transferform.Import)
	case "export":
		return m.startTransfer(n, transferform.Export)
	case "reload":
		return m.reloadNode(n)
	case "favorite":
		m.toggleFavorite(n)
	case "disconnect":
		if n != nil {
			m.disconnect(m.connOf(n), true)
		}
	case "delete":
		switch {
		case n != nil && n.Kind == KindDatabase:
			return m.startDDL(n, ddlform.KindDatabase, schema.Drop)
		case n != nil && n.Kind == KindTable:
			return m.startDDL(n, ddlform.KindTable, schema.Drop)
		case n != nil:
			m.modal = newRemoveConfirm(n)
		}
	case "lock_vault":
		if m.vault == nil {
			m.notify("La bóveda no está activa en esta sesión", toastWarn)
			return nil
		}
		m.lockReq = true
	case "help":
		m.modal = helpModal{}
	}
	return nil
}

// activate es Enter: conecta, abre la base (vista de base) o abre y cierra
// carpetas y grupos según lo seleccionado.
func (m *Model) activate(n *Node) tea.Cmd {
	switch {
	case n == nil:
		return nil
	case n.Kind == KindConn:
		st := m.state(n.Name)
		if st.status == statusConnected {
			return m.openConn(n)
		}
		m.openAfter[n.Name] = true
		return m.connect(n.Name)
	case n.Kind == KindDatabase:
		m.requestOpen(n.ConnName, n.Database, "")
		return nil
	case n.Kind == KindTable:
		m.requestOpen(n.ConnName, n.Database, n.Name)
		return nil
	}
	return m.toggle(n)
}

// toggle abre o cierra un nodo; al abrir una base sin tablas cargadas, las pide.
func (m *Model) toggle(n *Node) tea.Cmd {
	switch {
	case n == nil || n.Kind == KindTable:
		return nil
	case n.Kind == KindConn && m.state(n.Name).status != statusConnected:
		return m.connect(n.Name)
	}
	m.setOpen(n, !n.Open)
	var cmd tea.Cmd
	if n.Open && n.Kind == KindDatabase {
		cmd = m.loadTables(n.ConnName, n.Database, false)
	}
	m.rebuild(n.ID)
	return cmd
}

func (m *Model) expand(n *Node) tea.Cmd {
	switch {
	case n == nil || n.Kind == KindTable:
	case n.Kind == KindConn && m.state(n.Name).status != statusConnected:
		return m.connect(n.Name)
	case !n.Open:
		return m.toggle(n)
	case len(n.Children) > 0:
		m.step(1)
	}
	return nil
}

func (m *Model) collapse(n *Node) {
	switch {
	case n == nil:
	case n.Kind != KindTable && n.Open && m.query == "":
		m.setOpen(n, false)
		m.rebuild(n.ID)
	case n.parent != nil:
		m.refresh(n.parent.ID)
	}
}

// reloadNode es «r»: revisa de nuevo una carpeta, o vuelve a leer las bases y
// tablas de una conexión abierta.
func (m *Model) reloadNode(n *Node) tea.Cmd {
	switch {
	case n == nil:
		return nil
	case n.Kind == KindFolder:
		return m.rescan(n)
	case n.Kind == KindConn || n.Kind == KindDatabase || n.Kind == KindTable:
		return m.reloadConn(m.connOf(n))
	}
	return nil
}

// connOf devuelve el nombre de la conexión a la que pertenece el nodo.
func (m *Model) connOf(n *Node) string {
	switch n.Kind {
	case KindConn:
		return n.Name
	case KindDatabase, KindTable:
		return n.ConnName
	}
	return ""
}

// errText es el texto de un error para mostrar en un aviso: sin la causa
// técnica repetida, con lo esencial.
func errText(err error) string {
	var se *session.Error
	if errors.As(err, &se) {
		err = se.Err
	}
	var ae *driver.AdapterError
	if errors.As(err, &ae) {
		err = ae.Err
	}
	return err.Error()
}
