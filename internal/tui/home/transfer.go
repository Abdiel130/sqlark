// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package home

import (
	tea "charm.land/bubbletea/v2"

	"github.com/Abdiel130/sqlark/internal/driver"
	"github.com/Abdiel130/sqlark/internal/schema"
	"github.com/Abdiel130/sqlark/internal/tui/transferform"
)

// Importar y exportar desde el árbol: «i» sobre una conexión corre un guion
// en la raíz del servidor y sobre una base (o tabla) dentro de esa base; «E»
// respalda la base o la tabla seleccionada. La ventana es la de
// transferform; aquí se elige qué se pide y, al importar, se vuelven a leer
// las bases y tablas.

// transferModal muestra una importación o exportación en la ventana flotante.
type transferModal struct {
	f    *transferform.Flow
	conn string
}

func (d *transferModal) update(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	cmd := d.f.Key(k)
	if d.f.Done() {
		return true, tea.Batch(cmd, m.afterTransfer(d.conn, d.f.Result()))
	}
	return false, cmd
}

func (d *transferModal) view(m *Model) (string, []string, int) {
	w := d.f.Width(m.w)
	return d.f.Title(), d.f.Body(m.th, w-4, max(m.h-10, 8)), w
}

func (d *transferModal) hints(m *Model) string { return d.f.Hints(m.th) }

func (d *transferModal) animating(*Model) bool { return d.f.Busy() }

// modeOf es el modo de trabajo de una conexión abierta: el que tiene
// guardado o el de su URL, si pide solo lectura.
func (m *Model) modeOf(conn string) schema.Mode {
	st := m.state(conn)
	readOnly := st.sess != nil && st.sess.Target.Config.ReadOnly
	production := false
	if c, ok := m.file.Connection(conn); ok {
		readOnly = readOnly || c.ReadOnly
		production = c.IsProduction()
	}
	return schema.ModeOf(readOnly, production)
}

// startTransfer abre la ventana de importar o exportar para el nodo.
func (m *Model) startTransfer(n *Node, kind transferform.Kind) tea.Cmd {
	if n == nil {
		return nil
	}
	conn := m.connOf(n)
	if conn == "" {
		return nil
	}
	st := m.state(conn)
	if st.sess == nil {
		m.notify(conn+": conéctala primero (⏎)", toastInfo)
		return nil
	}
	capability := driver.CapImport
	if kind == transferform.Export {
		capability = driver.CapExport
	}
	if !st.sess.Has(capability) {
		m.notify(st.sess.Info().DisplayName+" todavía no sabe importar ni exportar en sqlark", toastInfo)
		return nil
	}
	databases := st.sess.Has(driver.CapDatabases)
	req := transferform.Request{
		Kind:       kind,
		Conn:       st.sess.Conn,
		Info:       st.sess.Info(),
		Mode:       m.modeOf(conn),
		Connection: conn,
		Database:   databaseOf(n),
		Databases:  st.sess.Has(driver.CapDatabaseDDL),
	}
	if kind == transferform.Import && n.Kind == KindTable {
		req.Table = n.Name // un CSV a la tabla
	}
	if kind == transferform.Export {
		switch {
		case n.Kind == KindTable:
			req.Table = n.Name
		case n.Kind == KindConn && databases:
			m.notify("Elige la base que quieres exportar", toastInfo)
			return nil
		}
	}
	m.modal = &transferModal{f: transferform.Start(req), conn: conn}
	return nil
}

// onTransfer recibe el final de la tarea de la ventana abierta.
func (m *Model) onTransfer(msg transferform.Msg) tea.Cmd {
	d, ok := m.modal.(*transferModal)
	if !ok || transferform.Of(msg) != d.f {
		return nil
	}
	return d.f.Handle(msg)
}

// afterTransfer avisa y, si se importó algo, vuelve a leer las bases y
// tablas de la conexión.
func (m *Model) afterTransfer(conn string, r transferform.Result) tea.Cmd {
	if r.Message == "" {
		return nil
	}
	var cmd tea.Cmd
	if r.Changed {
		cmd = m.reloadConn(conn)
	}
	kind := toastOK
	if r.Failed {
		kind = toastErr
	}
	m.notify(r.Message, kind)
	return cmd
}
