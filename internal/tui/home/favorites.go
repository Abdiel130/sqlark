// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package home

import "github.com/Abdiel130/sqlark/internal/config"

// Bases favoritas: van arriba en la lista de bases de su conexión. Se guardan
// en prefs.toml, que también escribe la vista de base; por eso se lee de
// nuevo antes de cada cambio.

func (m *Model) loadFavorites() {
	p, _ := m.o.Prefs.LoadPrefs()
	if p == nil {
		p = &config.Prefs{}
	}
	m.favs = p
}

// updateFavorites aplica un cambio a las favoritas y lo guarda. Si no había
// favoritas ni las hay después, no escribe nada.
func (m *Model) updateFavorites(fn func(*config.Prefs)) bool {
	m.loadFavorites()
	before := len(m.favs.Favorites)
	fn(m.favs)
	if before == 0 && len(m.favs.Favorites) == 0 {
		return true
	}
	if err := m.o.Prefs.SavePrefs(m.favs); err != nil {
		m.notify("No se pudieron guardar tus favoritas: "+err.Error(), toastWarn)
		return false
	}
	return true
}

// toggleFavorite marca o desmarca la base seleccionada; el cursor la sigue a
// su lugar nuevo.
func (m *Model) toggleFavorite(n *Node) {
	if n == nil || n.Kind != KindDatabase {
		m.notify("Elige una base para marcarla como favorita", toastInfo)
		return
	}
	on := false
	saved := m.updateFavorites(func(p *config.Prefs) { on = p.ToggleFavorite(n.ConnName, n.Database) })
	m.glow(n.ID)
	m.rebuild(n.ID)
	switch {
	case !saved: // ya se avisó
	case on:
		m.notify(n.Name+" es favorita: queda arriba", toastOK)
	default:
		m.notify(n.Name+" ya no es favorita", toastInfo)
	}
}

// favoritesFirst devuelve las bases con las favoritas arriba; cada parte
// conserva el orden en que las dio el servidor.
func (m *Model) favoritesFirst(conn string, dbs []string) []string {
	out := make([]string, 0, len(dbs))
	for _, fav := range []bool{true, false} {
		for _, db := range dbs {
			if m.favs.IsFavorite(conn, db) == fav {
				out = append(out, db)
			}
		}
	}
	return out
}
