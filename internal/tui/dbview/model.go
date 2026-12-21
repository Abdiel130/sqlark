// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

// Package dbview es la vista de una base de datos: la pantalla donde más
// tiempo pasa quien usa sqlark. A la izquierda, las tablas (ordenadas a su
// gusto: por uso, recientes, frecuentes, a-z o a mano, con fijadas arriba); a
// la derecha, las pestañas de trabajo (cada una, una tabla con su filtro y su
// posición) y, en la del frente, la tabla en pestañas internas: datos
// editables, columnas, índices, relaciones, DDL e información. Abajo, la
// barra de consulta rápida (where, orden y límite).
//
// Al salir se puede guardar el espacio de trabajo (las pestañas y cómo se
// dejó cada una) para retomarlo al volver a abrir la base.
//
// La vista no conoce motores: lee y escribe a través de Source. Todo lo que
// toca la fuente corre como tarea fuera del hilo de la interfaz.
package dbview

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Abdiel130/sqlark/internal/config"
	"github.com/Abdiel130/sqlark/internal/schema"
	"github.com/Abdiel130/sqlark/internal/theme"
	"github.com/Abdiel130/sqlark/internal/tui/ddlform"
	"github.com/Abdiel130/sqlark/internal/tui/fx"
	"github.com/Abdiel130/sqlark/internal/tui/keys"
	"github.com/Abdiel130/sqlark/internal/tui/transferform"
)

// Tiempos de la vista.
const (
	previewDelay = 90 * time.Millisecond  // al recorrer tablas: se espera a que el cursor se detenga
	tabDur       = 160 * time.Millisecond // el subrayado de la pestaña se desliza
	cascadeStep  = 14 * time.Millisecond  // al reordenar, cada fila aparece un poco después
	glowDur      = 1100 * time.Millisecond
	toastDur     = 2400 * time.Millisecond
	newTabGlow   = 1400 * time.Millisecond // la pestaña recién abierta brilla
	errDur       = 6 * time.Second
	fadeDur      = 180 * time.Millisecond
	skelDelay    = 70 * time.Millisecond // el esqueleto de carga no aparece si la respuesta es rápida
	doubleClick  = 400 * time.Millisecond
	recFade      = 150 * time.Millisecond // al cambiar de fila en la vista de registro
)

// Options configura la vista.
type Options struct {
	Source Source
	Prefs  config.PrefsStore
	// Conn y Database identifican lo que se abre (encabezado y preferencias).
	Conn, Database string
	// Engine es el motor o sabor (color del encabezado); Server, su versión.
	Engine, Server string
	ReadOnly       bool
	// Production pide revisar y confirmar los cambios antes de guardarlos;
	// sin él, ctrl+s guarda directo.
	Production bool
	// Demo indica que los datos son de ejemplo.
	Demo bool
	// Table abre directamente esa tabla, con el foco en los datos.
	Table string
	// Schema crea, edita y elimina tablas (nil: no se ofrece, como en la
	// demostración).
	Schema *schema.Editor
	// Transfer es la base de lo que se pide al exportar (conexión, motor y
	// modo); nil: no se ofrece, como en la demostración.
	Transfer *transferform.Request
	// Settings son los ajustes de sqlark (compartidos con quien orquesta:
	// los cambios de la paleta se ven aquí). nil: los de omisión.
	Settings *config.Settings
	// SaveSettings guarda los ajustes que cambian aquí (el ancho del panel
	// al arrastrarlo). nil: no se guardan.
	SaveSettings func(*config.Settings) error
	// Keys son los atajos (nil: los predeterminados).
	Keys *keys.Map
	// Queries es el historial de consultas de la consola (nil: en memoria).
	Queries config.QueryLog
}

type focus int

const (
	focusTables focus = iota
	focusMain
	focusBar
)

type tab int

const (
	tabData tab = iota
	tabColumns
	tabIndexes
	tabRelations
	tabDDL
	tabInfo
	tabCount
)

var tabNames = [tabCount]string{"Datos", "Columnas", "Índices", "Relaciones", "DDL", "Info"}

// Model es el estado de la vista.
type Model struct {
	th   theme.Theme
	w, h int
	now  time.Time
	o    Options

	prefs *config.Prefs
	base  *config.BasePrefs
	pkey  string

	tables    []Table
	tablesErr error
	// complete es el autocompletado de la consola y la barra (nil hasta
	// que se usa).
	complete *autoComplete
	loadingT bool
	// refreshingT: la lista se vuelve a leer con f5 (sin la cascada).
	refreshingT bool

	// Lectura automática (refresh.go): polling, se encendió con Poll; blurred, la ventana no tiene el foco;
	// pollGen descarta los turnos de un reloj anterior.
	polling bool
	blurred bool
	pollGen int

	side  sidebar
	focus focus

	// La pestaña de trabajo al frente. Sus campos (table, tab, views,
	// record…) se leen como si fueran del modelo: cambiar de pestaña es
	// cambiar este puntero.
	*workTab
	tabs    []*workTab
	nextTab int
	started bool // ya se abrió (o restauró) la primera vez

	// Cambios sin guardar de cada tabla: los comparten todas las pestañas
	// que la muestran.
	pend map[string]*pending
	pgen int // vista previa al recorrer tablas: descarta las viejas

	barField int // 0 where, 1 orden, 2 límite
	history  []string
	histPos  int

	edit  *editor
	modal modal

	// La consola SQL: consoleOn la muestra en el panel principal.
	console   *console
	consoleOn bool
	toast     toast

	drag      drag
	lastClick click

	// structChanged: se creó, cambió o eliminó una tabla; selectAfter, la
	// tabla que se elige cuando vuelva la lista.
	structChanged bool
	selectAfter   string

	closed bool
}

type toastKind int

const (
	toastInfo toastKind = iota
	toastOK
	toastWarn
	toastErr
)

type toast struct {
	text string
	kind toastKind
	at   time.Time
}

func (t toast) dur() time.Duration {
	if t.kind == toastErr || t.kind == toastWarn {
		return errDur
	}
	return toastDur
}

// New crea la vista. Init pide la lista de tablas.
func New(th theme.Theme, o Options) *Model {
	if o.Prefs == nil {
		o.Prefs = config.NewMemoryPrefs()
	}
	p, _ := o.Prefs.LoadPrefs()
	if p == nil {
		p = &config.Prefs{}
	}
	if o.Settings == nil {
		o.Settings = config.DefaultSettings()
	}
	if o.Keys == nil {
		o.Keys = keys.Default()
	}
	if o.Queries == nil {
		o.Queries = config.NewMemoryQueryLog()
	}
	key := o.Conn + "/" + o.Database
	m := &Model{
		th: th, now: time.Now(), o: o, prefs: p, pkey: key, base: p.Base(key),
		pend: map[string]*pending{}, loadingT: true,
	}
	m.tabs = []*workTab{m.blankTab()}
	m.workTab = m.tabs[0]
	m.side.cascadeAt = m.now
	return m
}

// st son los ajustes en uso.
func (m *Model) st() *config.Settings { return m.o.Settings }

// queryTimeout es lo más que se espera una lectura o un guardado.
func (m *Model) queryTimeout() time.Duration { return m.st().Data.QueryTimeout.D() }

// pageRows son las filas que se leen por página.
func (m *Model) pageRows() int { return m.st().Data.PageRows }

// ApplySettings aplica los ajustes que cambiaron en la paleta (el puntero es
// el mismo; aquí se rehace lo que depende de ellos).
func (m *Model) ApplySettings() tea.Cmd {
	m.o.Queries.SetLimit(m.st().History.Limit)
	m.clamp()
	if m.polling {
		return m.schedulePoll()
	}
	return nil
}

// Init pide la lista de tablas.
func (m *Model) Init() tea.Cmd { return m.loadTables() }

// SetTheme cambia la paleta.
func (m *Model) SetTheme(th theme.Theme) { m.th = th }

// Resize ajusta la vista al tamaño de la terminal.
func (m *Model) Resize(w, h int) { m.w, m.h = w, h; m.clamp() }

// Tick actualiza el reloj de las animaciones.
func (m *Model) Tick(now time.Time) { m.now = now }

// Closed indica que el usuario pidió volver a las conexiones.
func (m *Model) Closed() bool { return m.closed }

// Title es lo que se abrió («conexión › base»), para quien orquesta.
func (m *Model) Title() string { return m.o.Conn + " › " + m.o.Database }

// Animating indica si hacen falta más cuadros.
func (m *Model) Animating() bool {
	switch {
	case m.toast.text != "" && m.now.Sub(m.toast.at) < m.toast.dur():
		return true
	case m.now.Sub(m.tabAt) < fx.Dur(tabDur):
		return true
	case m.loadingT:
		return true
	case m.now.Sub(m.side.cascadeAt) < fx.Dur(cascadeStep)*time.Duration(len(m.side.rows)+8)+fx.Dur(fadeDur):
		return true
	case m.side.glow != "" && m.now.Sub(m.side.glowAt) < fx.Dur(glowDur):
		return true
	case m.tabsGlowing():
		return true
	}
	if d, ok := m.modal.(*ddlModal); ok && d.f.Busy() {
		return true
	}
	if d, ok := m.modal.(*transferModal); ok && d.f.Busy() {
		return true
	}
	if c := m.console; m.consoleOn && c != nil && (c.running || c.output() != nil && c.output().sheet != nil && c.output().sheet.loading) {
		return true
	}
	if v := m.view(); v != nil && (v.loading || v.schema == nil && v.schemaErr == nil || v.applying || m.now.Sub(v.recAt) < fx.Dur(recFade)) {
		return true
	}
	return false
}

func (m *Model) notify(text string, kind toastKind) {
	m.toast = toast{text: text, kind: kind, at: m.now}
}

func (m *Model) savePrefs() {
	if err := m.o.Prefs.SavePrefs(m.prefs); err != nil {
		m.notify("No se pudieron guardar tus preferencias: "+err.Error(), toastWarn)
	}
}

// saveSettings guarda los ajustes que cambian en la vista (el ancho del
// panel).
func (m *Model) saveSettings() {
	if m.o.SaveSettings == nil {
		return
	}
	if err := m.o.SaveSettings(m.st()); err != nil {
		m.notify("No se pudieron guardar tus ajustes: "+err.Error(), toastWarn)
	}
}

// view devuelve el estado de la tabla que se muestra.
func (m *Model) view() *tableView {
	if m.table == "" {
		return nil
	}
	return m.views[m.table]
}

func (m *Model) viewOf(name string) *tableView {
	v, ok := m.views[name]
	if !ok {
		v = m.newView(name)
		m.views[name] = v
	}
	return v
}

// newView crea el estado de una tabla para una pestaña: comparte los cambios
// sin guardar con las demás pestañas de esa tabla y reutiliza la estructura
// si alguna ya la leyó.
func (m *Model) newView(name string) *tableView {
	v := newTableView(name, m.pageRows())
	v.pend = m.pendOf(name)
	for _, t := range m.tabs {
		if o := t.views[name]; o != nil && o.schema != nil {
			v.setSchema(o.schema)
			break
		}
	}
	return v
}

func (m *Model) pendOf(name string) *pending {
	p, ok := m.pend[name]
	if !ok {
		p = newPending()
		m.pend[name] = p
	}
	return p
}

// viewsOf recorre el estado de una tabla en todas las pestañas.
func (m *Model) viewsOf(name string, fn func(*tableView)) {
	for _, t := range m.tabs {
		if v := t.views[name]; v != nil {
			fn(v)
		}
	}
}

func (m *Model) tableInfo(name string) *Table {
	for i := range m.tables {
		if m.tables[i].Name == name {
			return &m.tables[i]
		}
	}
	return nil
}

// --- Tareas ------------------------------------------------------------------

type (
	tablesMsg struct {
		list []Table
		err  error
	}
	loadedMsg struct {
		v      *tableView
		gen    int
		schema *Schema
		res    *Result
		err    error
		more   bool // página siguiente: se agrega a lo que ya hay
		only   bool // solo filas (el esquema ya estaba)
		quiet  bool // lectura automática: si falla o estorba, se conserva lo que había
	}
	previewMsg struct{ gen int }
	appliedMsg struct {
		v   *tableView
		n   int
		err error
	}
)

func (m *Model) loadTables() tea.Cmd {
	m.console.release()
	src := m.o.Source
	m.loadingT = true
	timeout := m.queryTimeout()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		list, err := src.Tables(ctx)
		return tablesMsg{list: list, err: err}
	}
}

// load pide el esquema (si falta) y la primera página de la tabla.
func (m *Model) load(name string) tea.Cmd {
	v := m.viewOf(name)
	if v.loading || v.schema != nil && v.res != nil && !v.stale && !m.old(v) {
		return nil
	}
	if v.res != nil && v.schema != nil && v.pend.count() == 0 {
		// Ya se había leído: se vuelve a leer sin perder la posición.
		return m.reread(v, false, !v.stale)
	}
	return m.query(v, false)
}

// query pide filas con el filtro aplicado. more pide la página siguiente.
func (m *Model) query(v *tableView, more bool) tea.Cmd {
	m.console.release()
	v.gen++
	v.loading, v.since, v.more, v.stale = true, m.now, more, false
	if !more {
		v.resErr = nil
	}
	gen, src, name := v.gen, m.o.Source, v.name
	q := Query{Table: name, Where: v.where, Order: v.order, Limit: v.limit}
	if !more && v.keepRows > q.Limit {
		q.Limit = min(v.keepRows, maxJump)
	}
	v.keepRows = 0
	quiet := v.quiet
	v.quiet = false
	if more && v.res != nil {
		q.Offset = len(v.res.Rows)
		if v.toEnd {
			q.Limit = maxJump
			if v.res.Total >= 0 && !v.res.Capped {
				q.Limit = min(max(v.res.Total-q.Offset, 1), maxJump)
			}
		}
	}
	needSchema := v.schema == nil || v.describe
	v.describe = false
	timeout := m.queryTimeout()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		msg := loadedMsg{v: v, gen: gen, more: more, only: !needSchema, quiet: quiet}
		if needSchema {
			msg.schema, msg.err = src.Describe(ctx, name)
			if msg.err != nil {
				return msg
			}
		}
		msg.res, msg.err = src.Query(ctx, q)
		return msg
	}
}

// Update procesa una tecla, el ratón o el resultado de una tarea.
func (m *Model) Update(msg tea.Msg) tea.Cmd {
	m.now = time.Now()
	var cmd tea.Cmd
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		cmd = m.key(msg)
	case tea.PasteMsg:
		if m.consoleOn && m.focus == focusMain && m.modal == nil && !m.console.onResults {
			m.console.ta.insert(msg.Content)
			if m.complete != nil {
				m.complete.close()
			}
			break
		}
		cmd = m.paste(msg.Content)
	case tea.MouseMsg:
		cmd = m.mouse(msg)
	case tablesMsg:
		cmd = m.onTables(msg)
	case loadedMsg:
		cmd = m.onLoaded(msg)
	case pollMsg:
		cmd = m.onPoll(msg)
	case tea.FocusMsg:
		cmd = m.onFocus()
	case tea.BlurMsg:
		m.onBlur()
	case previewMsg:
		if msg.gen == m.pgen && m.table != "" && !m.consoleOn {
			cmd = m.load(m.table)
		}
	case appliedMsg:
		cmd = m.onApplied(msg)
	case consoleMsg:
		cmd = m.onConsole(msg)
	case describedMsg:
		cmd = m.onDescribed(msg)
	case sqlPreviewMsg:
		cmd = m.onPreview(msg)
	case wideMsg:
		m.onWide(msg)
	case sheetMsg:
		msg.s.onMore(msg)
	case ddlform.Msg:
		cmd = m.onDDL(msg)
	case transferform.Msg:
		cmd = m.onTransfer(msg)
	}
	m.clamp()
	return cmd
}

func (m *Model) onTables(msg tablesMsg) tea.Cmd {
	m.loadingT = false
	m.tablesErr = msg.err
	if msg.err != nil {
		m.notify("No se pudieron leer las tablas: "+msg.err.Error(), toastErr)
		return nil
	}
	m.tables = msg.list
	m.syncCatalog()
	m.resort(!m.refreshingT)
	m.refreshingT = false
	if name := m.selectAfter; name != "" {
		m.selectAfter = ""
		if m.tableInfo(name) != nil {
			m.side.moveTo(name)
			return m.show(name, false)
		}
	}
	if !m.started {
		m.started = true
		if sp := m.base.Space; sp != nil && len(sp.Tabs) > 0 {
			if cmd, ok := m.restore(sp); ok {
				return cmd
			}
		}
	}
	start := m.table
	if start == "" && m.o.Table != "" && m.tableInfo(m.o.Table) != nil {
		start = m.o.Table
		m.focus = focusMain
	}
	if start == "" {
		// Se abre en la primera de la lista: la fijada o la que más se usa.
		start = m.side.firstTable()
	}
	if start == "" {
		return nil
	}
	m.side.moveTo(start)
	m.table = start
	if m.focus == focusMain {
		m.countUse()
	}
	return m.load(start)
}

func (m *Model) onLoaded(msg loadedMsg) tea.Cmd {
	v := msg.v
	if v == nil || msg.gen != v.gen {
		return nil
	}
	v.loading = false
	if msg.quiet && (msg.err != nil || m.edit != nil || v.pend.count() > 0) {
		// La lectura automática no pisa lo que el usuario empezó mientras
		// llegaba ni cambia los datos por un error pasajero: se intenta en
		// el siguiente turno.
		return nil
	}
	if msg.schema != nil {
		v.setSchema(msg.schema)
		m.learnSchema(msg.schema)
	}
	if msg.err != nil {
		if v.schema == nil {
			v.schemaErr = msg.err
		} else {
			v.resErr = msg.err
		}
		return nil
	}
	if msg.more && v.res != nil {
		v.res.Rows = append(v.res.Rows, msg.res.Rows...)
		v.res.More, v.res.Elapsed = msg.res.More, msg.res.Elapsed
		if msg.res.Total >= 0 {
			v.res.Total, v.res.Capped = msg.res.Total, msg.res.Capped
		}
		if !v.res.More && (v.res.Capped || v.res.Total < len(v.res.Rows)) {
			// Ya se leyó todo: el total exacto son las filas leídas.
			v.res.Total, v.res.Capped = len(v.res.Rows), false
		}
		if v.toEnd {
			v.toEnd = false
			v.row, v.recAt = v.rowCount()-1, m.now
			if v.res.More {
				m.notify("Hay más de "+grouped(maxJump)+" filas: filtra u ordena al revés para ver las últimas", toastWarn)
			}
		}
	} else {
		v.res, v.fetchedAt = msg.res, m.now
		v.measure()
		m.chooseLayout(v)
		if v.wantRow >= 0 {
			v.row, v.rowOff = v.wantRow, v.wantOff
			v.wantRow = -1
		}
	}
	v.row = min(v.row, max(v.rowCount()-1, 0))
	return nil
}

func (m *Model) onApplied(msg appliedMsg) tea.Cmd {
	v := msg.v
	v.applying = false
	if msg.err != nil {
		m.notify("No se guardó: "+msg.err.Error(), toastErr)
		return nil
	}
	v.pend.reset()
	m.notify(plural(msg.n, "cambio guardado", "cambios guardados")+" en "+v.name, toastOK)
	if t := m.tableInfo(v.name); t != nil && v.res != nil && t.Rows >= 0 {
		t.Rows = max(t.Rows+v.insertedDelta, 0)
	}
	v.insertedDelta = 0
	// Todas las pestañas de la tabla vuelven a leer: la del frente ya, las
	// demás al mostrarse.
	m.viewsOf(v.name, func(o *tableView) { o.stale = true })
	if cur := m.view(); cur != nil && cur.name == v.name {
		return m.query(cur, false)
	}
	return nil
}

// chooseLayout decide, al cargar una tabla por primera vez, si se ve como
// tabla o como registro: lo que el usuario eligió la última vez o, si nunca
// eligió, como registro cuando la tabla entera es una sola fila (las de
// configuración, por ejemplo).
func (m *Model) chooseLayout(v *tableView) {
	if v.layoutSet || v.res == nil {
		return
	}
	v.layoutSet = true
	switch m.base.Views[v.name] {
	case config.ViewRecord:
		v.vertical = true
	case config.ViewTable:
	default:
		if v.where == "" && v.res.Total == 1 {
			v.vertical, v.autoVertical = true, true
		}
	}
}

// toggleVertical cambia entre ver la tabla y ver un registro a la vez, y lo
// recuerda para esa tabla.
func (m *Model) toggleVertical(v *tableView) {
	v.vertical, v.autoVertical, v.layoutSet = !v.vertical, false, true
	v.recAt = m.now
	if m.base.Views == nil {
		m.base.Views = map[string]string{}
	}
	if v.vertical {
		m.base.Views[v.name] = config.ViewRecord
		m.notify("Vista de registro · ←→ cambia de fila, ↑↓ de columna", toastInfo)
	} else {
		m.base.Views[v.name] = config.ViewTable
		m.notify("Vista de tabla", toastInfo)
	}
	m.savePrefs()
}

// --- Foco y navegación -------------------------------------------------------

// show cambia la tabla que se muestra. preview: viene de recorrer la lista
// (se espera un instante antes de pedir los datos).
func (m *Model) show(name string, preview bool) tea.Cmd {
	if name == "" {
		return nil
	}
	if m.edit != nil {
		m.edit = nil
	}
	if !preview {
		m.browsing = false
		m.consoleOn = false
	} else if !m.browsing {
		m.browsing, m.before = true, m.table
	}
	m.table = name
	v := m.viewOf(name)
	if v.res != nil && !v.stale && !m.old(v) {
		return nil
	}
	if !preview {
		return m.load(name)
	}
	m.pgen++
	gen := m.pgen
	if v.schema == nil {
		v.since = m.now
	}
	return tea.Tick(previewDelay, func(time.Time) tea.Msg { return previewMsg{gen: gen} })
}

// countUse registra el uso de la tabla que se muestra (una vez por visita).
func (m *Model) countUse() {
	v := m.view()
	if v == nil || v.counted {
		return
	}
	v.counted = true
	m.base.Use(v.name, m.now)
	m.savePrefs()
}

func (m *Model) setFocus(f focus) tea.Cmd {
	if f == focusMain && m.table == "" {
		return nil
	}
	m.focus = f
	if f == focusMain || f == focusBar {
		m.browsing = false
		m.countUse()
		if v := m.view(); v != nil && v.res == nil && !v.loading {
			return m.load(v.name)
		}
	}
	return nil
}

func (m *Model) setTab(t tab) {
	if t == m.tab || t < 0 || t >= tabCount {
		return
	}
	g := m.geom()
	x, w := m.tabSlot(g, m.tab)
	if m.now.Sub(m.tabAt) < fx.Dur(tabDur) {
		x, w = m.underline(g)
	}
	m.tabX0 = [2]int{x, w}
	m.tab, m.tabAt = t, m.now
	if m.focus == focusBar && t != tabData {
		m.focus = focusMain
	}
	if m.table != "" && m.focus != focusTables {
		m.focus = focusMain
	}
}

// leave pide volver a las conexiones. Si hay cambios sin guardar, primero
// pregunta qué hacer con ellos; después, si guardar el espacio de trabajo.
func (m *Model) leave() {
	n, tables := m.pendingCount()
	if n > 0 {
		m.modal = &leaveConfirm{changes: n, tables: tables}
		return
	}
	m.askSpace()
}

// quitNow sale de la base sin preguntar por el espacio de trabajo: lo
// guarda o lo olvida según el ajuste exit.quit_space. Solo pregunta si hay
// cambios sin guardar.
func (m *Model) quitNow() tea.Cmd {
	if n, tables := m.pendingCount(); n > 0 {
		m.edit = nil
		m.modal = &leaveConfirm{changes: n, tables: tables, quit: true}
		return nil
	}
	m.closeSpace()
	return nil
}

// closeSpace cierra la base guardando o no el espacio según el ajuste.
func (m *Model) closeSpace() {
	m.modal, m.edit = nil, nil
	if m.consoleOn && m.console != nil && m.console.cancel != nil && m.console.running {
		m.console.cancel()
	}
	keep := false
	for _, t := range m.tabs {
		keep = keep || t.table != ""
	}
	if keep && m.st().Exit.QuitSpace == config.QuitSaveSpace {
		m.base.Space = m.snapshot()
		m.savePrefs()
	} else {
		m.forgetSpace()
	}
	m.closed = true
}

// pendingCount cuenta los cambios sin guardar de todas las tablas.
func (m *Model) pendingCount() (changes, tables int) {
	for _, p := range m.pend {
		if c := p.count(); c > 0 {
			changes += c
			tables++
		}
	}
	return changes, tables
}

// follow abre otra tabla filtrada (al seguir una relación) en una pestaña
// nueva junto a la actual; «<» regresa a la de origen. Si ya hay una pestaña
// con esa tabla y ese filtro, se pasa a ella.
func (m *Model) follow(table, where string) tea.Cmd {
	if m.tableInfo(table) == nil {
		m.notify("La tabla "+table+" no está en esta base", toastWarn)
		return nil
	}
	cmd := m.openTab(table, where, true, true)
	if where != "" {
		m.notify(table+" · "+where, toastInfo)
	}
	return cmd
}

// back regresa a la pestaña desde la que se abrió la actual.
func (m *Model) back() tea.Cmd {
	if i := m.tabIndex(m.opener); i >= 0 {
		return m.switchTab(i)
	}
	m.notify("Esta pestaña no se abrió desde otra", toastInfo)
	return nil
}

// --- Teclado -----------------------------------------------------------------

func (m *Model) key(k tea.KeyPressMsg) tea.Cmd {
	// Salir sin preguntar vale aunque haya algo abierto, salvo el aviso de
	// cambios sin guardar (que es lo único que sí pregunta).
	if m.keys().Is(keys.Global, keys.Quit, k.String()) {
		if _, asking := m.modal.(*leaveConfirm); !asking {
			return m.quitNow()
		}
	}
	if m.edit != nil {
		return m.edit.key(m, k)
	}
	if m.modal != nil {
		cur := m.modal
		done, cmd := cur.update(m, k)
		if done && m.modal == cur { // una ventana puede abrir la siguiente
			m.modal = nil
		}
		return cmd
	}
	if m.consoleOn && m.focus == focusMain {
		return m.consoleKey(k)
	}
	if m.focus == focusBar {
		return m.barKey(k)
	}
	if m.focus == focusTables && m.side.searching {
		return m.searchKey(k)
	}
	s := k.String()
	if cmd, ok := m.tabKey(s); ok {
		return cmd
	}
	switch s {
	case "tab", "shift+tab":
		if m.focus == focusTables {
			return m.setFocus(focusMain)
		}
		return m.setFocus(focusTables)
	}
	panel := m.panel()
	if a, ok := m.keys().Find(panel, s); ok {
		return m.do(a)
	}
	switch panel {
	case keys.Tables:
		return m.sideKey(k)
	case keys.Data:
		return m.gridKey(k)
	}
	return m.listKey(k)
}

// keys son los atajos en uso.
func (m *Model) keys() *keys.Map { return m.o.Keys }

// panel es el panel con el foco, para saber qué atajos valen.
func (m *Model) panel() keys.Scope {
	switch {
	case m.consoleOn && m.focus == focusMain && m.console.onResults:
		return keys.Results
	case m.consoleOn && m.focus == focusMain:
		return keys.Console
	case m.focus == focusTables:
		return keys.Tables
	case m.tab == tabData:
		return keys.Data
	}
	return keys.Structure
}

// Commands son los ámbitos cuyas acciones ofrece la paleta en este momento
// (nil: hay una ventana o una edición abierta y no se ofrece ninguna).
func (m *Model) Commands() keys.Scope {
	if m.edit != nil || m.modal != nil || m.focus == focusBar || m.side.searching {
		return ""
	}
	return m.panel()
}

// Run hace una acción pedida desde la paleta.
func (m *Model) Run(a keys.Action) tea.Cmd {
	if m.Commands() == "" {
		return nil
	}
	return m.do(a)
}

// do hace una acción con atajo.
func (m *Model) do(a keys.Action) tea.Cmd {
	switch a.Scope {
	case keys.Global:
		if a.ID == keys.Quit {
			return m.quitNow()
		}
	case keys.DB:
		return m.dbAction(a.ID)
	case keys.Tables:
		return m.tablesAction(a.ID)
	case keys.Data:
		return m.dataAction(a.ID)
	case keys.Structure:
		return m.structureAction(a.ID)
	case keys.Console:
		return m.consoleAction(a.ID)
	case keys.Results:
		return m.resultsAction(a.ID)
	}
	return nil
}

// dbAction es una acción de la vista de base (cualquier panel).
func (m *Model) dbAction(id string) tea.Cmd {
	switch id {
	case "help":
		m.modal = helpModal{}
	case "console":
		return m.toggleConsole()
	case "history":
		return m.openHistory()
	case "save":
		return m.review()
	case "refresh_all":
		return m.refreshAll()
	case "leave":
		m.leave()
	case "tab_data", "tab_columns", "tab_indexes", "tab_relations", "tab_ddl", "tab_info":
		i := map[string]tab{"tab_data": tabData, "tab_columns": tabColumns, "tab_indexes": tabIndexes,
			"tab_relations": tabRelations, "tab_ddl": tabDDL, "tab_info": tabInfo}[id]
		m.setTab(i)
	case "tab_prev":
		m.setTab((m.tab + tabCount - 1) % tabCount)
	case "tab_next":
		m.setTab((m.tab + 1) % tabCount)
	case "new_tab":
		return m.newEmptyTab()
	case "close_tab":
		return m.closeTab(m.tabIndex(m.id))
	case "next_tab":
		return m.cycleTab(1)
	case "prev_tab":
		return m.cycleTab(-1)
	}
	return nil
}

func (m *Model) paste(s string) tea.Cmd {
	switch {
	case m.edit != nil && m.edit.area != nil:
		if !m.edit.readOnly {
			m.edit.area.insert(s)
			m.edit.null = false
		}
	case m.edit != nil:
		m.edit.in.insert(s)
	case m.focus == focusBar:
		if v := m.view(); v != nil {
			v.field(m.barField).insert(s)
		}
	case m.focus == focusTables && m.side.searching:
		m.side.query += s
		m.resort(false)
	}
	return nil
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return itoa(n) + " " + many
}
