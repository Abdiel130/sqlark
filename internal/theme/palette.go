// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package theme

// Palette es la paleta completa de un tema. Los nombres describen el papel del
// color, no su tono: así un tema claro y uno oscuro se intercambian sin tocar
// la interfaz.
//
// Concepto «Alba»: la alondra (lark) canta al amanecer. Fondo de noche tinta,
// texto color papel cálido y un único acento ámbar de primera luz. El degradado
// de marca va de la noche (ciruela) al sol (ámbar), pasando por coral.
type Palette struct {
	Name string
	Dark bool

	// Superficies, de la más profunda a la más elevada.
	Ink     RGB // fondo de la terminal
	Surface RGB // fila seleccionada, ventanas flotantes
	Raised  RGB // teclas, pastillas, campos de texto
	Line    RGB // bordes, guías del árbol, separadores

	// Texto, del más apagado al más brillante.
	Faint  RGB // pistas, datos secundarios
	Muted  RGB // etiquetas, descripciones
	Text   RGB // texto normal
	Bright RGB // títulos, selección

	// Acentos de marca: el degradado del alba.
	Night RGB // inicio del degradado (cielo de noche)
	Plum  RGB
	Coral RGB
	Amber RGB // acento principal: foco, cursor, teclas

	// Semánticos.
	Sky  RGB // información, enlaces
	Sage RGB // éxito, conectado
	Gold RGB // advertencia, solo lectura
	Red  RGB // error, acción destructiva
}

// Alba es el tema oscuro (por defecto).
var Alba = Palette{
	Name:    "alba",
	Dark:    true,
	Ink:     Hex("#0f1117"),
	Surface: Hex("#181b25"),
	Raised:  Hex("#222634"),
	Line:    Hex("#2c3142"),
	Faint:   Hex("#545a70"),
	Muted:   Hex("#8a8fa3"),
	Text:    Hex("#e6e0d4"),
	Bright:  Hex("#fff5e6"),
	Night:   Hex("#4b4e9a"),
	Plum:    Hex("#9b7bd4"),
	Coral:   Hex("#ee6c4d"),
	Amber:   Hex("#f4a259"),
	Sky:     Hex("#79b8c9"),
	Sage:    Hex("#93c58a"),
	Gold:    Hex("#e9c46a"),
	Red:     Hex("#e5534b"),
}

// AlbaClara es la variante para terminales con fondo claro: papel en lugar de
// tinta, con los acentos oscurecidos para conservar el contraste.
var AlbaClara = Palette{
	Name:    "alba-clara",
	Dark:    false,
	Ink:     Hex("#f7f3ec"),
	Surface: Hex("#ede6d9"),
	Raised:  Hex("#e3d9c7"),
	Line:    Hex("#d3c8b4"),
	Faint:   Hex("#a39a8a"),
	Muted:   Hex("#756d60"),
	Text:    Hex("#2b2721"),
	Bright:  Hex("#15120e"),
	Night:   Hex("#3d3f86"),
	Plum:    Hex("#6c4fae"),
	Coral:   Hex("#c4472b"),
	Amber:   Hex("#c2661a"),
	Sky:     Hex("#2c7a8f"),
	Sage:    Hex("#4b8941"),
	Gold:    Hex("#9c7410"),
	Red:     Hex("#c0392b"),
}

// Dawn es el degradado de marca: noche → ciruela → coral → ámbar.
func (p Palette) Dawn(t float64) RGB { return Ramp(t, p.Night, p.Plum, p.Coral, p.Amber) }
