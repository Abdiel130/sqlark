// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

// Package ddlform es la interfaz para crear, editar y eliminar bases y
// tablas. La comparten la pantalla de conexiones y la vista de base: cada una
// la muestra en su ventana flotante y le pasa las teclas.
//
// Un Flow lleva todo el camino: cargar lo que hace falta, mostrar el
// formulario, pedir el plan al motor, confirmar según el modo de la conexión
// (internal/schema decide cómo) y aplicarlo. Lo que toca la base corre como
// tarea fuera del hilo de la interfaz; su resultado vuelve como Msg y la
// pantalla se lo devuelve al Flow con Handle.
package ddlform

import (
	"context"
	"errors"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Abdiel130/sqlark/internal/driver"
	"github.com/Abdiel130/sqlark/internal/schema"
	"github.com/Abdiel130/sqlark/internal/theme"
)

// Timeout es lo que se espera al motor en cada paso.
const Timeout = 30 * time.Second

// Kind es lo que se cambia.
type Kind int

// Qué se cambia.
const (
	KindDatabase Kind = iota
	KindTable
)

// Request es lo que se pide hacer.
type Request struct {
	Editor *schema.Editor
	Kind   Kind
	Action schema.Action
	// Database es la base de la tabla (en tablas).
	Database string
	// Name es la base o tabla que se edita o elimina ("" al crear).
	Name string
	// Tables son las tablas de la base, para sugerir a dónde apunta una
	// relación.
	Tables []string
}

// Result es lo que quedó.
type Result struct {
	Kind     Kind
	Action   schema.Action
	Database string
	// OldName es el nombre que tenía (al editar o eliminar); Name, el que
	// tiene ahora (al crear o editar).
	OldName, Name string
	// Applied: se aplicó algo (si no, se canceló).
	Applied bool
}

// Message es el aviso para mostrar al terminar.
func (r Result) Message() string {
	what := "La tabla "
	if r.Kind == KindDatabase {
		what = "La base "
	}
	switch r.Action {
	case schema.Create:
		return what + r.Name + " se creó"
	case schema.Drop:
		return what + r.OldName + " se eliminó"
	}
	if r.OldName != r.Name {
		return what + r.OldName + " ahora se llama " + r.Name
	}
	return what + r.Name + " se actualizó"
}

type stage int

const (
	stLoading stage = iota
	stForm
	stPlanning
	stConfirm
	stApplying
	stDone
)

// form es el formulario de una base o de una tabla.
type form interface {
	// key devuelve true si el formulario pide cerrarse (cancelar), submit
	// si pide aplicar y preview si pide ver el plan antes.
	key(k tea.KeyPressMsg) (closeForm, submit, preview bool)
	view(th theme.Theme, w, h int) []string
	hints(th theme.Theme) string
	title() string
	width() int
	setError(msg string)
	setInfo(msg string)
	// target es lo que se aplica: old y la definición nueva.
	planCmd(ctx context.Context, f *Flow) func() (*driver.Plan, error)
	newName() string
}

// Flow es una creación, edición o eliminación en curso.
type Flow struct {
	req    Request
	stage  stage
	since  time.Time
	form   form
	plan   *driver.Plan
	conf   *confirm
	err    string
	cancel context.CancelFunc
	result Result
}

// Msg es un resultado de una tarea del Flow; la pantalla se lo devuelve con
// Handle.
type Msg interface{ flow() *Flow }

type (
	loadedMsg struct {
		f   *Flow
		db  *schema.DatabaseForm
		tb  *schema.TableForm
		err error
	}
	plannedMsg struct {
		f       *Flow
		plan    *driver.Plan
		err     error
		preview bool
	}
	appliedMsg struct {
		f   *Flow
		err error
	}
)

func (m loadedMsg) flow() *Flow  { return m.f }
func (m plannedMsg) flow() *Flow { return m.f }
func (m appliedMsg) flow() *Flow { return m.f }

// Of dice a qué Flow va un mensaje.
func Of(msg Msg) *Flow { return msg.flow() }

// Start empieza el camino. Devuelve la tarea que carga lo necesario.
func Start(req Request) (*Flow, tea.Cmd) {
	f := &Flow{req: req, since: time.Now()}
	f.result = Result{Kind: req.Kind, Action: req.Action, Database: req.Database, OldName: req.Name}
	if req.Action == schema.Drop {
		f.stage = stPlanning
		return f, f.planDrop()
	}
	f.stage = stLoading
	ctx, cancel := context.WithTimeout(context.Background(), Timeout)
	f.cancel = cancel
	ed := req.Editor
	return f, func() tea.Msg {
		defer cancel()
		msg := loadedMsg{f: f}
		if req.Kind == KindDatabase {
			msg.db, msg.err = ed.LoadDatabase(ctx, req.Name)
		} else {
			msg.tb, msg.err = ed.LoadTable(ctx, req.Database, req.Name)
		}
		return msg
	}
}

func (f *Flow) planDrop() tea.Cmd {
	ctx, cancel := context.WithTimeout(context.Background(), Timeout)
	f.cancel = cancel
	ed, req := f.req.Editor, f.req
	return func() tea.Msg {
		defer cancel()
		msg := plannedMsg{f: f}
		if req.Kind == KindDatabase {
			msg.plan, msg.err = ed.PlanDropDatabase(ctx, req.Name)
		} else {
			msg.plan, msg.err = ed.PlanDropTable(ctx, req.Database, req.Name)
		}
		return msg
	}
}

// Done indica que el camino terminó (aplicado o cancelado).
func (f *Flow) Done() bool { return f.stage == stDone }

// Result es lo que quedó al terminar.
func (f *Flow) Result() Result { return f.result }

// Busy indica que se espera al motor.
func (f *Flow) Busy() bool {
	return f.stage == stLoading || f.stage == stPlanning || f.stage == stApplying
}

func (f *Flow) finish() {
	if f.cancel != nil {
		f.cancel()
		f.cancel = nil
	}
	f.stage = stDone
}

// Handle recibe el resultado de una tarea.
func (f *Flow) Handle(msg Msg) tea.Cmd {
	switch msg := msg.(type) {
	case loadedMsg:
		if f.stage != stLoading {
			return nil
		}
		if msg.err != nil {
			f.err = errText(msg.err)
			f.stage = stConfirm // sin formulario: solo se muestra el error
			f.conf = &confirm{onlyError: true}
			return nil
		}
		if msg.db != nil {
			f.form = newDatabaseForm(f.req, msg.db)
		} else {
			f.form = newTableForm(f.req, msg.tb)
		}
		f.stage = stForm
	case plannedMsg:
		if f.stage != stPlanning {
			return nil
		}
		return f.planned(msg)
	case appliedMsg:
		if f.stage != stApplying {
			return nil
		}
		if msg.err != nil {
			if f.form != nil {
				f.stage = stForm
				f.form.setError(errText(msg.err))
				return nil
			}
			f.stage = stConfirm
			f.conf.err = errText(msg.err)
			return nil
		}
		f.result.Applied = true
		if f.form != nil {
			f.result.Name = f.form.newName()
		}
		f.finish()
	}
	return nil
}

func (f *Flow) planned(msg plannedMsg) tea.Cmd {
	if msg.err != nil {
		if f.form != nil {
			f.stage = stForm
			f.form.setError(errText(msg.err))
			return nil
		}
		f.stage = stConfirm
		f.conf = &confirm{onlyError: true}
		f.err = errText(msg.err)
		return nil
	}
	f.plan = msg.plan
	if f.plan.Empty() {
		f.stage = stForm
		f.form.setInfo("No hay cambios que aplicar")
		return nil
	}
	how := f.req.Editor.Confirm(f.req.Action)
	if how == schema.ConfirmNone && !msg.preview {
		return f.apply()
	}
	f.conf = newConfirm(f, how, msg.preview)
	f.stage = stConfirm
	return nil
}

func (f *Flow) apply() tea.Cmd {
	f.stage = stApplying
	f.since = time.Now()
	ed, plan, kind := f.req.Editor, f.plan, f.req.Kind
	// Aplicar no se cancela: una sentencia de estructura a medias deja la
	// base peor que terminarla.
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*Timeout)
		defer cancel()
		var err error
		if kind == KindDatabase {
			err = ed.ApplyDatabase(ctx, plan)
		} else {
			err = ed.ApplyTable(ctx, plan)
		}
		return appliedMsg{f: f, err: err}
	}
}

func (f *Flow) submit(preview bool) tea.Cmd {
	f.stage = stPlanning
	ctx, cancel := context.WithTimeout(context.Background(), Timeout)
	f.cancel = cancel
	run := f.form.planCmd(ctx, f)
	return func() tea.Msg {
		defer cancel()
		p, err := run()
		return plannedMsg{f: f, plan: p, err: err, preview: preview}
	}
}

// Key recibe una tecla.
func (f *Flow) Key(k tea.KeyPressMsg) tea.Cmd {
	switch f.stage {
	case stLoading:
		if k.String() == "esc" {
			f.finish()
		}
	case stPlanning:
		if k.String() == "esc" {
			if f.cancel != nil {
				f.cancel()
			}
			if f.form != nil {
				f.stage = stForm
			} else {
				f.finish()
			}
		}
	case stForm:
		closeForm, submit, preview := f.form.key(k)
		switch {
		case closeForm:
			f.finish()
		case submit || preview:
			return f.submit(preview)
		}
	case stConfirm:
		back, apply := f.conf.key(k)
		switch {
		case apply && f.conf.how == schema.ConfirmName && !schema.NameMatches(f.conf.name.value(), f.req.Name):
			f.conf.err = "El nombre no coincide: escribe «" + f.req.Name + "» tal cual."
		case apply:
			return f.apply()
		case back && f.form != nil && !f.conf.onlyError:
			f.stage = stForm
		case back:
			f.finish()
		}
	}
	return nil
}

// Title es el título de la ventana.
func (f *Flow) Title() string {
	if f.form != nil && f.stage != stConfirm {
		return f.form.title()
	}
	return f.actionTitle()
}

func (f *Flow) actionTitle() string {
	noun := "tabla"
	if f.req.Kind == KindDatabase {
		noun = "base"
	}
	name := f.req.Name
	if f.form != nil {
		name = f.form.newName()
	}
	switch {
	case f.req.Action == schema.Create && name == "":
		return "Nueva " + noun
	case f.req.Action == schema.Create:
		return "Crear la " + noun + " " + name
	case f.req.Action == schema.Drop:
		return "Eliminar la " + noun + " " + name
	}
	return "Editar la " + noun + " " + f.req.Name
}

// Width es el ancho que pide la ventana, dentro de screen columnas.
func (f *Flow) Width(screen int) int {
	w := 76
	if f.form != nil && f.stage != stConfirm {
		w = f.form.width()
	}
	if f.stage == stConfirm && f.conf != nil && f.conf.showSQL {
		w = 96
	}
	return max(min(w, screen-4), 30)
}

// Body son los renglones de la ventana (w columnas de ancho y hasta h de
// alto).
func (f *Flow) Body(th theme.Theme, w, h int) []string {
	t := th
	switch f.stage {
	case stLoading:
		return []string{t.Muted.Render(theme.Spin(time.Since(f.since)) + " cargando" + theme.GlyphMore)}
	case stApplying:
		return []string{t.Muted.Render(theme.Spin(time.Since(f.since)) + " aplicando" + theme.GlyphMore)}
	case stPlanning:
		if f.form != nil {
			lines := f.form.view(th, w, h-2)
			return append(lines, "", t.Muted.Render(theme.Spin(time.Since(f.since))+" preparando el plan"+theme.GlyphMore))
		}
		return []string{t.Muted.Render(theme.Spin(time.Since(f.since)) + " preparando" + theme.GlyphMore)}
	case stForm:
		return f.form.view(th, w, h)
	case stConfirm:
		return f.conf.view(th, f, w, h)
	}
	return nil
}

// Hints son las teclas del pie de la ventana.
func (f *Flow) Hints(th theme.Theme) string {
	switch f.stage {
	case stForm:
		return f.form.hints(th)
	case stConfirm:
		return f.conf.hints(th, f)
	case stApplying:
		return th.Faint.Render("no se interrumpe mientras se aplica")
	}
	return th.Hints("esc", "cancelar")
}

// errText es el texto de un error para mostrar: sin la categoría técnica
// repetida al principio.
func errText(err error) string {
	var ae *driver.AdapterError
	if errors.As(err, &ae) {
		err = ae.Err
	}
	s := err.Error()
	s = strings.TrimPrefix(s, driver.ErrInvalidDef.Error()+": ")
	if errors.Is(err, context.Canceled) {
		return "se canceló"
	}
	return s
}
