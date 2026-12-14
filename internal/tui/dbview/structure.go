// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package dbview

import (
	tea "charm.land/bubbletea/v2"

	"github.com/Abdiel130/sqlark/internal/schema"
	"github.com/Abdiel130/sqlark/internal/tui/ddlform"
)

// Estructura de las tablas: crear (n), editar (e) y eliminar (d) desde la
// lista de tablas. El formulario y la confirmación son los de ddlform; aquí
// solo se abre la ventana y, al terminar, se pone al día la vista.

// ddlModal muestra un flujo de estructura en la ventana flotante.
type ddlModal struct{ f *ddlform.Flow }

func (d *ddlModal) update(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	cmd := d.f.Key(k)
	if d.f.Done() {
		return true, tea.Batch(cmd, m.afterDDL(d.f.Result()))
	}
	return false, cmd
}

func (d *ddlModal) view(m *Model) (string, []string, int) {
	w := d.f.Width(m.w)
	return d.f.Title(), d.f.Body(m.th, w-4, max(m.h-10, 8)), w
}

func (d *ddlModal) hints(m *Model) string { return d.f.Hints(m.th) }

// startDDL abre el formulario para crear una tabla, o el de editar o
// eliminar la tabla indicada.
func (m *Model) startDDL(a schema.Action, table string) tea.Cmd {
	ed := m.o.Schema
	if !ed.Tables() {
		why := "La demostración no cambia la estructura"
		if ed != nil {
			why = "No se puede cambiar la estructura: " + ed.Why(true)
		}
		m.notify(why, toastInfo)
		return nil
	}
	if a != schema.Create {
		if table == "" {
			return nil
		}
		if t := m.tableInfo(table); t != nil && t.View {
			m.notify(table+" es una vista: sqlark todavía no edita vistas", toastInfo)
			return nil
		}
		if p := m.pend[table]; p != nil && p.count() > 0 {
			m.notify(table+" tiene cambios sin guardar: guárdalos (ctrl+s) o descártalos antes", toastWarn)
			return nil
		}
	}
	names := make([]string, 0, len(m.tables))
	for _, t := range m.tables {
		names = append(names, t.Name)
	}
	f, cmd := ddlform.Start(ddlform.Request{
		Editor: ed, Kind: ddlform.KindTable, Action: a, Database: m.o.Database, Name: table, Tables: names,
	})
	m.modal = &ddlModal{f: f}
	return cmd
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
		return tea.Batch(cmd, m.afterDDL(d.f.Result()))
	}
	return cmd
}

// afterDDL pone la vista al día: la lista de tablas se vuelve a leer, las
// pestañas siguen a una tabla que cambió de nombre y se cierran las de una
// tabla eliminada.
func (m *Model) afterDDL(r ddlform.Result) tea.Cmd {
	if !r.Applied {
		return nil
	}
	m.structChanged = true
	m.forgetSchemas()
	m.notify(r.Message(), toastOK)
	switch r.Action {
	case schema.Create:
		m.selectAfter = r.Name
	case schema.Edit:
		old, name := r.OldName, r.Name
		for _, t := range m.tabs {
			delete(t.views, old)
			if t.table == old {
				t.table = name
			}
		}
		delete(m.pend, old)
		if old != name {
			m.base.RenameTable(old, name)
			m.savePrefs()
		}
		m.selectAfter = name
	case schema.Drop:
		for i := len(m.tabs) - 1; i >= 0; i-- {
			if m.tabs[i].table == r.OldName {
				m.closeTab(i)
			}
		}
		for _, t := range m.tabs {
			delete(t.views, r.OldName)
		}
		delete(m.pend, r.OldName)
		m.base.ForgetTable(r.OldName)
		m.savePrefs()
	}
	return m.loadTables()
}

// StructureChanged indica que se creó, cambió o eliminó alguna tabla: quien
// orquesta pone al día la lista de la pantalla de conexiones.
func (m *Model) StructureChanged() bool { return m.structChanged }
