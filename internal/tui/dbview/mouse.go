// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package dbview

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Abdiel130/sqlark/internal/config"
)

// El ratón hace lo mismo que el teclado, sin aprender nada: clic elige
// (tabla, celda, pestaña, campo de la barra), doble clic abre o edita, la
// rueda desplaza (con shift, de lado) y arrastrar cambia el ancho del panel
// de tablas o, en el orden propio, mueve una tabla.

type dragKind int

const (
	dragNone dragKind = iota
	dragResize
	dragTable
)

type drag struct {
	kind  dragKind
	table string
}

type click struct {
	x, y int
	at   time.Time
}

// double dice si este clic completa un doble clic.
func (m *Model) double(x, y int) bool {
	d := m.lastClick.y == y && abs(m.lastClick.x-x) <= 2 && m.now.Sub(m.lastClick.at) < doubleClick
	m.lastClick = click{x, y, m.now}
	if d {
		m.lastClick = click{}
	}
	return d
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func (m *Model) mouse(msg tea.MouseMsg) tea.Cmd {
	mo := msg.Mouse()
	g := m.geom()
	switch msg.(type) {
	case tea.MouseWheelMsg:
		return m.wheel(g, mo)
	case tea.MouseMotionMsg:
		return m.dragTo(g, mo)
	case tea.MouseReleaseMsg:
		if m.drag.kind == dragResize {
			m.saveSettings()
		}
		if m.drag.kind == dragTable {
			m.savePrefs()
		}
		m.drag = drag{}
		return nil
	case tea.MouseClickMsg:
		if mo.Button != tea.MouseLeft && mo.Button != tea.MouseMiddle {
			return nil
		}
		if mo.Button == tea.MouseLeft {
			if cmd, done := m.completeClick(mo.X, mo.Y); done {
				return cmd
			}
		}
		return m.clickAt(g, mo.X, mo.Y, mo.Button, mo.Mod)
	}
	return nil
}

// clickAt maneja un clic. ctrl+clic en algo que apunta a otra tabla (una
// llave foránea, una relación) la abre en otra pestaña, igual que ctrl+clic
// o clic medio en la lista de tablas; shift+clic (o alt+clic) en una celda
// elige su columna para copiar.
func (m *Model) clickAt(g geom, x, y int, button tea.MouseButton, mod tea.KeyMod) tea.Cmd {
	ctrl := mod&tea.ModCtrl != 0
	pick := mod&(tea.ModShift|tea.ModAlt) != 0
	if button == tea.MouseMiddle {
		// El clic medio solo abre o cierra pestañas.
		switch {
		case m.edit != nil || m.modal != nil:
			return nil
		case g.strip.has(x, y):
			return m.clickStrip(x-g.strip.x, button, false)
		case g.side.w > 0 && g.side.has(x, y):
			return m.clickSide(g, x, y, false, true)
		}
		return nil
	}
	double := m.double(x, y)
	// Con el editor abierto, un clic fuera confirma el valor.
	if m.edit != nil {
		lines, ex, ey := m.edit.layout(m, g)
		if (rect{ex, ey, ansiWidth(lines[0]), len(lines)}).has(x, y) {
			return nil
		}
		if v := m.view(); v != nil && !m.edit.readOnly && !m.edit.commit(m, v) {
			return nil
		}
		m.edit = nil
	}
	if m.consoleOn && m.modal == nil && g.main.w > 0 && g.main.has(x, y) {
		return m.consoleClick(g, x, y)
	}
	if m.modal != nil {
		if !m.modalRect().has(x, y) {
			m.modal = nil
		}
		return nil
	}
	switch {
	case y == 0:
		// El nombre de la conexión en el encabezado vuelve a las conexiones.
		if x < 12+runeLen(m.o.Conn)+4 {
			m.leave()
		}
		return nil
	case g.strip.has(x, y):
		return m.clickStrip(x-g.strip.x, button, double)
	case g.sep >= 0 && x >= g.sep-1 && x <= g.sep+1 && y >= g.side.y && y < g.side.y+g.side.h:
		m.drag = drag{kind: dragResize}
		return nil
	case g.side.w > 0 && g.side.has(x, y):
		return m.clickSide(g, x, y, double, ctrl)
	case g.main.w > 0 && g.main.has(x, y):
		return m.clickMain(g, x, y, double, ctrl, pick)
	}
	return nil
}

// clickSide elige una tabla de la lista; newTab (ctrl+clic o clic medio) la
// abre en otra pestaña.
func (m *Model) clickSide(g geom, x, y int, double, newTab bool) tea.Cmd {
	m.focus = focusTables
	switch y - g.side.y {
	case 0:
		if x >= g.side.x+g.side.w-runeLen(m.base.Sort)-3 {
			m.cycleSort(1)
		}
		return nil
	case 1:
		m.side.searching = true
		return nil
	case 2:
		return nil
	}
	i := m.side.off + (y - g.side.y - 3)
	if i < 0 || i >= len(m.side.rows) || !m.side.rows[i].selectable() {
		return nil
	}
	m.side.cur = i
	name := m.side.rows[i].table
	if newTab {
		return m.openTab(name, "", false, false)
	}
	if m.base.Sort == config.SortCustom && m.side.query == "" {
		m.drag = drag{kind: dragTable, table: name}
	}
	cmd := m.show(name, false)
	if double {
		return tea.Batch(cmd, m.setFocus(focusMain))
	}
	return cmd
}

func (m *Model) clickMain(g geom, x, y int, double, ctrl, pick bool) tea.Cmd {
	v := m.view()
	if v == nil {
		return nil
	}
	rx := x - g.main.x
	switch {
	case y == g.tabsY || y == g.lineY:
		for t := range tabCount {
			tx, tw := m.tabSlot(g, t)
			if rx >= tx-1 && rx <= tx+tw {
				m.setTab(t)
				m.focus = focusMain
				return nil
			}
		}
		return nil
	case y == g.barY && m.tab == tabData:
		for _, s := range m.barSlots(g.main.w) {
			if rx >= s.labelX && rx < s.x+s.w {
				m.focus = focusBar
				m.barField = s.field
				in := v.field(s.field)
				in.pos = min(max(rx-s.x, 0), len(in.r))
				return nil
			}
		}
		return nil
	case y == g.stripY && m.tab == tabData:
		if v.pend.count() > 0 {
			return m.review()
		}
		return nil
	case !g.content.has(x, y):
		return nil
	}
	m.focus = focusMain
	m.countUse()
	if m.tab != tabData {
		if m.tab == tabDDL {
			return nil
		}
		i := v.loff[m.tab] + (y - g.content.y - 2)
		if i >= 0 && i < m.listLen(v, m.tab) {
			v.lcur[m.tab] = i
			switch {
			case ctrl:
				return m.followItem(v)
			case double:
				return m.activate(v)
			}
		}
		return nil
	}
	if v.schema == nil {
		return nil
	}
	// Ficha: elige la columna del renglón; en el encabezado de la vista de
	// registro, las flechas cambian de fila.
	if g.rec.w > 0 && g.rec.has(x, y) {
		line := y - g.rec.y
		if line == 0 && g.grid.w == 0 {
			if x >= g.rec.x+g.rec.w-13 {
				if x < g.rec.x+g.rec.w-7 {
					return m.recordStep(v, -1)
				}
				return m.recordStep(v, 1)
			}
			return nil
		}
		if line < 0 || line >= len(v.recMap) || v.recMap[line] < 0 {
			return nil
		}
		if pick {
			v.toggleSel(v.recMap[line])
			return nil
		}
		v.col = v.recMap[line]
		switch {
		case ctrl:
			return m.followCell(v)
		case double:
			m.startEdit(v)
		}
		return nil
	}
	if g.grid.w == 0 || !g.grid.has(x, y) {
		return nil
	}
	gx := x - g.grid.x
	col := -1
	for _, s := range m.slots(v, g.grid.w) {
		if gx >= s.x && gx < s.x+s.w+2 {
			col = s.c
		}
	}
	switch row := y - g.grid.y; {
	case row == 0 && col >= 0:
		return m.sortBy(v, col)
	case row >= 2:
		i := v.rowOff + row - 2
		if i >= v.rowCount() {
			return nil
		}
		v.row = i
		if pick && col >= 0 {
			v.toggleSel(col)
			return nil
		}
		if col >= 0 {
			v.col = col
		}
		switch {
		case ctrl && col >= 0:
			return m.followCell(v)
		case double:
			m.startEdit(v)
		}
		return m.maybeMore(v)
	}
	return nil
}

func (m *Model) wheel(g geom, mo tea.Mouse) tea.Cmd {
	if m.edit != nil || m.modal != nil {
		return nil
	}
	d := 0
	side := false
	switch mo.Button {
	case tea.MouseWheelUp:
		d = -3
	case tea.MouseWheelDown:
		d = 3
	case tea.MouseWheelLeft:
		d, side = -1, true
	case tea.MouseWheelRight:
		d, side = 1, true
	}
	if mo.Mod&tea.ModShift != 0 {
		side = true
		d = max(min(d, 1), -1)
	}
	// Sobre la lista del autocompletado, la rueda elige de uno en uno.
	if !side && d != 0 && m.completeWheel(mo.X, mo.Y, max(min(d, 1), -1)) {
		return nil
	}
	switch {
	case g.side.w > 0 && g.side.has(mo.X, mo.Y):
		m.side.off = max(m.side.off+d, 0)
		lh := max(g.side.h-3, 1)
		m.side.off = min(m.side.off, max(len(m.side.rows)-lh, 0))
		// El cursor se queda en lo visible, sin cambiar la tabla abierta.
		return nil
	case m.consoleOn && g.main.w > 0 && g.main.has(mo.X, mo.Y):
		return m.consoleWheel(g, mo.Y, d, side)
	case g.main.w > 0 && g.main.has(mo.X, mo.Y):
		v := m.view()
		if v == nil || v.schema == nil {
			return nil
		}
		if m.tab != tabData {
			if m.tab == tabDDL {
				v.loff[m.tab] += d
			} else {
				v.lcur[m.tab] += d
			}
			return nil
		}
		if v.vertical {
			// Registro: la rueda recorre columnas; de lado (o con shift), filas.
			if side {
				return m.recordStep(v, d)
			}
			v.col = min(max(v.col+d/3, 0), len(v.schema.Columns)-1)
			return nil
		}
		if side {
			v.col = min(max(v.col+d, 0), len(v.schema.Columns)-1)
			return nil
		}
		v.row += d
		return m.maybeMore(v)
	}
	return nil
}

func (m *Model) dragTo(g geom, mo tea.Mouse) tea.Cmd {
	switch m.drag.kind {
	case dragResize:
		m.st().Appearance.SidebarWidth = min(max(mo.X-2, 18), m.w/2)
	case dragTable:
		i := m.side.off + (mo.Y - g.side.y - 3)
		m.moveTableTo(m.drag.table, i)
	}
	return nil
}
