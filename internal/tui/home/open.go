// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package home

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Abdiel130/sqlark/internal/driver"
)

// Abrir una base: Enter en una base, en una tabla o en una conexión (si se
// sabe con qué base abre) pide pasar a la vista de base. Quien orquesta la
// interfaz recoge el pedido con TakeOpen y hace la transición; la fila del
// cursor es de donde se abre el telón.

// OpenRequest es lo que se pidió abrir.
type OpenRequest struct {
	Conn, Database, Table string
	Engine, Server        string
	ReadOnly              bool
	// Production pide revisar y confirmar los cambios antes de guardarlos.
	Production bool
	// Live es la conexión abierta e Info, su motor (nil si no hay sesión).
	Live driver.Conn
	Info driver.Info
	// Y es la fila de la pantalla desde donde se abre (la del cursor) y
	// Anchor, dónde brilla el horizonte (0..1 del ancho).
	Y      int
	Anchor float64
}

// TakeOpen devuelve el pedido pendiente de abrir una base, si hay, y lo olvida.
func (m *Model) TakeOpen() (OpenRequest, bool) {
	if m.openReq == nil {
		return OpenRequest{}, false
	}
	r := *m.openReq
	m.openReq = nil
	return r, true
}

// CursorY es la fila de la pantalla donde está el cursor del árbol (a donde
// vuelve el telón al cerrar la vista de base).
func (m *Model) CursorY() int { return bodyTop + 2 + m.cur - m.off }

// CursorAnchor es la posición horizontal del nombre bajo el cursor (0..1).
func (m *Model) CursorAnchor() float64 {
	if m.w <= 0 || m.cur < 0 || m.cur >= len(m.rows) {
		return 0.2
	}
	x := 4 + 2*m.rows[m.cur].depth
	return float64(x) / float64(m.w)
}

// bodyTop es la primera fila del cuerpo (encabezado, horizonte, aire).
const bodyTop = 3

// requestOpen pide abrir conn/db (y, si se da, la tabla).
func (m *Model) requestOpen(conn, db, table string) {
	st := m.state(conn)
	r := OpenRequest{Conn: conn, Database: db, Table: table, Y: m.CursorY(), Anchor: m.CursorAnchor()}
	if c, ok := m.file.Connection(conn); ok {
		r.ReadOnly = c.ReadOnly
		r.Production = c.IsProduction()
	}
	if st.sess != nil {
		srv := st.sess.Server
		r.Engine = srv.Flavor
		r.Server = srv.Flavor + " " + srv.Version
		r.Live, r.Info = st.sess.Conn, st.sess.Info()
	}
	m.openReq = &r
}

// openConn abre la base con la que trabaja la conexión: la que indica su
// configuración, la única que hay o, si el motor no tiene bases (SQLite),
// el archivo mismo. Si no se sabe cuál, despliega las bases para elegir.
func (m *Model) openConn(n *Node) tea.Cmd {
	st := m.state(n.Name)
	if st.sess == nil {
		return nil
	}
	if !st.sess.Has(driver.CapDatabases) {
		m.requestOpen(n.Name, "", "")
		return nil
	}
	db := st.sess.DefaultDatabase()
	if db == "" && len(st.dbs) == 1 {
		db = st.dbs[0]
	}
	if db != "" {
		m.requestOpen(n.Name, db, "")
		return nil
	}
	if st.listing {
		m.openAfter[n.Name] = true
		return nil
	}
	if !n.Open {
		m.setOpen(n, true)
		m.rebuild(n.ID)
	}
	m.step(1)
	m.notify("Elige la base de datos que quieres abrir", toastInfo)
	return nil
}

// afterConnect abre la base si la conexión se pidió con Enter y ya se sabe
// cuál es.
func (m *Model) afterConnect(name string) {
	if !m.openAfter[name] {
		return
	}
	st := m.state(name)
	if st.sess == nil || st.listing {
		return
	}
	delete(m.openAfter, name)
	if n := m.ws.find(connID(name)); n != nil {
		m.refresh(n.ID)
		m.openConn(n)
	}
}

// --- Ratón -------------------------------------------------------------------

type click struct {
	x, y int
	at   time.Time
}

// Mouse maneja el ratón: clic elige, doble clic hace lo mismo que Enter y la
// rueda recorre el árbol.
func (m *Model) Mouse(msg tea.MouseMsg) tea.Cmd {
	m.now = time.Now()
	if m.modal != nil || m.ws.Empty() || m.loadErr != nil {
		return nil
	}
	mo := msg.Mouse()
	treeW, _ := m.layout()
	switch msg.(type) {
	case tea.MouseWheelMsg:
		switch mo.Button {
		case tea.MouseWheelUp:
			for range 3 {
				m.step(-1)
			}
		case tea.MouseWheelDown:
			for range 3 {
				m.step(1)
			}
		}
		return nil
	case tea.MouseClickMsg:
		if mo.Button != tea.MouseLeft || mo.X > treeW+1 {
			return nil
		}
	default:
		return nil
	}
	double := m.last.y == mo.Y && m.now.Sub(m.last.at) < 400*time.Millisecond
	m.last = click{mo.X, mo.Y, m.now}
	switch y := mo.Y - bodyTop; {
	case y == 0:
		m.searching = true
		return nil
	case y >= 2:
		i := m.off + y - 2
		if i < 0 || i >= len(m.rows) || !m.rows[i].selectable() {
			return nil
		}
		m.cur = i
		if double {
			m.last = click{}
			return m.activate(m.Selected())
		}
	}
	return nil
}
