// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package home

import (
	"context"
	"errors"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Abdiel130/sqlark/internal/config"
	"github.com/Abdiel130/sqlark/internal/driver"
	"github.com/Abdiel130/sqlark/internal/session"
)

// Conexiones vivas: conectar, listar bases y tablas, desconectar. Todo lo que
// toca la red corre como tarea (tea.Cmd) fuera del hilo de la interfaz; el
// resultado vuelve como mensaje y se ignora si llega tarde (gen).

type connStatus int

const (
	statusIdle connStatus = iota
	statusConnecting
	statusConnected
	statusFailed
)

// connState es lo que se sabe de una conexión durante esta ejecución.
type connState struct {
	status connStatus
	err    error
	since  time.Time
	gen    int // cambia al conectar/desconectar: descarta resultados viejos
	cancel context.CancelFunc
	sess   *session.Session

	dbs      []string
	listing  bool
	listErr  error
	tables   map[string][]driver.TableInfo
	loading  map[string]bool
	tableErr map[string]error
}

// busy indica que hay algo en curso (para animar el indicador).
func (s *connState) busy() bool {
	if s.status == statusConnecting || s.listing {
		return true
	}
	for _, l := range s.loading {
		if l {
			return true
		}
	}
	return false
}

func (m *Model) state(name string) *connState {
	st, ok := m.conns[name]
	if !ok {
		st = &connState{}
		m.conns[name] = st
	}
	return st
}

// Mensajes de las tareas.
type (
	connectedMsg struct {
		name string
		gen  int
		sess *session.Session
		err  error
		cr   creds // lo que escribió el usuario para este intento
	}
	listedMsg struct {
		name   string
		gen    int
		db     string // "" al listar bases
		tables bool   // true: lista de tablas de db
		dbs    []string
		list   []driver.TableInfo
		err    error
	}
)

// creds son las contraseñas que escribió el usuario para un intento: la de
// la base y la del túnel SSH. Solo viven en memoria; el administrador de
// sesiones las recuerda mientras sqlark está abierto.
type creds struct {
	pw, sshPw       string
	hasPw, hasSSHPw bool
}

// connect abre la conexión guardada name. cr, si se da, trae las
// contraseñas que escribió el usuario en las ventanas de contraseña.
func (m *Model) connect(name string, given ...creds) tea.Cmd {
	c, ok := m.file.Connection(name)
	if !ok {
		return nil
	}
	st := m.state(name)
	if st.status == statusConnecting {
		return nil
	}
	t, err := session.FromSaved(*c)
	if err != nil {
		m.fail(name, err)
		return nil
	}
	var cr creds
	if len(given) > 0 {
		cr = given[0]
	}
	if cr.hasSSHPw {
		t.SetSSHPassword(cr.sshPw)
	}
	if cr.hasPw {
		t.SetPassword(cr.pw)
	} else if m.mgr.ShouldPrompt(t) {
		// La conexión pide la contraseña al conectar: se pide antes de
		// intentar, no después de un rechazo.
		m.modal = newPasswordModal(name, nil, cr)
		return nil
	}
	st.gen++
	st.status, st.err, st.since = statusConnecting, nil, m.now
	ctx, cancel := context.WithTimeout(context.Background(), m.timeout)
	st.cancel = cancel
	gen, mgr := st.gen, m.mgr
	return func() tea.Msg {
		defer cancel()
		s, err := mgr.Open(ctx, t)
		return connectedMsg{name: name, gen: gen, sess: s, err: err, cr: cr}
	}
}

func (m *Model) fail(name string, err error) {
	delete(m.openAfter, name)
	st := m.state(name)
	st.status, st.err, st.since = statusFailed, err, m.now
	m.notify(name+": "+errText(err), toastErr)
}

func (m *Model) onConnected(msg connectedMsg) tea.Cmd {
	st := m.state(msg.name)
	if msg.gen != st.gen {
		return nil // se desconectó o se volvió a pedir mientras tanto
	}
	st.cancel = nil
	if msg.err != nil {
		// Servidor SSH nuevo: se muestra su huella y el usuario decide.
		if hk, ok := session.HostKey(msg.err); ok && !hk.Changed {
			st.status, st.err = statusIdle, nil
			m.modal = newTrustModal(msg.name, hk, msg.cr)
			return nil
		}
		if session.NeedsSSHPassword(msg.err) {
			st.status, st.err = statusIdle, nil
			m.modal = newSSHPasswordModal(msg.name, msg.err, msg.cr)
			return nil
		}
		if session.NeedsPassword(msg.err) {
			st.status, st.err = statusIdle, nil
			m.modal = newPasswordModal(msg.name, msg.err, msg.cr)
			return nil
		}
		m.fail(msg.name, msg.err)
		m.rebuild("")
		return nil
	}
	st.status, st.err, st.sess, st.since = statusConnected, nil, msg.sess, m.now
	st.dbs, st.listErr, st.tables, st.tableErr = nil, nil, nil, nil
	if err := m.store.Touch(msg.name, m.now); err == nil {
		m.used[msg.name] = m.now
	}
	m.open[connID(msg.name)] = true
	m.rebuild("")
	srv := msg.sess.Server
	via := ""
	if msg.sess.Tunnel != nil {
		via = " · por túnel SSH"
	}
	m.notify(msg.name+" "+"conectada · "+srv.Flavor+" "+srv.Version+via, toastOK)
	cmd := m.loadDatabases(msg.name)
	m.afterConnect(msg.name)
	return cmd
}

// loadDatabases pide la lista de bases; si el motor no lista bases, pide
// directamente las tablas.
func (m *Model) loadDatabases(name string) tea.Cmd {
	st := m.state(name)
	if st.sess == nil {
		return nil
	}
	if !st.sess.Has(driver.CapDatabases) {
		return m.loadTables(name, "", false)
	}
	st.listing, st.listErr = true, nil
	gen, s, timeout := st.gen, st.sess, m.timeout
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		dbs, err := s.Databases(ctx)
		return listedMsg{name: name, gen: gen, dbs: dbs, err: err}
	}
}

// loadTables pide las tablas de db (force: aunque ya estén cargadas).
func (m *Model) loadTables(name, db string, force bool) tea.Cmd {
	st := m.state(name)
	if st.sess == nil || !st.sess.Has(driver.CapTables) {
		return nil
	}
	if _, ok := st.tables[db]; ok && !force {
		return nil
	}
	if st.loading == nil {
		st.loading = map[string]bool{}
	}
	if st.loading[db] {
		return nil
	}
	st.loading[db] = true
	gen, s, timeout := st.gen, st.sess, m.timeout
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		list, err := s.Tables(ctx, db)
		return listedMsg{name: name, gen: gen, db: db, tables: true, list: list, err: err}
	}
}

func (m *Model) onListed(msg listedMsg) tea.Cmd {
	st := m.state(msg.name)
	if msg.gen != st.gen || st.sess == nil {
		return nil
	}
	if broken(msg.err) {
		// La conexión se cayó: se marca y se ofrece reconectar.
		m.disconnect(msg.name, false)
		m.fail(msg.name, msg.err)
		m.rebuild("")
		return nil
	}
	var cmd tea.Cmd
	if msg.tables {
		st.loading[msg.db] = false
		if st.tables == nil {
			st.tables = map[string][]driver.TableInfo{}
			st.tableErr = map[string]error{}
		}
		if st.tableErr == nil {
			st.tableErr = map[string]error{}
		}
		st.tables[msg.db], st.tableErr[msg.db] = msg.list, msg.err
		if msg.err != nil {
			m.notify(msg.db+": "+errText(msg.err), toastErr)
		}
	} else {
		st.listing, st.dbs, st.listErr = false, msg.dbs, msg.err
		if msg.err != nil {
			m.notify(msg.name+": "+errText(msg.err), toastErr)
		}
		// La base con la que se abrió la conexión (o la única que hay) se
		// despliega sola.
		def := st.sess.DefaultDatabase()
		if def == "" && len(msg.dbs) == 1 {
			def = msg.dbs[0]
		}
		if def != "" && slices.Contains(msg.dbs, def) {
			id := dbID(msg.name, def)
			if _, set := m.open[id]; !set {
				m.open[id] = true
			}
			if m.open[id] {
				cmd = m.loadTables(msg.name, def, false)
			}
		}
	}
	m.rebuild("")
	if !msg.tables {
		m.afterConnect(msg.name)
	}
	return cmd
}

// broken indica que el error es de la conexión (se cayó o se cerró), no de
// la consulta.
func broken(err error) bool {
	return errors.Is(err, driver.ErrClosed) || errors.Is(err, driver.ErrUnreachable)
}

// disconnect cierra la conexión (y cancela lo que esté en curso).
func (m *Model) disconnect(name string, announce bool) {
	if name == "" {
		return
	}
	st := m.state(name)
	was := st.status == statusConnected || st.status == statusConnecting
	if st.cancel != nil {
		st.cancel()
	}
	_ = m.mgr.Close(name)
	gen := st.gen + 1
	*st = connState{gen: gen}
	m.rebuild(connID(name))
	if announce && was {
		m.notify(name+" desconectada", toastInfo)
	}
}

// Reload vuelve a leer las bases y tablas de la conexión (por ejemplo,
// después de cambiar la estructura desde la vista de base).
func (m *Model) Reload(name string) tea.Cmd {
	if name == "" || m.state(name).status != statusConnected {
		return nil
	}
	return m.reloadConn(name)
}

// reloadConn olvida lo que se sabe de las bases y tablas y lo vuelve a leer.
func (m *Model) reloadConn(name string) tea.Cmd {
	st := m.state(name)
	switch st.status {
	case statusConnected:
		st.sess.Refresh()
		st.dbs, st.listErr = nil, nil
		var cmds []tea.Cmd
		for db := range st.tables {
			if m.open[dbID(name, db)] || !st.sess.Has(driver.CapDatabases) {
				cmds = append(cmds, m.loadTables(name, db, true))
			}
		}
		st.tables = nil
		cmds = append(cmds, m.loadDatabases(name))
		m.rebuild("")
		m.notify("Recargando "+name, toastInfo)
		return tea.Batch(cmds...)
	case statusIdle, statusFailed:
		return m.connect(name)
	}
	return nil
}

// attachLive cuelga del nodo de una conexión lo que se sabe de ella: sus
// bases y, en las abiertas, sus tablas.
func (m *Model) attachLive(n *Node) {
	st, ok := m.conns[n.Name]
	if !ok || st.status != statusConnected || st.sess == nil {
		return
	}
	if f := st.sess.Server.Flavor; f != "" && f != "sqlite" {
		n.Conn.Driver = f
	}
	if !st.sess.Has(driver.CapDatabases) {
		n.Children = m.tableNodes(n.Name, "", st)
		return
	}
	for _, db := range m.favoritesFirst(n.Name, st.dbs) {
		d := &Node{ID: dbID(n.Name, db), Kind: KindDatabase, Name: db, ConnName: n.Name, Database: db}
		d.Children = m.tableNodes(n.Name, db, st)
		n.Children = append(n.Children, d)
	}
}

func (m *Model) tableNodes(conn, db string, st *connState) []*Node {
	list := st.tables[db]
	out := make([]*Node, 0, len(list))
	for _, t := range list {
		out = append(out, &Node{
			ID: tableID(conn, db, t.Name), Kind: KindTable, Name: t.Name,
			ConnName: conn, Database: db, View: t.Kind == driver.KindView,
		})
	}
	return out
}

// --- Revisar carpetas ------------------------------------------------------------

type scannedMsg struct {
	path     string
	projects []config.Project
	err      error
	// rescan: revisión de una carpeta que ya existe (r), no desde la ventana.
	rescan bool
}

// scanCmd revisa la carpeta fuera del hilo de la interfaz.
func scanCmd(path string, rescan bool) tea.Cmd {
	return func() tea.Msg {
		ps, err := config.ScanFolder(path)
		return scannedMsg{path: path, projects: ps, err: err, rescan: rescan}
	}
}

// rescan vuelve a revisar una carpeta: solo agrega lo nuevo.
func (m *Model) rescan(folder *Node) tea.Cmd {
	m.notify("Revisando "+folder.Name+"…", toastInfo)
	return scanCmd(folder.FolderPath, true)
}

func (m *Model) onScanned(msg scannedMsg) tea.Cmd {
	if !msg.rescan {
		if s, ok := m.modal.(*scanModal); ok {
			s.done(m, msg)
		}
		return nil
	}
	if msg.err != nil {
		m.notify(msg.err.Error(), toastErr)
		return nil
	}
	var res config.ScanResult
	before := m.connNames()
	ok := m.save(func(f *config.File) error {
		res = f.ApplyScan(msg.path, msg.projects, nil, m.now)
		return nil
	})
	if !ok {
		return nil
	}
	m.glowNew(before)
	m.rebuild(folderID(msg.path))
	name := display(msg.path)
	if res.Connections == 0 {
		m.notify("Sin cambios en "+name+": no hay proyectos nuevos", toastInfo)
		return nil
	}
	m.notify(plural(res.Projects, "proyecto", "proyectos")+" con "+
		plural(res.Connections, "conexión nueva", "conexiones nuevas")+" en "+name+" · no se quitó nada", toastOK)
	return nil
}

// connNames devuelve los nombres de las conexiones guardadas.
func (m *Model) connNames() map[string]bool {
	out := map[string]bool{}
	for _, c := range m.file.Connections {
		out[c.Name] = true
	}
	return out
}

// glowNew hace brillar las conexiones (y sus proyectos) que no estaban.
func (m *Model) glowNew(before map[string]bool) {
	for _, c := range m.file.Connections {
		if before[c.Name] {
			continue
		}
		m.glow(connID(c.Name))
		if c.Project != "" && c.Group == "" {
			m.glow(projectID(c.Folder, c.Project))
		}
	}
}
