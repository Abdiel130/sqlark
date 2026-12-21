// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

// Package palette es la paleta de comandos de sqlark (F1): busca y corre
// las acciones del panel donde se está, cambia los ajustes y cambia los
// atajos de teclado. Es una ventana sobre la pantalla actual; quien la abre
// hace lo que pide (correr una acción, guardar ajustes o atajos) con Take*.
package palette

import (
	"errors"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/Abdiel130/sqlark/internal/config"
	"github.com/Abdiel130/sqlark/internal/theme"
	"github.com/Abdiel130/sqlark/internal/tui/fx"
	"github.com/Abdiel130/sqlark/internal/tui/keys"
)

// Section es la pestaña de la paleta.
type Section int

const (
	Commands Section = iota // acciones del panel actual
	Settings                // ajustes de config.toml
	Keys                    // atajos de keymap.toml
	sectionCount
)

var sectionNames = [sectionCount]string{"Comandos", "Ajustes", "Atajos"}

type kind int

const (
	kindAction kind = iota
	kindSetting
	kindKey
)

// item es una fila de la lista.
type item struct {
	kind   kind
	act    keys.Action
	def    config.SettingDef
	group  string
	search string // en minúsculas: título, grupo y teclas
}

// capture es la espera de una tecla para un atajo.
type capture int

const (
	captureNone    capture = iota
	captureReplace         // la tecla nueva sustituye a las que tenía
	captureAdd             // la tecla nueva se agrega a las que tenía
)

// Palette es la ventana de la paleta.
type Palette struct {
	th    theme.Theme
	km    *keys.Map
	st    *config.Settings
	scope keys.Scope // "" si la pantalla no ofrece comandos ahora
	w, h  int

	sec   Section
	query line
	items []item
	shown []int
	cur   int
	top   int

	// Edición de un ajuste con valor escrito.
	editing *config.SettingDef
	field   line
	// Espera de una tecla para un atajo.
	capture capture
	target  keys.Action

	status    string
	statusErr bool

	run           *keys.Action
	settingsDirty bool
	keysDirty     bool
	done          bool
}

// New abre la paleta. scope es el panel donde se está (sus acciones y las
// de los ámbitos de encima son los comandos); vacío: hay una ventana
// abierta y la paleta abre en los ajustes.
func New(th theme.Theme, km *keys.Map, st *config.Settings, scope keys.Scope) *Palette {
	p := &Palette{th: th, km: km, st: st, scope: scope}
	if scope == "" {
		p.sec = Settings
	}
	p.load()
	return p
}

// SetTheme cambia el tema (al cambiar el ajuste de apariencia).
func (p *Palette) SetTheme(th theme.Theme) { p.th = th }

// Resize ajusta la paleta al tamaño de la terminal.
func (p *Palette) Resize(w, h int) { p.w, p.h = w, h }

// Done: la paleta se cerró.
func (p *Palette) Done() bool { return p.done }

// Capturing: espera una tecla para un atajo (ctrl+c llega aquí, no sale).
func (p *Palette) Capturing() bool { return p.capture != captureNone }

// TakeRun es la acción que se eligió para correr (una vez).
func (p *Palette) TakeRun() (keys.Action, bool) {
	if p.run == nil {
		return keys.Action{}, false
	}
	a := *p.run
	p.run = nil
	return a, true
}

// TakeSettings: cambió algún ajuste y hay que guardarlo y aplicarlo.
func (p *Palette) TakeSettings() bool {
	d := p.settingsDirty
	p.settingsDirty = false
	return d
}

// TakeKeys: cambió algún atajo y hay que guardar keymap.toml.
func (p *Palette) TakeKeys() bool {
	d := p.keysDirty
	p.keysDirty = false
	return d
}

// Report muestra el resultado de guardar (o un error) en la paleta.
func (p *Palette) Report(msg string, isErr bool) { p.status, p.statusErr = msg, isErr }

// load arma la lista de la pestaña actual.
func (p *Palette) load() {
	p.items = p.items[:0]
	switch p.sec {
	case Commands:
		if p.scope == "" {
			break
		}
		for _, a := range p.km.Available(p.scope) {
			if a.NoPalette {
				continue
			}
			p.items = append(p.items, item{kind: kindAction, act: a, group: keys.ScopeTitles[a.Scope],
				search: strings.ToLower(a.Title + " " + keys.ScopeTitles[a.Scope] + " " + p.km.Label(a.Scope, a.ID))})
		}
	case Settings:
		for _, d := range config.SettingDefs {
			p.items = append(p.items, item{kind: kindSetting, def: d, group: d.Group,
				search: strings.ToLower(d.Title + " " + d.Group + " " + d.Key + " " + d.Help)})
		}
	case Keys:
		for _, s := range keys.ScopeOrder {
			for _, a := range p.km.Actions(s) {
				p.items = append(p.items, item{kind: kindKey, act: a, group: keys.ScopeTitles[s],
					search: strings.ToLower(a.Title + " " + keys.ScopeTitles[s] + " " + p.km.Label(s, a.ID))})
			}
		}
	}
	p.filter()
}

func (p *Palette) filter() {
	q := strings.Fields(strings.ToLower(p.query.value()))
	p.shown = p.shown[:0]
	for i, it := range p.items {
		ok := true
		for _, w := range q {
			if !strings.Contains(it.search, w) {
				ok = false
				break
			}
		}
		if ok {
			p.shown = append(p.shown, i)
		}
	}
	p.cur = min(p.cur, max(len(p.shown)-1, 0))
}

func (p *Palette) current() *item {
	if p.cur < 0 || p.cur >= len(p.shown) {
		return nil
	}
	return &p.items[p.shown[p.cur]]
}

func (p *Palette) setSection(s Section) {
	p.sec = (s + sectionCount) % sectionCount
	p.cur, p.top = 0, 0
	p.status = ""
	p.load()
}

// Update atiende una tecla.
func (p *Palette) Update(k tea.KeyPressMsg) {
	switch {
	case p.capture != captureNone:
		p.captureKey(k)
		return
	case p.editing != nil:
		p.editKey(k)
		return
	}
	s := k.String()
	if p.km.Is(keys.Global, keys.Palette, s) {
		p.done = true
		return
	}
	switch s {
	case "esc":
		if p.query.value() != "" {
			p.query.set("")
			p.cur, p.top = 0, 0
			p.filter()
			return
		}
		p.done = true
	case "tab":
		p.next(1)
	case "shift+tab":
		p.next(-1)
	case "up", "ctrl+p":
		p.cur = max(p.cur-1, 0)
	case "down", "ctrl+n":
		p.cur = min(p.cur+1, max(len(p.shown)-1, 0))
	case "pgup":
		p.cur = max(p.cur-10, 0)
	case "pgdown":
		p.cur = min(p.cur+10, max(len(p.shown)-1, 0))
	case "enter":
		p.activate()
	case "alt+a":
		p.startCapture(captureAdd)
	case "alt+r":
		p.reset()
	case "alt+d":
		p.unbind()
	default:
		if p.query.key(k) {
			p.cur, p.top = 0, 0
			p.filter()
		}
	}
}

func (p *Palette) next(d int) {
	s := (p.sec + Section(d) + sectionCount) % sectionCount
	if p.scope == "" && s == Commands {
		// Con una ventana abierta no hay comandos: se salta.
		s = (s + Section(d) + sectionCount) % sectionCount
	}
	p.setSection(s)
}

// activate es Enter sobre la fila elegida.
func (p *Palette) activate() {
	it := p.current()
	if it == nil {
		return
	}
	p.status = ""
	switch it.kind {
	case kindAction:
		a := it.act
		p.run = &a
		p.done = true
	case kindSetting:
		d := it.def
		if env, ok := d.Overridden(); ok {
			p.Report(env+" está puesta y manda sobre este ajuste", true)
			return
		}
		switch d.Kind {
		case config.KindBool, config.KindChoice:
			d.Toggle(p.st)
			p.settingsDirty = true
			p.Report(d.Title+": "+d.Value(p.st), false)
		default:
			p.editing = &d
			p.field.set(d.Raw(p.st))
		}
	case kindKey:
		p.startCapture(captureReplace)
	}
}

func (p *Palette) editKey(k tea.KeyPressMsg) {
	d := p.editing
	switch k.String() {
	case "esc":
		p.editing = nil
		p.status = ""
	case "enter":
		if err := d.Set(p.st, p.field.value()); err != nil {
			p.Report(err.Error(), true)
			return
		}
		p.editing = nil
		p.settingsDirty = true
		p.Report(d.Title+": "+d.Value(p.st), false)
	default:
		p.field.key(k)
	}
}

func (p *Palette) startCapture(c capture) {
	it := p.current()
	if p.sec != Keys || it == nil {
		return
	}
	p.capture, p.target = c, it.act
	p.status = ""
}

// captureKey toma la tecla que se presionó como el atajo nuevo.
func (p *Palette) captureKey(k tea.KeyPressMsg) {
	a := p.target
	c := p.capture
	p.capture = captureNone
	key := keys.Normalize(k.String())
	if key == "esc" {
		p.status = ""
		return
	}
	var err error
	if c == captureAdd {
		err = p.km.Add(a.Scope, a.ID, key)
	} else {
		err = p.km.Replace(a.Scope, a.ID, key)
	}
	if err != nil {
		p.Report(keyError(err), true)
		return
	}
	p.keysDirty = true
	p.Report(a.Title+": "+p.km.Label(a.Scope, a.ID), false)
	p.reloadKeep()
}

// keyError explica por qué no se pudo usar una tecla.
func keyError(err error) string {
	var ce *keys.ConflictError
	switch {
	case errors.As(err, &ce):
		return "No se cambió: " + ce.Error()
	case errors.Is(err, keys.ErrReserved):
		return "No se cambió: esa tecla es fija (moverse, escribir o cerrar)"
	case errors.Is(err, keys.ErrModifier):
		return "No se cambió: aquí el atajo lleva ctrl, alt o una tecla F"
	}
	return "No se cambió: " + err.Error()
}

func (p *Palette) reset() {
	it := p.current()
	if it == nil {
		return
	}
	switch p.sec {
	case Settings:
		d := it.def
		if err := d.Set(p.st, d.Raw(config.DefaultSettings())); err != nil {
			p.Report(err.Error(), true)
			return
		}
		p.settingsDirty = true
		p.Report(d.Title+": de vuelta a "+d.Value(p.st), false)
	case Keys:
		a := it.act
		if err := p.km.Reset(a.Scope, a.ID); err != nil {
			p.Report(keyError(err), true)
			return
		}
		p.keysDirty = true
		p.Report(a.Title+": de vuelta a "+p.km.Label(a.Scope, a.ID), false)
		p.reloadKeep()
	}
}

func (p *Palette) unbind() {
	it := p.current()
	if p.sec != Keys || it == nil {
		return
	}
	a := it.act
	if a.Scope == keys.Global && a.ID == keys.Palette {
		p.Report("La paleta necesita una tecla: cámbiala en lugar de quitarla", true)
		return
	}
	if err := p.km.Set(a.Scope, a.ID, nil); err != nil {
		p.Report(keyError(err), true)
		return
	}
	p.keysDirty = true
	p.Report(a.Title+": sin tecla", false)
	p.reloadKeep()
}

// reloadKeep vuelve a armar la lista (cambiaron las teclas) sin perder la
// fila elegida.
func (p *Palette) reloadKeep() {
	cur, top := p.cur, p.top
	p.load()
	p.cur, p.top = min(cur, max(len(p.shown)-1, 0)), top
}

// --- Dibujo ------------------------------------------------------------------

const listRows = 14

// Render dibuja la paleta sobre la pantalla (atenuada).
func (p *Palette) Render(bg []string) []string {
	if p.w <= 0 || p.h <= 0 {
		return bg
	}
	cw := min(p.w-4, 96)
	lines := p.card(cw)
	if len(lines) > p.h-2 {
		lines = append(lines[:max(p.h-3, 1)], lines[len(lines)-1])
	}
	x := (p.w - cw) / 2
	y := max((p.h-len(lines))/2-1, 1)
	return fx.Overlay(fx.Dim(bg, p.th.P.Line), strings.Join(lines, "\n"), x, y)
}

func (p *Palette) card(cw int) []string {
	t, pal := p.th, p.th.P
	inner := cw - 4
	tabs := ""
	for s := range sectionCount {
		if s == Commands && p.scope == "" {
			continue
		}
		name := sectionNames[s]
		if s == p.sec {
			tabs += t.Accent.Render(name)
		} else {
			tabs += t.Faint.Render(name)
		}
		if s < sectionCount-1 {
			tabs += t.Faint.Render("  " + theme.GlyphDot + "  ")
		}
	}
	title := t.Title.Render("Paleta")
	head := title + strings.Repeat(" ", max(inner-lipWidth(title)-lipWidth(tabs), 1)) + tabs
	field := p.query.view(t, inner-2, p.editing == nil && p.capture == captureNone, p.placeholder(), pal.Raised)
	out := []string{fx.HeaderHorizon.Line(cw, pal), "", "  " + head, "",
		"  " + fx.Fill(t.Accent.Render(theme.GlyphArrow+" ")+field, pal.Raised, inner), ""}
	out = append(out, p.list(inner)...)
	out = append(out, "")
	out = append(out, p.detail(inner)...)
	out = append(out, "", "  "+p.hints())
	out = append(out, "")
	for i, l := range out {
		if i == 0 {
			continue
		}
		out[i] = fx.Fill(fx.PadRight(l, cw), pal.Surface, cw)
	}
	return out
}

func (p *Palette) placeholder() string {
	switch p.sec {
	case Settings:
		return "buscar un ajuste"
	case Keys:
		return "buscar un atajo (acción o tecla)"
	}
	return "buscar un comando"
}

// list son las filas visibles, con el nombre del grupo cuando cambia.
func (p *Palette) list(w int) []string {
	t := p.th
	if len(p.shown) == 0 {
		msg := "Nada coincide con la búsqueda."
		if p.sec == Commands && p.scope == "" {
			msg = "Cierra la ventana abierta para usar los comandos."
		}
		return []string{"  " + t.Faint.Render(msg)}
	}
	if p.cur < p.top {
		p.top = p.cur
	}
	if p.cur >= p.top+listRows {
		p.top = p.cur - listRows + 1
	}
	var out []string
	group := ""
	if p.top > 0 {
		group = p.items[p.shown[p.top-1]].group
	}
	for i := p.top; i < min(p.top+listRows, len(p.shown)); i++ {
		it := p.items[p.shown[i]]
		if it.group != group {
			group = it.group
			out = append(out, "  "+t.Section.Render(strings.ToUpper(group)))
		}
		out = append(out, "  "+p.row(it, i == p.cur, w))
	}
	if n := len(p.shown); n > listRows {
		out = append(out, "  "+t.Faint.Render(itoa(p.cur+1)+" de "+itoa(n)))
	}
	return out
}

// row es una fila: el nombre a la izquierda y su tecla o valor a la derecha.
func (p *Palette) row(it item, sel bool, w int) string {
	t := p.th
	var name, right string
	mark := " "
	switch it.kind {
	case kindAction:
		name, right = it.act.Title, p.km.Label(it.act.Scope, it.act.ID)
	case kindSetting:
		name, right = it.def.Title, it.def.Value(p.st)
		if env, ok := it.def.Overridden(); ok {
			right += " (" + env + ")"
		}
		if it.def.Value(p.st) != it.def.Value(config.DefaultSettings()) {
			mark = theme.GlyphEdited
		}
	case kindKey:
		name, right = it.act.Title, p.km.Label(it.act.Scope, it.act.ID)
		if right == "" {
			right = "sin tecla"
		}
		if p.km.Modified(it.act.Scope, it.act.ID) {
			mark = theme.GlyphEdited
		}
		if sel && p.capture != captureNone {
			right = "presiona la tecla…"
		}
	}
	if sel && p.editing != nil {
		fw := min(max(w/3, 12), 24)
		right = p.field.view(t, fw, true, "", t.P.Raised)
		room := max(w-4-fw, 8)
		name = cut(name, room)
		pad := strings.Repeat(" ", max(w-4-runeLen(name)-fw, 1))
		return t.Accent.Render(mark) + " " + t.Selected.Render(" "+name+pad) + right
	}
	room := max(w-6-runeLen(right), 8)
	name = cut(name, room)
	pad := strings.Repeat(" ", max(w-4-runeLen(name)-runeLen(right), 1))
	if sel {
		return t.Accent.Render(mark) + " " + t.Selected.Render(" "+name+pad+right+" ")
	}
	return t.Accent.Render(mark) + "  " + t.Text.Render(name) + pad + t.Key.Render(right)
}

// detail es la explicación de la fila elegida, o el resultado del último
// cambio.
func (p *Palette) detail(w int) []string {
	t := p.th
	var out []string
	if p.status != "" {
		st := t.Success
		g := theme.GlyphCheck
		if p.statusErr {
			st, g = t.Danger, theme.GlyphError
		}
		out = append(out, "  "+st.Render(cut(g+" "+p.status, w)))
	}
	it := p.current()
	if it == nil {
		return out
	}
	switch it.kind {
	case kindSetting:
		d := it.def
		for _, l := range wrap(d.Help, w) {
			out = append(out, "  "+t.Muted.Render(l))
		}
		var notes []string
		if d.Kind == config.KindChoice {
			notes = append(notes, "opciones: "+strings.Join(d.Choices, ", "))
		}
		if d.Restart != "" {
			notes = append(notes, d.Restart)
		}
		if env, ok := d.Overridden(); ok {
			notes = append(notes, env+" está puesta y manda")
		}
		if len(notes) > 0 {
			out = append(out, "  "+t.Faint.Render(cut(strings.Join(notes, "  "+theme.GlyphDot+"  "), w)))
		}
	case kindKey:
		if p.capture != captureNone {
			verb := "Presiona la tecla nueva para"
			if p.capture == captureAdd {
				verb = "Presiona otra tecla para"
			}
			out = append(out, "  "+t.Warn.Render(cut(verb+" «"+it.act.Title+"» (esc cancela)", w)))
		} else {
			out = append(out, "  "+t.Faint.Render(cut(keys.ScopeTitles[it.act.Scope]+"  "+theme.GlyphDot+"  predeterminada: "+defaultLabel(it.act)+
				"  "+theme.GlyphDot+"  keymap.toml: ["+string(it.act.Scope)+"] "+it.act.ID, w)))
		}
	}
	return out
}

func defaultLabel(a keys.Action) string {
	if len(a.Keys) == 0 {
		return "sin tecla"
	}
	out := make([]string, len(a.Keys))
	for i, k := range a.Keys {
		out[i] = keys.Display(k)
	}
	return strings.Join(out, " ")
}

func (p *Palette) hints() string {
	t := p.th
	switch {
	case p.capture != captureNone:
		return t.Hints("tecla", "usarla", "esc", "cancelar")
	case p.editing != nil:
		return t.Hints(theme.GlyphEnter, "guardar", "esc", "cancelar")
	}
	switch p.sec {
	case Settings:
		return t.Hints(theme.GlyphEnter, "cambiar", "alt+r", "predeterminado", "tab", "atajos", "esc", "cerrar")
	case Keys:
		return t.Hints(theme.GlyphEnter, "cambiar", "alt+a", "agregar", "alt+d", "quitar", "alt+r", "predeterminada", "esc", "cerrar")
	}
	return t.Hints(theme.GlyphEnter, "hacer", "tab", "ajustes", "esc", "cerrar")
}
