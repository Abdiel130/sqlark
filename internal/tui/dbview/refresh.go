// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package dbview

import (
	"time"

	tea "charm.land/bubbletea/v2"
)

// Refresco de los datos. Lo que se ve de una tabla es lo que se leyó al
// abrirla; para no tener que reconectar a ver lo nuevo:
//
//   - f5 actualiza todo: la lista de tablas, la estructura y las filas de la
//     tabla al frente; las demás pestañas vuelven a leer al mostrarse.
//   - Mientras la ventana tiene el foco, la tabla al frente vuelve a leerse
//     sola cada refreshEvery, sin mover el cursor ni mostrar el esqueleto.
//   - Al volver a la ventana (o a una tabla) leída hace más de staleAfter,
//     se vuelve a leer en ese momento.
//
// La lectura automática solo pide una página (con su conteo, que ya tiene
// tope) y se salta si se está editando, hay cambios sin guardar, una ventana
// abierta o la consola ocupa la conexión: nunca pisa trabajo del usuario.
const staleAfter = 15 * time.Second

// refreshEvery es cada cuánto se lee sola la tabla al frente (0: nunca).
func (m *Model) refreshEvery() time.Duration { return m.st().Data.AutoRefresh.D() }

// pollMsg es el turno de la lectura automática; gen descarta los turnos de
// un reloj anterior (al volver el foco se empieza uno nuevo).
type pollMsg struct{ gen int }

// Poll enciende la lectura automática. Lo llama quien orquesta al abrir la
// vista.
func (m *Model) Poll() tea.Cmd {
	m.polling = true
	return m.schedulePoll()
}

// schedulePoll programa el siguiente turno de la lectura automática.
func (m *Model) schedulePoll() tea.Cmd {
	m.pollGen++
	gen := m.pollGen
	every := m.refreshEvery()
	if every <= 0 {
		return nil // apagada: el gen nuevo descarta el turno que estuviera en camino
	}
	return tea.Tick(every, func(time.Time) tea.Msg { return pollMsg{gen: gen} })
}

func (m *Model) onPoll(msg pollMsg) tea.Cmd {
	if msg.gen != m.pollGen || !m.polling || m.blurred || m.closed {
		// Sin foco el reloj se detiene: al volver se lee y se reanuda.
		return nil
	}
	return tea.Batch(m.autoRefresh(m.refreshEvery()/2), m.schedulePoll())
}

// onFocus reanuda la lectura automática y, si lo que se ve ya es viejo, lo
// vuelve a leer.
func (m *Model) onFocus() tea.Cmd {
	m.blurred = false
	if !m.polling {
		return m.autoRefresh(staleAfter)
	}
	return tea.Batch(m.autoRefresh(staleAfter), m.schedulePoll())
}

// onBlur detiene la lectura automática hasta que la ventana vuelva a tener
// el foco.
func (m *Model) onBlur() {
	m.blurred = true
	m.pollGen++
}

// autoRefresh vuelve a leer la tabla al frente si se leyó hace más de older
// y no hay nada del usuario que se pueda pisar.
func (m *Model) autoRefresh(older time.Duration) tea.Cmd {
	v := m.view()
	if v == nil || v.res == nil || !m.canRefresh(v) || m.now.Sub(v.fetchedAt) < older {
		return nil
	}
	return m.reread(v, false, true)
}

// canRefresh indica si se puede volver a leer la tabla sin que el usuario lo
// pida: no se está editando, no hay cambios sin guardar ni una ventana
// abierta, la consola no ocupa la conexión y no hay otra lectura en camino.
func (m *Model) canRefresh(v *tableView) bool {
	switch {
	case m.edit != nil, m.modal != nil, m.consoleOn, m.console.holding():
		return false
	case v.loading, v.applying, v.toEnd, v.pend.count() > 0:
		return false
	}
	return true
}

// reread vuelve a leer las filas de la tabla con su filtro, sin perder la
// posición: pide tantas filas como ya se tenían (hasta maxJump). describe
// vuelve a leer también la estructura. quiet: la pidió la lectura
// automática; si falla, se conserva lo que había.
func (m *Model) reread(v *tableView, describe, quiet bool) tea.Cmd {
	if v.res != nil {
		v.keepRows = len(v.res.Rows)
	}
	v.describe, v.quiet = describe, quiet
	return m.query(v, false)
}

// refreshAll es f5: vuelve a leer la lista de tablas, y la estructura y las
// filas de la tabla al frente. Las demás pestañas vuelven a leer al
// mostrarse.
func (m *Model) refreshAll() tea.Cmd {
	for _, t := range m.tabs {
		for _, v := range t.views {
			v.stale = true
		}
	}
	m.notify("Actualizando", toastInfo)
	m.forgetSchemas()
	cmd := m.loadTables()
	m.refreshingT = true
	v := m.view()
	if v == nil || m.consoleOn || v.loading || v.applying {
		return cmd
	}
	return tea.Batch(cmd, m.reread(v, true, false))
}

// old indica si lo leído de la tabla ya no es de fiar al volver a mostrarla.
func (m *Model) old(v *tableView) bool {
	return v.res != nil && m.now.Sub(v.fetchedAt) >= staleAfter && v.pend.count() == 0
}

// holding indica si la consola tiene un cursor abierto (ocupa una conexión
// y leer otra cosa lo soltaría).
func (c *console) holding() bool {
	if c == nil {
		return false
	}
	for _, o := range c.out {
		if o.sheet != nil && o.sheet.cursor != nil {
			return true
		}
	}
	return false
}
