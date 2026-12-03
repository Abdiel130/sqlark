// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

// Package home es la pantalla principal: el árbol de conexiones (carpetas de
// proyectos, grupos y conexiones sueltas), el detalle de lo seleccionado y las
// ventanas para agregar. En esta fase trabaja con datos de demostración.
package home

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Abdiel130/sqlark/internal/theme"
	"github.com/Abdiel130/sqlark/internal/tui/fx"
)

// Duraciones de las microanimaciones.
const (
	glowDur  = 1400 * time.Millisecond // brillo de lo recién agregado
	toastDur = 2600 * time.Millisecond
	fadeDur  = 180 * time.Millisecond
)

type toastKind int

const (
	toastInfo toastKind = iota
	toastOK
	toastWarn
)

type toast struct {
	text string
	kind toastKind
	at   time.Time
}

// Model es el estado de la pantalla principal.
type Model struct {
	th      theme.Theme
	version string
	w, h    int
	now     time.Time

	ws   *Workspace
	rows []row
	cur  int // índice en rows
	off  int // primera fila visible del árbol

	searching bool
	query     string

	modal modal
	toast toast
	quit  bool

	rescanned map[*Node]bool
}

// New crea la pantalla principal sobre un espacio de trabajo.
func New(th theme.Theme, version string, ws *Workspace) *Model {
	m := &Model{th: th, version: version, ws: ws, now: time.Now(), rescanned: map[*Node]bool{}}
	ws.link()
	m.refresh(nil)
	return m
}

// SetTheme cambia la paleta.
func (m *Model) SetTheme(th theme.Theme) { m.th = th }

// Resize ajusta la pantalla al tamaño de la terminal.
func (m *Model) Resize(w, h int) { m.w, m.h = w, h; m.scroll() }

// Tick actualiza el reloj de las animaciones.
func (m *Model) Tick(now time.Time) { m.now = now }

// Quit indica que el usuario pidió salir.
func (m *Model) Quit() bool { return m.quit }

// Animating indica si hay algo moviéndose y hacen falta más cuadros.
func (m *Model) Animating() bool {
	if m.toast.text != "" && m.now.Sub(m.toast.at) < toastDur {
		return true
	}
	if m.modal != nil && m.modal.animating(m) {
		return true
	}
	for _, r := range m.rows {
		if r.kind == rowNode && !r.node.Added.IsZero() && m.now.Sub(r.node.Added) < glowDur {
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

// refresh recalcula las filas y deja el cursor en keep (o lo más cerca posible).
func (m *Model) refresh(keep *Node) {
	m.rows = m.ws.flatten(m.query)
	if keep != nil {
		for i, r := range m.rows {
			if r.node == keep {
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
	}
	m.scroll()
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

// glow marca nodos recién agregados para que brillen al aparecer.
func (m *Model) glow(nodes ...*Node) {
	for _, n := range nodes {
		n.Added = m.now
		for _, c := range n.Children {
			c.Added = m.now
		}
	}
}

// glowLevel devuelve cuánto brilla un nodo (1 al aparecer, 0 en reposo).
func (m *Model) glowLevel(n *Node) float64 {
	if n.Added.IsZero() {
		return 0
	}
	return 1 - fx.OutCubic(fx.Progress(m.now.Sub(n.Added), 0, glowDur))
}

// Update procesa una tecla.
func (m *Model) Update(msg tea.Msg) {
	k, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return
	}
	m.now = time.Now()
	if m.modal != nil {
		if m.modal.update(m, k) {
			m.modal = nil
		}
		return
	}
	if m.searching {
		m.updateSearch(k)
		return
	}
	m.updateTree(k)
}

func (m *Model) updateSearch(k tea.KeyPressMsg) {
	switch k.String() {
	case "esc":
		m.searching, m.query = false, ""
		m.refresh(m.Selected())
	case "enter":
		m.searching = false
	case "up", "down":
		m.updateTree(k)
	case "backspace":
		if r := []rune(m.query); len(r) > 0 {
			m.query = string(r[:len(r)-1])
			m.refresh(m.Selected())
		}
	default:
		if k.Text != "" {
			m.query += k.Text
			m.cur = 0
			m.refresh(nil)
		}
	}
}

func (m *Model) updateTree(k tea.KeyPressMsg) {
	n := m.Selected()
	switch k.String() {
	case "q":
		m.quit = true
	case "up", "k":
		m.step(-1)
	case "down", "j":
		m.step(1)
	case "home":
		m.cur = 0
		m.refresh(nil)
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
		m.expand(n)
	case "left", "h":
		m.collapse(n)
	case "space":
		m.toggle(n)
	case "enter":
		if n != nil && n.Kind == KindConn {
			m.notify("Conectar a "+n.Name+" llega en la siguiente fase (diseño de demostración)", toastInfo)
		} else {
			m.toggle(n)
		}
	case "/":
		m.searching = true
	case "esc":
		if m.query != "" {
			m.query = ""
			m.refresh(n)
		}
	case "a":
		m.modal = newAddMenu()
	case "p":
		m.modal = newScanModal()
	case "n":
		m.modal = newConnForm(m)
	case "g":
		m.modal = newGroupForm()
	case "m":
		if n != nil && n.Kind == KindConn {
			m.modal = newMovePicker(m, n)
		}
	case "r":
		if n != nil && n.Kind == KindFolder {
			m.rescan(n)
		}
	case "?":
		m.modal = helpModal{}
	}
}

func (m *Model) toggle(n *Node) {
	if n == nil || n.Kind == KindConn {
		return
	}
	n.Open = !n.Open
	m.refresh(n)
}

func (m *Model) expand(n *Node) {
	switch {
	case n == nil || n.Kind == KindConn:
	case !n.Open:
		n.Open = true
		m.refresh(n)
	case len(n.Children) > 0:
		m.step(1)
	}
}

func (m *Model) collapse(n *Node) {
	switch {
	case n == nil:
	case n.Kind != KindConn && n.Open && m.query == "":
		n.Open = false
		m.refresh(n)
	case n.parent != nil:
		m.refresh(n.parent)
	}
}

// rescan simula volver a revisar una carpeta: solo agrega proyectos nuevos.
func (m *Model) rescan(folder *Node) {
	if m.rescanned[folder] {
		m.notify("Sin cambios en "+folder.Name+": no hay proyectos nuevos", toastInfo)
		return
	}
	m.rescanned[folder] = true
	p := project("nuevo-servicio", folder.Path,
		envConn("servicio", "mysql", "127.0.0.1", 3306, "app", "servicio", "", "", "DB_HOST", "DB_DATABASE"))
	folder.Children = append(folder.Children, p)
	folder.Open = true
	folder.ScannedAt = "justo ahora"
	m.ws.link()
	m.glow(p)
	m.refresh(p)
	m.notify("1 proyecto nuevo en "+folder.Name+" · no se quitó nada", toastOK)
}
