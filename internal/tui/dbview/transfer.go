// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package dbview

import (
	"context"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Abdiel130/sqlark/internal/driver"
	"github.com/Abdiel130/sqlark/internal/tui/transferform"
)

// Exportar desde la vista de base: «E» en la lista de tablas exporta la
// tabla; en los datos, lo que se ve (columnas elegidas, filtro y orden); en
// los resultados de la consola, el resultado (se vuelve a correr la consulta
// completa) con sus columnas elegidas. «i» en la lista de tablas o en los
// datos importa un CSV a la tabla. La ventana es la de transferform.

// transferModal muestra una exportación o importación en la ventana
// flotante; table es la tabla que se importa ("" al exportar).
type transferModal struct {
	f     *transferform.Flow
	table string
}

func (d *transferModal) update(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	cmd := d.f.Key(k)
	if d.f.Done() {
		return true, tea.Batch(cmd, m.afterTransfer(d.table, d.f.Result()))
	}
	return false, cmd
}

func (d *transferModal) view(m *Model) (string, []string, int) {
	w := d.f.Width(m.w)
	return d.f.Title(), d.f.Body(m.th, w-4, max(m.h-10, 8)), w
}

func (d *transferModal) hints(m *Model) string { return d.f.Hints(m.th) }

// exportSpec es lo que se exporta.
type exportSpec struct {
	table, query string
	// cols: columnas elegidas del resultado de query (por posición).
	cols []int
	// selection describe lo que se eligió en la rejilla ("" si es todo).
	selection string
}

// startExport abre la ventana para exportar una tabla o el resultado de una
// consulta de lectura.
func (m *Model) startExport(table, query string) tea.Cmd {
	return m.openExport(exportSpec{table: table, query: query})
}

func (m *Model) openExport(e exportSpec) tea.Cmd {
	if m.o.Transfer == nil || !m.o.Transfer.Info.Has(driver.CapExport) {
		why := "La demostración no exporta"
		if !m.o.Demo {
			why = "Este motor todavía no exporta en sqlark"
		}
		m.notify(why, toastInfo)
		return nil
	}
	if e.table == "" && e.query == "" {
		return nil
	}
	req := *m.o.Transfer
	req.Kind, req.Table, req.Query = transferform.Export, e.table, e.query
	req.Columns, req.Selection = e.cols, e.selection
	if req.Database == "" {
		req.Database = m.o.Database
	}
	m.modal = &transferModal{f: transferform.Start(req)}
	return nil
}

// exportGrid exporta lo que se ve en la rejilla de una tabla: las columnas
// elegidas (o todas), con su filtro y su orden, sin el límite de filas de la
// pantalla. Sin nada elegido ni filtro ni orden, la tabla completa.
func (m *Model) exportGrid(v *tableView) tea.Cmd {
	if v.sheet {
		return nil // el resultado lo exporta la consola
	}
	cols := v.selCols()
	if len(cols) == 0 && strings.TrimSpace(v.where) == "" && strings.TrimSpace(v.order) == "" {
		return m.startExport(v.name, "")
	}
	sel, ok := m.o.Source.(Selector)
	if !ok || v.schema == nil {
		return m.startExport(v.name, "")
	}
	names := make([]string, 0, len(cols))
	for _, c := range cols {
		if c < len(v.schema.Columns) {
			names = append(names, v.schema.Columns[c].Name)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	q, err := sel.SelectQuery(ctx, v.name, names, v.where, v.order)
	if err != nil {
		m.notify("No se pudo exportar: "+err.Error(), toastWarn)
		return nil
	}
	return m.openExport(exportSpec{table: v.name, query: q, selection: selectionText(len(names), v.where, v.order)})
}

// exportSheet exporta el resultado de una consulta: las columnas elegidas o
// todas.
func (m *Model) exportSheet(v *tableView, query string) tea.Cmd {
	cols := v.selCols()
	return m.openExport(exportSpec{query: query, cols: cols, selection: selectionText(len(cols), "", "")})
}

// selectionText describe lo elegido: «3 columnas · con filtro · ordenada».
func selectionText(cols int, where, order string) string {
	var parts []string
	switch {
	case cols == 1:
		parts = append(parts, "1 columna")
	case cols > 1:
		parts = append(parts, strconv.Itoa(cols)+" columnas")
	}
	if strings.TrimSpace(where) != "" {
		parts = append(parts, "con filtro")
	}
	if strings.TrimSpace(order) != "" {
		parts = append(parts, "ordenada")
	}
	return strings.Join(parts, " · ")
}

// onTransfer recibe el final de la tarea de la ventana abierta.
func (m *Model) onTransfer(msg transferform.Msg) tea.Cmd {
	d, ok := m.modal.(*transferModal)
	if !ok || transferform.Of(msg) != d.f {
		return nil
	}
	return d.f.Handle(msg)
}

func (m *Model) afterTransfer(table string, r transferform.Result) tea.Cmd {
	switch {
	case r.Message == "":
	case r.Failed:
		m.notify(r.Message, toastWarn)
	default:
		m.notify(r.Message, toastOK)
	}
	if table == "" || !r.Changed {
		return nil
	}
	// Las filas cambiaron: se vuelven a leer al mostrarse; la que está al
	// frente, ya.
	m.viewsOf(table, func(v *tableView) { v.stale = true })
	if v := m.view(); v != nil && v.name == table && !m.consoleOn && !v.loading && !v.applying {
		return tea.Batch(m.loadTables(), m.reread(v, false, true))
	}
	return m.loadTables()
}

// startImport abre la ventana para importar un CSV a la tabla.
func (m *Model) startImport(table string) tea.Cmd {
	if table == "" {
		return nil
	}
	if m.o.Transfer == nil || !m.o.Transfer.Info.Has(driver.CapImport) {
		why := "La demostración no importa"
		if !m.o.Demo {
			why = "Este motor todavía no importa en sqlark"
		}
		m.notify(why, toastInfo)
		return nil
	}
	if t := m.tableInfo(table); t != nil && t.View {
		m.notify(table+" es una vista: el CSV se importa a una tabla", toastInfo)
		return nil
	}
	req := *m.o.Transfer
	req.Kind, req.Table = transferform.Import, table
	if req.Database == "" {
		req.Database = m.o.Database
	}
	m.modal = &transferModal{f: transferform.Start(req), table: table}
	return nil
}
