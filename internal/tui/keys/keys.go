// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

// Package keys es el registro de atajos de la interfaz: cada acción que se
// puede cambiar tiene un identificador estable, la pantalla (ámbito) donde
// vive, su nombre para la persona y sus teclas predeterminadas. Los
// manejadores de teclas preguntan aquí qué acción es una tecla; la ayuda (?)
// y la paleta de comandos (F1) salen de esta misma lista, así que nunca
// dicen una tecla distinta de la que funciona.
//
// Lo que no se puede cambiar (moverse con flechas y hjkl, escribir y editar
// texto, confirmar y cancelar ventanas) está fijo y reservado: no se le
// puede asignar a una acción en la pantalla donde ya hace algo.
package keys

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/Abdiel130/sqlark/internal/config"
	"github.com/Abdiel130/sqlark/internal/theme"
)

// Scope es la pantalla o panel donde vive una acción.
type Scope string

// Ámbitos. Al pulsar una tecla, valen a la vez las acciones de varios
// (Chains): la global en todas partes, la de la vista de base en sus
// paneles, y la del panel con el foco.
const (
	Global    Scope = "global"     // en toda la aplicación
	Home      Scope = "conexiones" // pantalla de conexiones
	DB        Scope = "base"       // vista de base, en cualquier panel menos la consola
	Tables    Scope = "tablas"     // panel de tablas
	Data      Scope = "datos"      // rejilla de datos
	Structure Scope = "estructura" // pestañas Columnas, Índices, Relaciones, DDL e Info
	Console   Scope = "consola"    // editor de la consola SQL
	Results   Scope = "resultados" // resultados de la consola
)

// Chains son los ámbitos que valen a la vez en cada panel (el primero es el
// propio). Dos acciones chocan si comparten tecla y valen en un mismo panel.
var Chains = map[Scope][]Scope{
	Home:      {Home, Global},
	Tables:    {Tables, DB, Global},
	Data:      {Data, DB, Global},
	Structure: {Structure, DB, Global},
	Console:   {Console, Global},
	Results:   {Results, Global},
}

// ScopeTitles son los nombres de los ámbitos para la persona.
var ScopeTitles = map[Scope]string{
	Global:    "En todas partes",
	Home:      "Conexiones",
	DB:        "Vista de base",
	Tables:    "Panel de tablas",
	Data:      "Datos",
	Structure: "Estructura",
	Console:   "Consola SQL",
	Results:   "Resultados de la consola",
}

// ScopeOrder es el orden en que se listan los ámbitos.
var ScopeOrder = []Scope{Global, Home, DB, Tables, Data, Structure, Console, Results}

// Action es una acción con atajo.
type Action struct {
	ID    string
	Scope Scope
	// Also son otros ámbitos donde también vale (la consola, por ejemplo,
	// comparte con la vista de base la tecla que la abre y la cierra).
	Also  []Scope
	Title string
	// Keys son las teclas predeterminadas.
	Keys []string
	// NoPalette: no se ofrece en la paleta (necesita la tecla en sí, como
	// ir a la pestaña 3, o no tiene sentido sin el cursor en su lugar).
	NoPalette bool
}

// scopes son los ámbitos donde vale la acción.
func (a Action) scopes() []Scope { return append([]Scope{a.Scope}, a.Also...) }

// In dice si la acción vale en el ámbito s.
func (a Action) In(s Scope) bool { return slices.Contains(a.scopes(), s) }

// Map son los atajos en uso: los predeterminados con los cambios de la
// persona encima.
type Map struct {
	acts []Action
	// keys[id] son las teclas de cada acción.
	keys map[string][]string
	// user son los cambios respecto de lo predeterminado (lo que se guarda).
	user config.Keymap
}

func id(s Scope, action string) string { return string(s) + "." + action }

// Default devuelve los atajos predeterminados.
func Default() *Map {
	m := &Map{acts: Actions, user: config.Keymap{}}
	m.rebuild()
	return m
}

// New aplica los cambios de keymap.toml sobre los predeterminados. Lo que
// eligió la persona manda: si su tecla es la predeterminada de otra acción
// que no cambió (por ejemplo, una que llegó en una versión nueva), esa otra
// la cede. Lo que no se puede aplicar (una acción que no existe, una tecla
// reservada, global o que ya dio a otra acción) se ignora y se devuelve como
// aviso.
func New(user config.Keymap) (*Map, []error) {
	m := Default()
	var errs []error
	for scope, acts := range user {
		for action := range acts {
			if _, ok := m.find(Scope(scope), action); !ok {
				errs = append(errs, fmt.Errorf("keymap: [%s] %s no es una acción", scope, action))
				continue
			}
			m.keys[id(Scope(scope), action)] = nil
		}
	}
	// En el orden del registro, para que el resultado sea siempre el mismo.
	var failed []Action
	for _, a := range m.acts {
		ks, ok := user[string(a.Scope)][a.ID]
		if !ok {
			continue
		}
		var out []string
		for _, k := range ks {
			k = Normalize(k)
			if err := m.claim(a, k, user); err != nil {
				errs = append(errs, fmt.Errorf("keymap: [%s] %s: %w", a.Scope, a.ID, err))
				continue
			}
			if !slices.Contains(out, k) {
				out = append(out, k)
			}
		}
		m.keys[id(a.Scope, a.ID)] = out
		if len(ks) > 0 && len(out) == 0 {
			failed = append(failed, a)
		}
	}
	// Ninguna tecla sirvió: se quedan las predeterminadas que sigan libres.
	for _, a := range failed {
		var out []string
		for _, k := range a.Keys {
			if m.Check(a.Scope, a.ID, k) == nil {
				out = append(out, k)
			}
		}
		m.keys[id(a.Scope, a.ID)] = out
	}
	m.syncUser()
	return m, errs
}

// claim revisa que la acción pueda usar la tecla y, si es de acciones que la
// persona no cambió, se la quita. Las globales no ceden: sin la paleta no se
// podrían corregir los atajos. Si falla, no cambia nada.
func (m *Map) claim(a Action, key string, user config.Keymap) error {
	taken := map[string][]string{}
	for {
		err := m.Check(a.Scope, a.ID, key)
		if err == nil {
			return nil
		}
		var ce *ConflictError
		if errors.As(err, &ce) && ce.Action.Scope != Global {
			o := ce.Action
			if _, chosen := user[string(o.Scope)][o.ID]; !chosen {
				oid := id(o.Scope, o.ID)
				taken[oid] = m.keys[oid]
				m.keys[oid] = slices.DeleteFunc(slices.Clone(m.keys[oid]), func(k string) bool { return k == key })
				continue
			}
		}
		for oid, ks := range taken {
			m.keys[oid] = ks
		}
		return err
	}
}

func (m *Map) rebuild() {
	m.keys = make(map[string][]string, len(m.acts))
	for _, a := range m.acts {
		m.keys[id(a.Scope, a.ID)] = slices.Clone(a.Keys)
	}
}

// syncUser recalcula lo que difiere de lo predeterminado.
func (m *Map) syncUser() {
	m.user = config.Keymap{}
	for _, a := range m.acts {
		cur := m.keys[id(a.Scope, a.ID)]
		if slices.Equal(cur, a.Keys) {
			continue
		}
		if m.user[string(a.Scope)] == nil {
			m.user[string(a.Scope)] = map[string][]string{}
		}
		m.user[string(a.Scope)][a.ID] = slices.Clone(cur)
		if cur == nil {
			m.user[string(a.Scope)][a.ID] = []string{}
		}
	}
}

// User son los cambios respecto de lo predeterminado, para keymap.toml.
func (m *Map) User() config.Keymap { return m.user.Clone() }

func (m *Map) find(s Scope, action string) (Action, bool) {
	for _, a := range m.acts {
		if a.Scope == s && a.ID == action {
			return a, true
		}
	}
	return Action{}, false
}

// Lookup busca una acción.
func (m *Map) Lookup(s Scope, action string) (Action, bool) { return m.find(s, action) }

// Find dice qué acción es la tecla en el panel. Busca en la cadena del
// panel: primero las suyas, luego las de los ámbitos de encima.
func (m *Map) Find(panel Scope, key string) (Action, bool) {
	chain := Chains[panel]
	if chain == nil {
		chain = []Scope{panel}
	}
	for _, s := range chain {
		for _, a := range m.acts {
			if a.In(s) && slices.Contains(m.keys[id(a.Scope, a.ID)], key) {
				return a, true
			}
		}
	}
	return Action{}, false
}

// Action es el identificador de la acción de la tecla en el panel (vacío:
// ninguna).
func (m *Map) Action(panel Scope, key string) string {
	a, _ := m.Find(panel, key)
	return a.ID
}

// Available son las acciones que valen en el panel, en el orden de la
// cadena (las del panel primero).
func (m *Map) Available(panel Scope) []Action {
	var out []Action
	for _, s := range Chains[panel] {
		for _, a := range m.acts {
			seen := slices.ContainsFunc(out, func(o Action) bool { return o.Scope == a.Scope && o.ID == a.ID })
			if a.In(s) && !seen {
				out = append(out, a)
			}
		}
	}
	return out
}

// Is dice si la tecla es la de esa acción.
func (m *Map) Is(s Scope, action, key string) bool {
	return slices.Contains(m.keys[id(s, action)], key)
}

// Keys son las teclas de una acción.
func (m *Map) Keys(s Scope, action string) []string { return slices.Clone(m.keys[id(s, action)]) }

// Key es la primera tecla de una acción, como se muestra (vacío: sin tecla).
func (m *Map) Key(s Scope, action string) string {
	ks := m.keys[id(s, action)]
	if len(ks) == 0 {
		return ""
	}
	return Display(ks[0])
}

// Label son todas las teclas de una acción, como se muestran («e i ⏎»).
func (m *Map) Label(s Scope, action string) string {
	ks := m.keys[id(s, action)]
	out := make([]string, len(ks))
	for i, k := range ks {
		out[i] = Display(k)
	}
	return strings.Join(out, " ")
}

// Actions de un ámbito, en el orden del registro.
func (m *Map) Actions(s Scope) []Action {
	var out []Action
	for _, a := range m.acts {
		if a.Scope == s {
			out = append(out, a)
		}
	}
	return out
}

// Modified dice si la acción tiene teclas distintas de las predeterminadas.
func (m *Map) Modified(s Scope, action string) bool {
	_, ok := m.user[string(s)][action]
	return ok
}

// Errores al asignar una tecla.
var (
	ErrReserved = errors.New("esa tecla es fija en esa pantalla")
	ErrModifier = errors.New("aquí la tecla necesita ctrl, alt o ser una F (F1…F12): las letras se escriben")
)

// ConflictError dice con qué acción choca una tecla.
type ConflictError struct {
	Key    string
	Action Action
}

func (e *ConflictError) Error() string {
	return fmt.Sprintf("%s ya es «%s» (%s)", Display(e.Key), e.Action.Title, ScopeTitles[e.Action.Scope])
}

// Check dice si la tecla se puede dar a la acción: no reservada, con
// modificador donde se escribe texto, y sin chocar con otra acción que
// valga en el mismo panel.
func (m *Map) Check(s Scope, action, key string) error {
	a, ok := m.find(s, action)
	if !ok {
		return fmt.Errorf("%s no es una acción", action)
	}
	key = Normalize(key)
	if key == "" {
		return errors.New("tecla vacía")
	}
	for _, sc := range a.scopes() {
		for panel, chain := range Chains {
			if !slices.Contains(chain, sc) {
				continue
			}
			if Reserved(panel, key) {
				return fmt.Errorf("%s: %w (%s)", Display(key), ErrReserved, ScopeTitles[panel])
			}
			if (panel == Console || sc == Global) && !hasModifier(key) {
				return ErrModifier
			}
			for _, o := range m.acts {
				if o.Scope == a.Scope && o.ID == a.ID {
					continue
				}
				if !slices.Contains(m.keys[id(o.Scope, o.ID)], key) {
					continue
				}
				for _, os := range o.scopes() {
					if slices.Contains(chain, os) {
						return &ConflictError{Key: key, Action: o}
					}
				}
			}
		}
	}
	return nil
}

// Set cambia todas las teclas de una acción (vacío: sin tecla).
func (m *Map) Set(s Scope, action string, ks []string) error {
	if _, ok := m.find(s, action); !ok {
		return fmt.Errorf("%s no es una acción", action)
	}
	prev := m.keys[id(s, action)]
	m.keys[id(s, action)] = nil
	var out []string
	for _, k := range ks {
		k = Normalize(k)
		if err := m.Check(s, action, k); err != nil {
			m.keys[id(s, action)] = prev
			return err
		}
		if !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	m.keys[id(s, action)] = out
	m.syncUser()
	return nil
}

// Add agrega una tecla a la acción.
func (m *Map) Add(s Scope, action, key string) error {
	return m.Set(s, action, append(m.Keys(s, action), key))
}

// Replace cambia las teclas de la acción por una sola.
func (m *Map) Replace(s Scope, action, key string) error { return m.Set(s, action, []string{key}) }

// Reset vuelve la acción a sus teclas predeterminadas. Si alguna choca con un
// cambio de la persona, falla sin tocar nada.
func (m *Map) Reset(s Scope, action string) error {
	a, ok := m.find(s, action)
	if !ok {
		return fmt.Errorf("%s no es una acción", action)
	}
	return m.Set(s, action, a.Keys)
}

// ResetAll vuelve todos los atajos a los predeterminados.
func (m *Map) ResetAll() {
	m.rebuild()
	m.syncUser()
}

// Normalize escribe la tecla como la da la terminal: «Ctrl+K» es «ctrl+k» y
// « » es «space». Una letra sola conserva la mayúscula («G» es shift+g).
func Normalize(k string) string {
	if k != "" && strings.TrimSpace(k) == "" {
		return "space"
	}
	k = strings.TrimSpace(k)
	if len([]rune(k)) <= 1 {
		return k
	}
	return strings.ToLower(k)
}

func hasModifier(k string) bool {
	if strings.HasPrefix(k, "ctrl+") || strings.HasPrefix(k, "alt+") {
		return true
	}
	if len(k) >= 2 && k[0] == 'f' && k[1] >= '1' && k[1] <= '9' {
		return true
	}
	return false
}

// Display escribe la tecla para mostrarla: ⏎ para enter, ← para left…
func Display(k string) string {
	parts := strings.Split(k, "+")
	last := parts[len(parts)-1]
	if g, ok := theme.KeyNames[last]; ok {
		last = g
	}
	parts[len(parts)-1] = last
	return strings.Join(parts, "+")
}

// Expand cambia en un texto de ayuda cada «@ámbito.acción» por la tecla en
// uso de esa acción (la primera), para que la ayuda siga a los atajos que
// cambió el usuario. Una acción sin tecla queda como «—».
func (m *Map) Expand(s string) string {
	if !strings.Contains(s, "@") {
		return s
	}
	var b strings.Builder
	for {
		i := strings.IndexByte(s, '@')
		if i < 0 {
			b.WriteString(s)
			return b.String()
		}
		b.WriteString(s[:i])
		rest := s[i+1:]
		end := strings.IndexFunc(rest, func(r rune) bool {
			return r != '.' && r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r)
		})
		if end < 0 {
			end = len(rest)
		}
		ref := rest[:end]
		scope, action, ok := strings.Cut(ref, ".")
		if !ok {
			b.WriteByte('@')
			s = rest
			continue
		}
		k := m.Key(Scope(scope), action)
		if k == "" {
			k = "—"
		}
		b.WriteString(k)
		s = rest[end:]
	}
}
