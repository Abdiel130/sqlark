// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package transferform

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Abdiel130/sqlark/internal/config"
	"github.com/Abdiel130/sqlark/internal/data"
	"github.com/Abdiel130/sqlark/internal/driver"
	"github.com/Abdiel130/sqlark/internal/schema"
	"github.com/Abdiel130/sqlark/internal/theme"
	"github.com/Abdiel130/sqlark/internal/transfer"
	"github.com/Abdiel130/sqlark/internal/tui/ddlform"
)

// Importar un CSV a una tabla (Request.Table con Kind Import): se escribe la
// ruta; se leen las primeras filas y la estructura de la tabla; se elige cómo
// leer el archivo y qué campo va a cada columna (se emparejan solas por el
// nombre del encabezado o por posición); se confirma según el modo y se carga
// todo en una transacción.

// previewRows son las filas del archivo que se leen para elegir.
const previewRows = 6

// Opciones de la pantalla de columnas, antes de la lista de columnas.
const (
	optComma = iota
	optHeader
	optNull
	optMode
	optLatin1
	optCount
)

var (
	commas      = []rune{',', ';', '\t', '|'}
	commaNames  = map[rune]string{',': "coma ,", ';': "punto y coma ;", '\t': "tabulador", '|': "barra |"}
	loadModes   = [...]string{"solo insertar", "insertar o actualizar por llave"}
	encodingFor = map[bool]string{false: "UTF-8", true: "Windows-1252 (Latin-1)"}
)

// csvState es lo que se elige al importar un CSV.
type csvState struct {
	// raw son las primeras filas tal cual (sin separar el encabezado).
	raw   transfer.CSVPreview
	opts  transfer.CSVOptions
	cols  []driver.Column // las que se pueden cargar (sin las calculadas)
	field []int           // por columna: el campo del archivo (-1: no se carga)
	mode  data.LoadMode
	focus int
	off   int
	// table es la estructura leída (para saber la llave y lo obligatorio).
	table *driver.TableSchema
}

// preview es la vista previa con el encabezado según la opción.
func (c *csvState) preview() transfer.CSVPreview {
	p := c.raw
	p.Options = c.opts
	p.Header = nil
	if c.opts.Header && len(p.Rows) > 0 {
		p.Header, p.Rows = p.Rows[0], p.Rows[1:]
	}
	if len(p.Rows) > previewRows-1 {
		p.Rows = p.Rows[:previewRows-1]
	}
	return p
}

// rematch vuelve a emparejar las columnas con los campos.
func (c *csvState) rematch() {
	names := make([]string, len(c.cols))
	for i, col := range c.cols {
		names[i] = col.Name
	}
	c.field = transfer.MatchColumns(names, c.preview(), c.opts.Header)
}

// peekCSV lee el archivo y la estructura de la tabla en segundo plano.
func (f *Flow) peekCSV() tea.Cmd {
	f.stage = stLoading
	f.since = time.Now()
	req, fi := f.req, f.file
	return func() tea.Msg {
		msg := Msg{f: f, path: fi.Path}
		p, err := transfer.PeekCSV(fi, transfer.CSVOptions{}, previewRows)
		if err != nil {
			msg.err = err
			return msg
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		db, err := data.Open(req.Conn, req.Info, req.Database, false)
		if err == nil {
			msg.table, err = db.Describe(ctx, req.Table)
		}
		msg.peek, msg.err = p, err
		return msg
	}
}

// onPeek recibe el archivo leído y arma la pantalla de columnas.
func (f *Flow) onPeek(msg Msg) {
	if msg.err != nil {
		f.stage = stForm
		f.err = ddlform.ErrText(msg.err)
		return
	}
	c := &csvState{raw: msg.peek, opts: msg.peek.Options, table: msg.table}
	c.opts.Header = msg.peek.LooksLikeHeader
	for _, col := range msg.table.Columns {
		if !col.Generated {
			c.cols = append(c.cols, col)
		}
	}
	c.rematch()
	f.csv = c
	f.stage = stMap
	f.err = ""
}

// repeek vuelve a leer las primeras filas con otro separador o codificación.
func (f *Flow) repeek() {
	c := f.csv
	o := c.opts
	o.Header = false
	p, err := transfer.PeekCSV(f.file, o, previewRows)
	if err != nil {
		f.err = ddlform.ErrText(err)
		return
	}
	f.err = ""
	header := c.opts.Header
	c.raw, c.opts = p, p.Options
	c.opts.Header = header
	c.rematch()
}

func (f *Flow) mapItems() int { return optCount + len(f.csv.cols) }

func (f *Flow) mapKey(k tea.KeyPressMsg) tea.Cmd {
	c := f.csv
	key := k.String()
	switch key {
	case "esc":
		f.stage, f.err = stForm, ""
		return nil
	case "down", "tab", "j":
		c.focus = (c.focus + 1) % f.mapItems()
		return nil
	case "up", "shift+tab", "k":
		c.focus = (c.focus + f.mapItems() - 1) % f.mapItems()
		return nil
	case "enter", "ctrl+s":
		if err := f.checkMapping(); err != nil {
			f.err = err.Error()
			return nil
		}
		f.err = ""
		f.name = ddlform.NewField("")
		f.stage = stConfirm
		return nil
	case "space", "left", "right", "h", "l", "x":
	default:
		return nil
	}
	step := 1
	if key == "left" || key == "h" {
		step = -1
	}
	switch c.focus {
	case optComma:
		i := 0
		for j, r := range commas {
			if r == c.opts.Comma {
				i = j
			}
		}
		c.opts.Comma = commas[(i+step+len(commas))%len(commas)]
		f.repeek()
	case optHeader:
		c.opts.Header = !c.opts.Header
		c.rematch()
	case optNull:
		n := len(transfer.NullRuleNames)
		c.opts.Null = transfer.NullRule((int(c.opts.Null) + step + n) % n)
	case optMode:
		c.mode = data.LoadMode((int(c.mode) + step + len(loadModes)) % len(loadModes))
	case optLatin1:
		c.opts.Latin1 = !c.opts.Latin1
		f.repeek()
	default:
		// Campo de la columna: «no se carga» (-1) y luego cada campo.
		i := c.focus - optCount
		n := c.raw.Fields + 1
		c.field[i] = (c.field[i]+1+step+n)%n - 1
	}
	return nil
}

// checkMapping revisa lo elegido antes de confirmar.
func (f *Flow) checkMapping() error {
	c := f.csv
	picked := 0
	var missing []string
	for i, col := range c.cols {
		if c.field[i] >= 0 {
			picked++
			continue
		}
		if !col.Nullable && !col.HasDefault && !col.AutoIncrement {
			missing = append(missing, col.Name)
		}
	}
	switch {
	case picked == 0:
		return errors.New("elige el campo de al menos una columna")
	case len(missing) > 0:
		return fmt.Errorf("falta el campo de %s: no acepta NULL ni tiene valor por omisión", strings.Join(missing, ", "))
	}
	if c.mode == data.LoadUpsert {
		key := c.table.PrimaryKey()
		if len(key) == 0 {
			return errors.New("la tabla no tiene llave primaria: solo se puede insertar")
		}
		for _, k := range key {
			name := c.table.Columns[k].Name
			for i, col := range c.cols {
				if col.Name == name && c.field[i] < 0 {
					return fmt.Errorf("para insertar o actualizar elige el campo de la llave %s", name)
				}
			}
		}
	}
	return nil
}

// runCSV lanza la carga.
func (f *Flow) runCSV(ctx context.Context, cancel context.CancelFunc) tea.Cmd {
	c := f.csv
	o := transfer.CSVImportOptions{CSVOptions: c.opts, Mode: c.mode}
	for i, col := range c.cols {
		if c.field[i] >= 0 {
			o.Columns = append(o.Columns, transfer.CSVColumn{Column: col.Name, Field: c.field[i]})
		}
	}
	p := &f.prog
	o.Progress = func(v transfer.CSVProgress) {
		p.mu.Lock()
		p.csv = v
		p.mu.Unlock()
	}
	req, fi := f.req, f.file
	return func() tea.Msg {
		defer cancel()
		start := time.Now()
		res, err := transfer.ImportCSVFile(ctx, req.Conn, req.Info, req.Database, req.Table, fi, o)
		return Msg{f: f, csvRes: res, err: err, path: fi.Path, elapsed: time.Since(start)}
	}
}

// csvDone arma el resumen de la carga.
func (f *Flow) csvDone(msg Msg) {
	r := msg.csvRes
	took := msg.elapsed.Round(10 * time.Millisecond).String()
	f.failed = msg.err != nil
	switch {
	case errors.Is(msg.err, context.Canceled):
		f.summary = []string{"Se canceló: no se cargó ninguna fila."}
		f.result.Message = "Importación cancelada"
	case msg.err != nil:
		f.summary = []string{"No se cargó ninguna fila: todo se deshizo.", "", ddlform.ErrText(msg.err)}
		f.result.Message = "La importación del CSV falló"
	default:
		line := count(r.Inserted) + " filas nuevas"
		if c := f.csv; c != nil && c.mode == data.LoadUpsert {
			line += " · " + count(r.Updated) + " actualizadas"
		}
		f.summary = []string{
			"Listo: " + line,
			count(r.Rows) + " filas leídas · " + transfer.HumanSize(r.Bytes) + " · " + took,
		}
		f.result.Message = "Importado en " + f.req.Table + ": " + line
		f.result.Changed = true
	}
	f.result.Failed = f.failed
}

func (f *Flow) loadingView(th theme.Theme, w int) []string {
	spin := th.Accent.Render(theme.Spin(time.Since(f.since)))
	return []string{spin + " " + th.Text.Render(ddlform.Cut("Leyendo "+config.AbbrevHome(f.file.Path)+" y la tabla "+f.req.Table+"…", w-2))}
}

func (f *Flow) mapView(th theme.Theme, w, h int) []string {
	c := f.csv
	gz := ""
	if f.file.Gzip {
		gz = ", comprimido"
	}
	out := []string{
		th.Muted.Render(ddlform.Cut(config.AbbrevHome(f.file.Path)+" ("+transfer.HumanSize(f.file.Size)+gz+")", w)),
		"",
		f.choice(th, c.focus == optComma, "Separador", commaNames[c.opts.Comma]),
		f.check(th, c.focus == optHeader, c.opts.Header, "La primera fila trae los nombres de las columnas"),
		f.choice(th, c.focus == optNull, "Se lee como NULL", transfer.NullRuleNames[c.opts.Null]),
		f.choice(th, c.focus == optMode, "Modo", loadModes[c.mode]),
		f.choice(th, c.focus == optLatin1, "Codificación", encodingFor[c.opts.Latin1]),
		"",
	}
	p := c.preview()
	nameW := 4
	for _, col := range c.cols {
		nameW = max(nameW, len([]rune(col.Name)))
	}
	nameW = min(nameW, w/3)
	fieldW := min(24, max(w-nameW-12, 8))
	out = append(out, th.Section.Render(ddlform.Cut("  "+pad("COLUMNA", nameW+3)+pad("CAMPO DEL ARCHIVO", fieldW+5)+"EJEMPLO", w)))
	// La lista se desplaza para que se vea la columna con el foco.
	room := max(h-len(out)-2, 3)
	if sel := c.focus - optCount; sel >= 0 {
		if sel < c.off {
			c.off = sel
		}
		if sel >= c.off+room {
			c.off = sel - room + 1
		}
	}
	c.off = min(c.off, max(len(c.cols)-room, 0))
	for i := c.off; i < len(c.cols) && i < c.off+room; i++ {
		col := c.cols[i]
		name := pad(ddlform.Cut(col.Name, nameW), nameW)
		mark := "  "
		if col.Primary {
			mark = "PK"
		}
		field, sample := "— no se carga", ""
		if fi := c.field[i]; fi >= 0 {
			field = p.FieldName(fi)
			if len(p.Rows) > 0 && fi < len(p.Rows[0]) {
				sample = p.Rows[0][fi]
				if c.opts.Null.IsNull(sample) {
					sample = "NULL"
				}
			}
		}
		focused := c.focus == optCount+i
		val := th.Bright.Render(theme.GlyphBack + " " + pad(ddlform.Cut(field, fieldW), fieldW) + " " + theme.GlyphArrow)
		if c.field[i] < 0 {
			val = th.Faint.Render(theme.GlyphBack + " " + pad(ddlform.Cut(field, fieldW), fieldW) + " " + theme.GlyphArrow)
		}
		rest := max(w-nameW-fieldW-11, 0)
		out = append(out, cursor(th, focused)+th.Text.Render(name)+th.Warn.Render(mark)+" "+val+" "+th.Muted.Render(ddlform.Cut(oneLine(sample), rest)))
	}
	if len(c.cols) > room {
		out = append(out, th.Faint.Render(fmt.Sprintf("%d–%d de %d columnas", c.off+1, min(c.off+room, len(c.cols)), len(c.cols))))
	}
	return out
}

func (f *Flow) csvConfirmView(th theme.Theme, w int) []string {
	c := f.csv
	n := 0
	for _, fi := range c.field {
		if fi >= 0 {
			n++
		}
	}
	text := fmt.Sprintf("Se cargarán las filas de %s en la tabla %s (%d de %d columnas, %s). Todo va en una transacción: si una fila falla, no queda ninguna.",
		config.AbbrevHome(f.file.Path), f.req.Table, n, len(c.cols), loadModes[c.mode])
	var out []string
	for _, l := range ddlform.Wrap(text, w) {
		out = append(out, th.Text.Render(l))
	}
	out = append(out, "")
	if transfer.ImportConfirm(f.req.Mode) == schema.ConfirmName {
		return append(out,
			th.Warn.Render(theme.GlyphWarn+" ")+th.Text.Render("Conexión de producción. Escribe ")+th.Bright.Render(f.target())+th.Text.Render(" para confirmar:"),
			f.name.View(th, min(w, 48), true, "", th.P.Raised))
	}
	return append(out, th.Bright.Render("¿Importar?"))
}

func (f *Flow) csvRunningView(th theme.Theme, w int) []string {
	f.prog.mu.Lock()
	p := f.prog.csv
	f.prog.mu.Unlock()
	spin := th.Accent.Render(theme.Spin(time.Since(f.since)))
	took := time.Since(f.since).Truncate(time.Second).String()
	return []string{
		bar(th, w, float64(max(p.Percent(), 0))/100),
		spin + " " + th.Text.Render(ddlform.Cut(fmt.Sprintf("%3d%%  %s filas · %s", max(p.Percent(), 0), count(p.Rows), took), w-2)),
	}
}

// pad rellena con espacios hasta n columnas.
func pad(s string, n int) string {
	if k := len([]rune(s)); k < n {
		return s + strings.Repeat(" ", n-k)
	}
	return s
}

// oneLine junta los renglones de un valor para mostrarlo en uno.
func oneLine(s string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(s, "\n", " ")), " ")
}
