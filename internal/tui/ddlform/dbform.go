// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package ddlform

import (
	"context"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/Abdiel130/sqlark/internal/driver"
	"github.com/Abdiel130/sqlark/internal/schema"
	"github.com/Abdiel130/sqlark/internal/theme"
	"github.com/Abdiel130/sqlark/internal/tui/fx"
)

// databaseForm crea o edita una base: nombre y cotejamiento.
type databaseForm struct {
	old       *driver.DatabaseDef
	ch        *driver.DatabaseChoices
	name      input
	collation string
	row       int // 0 nombre, 1 cotejamiento
	pick      *picker
	err, info string
}

func newDatabaseForm(_ Request, f *schema.DatabaseForm) *databaseForm {
	d := &databaseForm{old: f.Old, ch: f.Choices}
	if f.Old != nil {
		d.name = newInput(f.Old.Name)
		d.collation = f.Old.Collation
		if !f.Choices.Rename {
			d.row = 1
		}
	}
	return d
}

func (d *databaseForm) nameLocked() bool { return d.old != nil && !d.ch.Rename }

func (d *databaseForm) def() *driver.DatabaseDef {
	return &driver.DatabaseDef{Name: strings.TrimSpace(d.name.value()), Collation: d.collation}
}

func (d *databaseForm) newName() string { return strings.TrimSpace(d.name.value()) }

func (d *databaseForm) title() string {
	if d.old == nil {
		return "Nueva base de datos"
	}
	return "Editar la base " + d.old.Name
}

func (d *databaseForm) width() int { return 72 }

func (d *databaseForm) setError(msg string) { d.err, d.info = msg, "" }
func (d *databaseForm) setInfo(msg string)  { d.info, d.err = msg, "" }

func (d *databaseForm) planCmd(ctx context.Context, f *Flow) func() (*driver.Plan, error) {
	old, def, ed := d.old, d.def(), f.req.Editor
	return func() (*driver.Plan, error) { return ed.PlanDatabase(ctx, old, def) }
}

func (d *databaseForm) collationItems() []pickItem {
	items := []pickItem{{value: "", label: "la del servidor", detail: d.ch.DefaultCollation}}
	for _, c := range d.ch.Collations {
		detail := c.Charset
		if c.Default {
			detail += " · por omisión"
		}
		items = append(items, pickItem{value: c.Name, label: c.Name, detail: detail})
	}
	return items
}

func (d *databaseForm) key(k tea.KeyPressMsg) (closeForm, submit, preview bool) {
	if d.pick != nil {
		if d.pick.key(k) {
			d.pick = nil
		}
		return false, false, false
	}
	switch k.String() {
	case "esc":
		return true, false, false
	case "ctrl+s":
		return false, true, false
	case "ctrl+p":
		return false, false, true
	case "up", "shift+tab":
		if !d.nameLocked() {
			d.row = 0
		}
		return false, false, false
	case "down", "tab":
		d.row = 1
		return false, false, false
	case "enter":
		if d.row == 0 {
			d.row = 1
			return false, false, false
		}
		d.pick = newPicker("Cotejamiento", d.collationItems(), d.collation, func(v string) { d.collation = v })
		return false, false, false
	}
	if d.row == 0 && !d.nameLocked() && d.name.key(k) {
		d.err, d.info = "", ""
	}
	return false, false, false
}

func (d *databaseForm) view(th theme.Theme, w, h int) []string {
	t := th
	if d.pick != nil {
		return d.pick.view(th, w, h)
	}
	label := func(s string, focused bool) string {
		st := t.Muted
		if focused {
			st = t.Accent
		}
		return st.Render(pad(s, 14))
	}
	fw := min(w-14, 46)
	var nameLine string
	if d.nameLocked() {
		nameLine = label("Nombre", false) + t.Text.Render(d.old.Name) + t.Faint.Render("  (el motor no cambia el nombre de una base)")
	} else {
		nameLine = label("Nombre", d.row == 0) + d.name.view(th, fw, d.row == 0, "por ejemplo: hotel_pruebas", "", bgOf(th, d.row == 0))
	}
	coll := d.collation
	shown := t.Text.Render(coll)
	if coll == "" {
		shown = t.Faint.Render("la del servidor (" + d.ch.DefaultCollation + ")")
	}
	collLine := label("Cotejamiento", d.row == 1) + fx.Fill(" "+shown+"  "+t.Faint.Render(theme.GlyphEnter+" elegir"), bgOf(th, d.row == 1), w-14)
	out := []string{nameLine, "", collLine}
	if d.err != "" {
		out = append(out, "")
		for _, l := range wrap(d.err, w) {
			out = append(out, t.Danger.Render(l))
		}
	}
	if d.info != "" {
		out = append(out, "", t.Info.Render(d.info))
	}
	return out
}

func (d *databaseForm) hints(th theme.Theme) string {
	if d.pick != nil {
		return th.Hints(theme.GlyphEnter, "elegir", "esc", "volver")
	}
	verb := "crear"
	if d.old != nil {
		verb = "guardar"
	}
	return th.Hints("ctrl+s", verb, "ctrl+p", "ver SQL", "↑↓", "campo", "esc", "cancelar")
}

func bgOf(th theme.Theme, focused bool) theme.RGB {
	if focused {
		return th.P.Raised
	}
	return th.P.Ink
}
