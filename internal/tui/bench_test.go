// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package tui

import (
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Abdiel130/sqlark/internal/config"
	"github.com/Abdiel130/sqlark/internal/tui/home"
)

// Meta de rendimiento: abrir en menos de 100 ms. Mide desde que se arma la
// interfaz con las conexiones de demostración (en un directorio temporal,
// sin tocar la configuración real) hasta el primer cuadro de la pantalla
// principal. Se corre con `make bench`.
func BenchmarkArranqueHastaPrimerCuadro(b *testing.B) {
	root := b.TempDir()
	b.Setenv("HOME", root)
	f, err := home.Demo(root, time.Now())
	if err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		m := newModel(Options{Version: "0.0.0", NoSplash: true, Store: config.NewMemoryStore(f)})
		m.poll = false
		m.Init()
		m.Update(tea.WindowSizeMsg{Width: 160, Height: 45})
		if m.View().Content == "" {
			b.Fatal("primer cuadro vacío")
		}
		_ = m.home.Close()
	}
}
