// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package theme

import (
	"strings"
	"time"

	"charm.land/lipgloss/v2"
)

// Glifos de la interfaz. Solo se usan caracteres de ancho 1 presentes en las
// fuentes monoespaciadas comunes (sin íconos de fuentes parchadas ni emojis).
const (
	GlyphMark      = "◓" // sol sobre el horizonte: la marca de sqlark
	GlyphOpen      = "▾"
	GlyphClosed    = "▸"
	GlyphConn      = "●"
	GlyphConnOff   = "○"
	GlyphCursor    = "▌"
	GlyphGuide     = "│"
	GlyphCheck     = "✓"
	GlyphCross     = "×"
	GlyphBoxOn     = "■"
	GlyphBoxOff    = "□"
	GlyphDot       = "·"
	GlyphArrow     = "›"
	GlyphEnter     = "⏎"
	GlyphHorizon   = "─"
	GlyphHorizonHi = "━"
	GlyphCaret     = "▏"
	GlyphTable     = "≡"
	GlyphView      = "≈"
	GlyphError     = "×"
	GlyphWarn      = "▲" // aviso que pide decidir (servidor SSH nuevo)
	GlyphTunnel    = "⇄" // la conexión pasa por un túnel SSH

	// Vista de base.
	GlyphPin     = "◆" // tabla fijada o base favorita
	GlyphAsc     = "↑" // orden ascendente
	GlyphDesc    = "↓" // orden descendente
	GlyphAdded   = "+" // fila nueva sin guardar
	GlyphRemoved = "−" // fila marcada para borrar
	GlyphEdited  = "•" // fila o tabla con cambios sin guardar
	GlyphLink    = "→" // llave foránea: apunta a otra tabla
	GlyphLinkIn  = "←" // otra tabla apunta a esta
	GlyphBack    = "‹" // hay más a la izquierda / volver
	GlyphMore    = "…" // texto recortado
	GlyphSkel    = "━" // esqueleto mientras carga
	GlyphNew     = "+" // abrir una pestaña nueva
	GlyphClose   = "×" // cerrar la pestaña

	// Tipos de sugerencia del autocompletado.
	GlyphColumn   = "▪" // columna
	GlyphKeyword  = "◇" // palabra clave
	GlyphFunction = "ƒ" // función
	GlyphType     = "τ" // tipo de columna
	GlyphValue    = "◦" // valor (opción de un enum)
	GlyphAlias    = "@" // alias de una tabla de la sentencia
	GlyphSnippet  = "»" // fragmento armado (lista de columnas, unión)
)

// KeyNames son los nombres cortos de las teclas especiales al mostrar un
// atajo (ayuda, paleta de comandos y pies de pantalla).
var KeyNames = map[string]string{
	"enter": GlyphEnter, "left": "←", "right": "→", "up": "↑", "down": "↓",
	"space": "espacio", "backspace": "⌫", "delete": "supr", "pgup": "repág", "pgdown": "avpág",
	"home": "inicio", "end": "fin",
}

// glyphSpin son los cuadros del indicador de espera: el sol que gira
// alrededor del horizonte.
var glyphSpin = [...]string{"◐", "◓", "◑", "◒"}

// spinFrame es lo que dura cada cuadro del indicador de espera.
const spinFrame = 120 * time.Millisecond

// Spin devuelve el cuadro del indicador de espera para el tiempo transcurrido.
func Spin(elapsed time.Duration) string {
	if elapsed < 0 {
		elapsed = 0
	}
	return glyphSpin[int(elapsed/spinFrame)%len(glyphSpin)]
}

// Theme junta la paleta con los estilos semánticos que usa la interfaz.
type Theme struct {
	P Palette

	Text, Muted, Faint, Bright  lipgloss.Style
	Accent, Title, Section      lipgloss.Style
	Key, KeyLabel               lipgloss.Style
	Selected                    lipgloss.Style
	Success, Warn, Danger, Info lipgloss.Style
	Null                        lipgloss.Style // NULL en los datos
}

// New construye el tema a partir de una paleta.
func New(p Palette) Theme {
	s := lipgloss.NewStyle
	return Theme{
		P:        p,
		Text:     s().Foreground(p.Text),
		Muted:    s().Foreground(p.Muted),
		Faint:    s().Foreground(p.Faint),
		Bright:   s().Foreground(p.Bright).Bold(true),
		Accent:   s().Foreground(p.Amber),
		Title:    s().Foreground(p.Bright).Bold(true),
		Section:  s().Foreground(p.Faint).Bold(true),
		Key:      s().Foreground(p.Amber).Bold(true),
		KeyLabel: s().Foreground(p.Muted),
		Selected: s().Background(p.Surface),
		Success:  s().Foreground(p.Sage),
		Warn:     s().Foreground(p.Gold),
		Danger:   s().Foreground(p.Red),
		Info:     s().Foreground(p.Sky),
		Null:     s().Foreground(p.Faint).Italic(true),
	}
}

// Default es el tema oscuro «Alba».
func Default() Theme { return New(Alba) }

// ForBackground elige la variante según el fondo detectado en la terminal.
func ForBackground(dark bool) Theme {
	if dark {
		return New(Alba)
	}
	return New(AlbaClara)
}

// Fg es un atajo para un estilo de solo color de texto.
func Fg(c RGB) lipgloss.Style { return lipgloss.NewStyle().Foreground(c) }

// Hint dibuja una pista de teclado: la tecla en ámbar y la acción apagada.
func (t Theme) Hint(key, label string) string {
	return t.Key.Render(key) + " " + t.KeyLabel.Render(label)
}

// Hints une varias pistas (pares tecla, acción) con separación uniforme.
func (t Theme) Hints(pairs ...string) string {
	parts := make([]string, 0, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		parts = append(parts, t.Hint(pairs[i], pairs[i+1]))
	}
	return strings.Join(parts, "   ")
}

// Pill dibuja una etiqueta con fondo de color (motor, estado).
func (t Theme) Pill(text string, bg RGB) string {
	return lipgloss.NewStyle().Background(bg).Foreground(t.P.Ink).Bold(true).Padding(0, 1).Render(text)
}

// Wordmark dibuja «sqlark» con el degradado del alba, letra por letra.
func (t Theme) Wordmark() string {
	const word = "sqlark"
	var b strings.Builder
	for i, r := range word {
		c := t.P.Dawn(0.35 + 0.65*float64(i)/float64(len(word)-1))
		b.WriteString(lipgloss.NewStyle().Foreground(c).Bold(true).Render(string(r)))
	}
	return b.String()
}

// KeyCap dibuja una tecla como tapa: fondo elevado y letra ámbar.
func (t Theme) KeyCap(key string) string {
	return lipgloss.NewStyle().Background(t.P.Raised).Foreground(t.P.Amber).Bold(true).Padding(0, 1).Render(key)
}
