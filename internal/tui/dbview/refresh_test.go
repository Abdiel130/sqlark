// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package dbview

import (
	"context"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// countingSource cuenta lo que se le pide a la demostración.
type countingSource struct {
	*DemoSource
	queries, describes, tables int
}

func (s *countingSource) Query(ctx context.Context, q Query) (*Result, error) {
	s.queries++
	return s.DemoSource.Query(ctx, q)
}

func (s *countingSource) Describe(ctx context.Context, table string) (*Schema, error) {
	s.describes++
	return s.DemoSource.Describe(ctx, table)
}

func (s *countingSource) Tables(ctx context.Context) ([]Table, error) {
	s.tables++
	return s.DemoSource.Tables(ctx)
}

func openCounting(t *testing.T, table string) (*Model, *countingSource) {
	t.Helper()
	src := &countingSource{DemoSource: NewDemoSource(0)}
	m := open(t, 140, 36, Options{Table: table, Source: src})
	m.mustTable(t, table)
	return m, src
}

func TestF5ActualizaTablasEstructuraYFilasSinMoverElCursor(t *testing.T) {
	m, src := openCounting(t, "reservaciones")
	v := m.view()
	v.row, v.col = 3, 2
	q, d, tb := src.queries, src.describes, src.tables
	run(m, m.Update(tea.KeyPressMsg{Code: tea.KeyF5}))
	if src.queries != q+1 || src.describes != d+1 || src.tables != tb+1 {
		t.Fatalf("f5 vuelve a leer todo: filas %d→%d, estructura %d→%d, tablas %d→%d",
			q, src.queries, d, src.describes, tb, src.tables)
	}
	if v.row != 3 || v.col != 2 {
		t.Errorf("el cursor se queda donde estaba: %d,%d", v.row, v.col)
	}
	if v.stale || v.loading {
		t.Error("la tabla al frente quedó al día")
	}
}

func TestF5MarcaLasOtrasPestanasParaReleer(t *testing.T) {
	m, src := openCounting(t, "reservaciones")
	press(m, "ctrl+t")
	goTo(m, "huespedes")
	m.mustTable(t, "huespedes")
	run(m, m.Update(tea.KeyPressMsg{Code: tea.KeyF5}))
	q := src.queries
	run(m, m.switchTab(0))
	if src.queries != q+1 {
		t.Fatalf("al volver a la otra pestaña se vuelve a leer: %d→%d", q, src.queries)
	}
}

func TestLecturaAutomaticaRespetaAlUsuario(t *testing.T) {
	m, src := openCounting(t, "huespedes")
	v := m.view()
	v.fetchedAt = m.now.Add(-time.Hour)

	q := src.queries
	run(m, m.autoRefresh(m.refreshEvery()/2))
	if src.queries != q+1 {
		t.Fatal("la tabla al frente se vuelve a leer sola")
	}
	q = src.queries
	run(m, m.autoRefresh(m.refreshEvery()/2))
	if src.queries != q {
		t.Fatal("lo recién leído no se vuelve a pedir")
	}

	v.fetchedAt = m.now.Add(-time.Hour)
	v.col = v.schema.Col("nombre")
	press(m, "enter")
	q = src.queries
	run(m, m.autoRefresh(0))
	if src.queries != q {
		t.Fatal("no se lee mientras se edita una celda")
	}
	press(m, "ctrl+u", "Renata", "enter")
	run(m, m.autoRefresh(0))
	if src.queries != q || v.pend.count() != 1 {
		t.Fatal("no se lee con cambios sin guardar")
	}
	press(m, "u")
	press(m, "?")
	run(m, m.autoRefresh(0))
	if src.queries != q {
		t.Fatal("no se lee con una ventana abierta")
	}
}

func TestSinFocoNoSeConsultaYAlVolverSeLee(t *testing.T) {
	m, src := openCounting(t, "huespedes")
	m.polling = true
	m.view().fetchedAt = m.now.Add(-time.Hour)

	m.Update(tea.BlurMsg{})
	q := src.queries
	if cmd := m.Update(pollMsg{gen: m.pollGen}); cmd != nil {
		t.Fatal("sin foco el turno no pide nada ni programa otro")
	}
	if src.queries != q {
		t.Fatal("sin foco no se consulta")
	}

	// Al volver el foco se lee lo viejo; el reloj se reanuda (no se corre:
	// es una espera de un minuto).
	m.polling = false
	run(m, m.Update(tea.FocusMsg{}))
	if src.queries != q+1 {
		t.Fatalf("al volver el foco se lee: %d→%d", q, src.queries)
	}
}

func TestVolverAUnaTablaViejaLaRelee(t *testing.T) {
	m, src := openCounting(t, "huespedes")
	v := m.view()
	goTo(m, "reservaciones")
	m.mustTable(t, "reservaciones")

	q := src.queries
	goTo(m, "huespedes")
	if src.queries != q {
		t.Fatal("una tabla recién leída no se vuelve a pedir")
	}
	goTo(m, "reservaciones")
	v.fetchedAt = m.now.Add(-time.Hour)
	q = src.queries
	goTo(m, "huespedes")
	if src.queries != q+1 {
		t.Fatal("una tabla vieja se vuelve a leer al mostrarla")
	}
}
