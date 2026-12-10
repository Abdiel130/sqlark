// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package ddlform

import (
	tea "charm.land/bubbletea/v2"

	"github.com/Abdiel130/sqlark/internal/theme"
)

// Field es el campo de texto de estos formularios, para que otras ventanas
// (importar y exportar) se vean y se escriban igual.
type Field struct{ in input }

// NewField crea un campo con s y el cursor al final.
func NewField(s string) Field { return Field{in: newInput(s)} }

// Value es el texto del campo.
func (f *Field) Value() string { return f.in.value() }

// Key aplica una tecla de edición; devuelve true si la usó.
func (f *Field) Key(k tea.KeyPressMsg) bool { return f.in.key(k) }

// View dibuja el campo en w columnas sobre bg.
func (f *Field) View(th theme.Theme, w int, focused bool, placeholder string, bg theme.RGB) string {
	return f.in.view(th, w, focused, placeholder, "", bg)
}

// Wrap parte un texto en renglones de hasta w columnas, entre palabras.
func Wrap(s string, w int) []string { return wrap(s, w) }

// Cut recorta s a w columnas con «…».
func Cut(s string, w int) string { return cut(s, w) }

// ErrText es el texto de un error para mostrarlo al usuario.
func ErrText(err error) string { return errText(err) }
