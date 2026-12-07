// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package ddlform

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/Abdiel130/sqlark/internal/schema"
	"github.com/Abdiel130/sqlark/internal/theme"
)

// confirm muestra el plan y pide confirmarlo como manda el modo: nada (solo
// se revisa), s/n, o escribir el nombre exacto.
type confirm struct {
	how     schema.Confirm
	showSQL bool
	name    input // para ConfirmName
	scroll  int
	err     string
	// onlyError: no hay plan, solo un error que mostrar.
	onlyError bool
}

func newConfirm(f *Flow, how schema.Confirm, preview bool) *confirm {
	return &confirm{
		how: how,
		// En producción siempre se ve el SQL; en modo normal, si se pidió.
		showSQL: preview || f.req.Editor.Mode() == schema.ModeProduction,
	}
}

// target es el nombre que hay que escribir para confirmar.
func (c *confirm) target(f *Flow) string { return f.req.Name }

// key devuelve back (volver o cancelar) y apply (aplicar).
func (c *confirm) key(k tea.KeyPressMsg) (back, apply bool) {
	if c.onlyError {
		switch k.String() {
		case "esc", "enter", "q":
			return true, false
		}
		return false, false
	}
	switch k.String() {
	case "esc":
		return true, false
	case "ctrl+p":
		c.showSQL = !c.showSQL
		c.scroll = 0
		return false, false
	case "up":
		c.scroll = max(c.scroll-1, 0)
		return false, false
	case "down":
		c.scroll++
		return false, false
	case "pgup":
		c.scroll = max(c.scroll-10, 0)
		return false, false
	case "pgdown":
		c.scroll += 10
		return false, false
	}
	switch c.how {
	case schema.ConfirmName:
		if k.String() == "enter" {
			return false, true // el Flow revisa el nombre
		}
		c.name.key(k)
		c.err = ""
	case schema.ConfirmYesNo:
		switch k.String() {
		case "s", "S", "y", "Y", "enter":
			return false, true
		case "n", "N", "q":
			return true, false
		}
	default:
		switch k.String() {
		case "enter", "ctrl+s":
			return false, true
		case "q":
			return true, false
		}
	}
	return false, false
}

func (c *confirm) view(th theme.Theme, f *Flow, w, h int) []string {
	t := th
	if c.onlyError {
		var out []string
		for _, l := range wrap(f.err, w) {
			out = append(out, t.Danger.Render(l))
		}
		return out
	}
	var out []string
	danger := f.req.Action == schema.Drop
	for _, n := range f.plan.Notes {
		for i, l := range wrap(n, w-2) {
			mark := "  "
			if i == 0 {
				mark = t.Warn.Render(theme.GlyphWarn) + " "
			}
			out = append(out, mark+t.Text.Render(l))
		}
	}
	if c.showSQL {
		if len(out) > 0 {
			out = append(out, "")
		}
		out = append(out, t.Section.Render("SQL QUE SE EJECUTA"))
		var sql []string
		for _, l := range strings.Split(f.plan.SQL(), "\n") {
			sql = append(sql, t.Muted.Render(cut(l, w)))
		}
		room := max(h-len(out)-6, 4)
		c.scroll = min(c.scroll, max(len(sql)-room, 0))
		end := min(c.scroll+room, len(sql))
		out = append(out, sql[c.scroll:end]...)
		if len(sql) > room {
			out = append(out, t.Faint.Render("líneas "+strconv.Itoa(c.scroll+1)+"–"+strconv.Itoa(end)+
				" de "+strconv.Itoa(len(sql))+" · ↑↓ para recorrer"))
		}
	} else if len(out) == 0 {
		n := len(f.plan.Statements)
		out = append(out, t.Muted.Render("Se "+plural(n, "ejecuta 1 sentencia", "ejecutan "+strconv.Itoa(n)+" sentencias")+"."))
	}
	out = append(out, "")
	switch c.how {
	case schema.ConfirmName:
		q := t.Text.Render("Escribe el nombre exacto ") + t.Bright.Render(c.target(f)) + t.Text.Render(" para confirmar:")
		out = append(out, q, c.name.view(th, min(w, 48), true, "", "", th.P.Raised))
	case schema.ConfirmYesNo:
		q := "¿Aplicar estos cambios?"
		if danger {
			q = "¿Estás seguro? No se puede deshacer."
		}
		style := t.Bright
		if danger {
			style = t.Danger
		}
		out = append(out, style.Render(q))
	}
	if c.err != "" {
		out = append(out, "")
		for _, l := range wrap(c.err, w) {
			out = append(out, t.Danger.Render(l))
		}
	}
	return out
}

func (c *confirm) hints(th theme.Theme, f *Flow) string {
	if c.onlyError {
		return th.Hints("esc", "cerrar")
	}
	sql := "ver SQL"
	if c.showSQL {
		sql = "ocultar SQL"
	}
	back := "volver"
	if f.form == nil {
		back = "cancelar"
	}
	verb := "aplicar"
	if f.req.Action == schema.Drop {
		verb = "eliminar"
	}
	switch c.how {
	case schema.ConfirmName:
		return th.Hints(theme.GlyphEnter, verb, "ctrl+p", sql, "esc", back)
	case schema.ConfirmYesNo:
		return th.Hints("s", verb, "n", back, "ctrl+p", sql)
	}
	return th.Hints(theme.GlyphEnter, verb, "esc", back)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
