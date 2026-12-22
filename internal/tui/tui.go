// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

// Package tui es el motor de la interfaz interactiva de sqlark. Orquesta el
// arranque (splash), la pantalla principal y la vista de base (con la
// transición entre ellas), lleva el reloj de las animaciones y elige el tema
// según el fondo de la terminal.
//
// Solo dibuja cuadros mientras algo se mueve: en reposo no consume CPU.
package tui

import (
	"context"
	"errors"
	"io"
	"os"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Abdiel130/sqlark/internal/config"
	"github.com/Abdiel130/sqlark/internal/data"
	"github.com/Abdiel130/sqlark/internal/driver"
	"github.com/Abdiel130/sqlark/internal/schema"
	"github.com/Abdiel130/sqlark/internal/theme"
	"github.com/Abdiel130/sqlark/internal/tui/dbview"
	"github.com/Abdiel130/sqlark/internal/tui/fx"
	"github.com/Abdiel130/sqlark/internal/tui/home"
	"github.com/Abdiel130/sqlark/internal/tui/keys"
	"github.com/Abdiel130/sqlark/internal/tui/palette"
	"github.com/Abdiel130/sqlark/internal/tui/splash"
	"github.com/Abdiel130/sqlark/internal/tui/transferform"
	"github.com/Abdiel130/sqlark/internal/tui/vaultgate"
	"github.com/Abdiel130/sqlark/internal/vault"
)

// frameRate es la cadencia de las animaciones.
const frameRate = time.Second / 60

// Options configura la interfaz.
type Options struct {
	Version  string
	NoSplash bool
	// Demo abre con conexiones de demostración en una carpeta temporal y
	// sin tocar la configuración real.
	Demo bool
	// Store es donde se leen y guardan las conexiones (nil: connections.toml).
	Store config.Store
	// Prefs guarda las preferencias de la interfaz (nil: prefs.toml).
	Prefs config.PrefsStore
	// Vault es la bóveda local cifrada (nil: se abre por defecto, salvo en Demo).
	Vault *vault.Vault
	// Timeout para conectar y listar (cero: el de los ajustes).
	Timeout time.Duration
	// Settings guarda los ajustes (nil: config.toml; en Demo, en memoria).
	Settings config.SettingsStore
	// Keymap guarda los atajos (nil: keymap.toml; en Demo, en memoria).
	Keymap config.KeymapStore
	// Queries es el historial de la consola (nil: queries.jsonl; en Demo,
	// en memoria).
	Queries config.QueryLog

	In  io.Reader
	Out io.Writer
}

// Run abre la interfaz y bloquea hasta que el usuario sale. Al salir cierra
// todas las conexiones abiertas.
func Run(ctx context.Context, o Options) error {
	if o.In == nil {
		o.In = os.Stdin
	}
	if o.Out == nil {
		o.Out = os.Stdout
	}
	if o.Demo {
		root, err := os.MkdirTemp("", "sqlark-demo-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(root)
		f, err := home.Demo(root, time.Now())
		if err != nil {
			return err
		}
		store := config.NewMemoryStore(f)
		for name, at := range home.DemoUsage(time.Now()) {
			_ = store.Touch(name, at)
		}
		o.Store = store
		o.Prefs = config.NewMemoryPrefs()
		o.Settings = config.NewMemorySettings()
		o.Keymap = config.NewMemoryKeymap()
		o.Queries = config.NewMemoryQueryLog()
	}
	if o.Prefs == nil {
		if p, err := config.OpenPrefs(); err == nil {
			o.Prefs = p
		} else {
			o.Prefs = config.NewMemoryPrefs()
		}
	}
	if o.Store == nil {
		s, err := config.OpenStore()
		if err != nil {
			return err
		}
		o.Store = s
	}
	env := loadEnv(&o)
	if !o.Demo && o.Vault == nil {
		if v, err := vault.OpenDefault(config.ResolveVaultTTL(env.settings)); err == nil {
			o.Vault = v
		}
	}
	m := newModelEnv(o, env)
	defer m.home.Close()
	_, err := tea.NewProgram(m, tea.WithContext(ctx), tea.WithInput(o.In), tea.WithOutput(o.Out)).Run()
	if errors.Is(err, tea.ErrProgramKilled) && ctx.Err() != nil {
		return nil
	}
	if err != nil {
		return err
	}
	return m.exitErr
}

// env es lo que la interfaz lee al abrir: ajustes, atajos e historial, y
// los avisos de lo que no se pudo leer.
type env struct {
	settings *config.Settings
	keys     *keys.Map
	warnings []string
}

// loadEnv abre los ajustes, los atajos y el historial (en disco o, si no
// se puede, en memoria) y deja en o los almacenes que se usan.
func loadEnv(o *Options) env {
	var e env
	if o.Settings == nil {
		if st, err := config.OpenSettings(); err == nil {
			o.Settings = st
		} else {
			o.Settings = config.NewMemorySettings()
			e.warnings = append(e.warnings, "Los ajustes no se guardarán: "+err.Error())
		}
	}
	st, err := config.LoadSettingsMigrating(o.Settings, o.Prefs)
	if err != nil {
		e.warnings = append(e.warnings, "Ajustes: "+err.Error())
	}
	if st == nil {
		st = config.DefaultSettings()
	}
	e.settings = st
	if o.Keymap == nil {
		if km, err := config.OpenKeymap(); err == nil {
			o.Keymap = km
		} else {
			o.Keymap = config.NewMemoryKeymap()
			e.warnings = append(e.warnings, "Los atajos no se guardarán: "+err.Error())
		}
	}
	user, err := o.Keymap.LoadKeymap()
	if err != nil {
		e.warnings = append(e.warnings, "Atajos: "+err.Error())
	}
	km, errs := keys.New(user)
	for _, err := range errs {
		e.warnings = append(e.warnings, "Atajos: "+err.Error())
	}
	e.keys = km
	if o.Queries == nil {
		if q, err := config.OpenQueryLog(st.History.Limit); err == nil {
			o.Queries = q
		} else {
			o.Queries = config.NewMemoryQueryLog()
			e.warnings = append(e.warnings, "El historial no se guardará: "+err.Error())
		}
	}
	o.Queries.SetLimit(st.History.Limit)
	return e
}

type frameMsg time.Time

func tick() tea.Cmd {
	return tea.Tick(frameRate, func(t time.Time) tea.Msg { return frameMsg(t) })
}

// Duraciones de la transición entre conexiones y vista de base: abrir se
// toma un poco más (es la llegada); volver es más rápido.
const (
	openDur  = 340 * time.Millisecond
	closeDur = 240 * time.Millisecond
)

// curtain es la transición entre la pantalla principal y la vista de base:
// la pantalla se abre como telón desde la fila elegida y, al volver, se
// cierra sobre ella. Es solo de dibujo: las teclas ya van a la pantalla nueva.
type curtain struct {
	start   time.Time
	opening bool
	pivot   int
	anchor  float64
	frozen  []string // la vista de base al cerrarse (ya no existe)
}

type model struct {
	th             theme.Theme
	version        string
	w, h           int
	start          time.Time
	now            time.Time
	vault          *vault.Vault
	gate           *vaultgate.Gate // nil cuando la bóveda ya abrió o no aplica
	splash         *splash.Splash  // nil cuando terminó
	home           *home.Model
	db             *dbview.Model // nil en la pantalla principal
	dbConn         string        // conexión de la vista de base abierta
	curtain        *curtain
	prefs          config.PrefsStore
	settingsStore  config.SettingsStore
	keymapStore    config.KeymapStore
	queries        config.QueryLog
	settings       *config.Settings
	keys           *keys.Map
	palette        *palette.Palette // nil cuando está cerrada
	darkBg         bool             // la terminal tiene fondo oscuro
	noSplash       bool
	lockedFromHome bool
	exitErr        error
	ticking        bool
	// poll enciende la lectura automática de la vista de base (las pruebas
	// la apagan: corren las esperas de inmediato).
	poll bool
}

func newModel(o Options) *model {
	if o.Prefs == nil {
		o.Prefs = config.NewMemoryPrefs()
	}
	if o.Settings == nil {
		o.Settings = config.NewMemorySettings()
	}
	if o.Keymap == nil {
		o.Keymap = config.NewMemoryKeymap()
	}
	if o.Queries == nil {
		o.Queries = config.NewMemoryQueryLog()
	}
	return newModelEnv(o, loadEnv(&o))
}

func newModelEnv(o Options, e env) *model {
	if o.Prefs == nil {
		o.Prefs = config.NewMemoryPrefs()
	}
	st := e.settings
	fx.SetMotion(st.Appearance.Animations)
	// Sin animaciones tampoco hay arranque animado.
	o.NoSplash = o.NoSplash || !st.Appearance.Splash || !st.Appearance.Animations
	m := &model{
		version:       o.Version,
		prefs:         o.Prefs,
		settingsStore: o.Settings,
		keymapStore:   o.Keymap,
		queries:       o.Queries,
		settings:      st,
		keys:          e.keys,
		darkBg:        true,
		vault:         o.Vault,
		noSplash:      o.NoSplash,
		poll:          true,
	}
	m.th = m.themeFor()
	th := m.th
	m.home = home.New(th, o.Version, home.Options{Store: o.Store, Vault: o.Vault, Timeout: o.Timeout,
		Settings: st, Keys: e.keys, Prefs: o.Prefs})
	for _, w := range e.warnings {
		m.home.Warn(w)
	}
	if o.Vault != nil && !o.Vault.UnlockFromCache() {
		m.gate = vaultgate.New(th, o.Version, vaultgate.Options{
			Store:       o.Vault,
			QuickReveal: o.NoSplash,
			AllowSkip:   !o.Vault.Exists(),
		})
	} else if !o.NoSplash {
		m.splash = splash.New(th, o.Version)
	}
	return m
}

func (m *model) Init() tea.Cmd {
	m.start = time.Now()
	m.ticking = (m.gate != nil && m.gate.Animating()) || m.splash != nil
	if m.ticking {
		return tea.Batch(tea.RequestBackgroundColor, tick())
	}
	return tea.RequestBackgroundColor
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.home.Resize(m.w, m.h)
		if m.db != nil {
			m.db.Resize(m.w, m.h)
		}
		if m.gate != nil {
			m.gate.Resize(m.w, m.h)
		}
		if m.splash != nil {
			m.splash.Resize(m.w, m.h)
		}
		if m.palette != nil {
			m.palette.Resize(m.w, m.h)
		}
	case tea.BackgroundColorMsg:
		m.darkBg = msg.IsDark()
		m.applyTheme()
	case frameMsg:
		m.ticking = false
		now := time.Time(msg)
		m.now = now
		if m.gate != nil {
			m.gate.Tick(now)
			if m.gate.Done() {
				if cmd := m.finishGate(now); cmd != nil {
					return m, cmd
				}
			}
			break
		}
		m.home.Tick(now)
		if m.db != nil {
			m.db.Tick(now)
		}
		if c := m.curtain; c != nil && now.Sub(c.start) >= m.curtainDur() {
			m.curtain = nil
		}
		if m.splash != nil {
			m.splash.Advance(now.Sub(m.start))
			if m.splash.Done() {
				m.splash = nil
			}
		}
	case tea.KeyPressMsg:
		if msg.String() == "ctrl+c" && (m.palette == nil || !m.palette.Capturing()) {
			return m, tea.Quit
		}
		if m.palette != nil {
			return m, tea.Batch(m.updatePalette(msg), m.keepTicking())
		}
		if m.gate == nil && m.splash == nil && m.curtain == nil && m.keys.Is(keys.Global, keys.Palette, msg.String()) {
			m.openPalette()
			return m, nil
		}
		if m.gate != nil {
			cmd := m.gate.Update(msg)
			var doneCmd tea.Cmd
			if m.gate.Done() {
				doneCmd = m.finishGate(time.Now())
			}
			return m, tea.Batch(cmd, doneCmd, m.keepTicking())
		}
		if m.splash != nil {
			m.splash.Skip()
			break
		}
		if m.db != nil {
			cmd := m.db.Update(msg)
			return m, tea.Batch(cmd, m.afterDB(), m.keepTicking())
		}
		cmd := m.home.Update(msg)
		if m.home.Quit() {
			return m, tea.Quit
		}
		m.checkHomeLock()
		return m, tea.Batch(cmd, m.openDB(), m.keepTicking())
	case tea.MouseMsg:
		if m.gate != nil || m.splash != nil || m.palette != nil {
			break
		}
		if m.db != nil {
			cmd := m.db.Update(msg)
			return m, tea.Batch(cmd, m.afterDB(), m.keepTicking())
		}
		cmd := m.home.Mouse(msg)
		return m, tea.Batch(cmd, m.openDB(), m.keepTicking())
	default:
		if m.gate != nil {
			cmd := m.gate.Update(msg)
			var doneCmd tea.Cmd
			if m.gate.Done() {
				doneCmd = m.finishGate(time.Now())
			}
			return m, tea.Batch(cmd, doneCmd, m.keepTicking())
		}
		// Resultados de tareas: cada pantalla toma los suyos e ignora el resto.
		cmd := m.home.Update(msg)
		var dbCmd tea.Cmd
		if m.db != nil {
			dbCmd = m.db.Update(msg)
		}
		return m, tea.Batch(cmd, dbCmd, m.openDB(), m.keepTicking())
	}
	return m, m.keepTicking()
}

func (m *model) finishGate(now time.Time) tea.Cmd {
	out := m.gate.Outcome()
	m.gate = nil
	switch out {
	case vaultgate.OutcomeQuit:
		return tea.Quit
	case vaultgate.OutcomeLockedOut:
		m.exitErr = errors.New("demasiados intentos fallidos al abrir la bóveda")
		return tea.Quit
	case vaultgate.OutcomeUnlocked, vaultgate.OutcomeCreated:
		if m.lockedFromHome {
			m.lockedFromHome = false
			m.home.NotifyUnlocked()
			return nil
		}
		if !m.noSplash {
			m.splash = splash.NewFromHorizon(m.th, m.version)
			m.splash.Resize(m.w, m.h)
			m.start = now
		}
	case vaultgate.OutcomeSkipped:
		if m.lockedFromHome {
			m.lockedFromHome = false
			return nil
		}
		if !m.noSplash {
			m.splash = splash.New(m.th, m.version)
			m.splash.Resize(m.w, m.h)
			m.start = now
		}
	}
	return nil
}

func (m *model) checkHomeLock() {
	if m.vault == nil || !m.home.TakeLock() {
		return
	}
	_ = m.vault.Lock()
	m.home.ClearSecrets()
	m.lockedFromHome = true
	m.gate = vaultgate.New(m.th, m.version, vaultgate.Options{
		Store:       m.vault,
		QuickReveal: true,
		AllowSkip:   !m.vault.Exists(),
	})
	m.gate.Resize(m.w, m.h)
}

func (m *model) curtainDur() time.Duration {
	if m.curtain != nil && m.curtain.opening {
		return fx.Dur(openDur)
	}
	return fx.Dur(closeDur)
}

// themeFor es el tema según el ajuste: el del fondo de la terminal o el
// que se fijó.
func (m *model) themeFor() theme.Theme {
	switch m.settings.Appearance.Theme {
	case config.ThemeDark:
		return theme.ForBackground(true)
	case config.ThemeLight:
		return theme.ForBackground(false)
	}
	return theme.ForBackground(m.darkBg)
}

// applyTheme pinta todas las pantallas con el tema que toca.
func (m *model) applyTheme() {
	m.th = m.themeFor()
	m.home.SetTheme(m.th)
	if m.db != nil {
		m.db.SetTheme(m.th)
	}
	if m.gate != nil {
		m.gate.SetTheme(m.th)
	}
	if m.splash != nil {
		m.splash.SetTheme(m.th)
	}
	if m.palette != nil {
		m.palette.SetTheme(m.th)
	}
}

// openPalette abre la paleta con los comandos de la pantalla actual.
func (m *model) openPalette() {
	scope := m.home.Commands()
	if m.db != nil {
		scope = m.db.Commands()
	}
	m.palette = palette.New(m.th, m.keys, m.settings, scope)
	m.palette.Resize(m.w, m.h)
}

// updatePalette pasa la tecla a la paleta y hace lo que pidió: guardar y
// aplicar ajustes o atajos, o correr una acción al cerrarse.
func (m *model) updatePalette(k tea.KeyPressMsg) tea.Cmd {
	p := m.palette
	p.Update(k)
	var cmds []tea.Cmd
	if p.TakeSettings() {
		if err := m.settingsStore.SaveSettings(m.settings); err != nil {
			p.Report("No se pudo guardar config.toml: "+err.Error(), true)
		}
		cmds = append(cmds, m.applySettings())
	}
	if p.TakeKeys() {
		if err := m.keymapStore.SaveKeymap(m.keys.User()); err != nil {
			p.Report("No se pudo guardar keymap.toml: "+err.Error(), true)
		}
	}
	if !p.Done() {
		return tea.Batch(cmds...)
	}
	m.palette = nil
	if a, ok := p.TakeRun(); ok {
		if m.db != nil {
			cmds = append(cmds, m.db.Run(a), m.afterDB())
		} else {
			cmds = append(cmds, m.home.Run(a))
			if m.home.Quit() {
				return tea.Quit
			}
			m.checkHomeLock()
			cmds = append(cmds, m.openDB())
		}
	}
	return tea.Batch(cmds...)
}

// applySettings aplica en vivo los ajustes que cambiaron.
func (m *model) applySettings() tea.Cmd {
	fx.SetMotion(m.settings.Appearance.Animations)
	m.applyTheme()
	m.queries.SetLimit(m.settings.History.Limit)
	m.home.ApplySettings()
	if m.db != nil {
		return m.db.ApplySettings()
	}
	return nil
}

// openDB abre la vista de base si la pantalla principal lo pidió.
func (m *model) openDB() tea.Cmd {
	req, ok := m.home.TakeOpen()
	if !ok {
		return nil
	}
	src, demo := source(req)
	m.dbConn = req.Conn
	m.db = dbview.New(m.th, dbview.Options{
		Source:     src,
		Prefs:      m.prefs,
		Conn:       req.Conn,
		Database:   req.Database,
		Engine:     req.Engine,
		Server:     req.Server,
		ReadOnly:   req.ReadOnly,
		Production: req.Production,
		Demo:       demo,
		Table:      req.Table,
		Schema:     structure(req, demo),
		Transfer:   exporter(req, demo),
		Settings:   m.settings,
		SaveSettings: func(*config.Settings) error {
			return m.settingsStore.SaveSettings(m.settings)
		},
		Keys:    m.keys,
		Queries: m.queries,
	})
	m.db.Resize(m.w, m.h)
	m.curtain = &curtain{start: time.Now(), opening: true, pivot: req.Y, anchor: req.Anchor}
	if !m.poll {
		return m.db.Init()
	}
	return tea.Batch(m.db.Init(), m.db.Poll())
}

// source es de donde lee la vista: la base real con el motor de datos o, si
// no hay conexión abierta (o el motor no consulta datos), la demostración.
func source(req home.OpenRequest) (dbview.Source, bool) {
	if req.Live != nil {
		if db, err := data.Open(req.Live, req.Info, req.Database, req.ReadOnly); err == nil {
			return dbview.NewLiveSource(db), false
		}
	}
	return dbview.NewDemoSource(35 * time.Millisecond), true
}

// structure es el editor de estructura de la base abierta (nil en la
// demostración).
func structure(req home.OpenRequest, demo bool) *schema.Editor {
	if demo || req.Live == nil {
		return nil
	}
	return schema.New(req.Live, req.Info, schema.ModeOf(req.ReadOnly, req.Production))
}

// exporter es la base de lo que se pide al exportar o importar desde la
// vista de base (nil en la demostración o si el motor no hace ninguna).
func exporter(req home.OpenRequest, demo bool) *transferform.Request {
	if demo || req.Live == nil || !req.Info.Has(driver.CapExport) && !req.Info.Has(driver.CapImport) {
		return nil
	}
	return &transferform.Request{
		Conn:       req.Live,
		Info:       req.Info,
		Mode:       schema.ModeOf(req.ReadOnly, req.Production),
		Connection: req.Conn,
		Database:   req.Database,
		Databases:  req.Info.Has(driver.CapDatabaseDDL),
	}
}

// afterDB vuelve a la pantalla principal si la vista de base se cerró.
// Si en la vista se cambió la estructura, la pantalla principal vuelve a
// leer las bases y tablas de esa conexión.
func (m *model) afterDB() tea.Cmd {
	if m.db == nil || !m.db.Closed() {
		return nil
	}
	m.db.Close()
	var reload tea.Cmd
	if m.db.StructureChanged() {
		reload = m.home.Reload(m.dbConn)
	}
	m.curtain = &curtain{start: time.Now(), pivot: m.home.CursorY(), anchor: m.home.CursorAnchor(), frozen: m.db.Lines()}
	m.db = nil
	return reload
}

// keepTicking pide el siguiente cuadro solo si hay algo animándose.
func (m *model) keepTicking() tea.Cmd {
	busy := (m.gate != nil && m.gate.Animating()) || m.splash != nil || m.curtain != nil || m.home.Animating() || (m.db != nil && m.db.Animating())
	if m.ticking || !busy {
		return nil
	}
	m.ticking = true
	return tick()
}

func (m *model) View() tea.View {
	var content string
	if m.w > 0 && m.h > 0 {
		switch {
		case m.gate != nil:
			var homeLines []string
			if m.noSplash || m.lockedFromHome {
				homeLines = m.home.Lines()
			}
			content = m.gate.Render(homeLines)
		case m.splash != nil:
			content = m.splash.Render(m.screen())
		case m.palette != nil:
			content = join(m.palette.Render(m.screen()))
		default:
			content = join(m.screen())
		}
	}
	v := tea.NewView(content)
	v.AltScreen = true
	v.WindowTitle = "sqlark"
	if m.db != nil {
		v.WindowTitle = "sqlark · " + m.db.Title()
	}
	// El ratón funciona en todas las pantallas (clic, rueda y arrastrar).
	v.MouseMode = tea.MouseModeCellMotion
	// El foco de la ventana pausa y reanuda la lectura automática de la
	// vista de base (sin foco no se consulta).
	v.ReportFocus = true
	// La identidad incluye el fondo: se pinta con la tinta (o el papel) del
	// tema y la terminal recupera el suyo al salir.
	v.BackgroundColor = m.th.P.Ink
	v.ForegroundColor = m.th.P.Text
	return v
}

// screen es la pantalla actual, con la transición si hay una en curso.
func (m *model) screen() []string {
	c := m.curtain
	if c == nil {
		if m.db != nil {
			return m.db.Lines()
		}
		return m.home.Lines()
	}
	now := m.now
	if now.IsZero() || now.Before(c.start) {
		now = c.start
	}
	k := fx.Progress(now.Sub(c.start), 0, m.curtainDur())
	if c.opening && m.db != nil {
		return fx.Split(m.home.Lines(), m.db.Lines(), c.pivot, c.anchor, fx.OutCubic(k), m.th.P)
	}
	if !c.opening && c.frozen != nil {
		return fx.Split(m.home.Lines(), c.frozen, c.pivot, c.anchor, 1-fx.InOutCubic(k), m.th.P)
	}
	if m.db != nil {
		return m.db.Lines()
	}
	return m.home.Lines()
}

func join(lines []string) string {
	n := 0
	for _, l := range lines {
		n += len(l) + 1
	}
	b := make([]byte, 0, n)
	for i, l := range lines {
		if i > 0 {
			b = append(b, '\n')
		}
		b = append(b, l...)
	}
	return string(b)
}
