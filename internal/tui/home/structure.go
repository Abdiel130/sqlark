// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package home

import (
	tea "charm.land/bubbletea/v2"

	"github.com/Abdiel130/sqlark/internal/config"
	"github.com/Abdiel130/sqlark/internal/driver"
	"github.com/Abdiel130/sqlark/internal/schema"
	"github.com/Abdiel130/sqlark/internal/tui/ddlform"
)

// Estructura desde el árbol: sobre una conexión abierta, una base o una
// tabla se crean (c tabla o base, C base), editan (e) y eliminan (d) bases y
// tablas. El formulario y la confirmación son los de ddlform; aquí se elige
// qué se pide y, al terminar, se vuelven a leer las bases y tablas.

// ddlModal muestra un flujo de estructura en la ventana flotante.
type ddlModal struct {
	f    *ddlform.Flow
	conn string
}

func (d *ddlModal) update(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	cmd := d.f.Key(k)
	if d.f.Done() {
		return true, tea.Batch(cmd, m.afterDDL(d.conn, d.f.Result()))
	}
	return false, cmd
}

func (d *ddlModal) view(m *Model) (string, []string, int) {
	w := d.f.Width(m.w)
	return d.f.Title(), d.f.Body(m.th, w-4, max(m.h-10, 8)), w
}

func (d *ddlModal) hints(m *Model) string { return d.f.Hints(m.th) }

func (d *ddlModal) animating(*Model) bool { return d.f.Busy() }

// editorFor prepara el editor de estructura de una conexión abierta, con el
// modo que tiene guardado (o el de su URL, si pide solo lectura).
func (m *Model) editorFor(conn string) (*schema.Editor, string) {
	st := m.state(conn)
	if st.sess == nil {
		return nil, "conéctala primero (⏎)"
	}
	return schema.New(st.sess.Conn, st.sess.Info(), m.modeOf(conn)), ""
}

// databaseOf es la base del nodo: la base misma, la de una tabla o, en una
// conexión sin bases (SQLite), ninguna.
func databaseOf(n *Node) string {
	switch n.Kind {
	case KindDatabase:
		return n.Name
	case KindTable:
		return n.Database
	}
	return ""
}

// startDDL abre el formulario o la confirmación para el nodo.
func (m *Model) startDDL(n *Node, kind ddlform.Kind, a schema.Action) tea.Cmd {
	if n == nil {
		return nil
	}
	conn := m.connOf(n)
	if conn == "" {
		return nil
	}
	ed, why := m.editorFor(conn)
	if ed == nil {
		m.notify(conn+": "+why, toastInfo)
		return nil
	}
	tables := kind == ddlform.KindTable
	if (tables && !ed.Tables()) || (!tables && !ed.Databases()) {
		m.notify("No se puede: "+ed.Why(tables), toastInfo)
		return nil
	}
	req := ddlform.Request{Editor: ed, Kind: kind, Action: a}
	switch {
	case tables:
		req.Database = databaseOf(n)
		st := m.state(conn)
		if n.Kind == KindConn && len(st.dbs) == 1 {
			req.Database = st.dbs[0] // SQLite: su única base (main)
		}
		if a != schema.Create {
			if n.Kind != KindTable {
				return nil
			}
			if n.View {
				m.notify(n.Name+" es una vista: sqlark todavía no edita vistas", toastInfo)
				return nil
			}
			req.Name = n.Name
		}
		for _, t := range st.tables[req.Database] {
			req.Tables = append(req.Tables, t.Name)
		}
	case a != schema.Create:
		if n.Kind != KindDatabase {
			return nil
		}
		req.Name = n.Name
	}
	f, cmd := ddlform.Start(req)
	m.modal = &ddlModal{f: f, conn: conn}
	return cmd
}

// createHere es «c»: sobre una conexión con bases, una base nueva; sobre una
// base, una tabla, o en una conexión sin bases (SQLite), una tabla.
func (m *Model) createHere(n *Node) tea.Cmd {
	if n == nil {
		return nil
	}
	switch n.Kind {
	case KindConn:
		if st := m.state(n.Name); st.sess != nil && st.sess.Has(driver.CapDatabases) && st.sess.Has(driver.CapDatabaseDDL) {
			return m.startDDL(n, ddlform.KindDatabase, schema.Create)
		}
		return m.startDDL(n, ddlform.KindTable, schema.Create)
	case KindDatabase, KindTable:
		return m.startDDL(n, ddlform.KindTable, schema.Create)
	}
	return nil
}

// onDDL recibe el resultado de una tarea del flujo abierto.
func (m *Model) onDDL(msg ddlform.Msg) tea.Cmd {
	d, ok := m.modal.(*ddlModal)
	if !ok || ddlform.Of(msg) != d.f {
		return nil
	}
	cmd := d.f.Handle(msg)
	if d.f.Done() {
		m.modal = nil
		return tea.Batch(cmd, m.afterDDL(d.conn, d.f.Result()))
	}
	return cmd
}

// afterDDL avisa y vuelve a leer las bases y tablas de la conexión. Una
// base nueva se despliega para ver sus tablas.
func (m *Model) afterDDL(conn string, r ddlform.Result) tea.Cmd {
	if !r.Applied {
		return nil
	}
	// El cursor queda en lo que se creó o editó; al eliminar, en su padre.
	switch {
	case r.Kind == ddlform.KindDatabase && r.Action == schema.Drop:
		st := m.state(conn)
		delete(st.tables, r.OldName)
		delete(m.open, dbID(conn, r.OldName))
		m.updateFavorites(func(p *config.Prefs) { p.ForgetFavorite(conn, r.OldName) })
		m.want = connID(conn)
	case r.Kind == ddlform.KindDatabase:
		if r.Action == schema.Create {
			m.open[dbID(conn, r.Name)] = true
		} else if r.OldName != r.Name && m.favs.IsFavorite(conn, r.OldName) {
			m.updateFavorites(func(p *config.Prefs) {
				p.ForgetFavorite(conn, r.OldName)
				p.ToggleFavorite(conn, r.Name)
			})
		}
		m.want = dbID(conn, r.Name)
	case r.Action == schema.Drop:
		m.want = m.tableParent(conn, r.Database)
	default:
		m.open[m.tableParent(conn, r.Database)] = true
		m.want = tableID(conn, r.Database, r.Name)
	}
	cmd := m.reloadConn(conn)
	m.notify(r.Message(), toastOK) // después: recargar avisa por su cuenta
	return cmd
}

// manages indica si la conexión del nodo administra bases (crear, editar y
// eliminar): para mostrar esas teclas solo donde sirven.
func (m *Model) manages(n *Node) bool {
	st := m.state(m.connOf(n))
	return st.sess != nil && st.sess.Has(driver.CapDatabaseDDL)
}

// tableParent es el nodo bajo el que cuelgan las tablas de la base: la base
// o, en una conexión sin bases (SQLite), la conexión misma.
func (m *Model) tableParent(conn, db string) string {
	if st := m.state(conn); st.sess != nil && !st.sess.Has(driver.CapDatabases) {
		return connID(conn)
	}
	return dbID(conn, db)
}
