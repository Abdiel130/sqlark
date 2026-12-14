// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package ddlform

import (
	"strings"
	"unicode/utf8"

	"github.com/Abdiel130/sqlark/internal/complete"
	"github.com/Abdiel130/sqlark/internal/tui/suggest"
)

// suggestCell abre (o actualiza) la lista de sugerencias de la celda que se
// escribe: tipos, columnas o tablas según el campo. En listas separadas por
// coma se completa la última parte. Con la celda vacía solo se abre a mano
// (manual: ctrl+espacio).
func (t *tableForm) suggestCell(f *field, manual bool) {
	if f == nil || f.suggest == nil || t.in.pos != len(t.in.r) {
		t.pop.Close()
		return
	}
	v := t.in.value()
	from := 0
	if i := strings.LastIndex(v, ","); i >= 0 {
		from = i + 1
		for from < len(v) && v[from] == ' ' {
			from++
		}
	}
	prefix := v[from:]
	if prefix == "" && from == 0 && !manual {
		t.pop.Close()
		return
	}
	opts := f.suggest(t)
	items := make([]complete.Item, len(opts))
	for i, o := range opts {
		items[i] = complete.Item{Label: o, Insert: o, Cursor: -1, Kind: f.sugKind}
	}
	res := complete.Result{From: from, To: len(v), Prefix: prefix, Items: complete.List(prefix, items)}
	if len(res.Items) == 1 && strings.EqualFold(res.Items[0].Insert, prefix) {
		// Ya está escrita: no hay nada que ofrecer.
		res.Items = nil
	}
	t.pop.Show(res)
}

// acceptSuggestion escribe la sugerencia elegida en la celda.
func (t *tableForm) acceptSuggestion() {
	it, ok := t.pop.Selected()
	res := t.pop.Result()
	t.pop.Close()
	if !ok {
		return
	}
	text, cur := suggest.Apply(t.in.value(), res.From, res.To, it)
	t.in = newInput(text)
	t.in.pos = utf8.RuneCountInString(text[:cur])
}
