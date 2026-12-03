// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package theme

// engineHue asigna a cada motor de base de datos (por su nombre en el
// registro de adaptadores) un color propio, distinto de los acentos de marca.
// Un motor desconocido usa el color apagado: la interfaz nunca falla por eso.
var engineHue = map[string][2]RGB{ // {oscuro, claro}
	"mysql":    {Hex("#5fa8c8"), Hex("#2a6f8c")},
	"mariadb":  {Hex("#c9a27e"), Hex("#8a5f37")},
	"sqlite":   {Hex("#8fa6e3"), Hex("#4660a8")},
	"postgres": {Hex("#7d9bd1"), Hex("#3b5c99")},
	"mssql":    {Hex("#d77a7a"), Hex("#a33d3d")},
}

// Engine devuelve el color del motor indicado.
func (p Palette) Engine(name string) RGB {
	h, ok := engineHue[name]
	switch {
	case !ok:
		return p.Muted
	case p.Dark:
		return h[0]
	default:
		return h[1]
	}
}
