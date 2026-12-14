// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

// Package transferform es la ventana de importar y exportar de la interfaz:
// pide el archivo y las opciones, confirma según el modo de la conexión,
// corre el motor transfer en segundo plano con su avance y muestra el
// resultado. La pantalla que la abre solo la muestra, le pasa las teclas y
// los mensajes (Msg) y, al terminar, lee Result.
//
// El archivo se escribe como ruta de la máquina donde corre sqlark. Un
// explorador de archivos (y subirlos desde otra máquina) queda pendiente en
// el roadmap.
package transferform

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Abdiel130/sqlark/internal/config"
	"github.com/Abdiel130/sqlark/internal/driver"
	"github.com/Abdiel130/sqlark/internal/schema"
	"github.com/Abdiel130/sqlark/internal/theme"
	"github.com/Abdiel130/sqlark/internal/transfer"
	"github.com/Abdiel130/sqlark/internal/tui/ddlform"
)

// Kind es lo que se hace.
type Kind int

const (
	// Import corre un guion .sql en la raíz del servidor o en una base.
	Import Kind = iota
	// Export respalda una base o una tabla en .sql, o exporta una tabla, una
	// selección o un resultado a CSV, JSON o XLSX.
	Export
)

// Request es lo que se pide.
type Request struct {
	Kind Kind
	Conn driver.Conn
	Info driver.Info
	Mode schema.Mode
	// Connection es el nombre de la conexión: se escribe para confirmar una
	// importación en la raíz en producción.
	Connection string
	// Database es la base (vacía: la raíz del servidor al importar).
	Database string
	// Table es la tabla o vista a exportar (vacía: toda la base).
	Table string
	// Query exporta el resultado de esta consulta de lectura (CSV, JSON o
	// XLSX): se vuelve a correr completa, sin el límite de filas de la
	// pantalla. Con Table, es lo que se ve de esa tabla (Selection).
	Query string
	// Columns: solo estas columnas del resultado de Query, por posición.
	Columns []int
	// Selection describe lo que se eligió en la rejilla («3 columnas · con
	// filtro»); vacío si se exporta todo.
	Selection string
	// Databases: el servidor crea bases (ofrece incluir CREATE DATABASE y
	// el respaldo se nombra como la base). Sin esto (SQLite) se nombra como
	// la conexión.
	Databases bool
	// Now fija la hora del nombre sugerido (para pruebas).
	Now time.Time
}

// Result es lo que quedó al cerrar la ventana.
type Result struct {
	Kind Kind
	// Changed: se importó algo (hay que volver a leer bases y tablas).
	Changed bool
	// Message es el aviso para mostrar al cerrar (vacío: se canceló).
	Message string
	// Failed: terminó con error.
	Failed bool
}

type stage int

const (
	stForm    stage = iota
	stLoading       // leyendo el CSV y la tabla
	stMap           // CSV: opciones y columnas
	stConfirm
	stRunning
	stResult
	stClosed
)

// Contenido de un respaldo SQL.
const (
	contentAll = iota
	contentStructure
	contentData
)

var contentNames = [...]string{"estructura y datos", "solo la estructura", "solo los datos"}

// Flow es una importación o exportación en curso.
type Flow struct {
	req   Request
	stage stage

	path  ddlform.Field
	focus int
	// Importar: seguir aunque una sentencia falle.
	keepGoing bool
	// Exportar: contenido y si se agrega CREATE DATABASE.
	content  int
	createDB bool
	// overwrite: ya se avisó que el archivo existe; ⏎ otra vez lo reemplaza.
	overwrite string

	file    transfer.FileInfo
	name    ddlform.Field
	err     string
	since   time.Time
	cancel  context.CancelFunc
	prog    progress
	summary []string
	failed  bool
	result  Result
	// csv: importar un CSV a Request.Table (nil en lo demás).
	csv *csvState
}

// progress es el avance que escribe la tarea y lee la pantalla.
type progress struct {
	mu   sync.Mutex
	imp  transfer.Progress
	dump transfer.DumpProgress
	csv  transfer.CSVProgress
}

// Msg es el final de la tarea; la pantalla se lo devuelve con Handle.
type Msg struct {
	f       *Flow
	imp     transfer.ImportResult
	dump    transfer.DumpResult
	rows    int64
	peek    transfer.CSVPreview
	table   *driver.TableSchema
	csvRes  transfer.CSVResult
	path    string
	err     error
	elapsed time.Duration
}

// Of dice a qué Flow va un mensaje.
func Of(msg Msg) *Flow { return msg.f }

// Start abre la ventana. En solo lectura una importación muestra por qué no
// se puede.
func Start(req Request) *Flow {
	f := &Flow{req: req, since: time.Now(), result: Result{Kind: req.Kind}}
	if req.Now.IsZero() {
		f.req.Now = time.Now()
	}
	if req.Kind == Import {
		f.path = ddlform.NewField("")
		if transfer.ImportConfirm(req.Mode) == schema.ConfirmBlocked {
			f.err = transfer.ErrReadOnly.Error() + "."
			f.stage = stResult
			f.failed = true
		}
		return f
	}
	f.path = ddlform.NewField(f.suggest())
	return f
}

// suggest es el archivo propuesto al exportar: en la carpeta personal, con
// el nombre de la base o tabla y la fecha.
func (f *Flow) suggest() string {
	name, ext := f.req.Connection, ".sql"
	switch {
	case f.req.Query != "" && f.req.Table != "":
		name, ext = f.req.Table, ".csv"
	case f.req.Query != "":
		name, ext = "consulta", ".csv"
	case f.req.Table != "":
		name = f.req.Table
	case f.req.Databases && f.req.Database != "":
		name = f.req.Database
	}
	// Una conexión SQLite se llama como su archivo: queda el nombre sin
	// carpeta ni extensión.
	name = filepath.Base(name)
	name = strings.TrimSuffix(name, filepath.Ext(name))
	name = strings.Map(func(r rune) rune {
		if r == ' ' || r == ':' || r == '/' || r == '\\' {
			return '_'
		}
		return r
	}, name)
	if name == "" || name == "." {
		name = "respaldo"
	}
	return config.AbbrevHome(filepath.Join(config.ExpandHome("~"), name+"-"+f.req.Now.Format("20060102-1504")+ext))
}

// Done indica que la ventana se cerró.
func (f *Flow) Done() bool { return f.stage == stClosed }

// Busy indica que corre la tarea (la pantalla redibuja el avance).
func (f *Flow) Busy() bool { return f.stage == stRunning }

// Result es lo que quedó al cerrar.
func (f *Flow) Result() Result { return f.result }

func (f *Flow) close() {
	if f.cancel != nil {
		f.cancel()
		f.cancel = nil
	}
	f.stage = stClosed
}

// format es el formato que sale de la extensión del archivo al exportar.
func (f *Flow) format() transfer.Format {
	if ft := transfer.FormatOf(f.path.Value()); ft != "" {
		return ft
	}
	return transfer.FormatSQL
}

// fields es cuántos campos tiene el formulario.
func (f *Flow) fields() int {
	switch {
	case f.req.Kind == Import && f.req.Table != "":
		return 1
	case f.req.Kind == Import:
		return 2
	case f.req.Query != "" || f.format() != transfer.FormatSQL:
		return 1
	case f.req.Databases && f.req.Table == "":
		return 3
	}
	return 2
}

// Key procesa una tecla.
func (f *Flow) Key(k tea.KeyPressMsg) tea.Cmd {
	switch f.stage {
	case stForm:
		return f.formKey(k)
	case stMap:
		return f.mapKey(k)
	case stLoading:
		if k.String() == "esc" {
			f.stage = stForm
		}
	case stConfirm:
		return f.confirmKey(k)
	case stRunning:
		if k.String() == "esc" && f.cancel != nil {
			f.cancel()
		}
	case stResult:
		switch k.String() {
		case "esc", "enter", "q":
			f.close()
		}
	}
	return nil
}

func (f *Flow) formKey(k tea.KeyPressMsg) tea.Cmd {
	switch k.String() {
	case "esc":
		f.close()
		return nil
	case "tab", "down":
		f.focus = (f.focus + 1) % f.fields()
		return nil
	case "shift+tab", "up":
		f.focus = (f.focus + f.fields() - 1) % f.fields()
		return nil
	case "enter", "ctrl+s":
		return f.submit()
	}
	if f.focus == 0 {
		if f.path.Key(k) {
			f.err, f.overwrite = "", ""
			f.focus = min(f.focus, f.fields()-1)
		}
		return nil
	}
	switch k.String() {
	case "space", "left", "right", "x":
		switch {
		case f.req.Kind == Import:
			f.keepGoing = !f.keepGoing
		case f.focus == 1:
			step := 1
			if k.String() == "left" {
				step = len(contentNames) - 1
			}
			f.content = (f.content + step) % len(contentNames)
		default:
			f.createDB = !f.createDB
		}
	}
	return nil
}

// path es la ruta escrita, con ~ expandido.
func (f *Flow) fullPath() string { return config.ExpandHome(strings.TrimSpace(f.path.Value())) }

func (f *Flow) submit() tea.Cmd {
	f.err = ""
	if f.req.Kind == Import {
		fi, err := transfer.Stat(f.fullPath())
		if err != nil {
			f.err = err.Error()
			return nil
		}
		f.file = fi
		isCSV := transfer.FormatOf(fi.Path) == transfer.FormatCSV
		switch {
		case isCSV && f.req.Table != "":
			return f.peekCSV()
		case isCSV:
			f.err = "Un CSV se importa a una tabla: ábrelo desde la tabla (i en la lista de tablas)."
			return nil
		}
		f.csv = nil
		f.name = ddlform.NewField("")
		f.stage = stConfirm
		return nil
	}
	path := f.fullPath()
	if f.req.Query != "" && f.format() == transfer.FormatSQL {
		f.err = "Un resultado se exporta a CSV, JSON o XLSX: termina el archivo en .csv, .json o .xlsx."
		return nil
	}
	if f.format() != transfer.FormatSQL && f.req.Table == "" && f.req.Query == "" {
		f.err = "CSV, JSON y XLSX exportan una tabla: para la base completa usa .sql o .sql.gz."
		return nil
	}
	exists, err := transfer.CheckOutput(path)
	if err != nil {
		f.err = err.Error()
		return nil
	}
	if exists && f.overwrite != path {
		f.overwrite = path
		f.err = "El archivo ya existe: ⏎ otra vez para reemplazarlo."
		return nil
	}
	return f.run()
}

func (f *Flow) confirmKey(k tea.KeyPressMsg) tea.Cmd {
	how := transfer.ImportConfirm(f.req.Mode)
	if k.String() == "esc" {
		f.stage = stForm
		if f.csv != nil {
			f.stage = stMap
		}
		f.err = ""
		return nil
	}
	if how == schema.ConfirmName {
		if k.String() == "enter" {
			if err := transfer.Authorize(f.req.Mode, f.target(), f.name.Value()); err != nil {
				f.err = "El nombre no coincide: escribe «" + f.target() + "» tal cual."
				return nil
			}
			return f.run()
		}
		if f.name.Key(k) {
			f.err = ""
		}
		return nil
	}
	switch k.String() {
	case "s", "S", "y", "Y", "enter":
		return f.run()
	case "n", "N", "q":
		f.stage = stForm
		if f.csv != nil {
			f.stage = stMap
		}
	}
	return nil
}

// target es el nombre que se escribe para confirmar en producción.
func (f *Flow) target() string { return transfer.ImportTarget(f.req.Database, f.req.Connection) }

// where es dónde se importa, para mostrarlo.
func (f *Flow) where() string {
	if f.req.Database == "" {
		return "la raíz del servidor " + f.req.Connection
	}
	return "la base " + f.req.Database
}

// run lanza la tarea. Corre sin límite de tiempo: un respaldo grande tarda
// lo que tarde; esc la cancela.
func (f *Flow) run() tea.Cmd {
	f.stage = stRunning
	f.err = ""
	f.since = time.Now()
	ctx, cancel := context.WithCancel(context.Background())
	f.cancel = cancel
	if f.csv != nil {
		return f.runCSV(ctx, cancel)
	}
	req, p := f.req, &f.prog
	path := f.fullPath()
	if f.req.Kind == Import {
		o := transfer.ImportOptions{
			Database:        req.Database,
			ContinueOnError: f.keepGoing,
			Progress: func(v transfer.Progress) {
				p.mu.Lock()
				p.imp = v
				p.mu.Unlock()
			},
		}
		return func() tea.Msg {
			defer cancel()
			start := time.Now()
			res, err := transfer.ImportFile(ctx, req.Conn, req.Info, path, o)
			return Msg{f: f, imp: res, err: err, path: path, elapsed: time.Since(start)}
		}
	}
	format := f.format()
	o := transfer.DumpOptions{
		NoData:         f.content == contentStructure,
		NoStructure:    f.content == contentData,
		CreateDatabase: f.createDB && f.fields() == 3,
		Progress: func(v transfer.DumpProgress) {
			p.mu.Lock()
			p.dump = v
			p.mu.Unlock()
		},
	}
	if req.Table != "" {
		o.Tables = []string{req.Table}
	}
	return func() tea.Msg {
		defer cancel()
		start := time.Now()
		msg := Msg{f: f, path: path}
		switch {
		case req.Query != "":
			msg.err = transfer.ExportFile(path, func(w io.Writer) error {
				var err error
				msg.rows, err = transfer.ExportQuery(ctx, req.Conn, req.Info, req.Database, req.Query, req.Columns, format, w)
				return err
			})
		case format == transfer.FormatSQL:
			msg.dump, msg.err = transfer.DumpFile(ctx, req.Conn, req.Info, req.Database, path, o)
		default:
			msg.err = transfer.ExportFile(path, func(w io.Writer) error {
				var err error
				msg.rows, err = transfer.ExportTable(ctx, req.Conn, req.Info, req.Database, req.Table, format, w)
				return err
			})
		}
		msg.elapsed = time.Since(start)
		return msg
	}
}

// Handle recibe el final de la tarea y arma el resumen.
func (f *Flow) Handle(msg Msg) tea.Cmd {
	if msg.f == f && f.stage == stLoading && msg.path == f.file.Path {
		f.onPeek(msg)
		return nil
	}
	if msg.f != f || f.stage != stRunning {
		return nil
	}
	f.cancel = nil
	f.stage = stResult
	if f.csv != nil {
		f.csvDone(msg)
		return nil
	}
	took := msg.elapsed.Round(10 * time.Millisecond).String()
	canceled := errors.Is(msg.err, context.Canceled)
	f.failed = msg.err != nil
	if f.req.Kind == Import {
		r := msg.imp
		f.failed = f.failed || r.Errors > 0
		f.result.Changed = r.Statements > 0
		line := fmt.Sprintf("%s sentencias en %s · %s leídos · %d errores",
			count(int64(r.Statements)), took, transfer.HumanSize(r.Bytes), r.Errors)
		switch {
		case canceled:
			f.summary = []string{"Se canceló. Lo que ya corrió se queda: " + line}
			f.result.Message = "Importación cancelada"
		case r.Errors > 0 && f.keepGoing:
			f.summary = []string{"Terminó con errores: " + line}
			f.result.Message = fmt.Sprintf("Importación con %d errores", r.Errors)
		case msg.err != nil:
			f.summary = []string{"Se detuvo en un error: " + line}
			f.result.Message = "La importación se detuvo en un error"
		default:
			f.summary = []string{"Listo: " + line}
			f.result.Message = "Importado en " + f.where() + ": " + count(int64(r.Statements)) + " sentencias"
		}
		for _, e := range r.Failures {
			f.summary = append(f.summary, "", e.Error())
		}
		if msg.err != nil && !f.keepGoing && !canceled {
			f.summary = append(f.summary, "", ddlform.ErrText(msg.err))
		}
		if r.Errors > len(r.Failures) && f.keepGoing {
			f.summary = append(f.summary, "", fmt.Sprintf("(se muestran %d de %d errores)", len(r.Failures), r.Errors))
		}
		f.result.Failed = f.failed
		return nil
	}
	short := config.AbbrevHome(msg.path)
	switch {
	case canceled:
		f.summary = []string{"Se canceló: no se escribió el archivo."}
		f.result.Message = "Exportación cancelada"
	case msg.err != nil:
		f.summary = []string{"No se pudo exportar:", "", ddlform.ErrText(msg.err)}
		f.result.Message = "No se pudo exportar"
	case f.req.Query == "" && f.format() == transfer.FormatSQL:
		d := msg.dump
		f.summary = []string{
			"Se guardó " + short,
			fmt.Sprintf("%d objetos · %s filas · %s · %s", d.Objects, count(d.Rows), transfer.HumanSize(d.Bytes), took),
		}
		f.result.Message = "Exportado a " + short
	default:
		f.summary = []string{"Se guardó " + short, count(msg.rows) + " filas · " + took}
		f.result.Message = "Exportado a " + short
	}
	f.result.Failed = f.failed
	return nil
}

// Title es el título de la ventana.
func (f *Flow) Title() string {
	if f.req.Kind == Import {
		if f.req.Table != "" {
			return "Importar en la tabla " + f.req.Table
		}
		if f.req.Database == "" {
			return "Importar en " + f.req.Connection
		}
		return "Importar en la base " + f.req.Database
	}
	switch {
	case f.req.Selection != "" && f.req.Table != "":
		return "Exportar la selección de " + f.req.Table
	case f.req.Selection != "":
		return "Exportar la selección del resultado"
	case f.req.Query != "" && f.req.Table != "":
		return "Exportar la tabla " + f.req.Table
	case f.req.Query != "":
		return "Exportar el resultado"
	case f.req.Table != "":
		return "Exportar la tabla " + f.req.Table
	}
	return "Exportar la base " + f.req.Database
}

// Width es el ancho que pide la ventana, dentro de screen columnas.
func (f *Flow) Width(screen int) int { return max(min(78, screen-4), 30) }

// Body son los renglones de la ventana (w columnas y hasta h renglones).
func (f *Flow) Body(th theme.Theme, w, h int) []string {
	var out []string
	switch f.stage {
	case stForm:
		out = f.formView(th, w)
	case stLoading:
		out = f.loadingView(th, w)
	case stMap:
		out = f.mapView(th, w, h-2)
	case stConfirm:
		out = f.confirmView(th, w)
	case stRunning:
		out = f.runningView(th, w)
	case stResult:
		out = f.resultView(th, w)
	}
	if f.err != "" && f.stage != stResult {
		out = append(out, "")
		for _, l := range ddlform.Wrap(f.err, w) {
			out = append(out, th.Danger.Render(l))
		}
	}
	if len(out) > h {
		out = append(out[:h-1], th.Faint.Render(theme.GlyphMore))
	}
	return out
}

func (f *Flow) formView(th theme.Theme, w int) []string {
	label := "ARCHIVO .SQL O .SQL.GZ EN ESTA MÁQUINA"
	if f.req.Table != "" {
		label = "ARCHIVO .CSV (O .CSV.GZ) EN ESTA MÁQUINA"
	}
	if f.req.Kind == Export {
		label = "GUARDAR EN"
	}
	out := []string{
		th.Section.Render(label),
		f.path.View(th, w, f.focus == 0, "/ruta/al/respaldo.sql", th.P.Raised),
	}
	if f.req.Kind == Import && f.req.Table != "" {
		out[1] = f.path.View(th, w, f.focus == 0, "/ruta/a/los/datos.csv", th.P.Raised)
		out = append(out, th.Faint.Render(ddlform.Cut("~ es tu carpeta personal · después eliges el separador y las columnas", w)))
		if transfer.ImportConfirm(f.req.Mode) == schema.ConfirmName {
			out = append(out, "", th.Warn.Render(theme.GlyphWarn+" ")+th.Text.Render("Conexión de producción: se confirma escribiendo el nombre."))
		}
		return out
	}
	if f.req.Kind == Import {
		out = append(out, th.Faint.Render(ddlform.Cut("~ es tu carpeta personal · corre en "+f.where(), w)))
		out = append(out, "", f.check(th, f.focus == 1, f.keepGoing, "Seguir aunque una sentencia falle"))
		if transfer.ImportConfirm(f.req.Mode) == schema.ConfirmName {
			out = append(out, "", th.Warn.Render(theme.GlyphWarn+" ")+th.Text.Render("Conexión de producción: se confirma escribiendo el nombre."))
		}
		return out
	}
	ft := f.format()
	exts := ".sql, .sql.gz, .csv, .json o .xlsx"
	if f.req.Selection != "" {
		exts = ".csv, .json o .xlsx"
		out = append([]string{th.Muted.Render(ddlform.Cut("Solo lo elegido: "+f.req.Selection+" · sin límite de filas", w)), ""}, out...)
	} else if f.req.Query != "" {
		exts = ".csv, .json o .xlsx"
		lines := ddlform.Wrap(f.req.Query, w)
		if len(lines) > 3 {
			lines = lines[:3]
			lines[2] = ddlform.Cut(lines[2], w-1) + theme.GlyphMore
		}
		var q []string
		for _, l := range lines {
			q = append(q, th.Muted.Render(l))
		}
		out = append(append(q, ""), out...)
	}
	out = append(out, th.Faint.Render(ddlform.Cut("formato "+strings.ToUpper(string(ft))+" según la extensión: "+exts, w)))
	if ft != transfer.FormatSQL || f.req.Query != "" {
		return out
	}
	out = append(out, "", f.choice(th, f.focus == 1, "Contenido", contentNames[f.content]))
	if f.fields() == 3 {
		out = append(out, f.check(th, f.focus == 2, f.createDB, "Incluir CREATE DATABASE y USE (para cargarlo en la raíz)"))
	}
	return out
}

// check dibuja una casilla.
func (f *Flow) check(th theme.Theme, focused, on bool, label string) string {
	box := theme.GlyphBoxOff
	if on {
		box = theme.GlyphBoxOn
	}
	return cursor(th, focused) + th.Accent.Render(box) + " " + th.Text.Render(label)
}

// choice dibuja una opción que se cambia con ← →.
func (f *Flow) choice(th theme.Theme, focused bool, label, value string) string {
	return cursor(th, focused) + th.Text.Render(label+": ") + th.Bright.Render(theme.GlyphBack+" "+value+" "+theme.GlyphArrow)
}

func cursor(th theme.Theme, focused bool) string {
	if focused {
		return th.Accent.Render(theme.GlyphCursor) + " "
	}
	return "  "
}

func (f *Flow) confirmView(th theme.Theme, w int) []string {
	if f.csv != nil {
		return f.csvConfirmView(th, w)
	}
	var out []string
	gz := ""
	if f.file.Gzip {
		gz = ", comprimido"
	}
	for _, l := range ddlform.Wrap("Se correrá "+config.AbbrevHome(f.file.Path)+" ("+transfer.HumanSize(f.file.Size)+gz+") en "+f.where()+
		", sentencia por sentencia. Lo que corra no se deshace.", w) {
		out = append(out, th.Text.Render(l))
	}
	if f.keepGoing {
		out = append(out, th.Muted.Render("Si una sentencia falla, se anota y se sigue."))
	}
	out = append(out, "")
	if transfer.ImportConfirm(f.req.Mode) == schema.ConfirmName {
		out = append(out,
			th.Warn.Render(theme.GlyphWarn+" ")+th.Text.Render("Conexión de producción. Escribe ")+th.Bright.Render(f.target())+th.Text.Render(" para confirmar:"),
			f.name.View(th, min(w, 48), true, "", th.P.Raised))
		return out
	}
	return append(out, th.Bright.Render("¿Importar?"))
}

func (f *Flow) runningView(th theme.Theme, w int) []string {
	f.prog.mu.Lock()
	imp, dump := f.prog.imp, f.prog.dump
	f.prog.mu.Unlock()
	if f.csv != nil {
		return f.csvRunningView(th, w)
	}
	spin := th.Accent.Render(theme.Spin(time.Since(f.since)))
	took := time.Since(f.since).Truncate(time.Second).String()
	if f.req.Kind == Import {
		pct := imp.Percent()
		return []string{
			bar(th, w, float64(pct)/100),
			spin + " " + th.Text.Render(fmt.Sprintf("%3d%%  %s sentencias · línea %s · %d errores · %s",
				pct, count(int64(imp.Statements)), count(int64(imp.Line)), imp.Errors, took)),
		}
	}
	frac := 0.0
	if dump.Total > 0 {
		frac = float64(dump.Done) / float64(dump.Total)
	}
	return []string{
		bar(th, w, frac),
		spin + " " + th.Text.Render(ddlform.Cut(fmt.Sprintf("%d de %d · %s · %s filas · %s",
			dump.Done, dump.Total, dump.Object, count(dump.Rows), took), w-2)),
	}
}

// bar dibuja la barra de avance sobre el horizonte de la marca.
func bar(th theme.Theme, w int, frac float64) string {
	frac = min(max(frac, 0), 1)
	n := int(frac * float64(w))
	return th.Accent.Render(strings.Repeat(theme.GlyphHorizonHi, n)) + th.Faint.Render(strings.Repeat(theme.GlyphHorizon, w-n))
}

func (f *Flow) resultView(th theme.Theme, w int) []string {
	var out []string
	if f.err != "" {
		for _, l := range ddlform.Wrap(f.err, w) {
			out = append(out, th.Danger.Render(l))
		}
		return out
	}
	for i, s := range f.summary {
		style := th.Text
		switch {
		case i == 0 && f.failed:
			style = th.Warn
		case i == 0:
			style = th.Success
		case i > 0 && s != "":
			style = th.Muted
		}
		for _, l := range ddlform.Wrap(s, w) {
			out = append(out, style.Render(l))
		}
	}
	return out
}

// Hints son las teclas del pie de la ventana.
func (f *Flow) Hints(th theme.Theme) string {
	switch f.stage {
	case stForm:
		verb := "importar"
		if f.req.Kind == Export {
			verb = "exportar"
		}
		if f.req.Kind == Import && f.req.Table != "" {
			return th.Hints(theme.GlyphEnter, "leer el archivo", "esc", "cancelar")
		}
		if f.focus > 0 {
			return th.Hints(theme.GlyphEnter, verb, "espacio", "cambiar", "tab", "campo", "esc", "cancelar")
		}
		return th.Hints(theme.GlyphEnter, verb, "tab", "opciones", "esc", "cancelar")
	case stConfirm:
		if transfer.ImportConfirm(f.req.Mode) == schema.ConfirmName {
			return th.Hints(theme.GlyphEnter, "importar", "esc", "volver")
		}
		return th.Hints("s", "importar", "n", "volver")
	case stLoading, stRunning:
		return th.Hints("esc", "cancelar")
	case stMap:
		return th.Hints(theme.GlyphEnter, "seguir", "↑↓", "opción", "← →", "cambiar", "esc", "volver")
	}
	return th.Hints(theme.GlyphEnter, "cerrar")
}

// count escribe un número con separador de miles.
func count(n int64) string {
	s := strconv.FormatInt(n, 10)
	if n < 0 {
		return s
	}
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
