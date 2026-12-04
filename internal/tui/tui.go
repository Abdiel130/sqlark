// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

// Package tui es el motor de la interfaz interactiva de sqlark. Orquesta el
// arranque (splash) y la pantalla principal, lleva el reloj de las animaciones
// y elige el tema según el fondo de la terminal.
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
	"github.com/Abdiel130/sqlark/internal/theme"
	"github.com/Abdiel130/sqlark/internal/tui/home"
	"github.com/Abdiel130/sqlark/internal/tui/splash"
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
	// Timeout para conectar y listar (cero: el de la pantalla principal).
	Timeout time.Duration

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
	}
	if o.Store == nil {
		s, err := config.OpenStore()
		if err != nil {
			return err
		}
		o.Store = s
	}
	m := newModel(o)
	defer m.home.Close()
	_, err := tea.NewProgram(m, tea.WithContext(ctx), tea.WithInput(o.In), tea.WithOutput(o.Out)).Run()
	if errors.Is(err, tea.ErrProgramKilled) && ctx.Err() != nil {
		return nil
	}
	return err
}

type frameMsg time.Time

func tick() tea.Cmd {
	return tea.Tick(frameRate, func(t time.Time) tea.Msg { return frameMsg(t) })
}

type model struct {
	th      theme.Theme
	w, h    int
	start   time.Time
	splash  *splash.Splash // nil cuando terminó
	home    *home.Model
	ticking bool
}

func newModel(o Options) *model {
	th := theme.Default()
	m := &model{th: th, home: home.New(th, o.Version, home.Options{Store: o.Store, Timeout: o.Timeout})}
	if !o.NoSplash {
		m.splash = splash.New(th, o.Version)
	}
	return m
}

func (m *model) Init() tea.Cmd {
	m.start = time.Now()
	m.ticking = m.splash != nil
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
		if m.splash != nil {
			m.splash.Resize(m.w, m.h)
		}
	case tea.BackgroundColorMsg:
		m.th = theme.ForBackground(msg.IsDark())
		m.home.SetTheme(m.th)
		if m.splash != nil {
			m.splash.SetTheme(m.th)
		}
	case frameMsg:
		m.ticking = false
		now := time.Time(msg)
		m.home.Tick(now)
		if m.splash != nil {
			m.splash.Advance(now.Sub(m.start))
			if m.splash.Done() {
				m.splash = nil
			}
		}
	case tea.KeyPressMsg:
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}
		if m.splash != nil {
			m.splash.Skip()
			break
		}
		cmd := m.home.Update(msg)
		if m.home.Quit() {
			return m, tea.Quit
		}
		return m, tea.Batch(cmd, m.keepTicking())
	default:
		// Resultados de las tareas de la pantalla principal (conectar, listar…).
		cmd := m.home.Update(msg)
		return m, tea.Batch(cmd, m.keepTicking())
	}
	return m, m.keepTicking()
}

// keepTicking pide el siguiente cuadro solo si hay algo animándose.
func (m *model) keepTicking() tea.Cmd {
	if m.ticking || (m.splash == nil && !m.home.Animating()) {
		return nil
	}
	m.ticking = true
	return tick()
}

func (m *model) View() tea.View {
	var content string
	if m.w > 0 && m.h > 0 {
		lines := m.home.Lines()
		if m.splash != nil {
			content = m.splash.Render(lines)
		} else {
			content = join(lines)
		}
	}
	v := tea.NewView(content)
	v.AltScreen = true
	v.WindowTitle = "sqlark"
	// La identidad incluye el fondo: se pinta con la tinta (o el papel) del
	// tema y la terminal recupera el suyo al salir.
	v.BackgroundColor = m.th.P.Ink
	v.ForegroundColor = m.th.P.Text
	return v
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
