// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package dbview

import (
	"context"
	"errors"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Abdiel130/sqlark/internal/config"
	"github.com/Abdiel130/sqlark/internal/data"
	"github.com/Abdiel130/sqlark/internal/data/sqltext"
	"github.com/Abdiel130/sqlark/internal/driver"
	"github.com/Abdiel130/sqlark/internal/theme"
	"github.com/Abdiel130/sqlark/internal/tui/fx"
)

// --- Consola SQL -------------------------------------------------------------

// console es el editor de SQL libre: ocupa el panel principal (ctrl+e lo abre
// y lo cierra). ctrl+r ejecuta la sentencia del cursor y f5 el guion entero
// en una transacción. Todo corre en segundo plano y esc lo cancela; los
// resultados grandes llegan por partes. En modo producción las escrituras
// pasan antes por la vista previa.
type console struct {
	ta   *textArea
	xoff int
	// onResults: el foco está en los resultados (no en el editor).
	onResults bool

	out []*consoleOut
	cur int

	running bool
	task    string // qué se está haciendo: «ejecutando», «previsualizando»
	cancel  context.CancelFunc
	since   time.Time
	gen     int

	// histPos es la entrada del historial que se ve con alt+↑↓ (-1: el
	// borrador); histDraft es lo que se escribía antes de recorrerlo.
	histPos   int
	histDraft string
	histList  []config.QueryEntry

	// Colores y sentencias del texto, recalculados solo si cambia.
	src    string
	colors [][]theme.RGB
	stmts  []data.Statement
}

// consoleOut es el resultado de una sentencia.
type consoleOut struct {
	stmt     data.Statement
	sheet    *sheet // nil si no devuelve filas
	affected int64
	lastID   int64
	elapsed  time.Duration
	err      error
	// expected son las filas que previó la vista previa (-1: no hubo).
	expected int64
}

// consoleMsg trae lo que devolvió una ejecución.
type consoleMsg struct {
	gen int
	out []*consoleOut
	// failed es el índice de la sentencia que falló en un guion (-1: ninguna).
	failed int
	// script: era un guion (varias sentencias en una transacción).
	script bool
	// stmts son las sentencias del guion (para el historial).
	stmts []data.Statement
	err   error
}

// runner devuelve quién ejecuta SQL (nil si la fuente no puede).
func (m *Model) runner() SQLRunner {
	if s, ok := m.o.Source.(SQLSource); ok {
		return s.SQL()
	}
	return nil
}

// toggleConsole abre o cierra la consola.
func (m *Model) toggleConsole() tea.Cmd {
	if m.consoleOn {
		m.consoleOn = false
		if m.table != "" {
			return m.load(m.table)
		}
		return nil
	}
	if m.runner() == nil {
		m.notify("La consola SQL necesita una conexión real", toastInfo)
		return nil
	}
	if m.console == nil {
		m.console = &console{ta: newTextArea(""), cur: -1, histPos: -1}
		if m.table != "" {
			m.console.ta.set("SELECT * FROM " + m.o.Source.Ident(m.table))
			m.console.ta.col = len(m.console.ta.lines[0])
		}
	}
	m.consoleOn = true
	m.focus = focusMain
	m.edit = nil
	return nil
}

// release suelta los cursores abiertos de la consola: lo leído se queda.
// Se llama antes de cualquier otra consulta, porque un cursor abierto ocupa
// una conexión (y hay motores con una sola).
func (c *console) release() {
	if c == nil {
		return
	}
	for _, o := range c.out {
		o.sheet.release()
	}
}

// Close suelta lo que la vista tenga abierto en la base.
func (m *Model) Close() {
	m.console.release()
	if p, ok := m.modal.(*sqlPreview); ok {
		p.release()
	}
	if m.console != nil && m.console.cancel != nil {
		m.console.cancel()
	}
}

// --- Texto -------------------------------------------------------------------

// offset es la posición (en bytes) del cursor del editor en el texto.
func (c *console) offset() int {
	n := 0
	for i := 0; i < c.ta.row; i++ {
		n += len(string(c.ta.lines[i])) + 1
	}
	return n + len(string(c.ta.lines[c.ta.row][:c.ta.col]))
}

// analyze colorea el texto y lo parte en sentencias (solo si cambió).
func (m *Model) analyze(c *console) {
	src := c.ta.value()
	if src == c.src && c.colors != nil {
		return
	}
	r := m.runner()
	syn := r.Syntax()
	c.src, c.stmts = src, r.Split(src)
	p := m.th.P
	byteCol := make([]theme.RGB, len(src))
	for _, tk := range sqltext.Scan(src, syn) {
		col := p.Text
		switch tk.Kind {
		case sqltext.Comment:
			col = p.Faint
		case sqltext.String:
			col = p.Sage
		case sqltext.Number:
			col = p.Gold
		case sqltext.Param:
			col = p.Amber
		case sqltext.Punct, sqltext.Semicolon:
			col = p.Muted
		case sqltext.Word:
			w := src[tk.Start:tk.End]
			switch {
			case sqltext.IsKeyword(w):
				col = p.Plum
			case sqlTypes[strings.ToLower(w)]:
				col = p.Sky
			}
		}
		for i := tk.Start; i < tk.End; i++ {
			byteCol[i] = col
		}
	}
	c.colors = make([][]theme.RGB, len(c.ta.lines))
	off := 0
	for i, l := range c.ta.lines {
		cols := make([]theme.RGB, len(l))
		b := off
		for j, ch := range l {
			if b < len(byteCol) {
				cols[j] = byteCol[b]
			}
			b += len(string(ch))
		}
		c.colors[i] = cols
		off += len(string(l)) + 1
	}
}

// current es la sentencia del cursor (-1 si no hay).
func (c *console) current() int {
	return data.StatementAt(c.stmts, c.offset())
}

// lineSpan son las líneas que ocupa la sentencia i.
func (c *console) lineSpan(i int) (from, to int) {
	if i < 0 || i >= len(c.stmts) {
		return -1, -1
	}
	st := c.stmts[i]
	off := 0
	from, to = -1, -1
	for row, l := range c.ta.lines {
		end := off + len(string(l))
		if from < 0 && st.Start <= end {
			from = row
		}
		if st.End <= end+1 {
			to = row
			break
		}
		off = end + 1
	}
	if to < 0 {
		to = len(c.ta.lines) - 1
	}
	return from, to
}

// --- Geometría ---------------------------------------------------------------

type consoleGeom struct {
	titleY int
	editor rect
	ruleY  int
	res    rect
	statY  int
}

func consoleLayout(r rect) consoleGeom {
	eh := min(max(r.h*2/5, 3), 14)
	if r.h < 12 {
		eh = max(min(r.h-6, 3), 1)
	}
	g := consoleGeom{titleY: r.y}
	g.editor = rect{r.x, r.y + 2, r.w, eh}
	g.ruleY = g.editor.y + eh
	g.statY = r.y + r.h - 1
	g.res = rect{r.x, g.ruleY + 1, r.w, max(g.statY-g.ruleY-1, 1)}
	return g
}

// clampConsole mantiene a la vista el cursor del editor y el de la rejilla.
func (m *Model) clampConsole(g geom) {
	c := m.console
	cg := consoleLayout(g.main)
	c.ta.scroll(cg.editor.h)
	if o := c.output(); o != nil && o.sheet != nil {
		m.keepSheet(o.sheet, cg.res)
	}
}

func (c *console) output() *consoleOut {
	if c.cur < 0 || c.cur >= len(c.out) {
		return nil
	}
	return c.out[c.cur]
}

// --- Dibujo ------------------------------------------------------------------

func (m *Model) consoleLines(r rect) []string {
	c := m.console
	t := m.th
	p := t.P
	m.analyze(c)
	cg := consoleLayout(r)
	out := make([]string, r.h)
	put := func(y int, s string) {
		if i := y - r.y; i >= 0 && i < r.h {
			out[i] = s
		}
	}

	// Título.
	left := t.Faint.Render(theme.GlyphConn) + " " + t.Title.Render("Consola SQL") + t.Faint.Render("  "+m.o.Database)
	var right string
	switch {
	case m.o.ReadOnly:
		right = t.Warn.Render("solo lectura")
	case m.o.Production:
		right = t.Danger.Render("producción") + t.Faint.Render(" · las escrituras se revisan antes")
	}
	put(cg.titleY, spread(left, right, r.w))
	put(cg.titleY+1, theme.Fg(p.Line).Render(strings.Repeat("─", r.w)))

	// Editor.
	focused := m.focus == focusMain && !c.onResults && m.modal == nil
	nw := len(itoa(len(c.ta.lines))) + 2
	tw := max(r.w-nw, 4)
	if c.ta.col < c.xoff {
		c.xoff = c.ta.col
	}
	if c.ta.col >= c.xoff+tw-1 {
		c.xoff = c.ta.col - tw + 2
	}
	cs, ce := c.lineSpan(c.current())
	bg := p.Ink
	if focused {
		bg = p.Surface
	}
	for i := 0; i < cg.editor.h; i++ {
		row := c.ta.top + i
		if row >= len(c.ta.lines) {
			put(cg.editor.y+i, fx.Fill("", bg, r.w))
			continue
		}
		mark, numCol := " ", p.Faint
		if row >= cs && row <= ce && len(c.stmts) > 0 {
			mark, numCol = theme.GlyphGuide, p.Muted
			if focused {
				numCol = p.Amber
			}
		}
		gutter := theme.Fg(numCol).Render(align(itoa(row+1), nw-2, true)) + theme.Fg(numCol).Render(mark) + " "
		l := c.ta.lines[row]
		from := min(c.xoff, len(l))
		to := min(c.xoff+tw-1, len(l))
		caret := -1
		if focused && row == c.ta.row {
			caret = c.ta.col
		}
		var text string
		if c.ta.empty() && row == 0 {
			text = theme.Fg(p.Amber).Background(bg).Render(theme.GlyphCaret) +
				theme.Fg(p.Faint).Background(bg).Render(cut(" Escribe SQL. ctrl+r ejecuta la sentencia del cursor; f5, todo el guion", tw-2))
			if !focused {
				text = t.Faint.Render(cut("Escribe SQL aquí", tw))
			}
		} else {
			text = jsonPaint(t, l, c.colors[row], from, to, caret, bg)
		}
		put(cg.editor.y+i, gutter+fx.Fill(text, bg, tw))
	}

	// Separador con los resultados.
	put(cg.ruleY, m.consoleRule(r.w))

	// Resultados.
	o := c.output()
	var res []string
	switch {
	case o == nil && c.running:
		res = m.centered(cg.res, []string{t.Accent.Render(theme.Spin(m.now.Sub(c.since))) + " " + t.Muted.Render(c.task)})
	case o == nil:
		res = m.centered(cg.res, []string{
			t.Muted.Render("Los resultados aparecen aquí"), "",
			m.hints("@consola.run", "ejecutar", "@consola.run_all", "todo", "@consola.preview", "vista previa"),
			t.Hints("ctrl+espacio", "sugerencias", "tab", "completar"),
		})
	case o.sheet != nil:
		o.sheet.v.focused = m.focus == focusMain && c.onResults && m.modal == nil
		res = m.gridLines(o.sheet.v, cg.res)
	case o.err != nil:
		head := o.stmt.Verb + " falló"
		if len(c.stmts) > 1 {
			if i := data.StatementAt(c.stmts, o.stmt.Start); i >= 0 && c.stmts[i].Start == o.stmt.Start {
				head = "Falló la sentencia " + itoa(i+1) + " (" + o.stmt.Verb + ")"
			}
		}
		lines := []string{t.Danger.Render(theme.GlyphError + " " + head)}
		for _, l := range wrap(o.err.Error(), cg.res.w-8, cg.res.h-3) {
			lines = append(lines, t.Muted.Render(l))
		}
		res = m.centered(cg.res, lines)
	default:
		res = m.centered(cg.res, []string{t.Success.Render(theme.GlyphCheck+" ") + t.Bright.Render(o.summary()), t.Faint.Render(cut(oneLine(o.stmt.Text), cg.res.w-8))})
	}
	for i := 0; i < cg.res.h && i < len(res); i++ {
		put(cg.res.y+i, res[i])
	}
	put(cg.statY, m.consoleStatus(r.w))
	for i := range out {
		out[i] = fx.PadRight(cutANSI(out[i], r.w), r.w)
	}
	return out
}

// consoleRule separa el editor de los resultados y, si hay varios, los
// enumera.
func (m *Model) consoleRule(w int) string {
	c := m.console
	t := m.th
	line := theme.Fg(t.P.Line).Render
	if len(c.out) <= 1 {
		return line(strings.Repeat("─", w))
	}
	var b strings.Builder
	b.WriteString(line("── "))
	used := 3
	for i, o := range c.out {
		label := itoa(i+1) + " " + o.stmt.Verb
		st := t.Faint
		switch {
		case i == c.cur:
			st = t.Key
		case o.err != nil:
			st = t.Danger
		}
		if used+len(label)+2 > w-4 {
			b.WriteString(t.Faint.Render(theme.GlyphMore))
			used++
			break
		}
		b.WriteString(st.Render(label) + "  ")
		used += runeLen(label) + 2
	}
	return b.String() + line(strings.Repeat("─", max(w-used, 0)))
}

// consoleStatus es la última línea: qué pasó con el resultado a la vista.
func (m *Model) consoleStatus(w int) string {
	c := m.console
	t := m.th
	if c.running {
		return t.Accent.Render(theme.Spin(m.now.Sub(c.since))) + " " + t.Muted.Render(c.task+" "+since(m.now.Sub(c.since))) +
			"   " + t.Hints("esc", "cancelar")
	}
	o := c.output()
	if o == nil {
		return ""
	}
	parts := []string{t.Key.Render(o.stmt.Verb)}
	switch {
	case o.err != nil:
		parts = append(parts, t.Danger.Render("error"))
	case o.sheet != nil:
		parts = append(parts, t.Muted.Render(o.sheet.countText()))
		if o.sheet.err != nil {
			parts = append(parts, t.Danger.Render("se cortó: "+o.sheet.err.Error()))
		}
	default:
		parts = append(parts, t.Muted.Render(o.summary()))
	}
	if o.expected >= 0 && o.err == nil && o.sheet == nil {
		if o.expected == o.affected {
			parts = append(parts, t.Success.Render("como se previó"))
		} else {
			parts = append(parts, t.Warn.Render("se previeron "+grouped(int(o.expected))))
		}
	}
	parts = append(parts, t.Faint.Render(since(o.elapsed)))
	return cutANSI(strings.Join(parts, t.Faint.Render(" · ")), w)
}

// summary describe el efecto de una sentencia que no devuelve filas.
func (o *consoleOut) summary() string {
	switch o.stmt.Kind {
	case data.KindSchema:
		return "Estructura cambiada"
	case data.KindSession:
		return "Hecho"
	}
	s := plural(int(o.affected), "fila afectada", "filas afectadas")
	if o.lastID > 0 && o.stmt.Verb == "INSERT" {
		s += " · último id " + itoa(int(o.lastID))
	}
	return s
}

// since escribe una duración corta: 340 ms, 2.4 s, 1 min 05 s.
func since(d time.Duration) string {
	switch {
	case d < time.Millisecond:
		return "<1 ms"
	case d < time.Second:
		return itoa(int(d.Milliseconds())) + " ms"
	case d < time.Minute:
		return strings.TrimSuffix(strings.TrimSuffix(d.Round(100*time.Millisecond).String(), "s"), ".0") + " s"
	}
	s := int(d.Seconds())
	sec := itoa(s % 60)
	if len(sec) == 1 {
		sec = "0" + sec
	}
	return itoa(s/60) + " min " + sec + " s"
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// --- Teclado -----------------------------------------------------------------

func (m *Model) consoleKey(k tea.KeyPressMsg) tea.Cmd {
	c := m.console
	key := k.String()
	if !c.onResults {
		if cmd, done := m.consoleComplete(k); done {
			return cmd
		}
	}
	if a, ok := m.keys().Find(m.panel(), key); ok {
		return m.do(a)
	}
	switch key {
	case "shift+tab":
		return m.setFocus(focusTables)
	case "esc":
		switch {
		case c.running:
			c.cancel()
			m.notify("Cancelando…", toastInfo)
		case c.onResults:
			c.onResults = false
		case len(c.out) > 0:
			c.onResults = true
		default:
			return m.setFocus(focusTables)
		}
		return nil
	}
	if c.onResults {
		if o := c.output(); o != nil && o.sheet != nil {
			cg := consoleLayout(m.geom().main)
			cmd, _ := m.sheetKey(o.sheet, key, max(cg.res.h-3, 1))
			return cmd
		}
		return nil
	}
	c.histPos = -1 // escribir suelta el recorrido del historial
	if key == "tab" {
		c.ta.insert(jsonIndent)
		return nil
	}
	if key == "enter" {
		c.ta.split(leadingSpace(c.ta.cur()))
		return nil
	}
	cg := consoleLayout(m.geom().main)
	before := c.ta.value()
	c.ta.key(k, cg.editor.h)
	return m.consoleTyped(k, before)
}

// consoleAction es una acción del editor de la consola.
func (m *Model) consoleAction(id string) tea.Cmd {
	c := m.console
	if c == nil {
		return nil
	}
	c.onResults = false
	switch id {
	case "run":
		return m.runConsole(false, false)
	case "run_all":
		return m.runConsole(true, false)
	case "preview":
		return m.runConsole(false, true)
	case "history_prev":
		m.historyStep(1)
	case "history_next":
		m.historyStep(-1)
	}
	return nil
}

// resultsAction es una acción de los resultados de la consola.
func (m *Model) resultsAction(id string) tea.Cmd {
	c := m.console
	switch id {
	case "editor":
		c.onResults = false
	case "prev":
		c.cur = max(c.cur-1, 0)
	case "next":
		c.cur = min(c.cur+1, len(c.out)-1)
	case "export":
		o := c.output()
		if o == nil || !o.stmt.Rows || o.stmt.Writes() {
			m.notify("Se exporta el resultado de una consulta de lectura", toastInfo)
			return nil
		}
		if o.sheet != nil {
			return m.exportSheet(o.sheet.v, o.stmt.Text)
		}
		return m.startExport("", o.stmt.Text)
	}
	return nil
}

// leadingSpace es la sangría de la línea, para conservarla al partirla.
func leadingSpace(l []rune) string {
	n := 0
	for n < len(l) && l[n] == ' ' {
		n++
	}
	return string(l[:n])
}

// --- Ejecutar ----------------------------------------------------------------

// runConsole ejecuta la sentencia del cursor (o todo el guion, all). Con
// preview, o si escribe en modo producción, primero la previsualiza.
func (m *Model) runConsole(all, preview bool) tea.Cmd {
	c := m.console
	if c.running {
		m.notify("Ya hay algo en curso: esc lo cancela", toastWarn)
		return nil
	}
	m.analyze(c)
	stmts := c.stmts
	if !all {
		i := c.current()
		if i < 0 {
			m.notify("No hay ninguna sentencia en el cursor", toastInfo)
			return nil
		}
		stmts = stmts[i : i+1]
	}
	if len(stmts) == 0 {
		m.notify("Escribe una sentencia primero", toastInfo)
		return nil
	}
	r := m.runner()
	writes := false
	for i, st := range stmts {
		if err := r.Check(st); err != nil {
			msg := err.Error()
			if len(stmts) > 1 {
				msg = "Sentencia " + itoa(i+1) + ": " + msg
			}
			m.notify(msg, toastErr)
			return nil
		}
		writes = writes || st.Writes()
	}
	switch {
	case preview && !writes:
		m.notify("Una consulta de lectura no cambia nada: ctrl+r la ejecuta", toastInfo)
		return nil
	case preview || writes && m.o.Production:
		return m.startPreview(stmts)
	}
	return m.execConsole(stmts, nil)
}

// begin prepara una tarea de la consola: suelta los cursores abiertos y da
// un contexto que esc cancela.
func (m *Model) begin(task string, timeout time.Duration) (context.Context, int) {
	c := m.console
	c.release()
	var ctx context.Context
	if timeout > 0 {
		ctx, c.cancel = context.WithTimeout(context.Background(), timeout)
	} else {
		ctx, c.cancel = context.WithCancel(context.Background())
	}
	c.gen++
	c.running, c.task, c.since = true, task, m.now
	return ctx, c.gen
}

// execConsole ejecuta las sentencias. Una sola se lee por partes; un guion
// corre en una transacción y guarda hasta scriptRows filas de cada consulta.
// expected son las filas que previó la vista previa, por sentencia.
func (m *Model) execConsole(stmts []data.Statement, expected map[int]int64) tea.Cmd {
	r := m.runner()
	ctx, gen := m.begin("ejecutando", 0)
	cancel := m.console.cancel
	scriptRows := m.st().Data.ScriptRows
	exp := func(i int) int64 {
		if n, ok := expected[i]; ok {
			return n
		}
		return -1
	}
	if len(stmts) == 1 {
		st := stmts[0]
		return func() tea.Msg {
			o := &consoleOut{stmt: st, expected: exp(0)}
			res, err := r.Run(ctx, st)
			if err != nil {
				cancel()
				o.err = err
				return consoleMsg{gen: gen, out: []*consoleOut{o}, failed: 0, err: err}
			}
			o.affected, o.lastID, o.elapsed = res.Affected, res.LastInsertID, res.Elapsed
			if res.Cursor != nil {
				rows, ferr := fetchFirst(res.Cursor)
				o.sheet = newSheet(resultColumns(res.Columns), rows, res.Cursor, "La consulta no devolvió filas", cancel)
				if ferr != nil {
					o.sheet.err = ferr
					o.sheet.release()
				}
			} else {
				cancel()
			}
			return consoleMsg{gen: gen, out: []*consoleOut{o}, failed: -1}
		}
	}
	return func() tea.Msg {
		defer cancel()
		results, err := r.RunAll(ctx, stmts, scriptRows)
		msg := consoleMsg{gen: gen, failed: -1, script: true, err: err, stmts: stmts}
		for i, res := range results {
			o := &consoleOut{stmt: res.Stmt, affected: res.Affected, lastID: res.LastInsertID, elapsed: res.Elapsed, expected: exp(i)}
			if res.Columns != nil {
				o.sheet = newSheet(resultColumns(res.Columns), res.Rows, nil, "La consulta no devolvió filas", nil)
				o.sheet.stopped = res.More
			}
			msg.out = append(msg.out, o)
		}
		var se *data.ScriptError
		if errors.As(err, &se) {
			msg.failed = se.Index
			msg.out = append(msg.out, &consoleOut{stmt: stmts[se.Index], err: se.Err, expected: -1})
		} else if err != nil {
			// No se pudo abrir o confirmar la transacción.
			msg.out = append(msg.out, &consoleOut{stmt: stmts[len(stmts)-1], err: err, expected: -1})
		}
		return msg
	}
}

// onConsole recibe el resultado de una ejecución.
func (m *Model) onConsole(msg consoleMsg) tea.Cmd {
	c := m.console
	if c == nil || msg.gen != c.gen {
		for _, o := range msg.out {
			o.sheet.release()
		}
		return nil
	}
	c.running = false
	c.release()
	c.out, c.cur = msg.out, len(msg.out)-1
	// A la vista: la última con filas o la que falló.
	for i := len(msg.out) - 1; i >= 0; i-- {
		if msg.out[i].sheet != nil {
			c.cur = i
			break
		}
	}
	if msg.err != nil {
		c.cur = len(msg.out) - 1
	}
	if o := c.output(); o != nil && o.sheet != nil {
		c.onResults = false
	}
	canceled := errors.Is(msg.err, driver.ErrCanceled) || errors.Is(msg.err, context.Canceled)
	m.recordQueries(msg, canceled)
	var cmds []tea.Cmd
	switch {
	case canceled:
		m.notify("Cancelado: no se guardó nada", toastWarn)
	case msg.failed >= 0 && msg.script:
		m.notify("Falló la sentencia "+itoa(msg.failed+1)+": se deshizo todo el guion", toastErr)
	case msg.err != nil && msg.script:
		m.notify("No se pudo ejecutar el guion: se deshizo todo", toastErr)
	case msg.err != nil:
		m.notify("No se pudo ejecutar", toastErr)
	}
	// Lo que cambió deja viejas las tablas abiertas.
	writes, schema := false, false
	for _, o := range msg.out {
		if o.err != nil || msg.err != nil {
			continue
		}
		writes = writes || o.stmt.Kind == data.KindWrite
		schema = schema || o.stmt.Kind == data.KindSchema
	}
	if writes || schema {
		for _, t := range m.tabs {
			for _, v := range t.views {
				v.stale = true
				// La estructura se vuelve a leer, salvo si hay cambios sin
				// guardar que dependen de ella.
				if schema && v.pend.count() == 0 {
					v.schema, v.res = nil, nil
				}
			}
		}
	}
	if schema {
		cmds = append(cmds, m.loadTables())
	}
	return tea.Batch(cmds...)
}

// --- Ratón -------------------------------------------------------------------

// consoleClick: un clic en el editor pone ahí el cursor; en los resultados,
// elige la celda.
func (m *Model) consoleClick(g geom, x, y int) tea.Cmd {
	c := m.console
	m.focus = focusMain
	cg := consoleLayout(g.main)
	switch {
	case cg.editor.has(x, y):
		c.onResults = false
		nw := len(itoa(len(c.ta.lines))) + 2
		c.ta.row = min(c.ta.top+y-cg.editor.y, len(c.ta.lines)-1)
		c.ta.col = min(max(x-cg.editor.x-nw+c.xoff, 0), len(c.ta.cur()))
	case cg.res.has(x, y):
		o := c.output()
		if o == nil || o.sheet == nil {
			return nil
		}
		c.onResults = true
		v := o.sheet.v
		if row := v.rowOff + y - cg.res.y - 2; y-cg.res.y >= 2 && row < v.rowCount() {
			v.row = row
		}
		for _, s := range m.slots(v, cg.res.w) {
			if x-cg.res.x >= s.x && x-cg.res.x < s.x+s.w {
				v.col = s.c
			}
		}
	}
	return nil
}

// consoleWheel desplaza el editor o la rejilla de resultados.
func (m *Model) consoleWheel(g geom, y, d int, side bool) tea.Cmd {
	c := m.console
	cg := consoleLayout(g.main)
	if y < cg.ruleY {
		c.ta.moveRow(d)
		return nil
	}
	o := c.output()
	if o == nil || o.sheet == nil {
		return nil
	}
	v := o.sheet.v
	if side {
		v.col = min(max(v.col+d, 0), len(v.schema.Columns)-1)
		return nil
	}
	v.row += d
	if v.row >= v.rowCount()-cg.res.h {
		return o.sheet.more()
	}
	return nil
}
