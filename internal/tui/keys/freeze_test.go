// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package keys

import (
	"strings"
	"testing"

	"github.com/Abdiel130/sqlark/internal/config/golden"
)

// keymap.toml guarda «[ámbito] acción = [teclas]»: los ámbitos y los
// identificadores de las acciones están congelados desde la 1.0. Una acción
// nueva se agrega; una que ya existe no se renombra ni se quita.
func TestFormatoKeymapToml(t *testing.T) {
	var b strings.Builder
	for _, a := range Actions {
		b.WriteString(string(a.Scope) + "." + a.ID + "\n")
	}
	golden.Check(t, "keymap.toml.txt", b.String())
}
