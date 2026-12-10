// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package dbview

import (
	tea "charm.land/bubbletea/v2"

	"github.com/Abdiel130/sqlark/internal/tui/transferform"
)

// Exportar desde la vista de base: «E» en la lista de tablas o en los datos
// exporta la tabla; en los resultados de la consola, el resultado (se vuelve
// a correr la consulta completa). La ventana es la de transferform.

// transferModal muestra una exportación en la ventana flotante.
type transferModal struct{ f *transferform.Flow }

func (d *transferModal) update(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	cmd := d.f.Key(k)
	if d.f.Done() {
		m.afterTransfer(d.f.Result())
		return true, cmd
	}
	return false, cmd
}

func (d *transferModal) view(m *Model) (string, []string, int) {
	w := d.f.Width(m.w)
	return d.f.Title(), d.f.Body(m.th, w-4, max(m.h-10, 8)), w
}

func (d *transferModal) hints(m *Model) string { return d.f.Hints(m.th) }

// startExport abre la ventana para exportar una tabla o el resultado de una
// consulta de lectura.
func (m *Model) startExport(table, query string) tea.Cmd {
	if m.o.Transfer == nil {
		why := "La demostración no exporta"
		if !m.o.Demo {
			why = "Este motor todavía no exporta en sqlark"
		}
		m.notify(why, toastInfo)
		return nil
	}
	if table == "" && query == "" {
		return nil
	}
	req := *m.o.Transfer
	req.Kind, req.Table, req.Query = transferform.Export, table, query
	if req.Database == "" {
		req.Database = m.o.Database
	}
	m.modal = &transferModal{f: transferform.Start(req)}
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

func (m *Model) afterTransfer(r transferform.Result) {
	switch {
	case r.Message == "":
	case r.Failed:
		m.notify(r.Message, toastWarn)
	default:
		m.notify(r.Message, toastOK)
	}
}
