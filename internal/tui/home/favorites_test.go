// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package home

import (
	"slices"
	"strings"
	"testing"

	"github.com/Abdiel130/sqlark/internal/config"
	"github.com/Abdiel130/sqlark/internal/theme"
)

func TestBaseFavoritaVaArribaYSeGuarda(t *testing.T) {
	m, conn := connected(t, false, false)
	m.conns[conn].dbs = []string{"alfa", "beta", "main", "zeta"}
	m.rebuild("")
	order := func() []string {
		var out []string
		for _, n := range m.ws.find(connID(conn)).Children {
			out = append(out, n.Name)
		}
		return out
	}
	// Lo que la vista de base guardó mientras tanto no se pierde.
	p, _ := m.o.Prefs.LoadPrefs()
	p.Base(conn + "/main").TogglePin("clientes")
	if err := m.o.Prefs.SavePrefs(p); err != nil {
		t.Fatal(err)
	}

	selectName(t, m, "zeta")
	press(m, "f")
	selectName(t, m, "beta")
	press(m, "f")
	if got := order(); !slices.Equal(got, []string{"beta", "zeta", "alfa", "main"}) {
		t.Fatalf("las favoritas van arriba: %v", got)
	}
	if n := m.Selected(); n == nil || n.Name != "beta" {
		t.Fatalf("el cursor sigue a la base: %+v", n)
	}
	if s := screen(m); !strings.Contains(s, "beta "+theme.GlyphPin) || strings.Contains(s, "alfa "+theme.GlyphPin) {
		t.Errorf("solo las favoritas llevan la marca:\n%s", s)
	}
	p, _ = m.o.Prefs.LoadPrefs()
	if !p.IsFavorite(conn, "zeta") || !p.Base(conn+"/main").IsPinned("clientes") {
		t.Errorf("se guardan sin perder lo demás: %+v", p)
	}

	press(m, "f")
	if got := order(); !slices.Equal(got, []string{"zeta", "alfa", "beta", "main"}) {
		t.Fatalf("al quitarla vuelve a su lugar: %v", got)
	}

	// Sobre la conexión no marca nada.
	selectName(t, m, conn)
	press(m, "f")
	if p, _ = m.o.Prefs.LoadPrefs(); len(p.Favorites[conn]) != 1 {
		t.Errorf("solo se marcan bases: %v", p.Favorites)
	}
}

func TestFavoritasSiguenALaConexion(t *testing.T) {
	m := newDemo(t, 120, 40)
	m.updateFavorites(func(p *config.Prefs) { p.ToggleFavorite("mysql-docker", "ventas") })
	selectName(t, m, "mysql-docker")
	press(m, "e")
	formTo(t, m, fName)
	press(m, "-2")
	ctrl(m, 's')
	if m.modal != nil || !m.favs.IsFavorite("mysql-docker-2", "ventas") || m.favs.IsFavorite("mysql-docker", "ventas") {
		t.Fatalf("al renombrar la conexión conserva sus favoritas: %v", m.favs.Favorites)
	}
	selectName(t, m, "mysql-docker-2")
	press(m, "d", "enter")
	if len(m.favs.Favorites) != 0 {
		t.Errorf("al quitar la conexión se olvidan: %v", m.favs.Favorites)
	}
}
