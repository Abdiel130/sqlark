// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package dbview

import (
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/Abdiel130/sqlark/internal/data"
	"github.com/Abdiel130/sqlark/internal/driver"
)

// --- Rejilla de resultados ---------------------------------------------------

// sheet muestra filas que no son de una tabla (el resultado de la consola o
// la vista previa de una escritura) con la misma rejilla de los datos, de
// solo lectura. Las filas llegan por partes desde un cursor: se piden más al
// acercarse al final, en segundo plano, hasta maxSheetRows.
type sheet struct {
	v      *tableView
	cursor *data.Cursor
	// stop termina la consulta del cursor (su contexto) al soltarlo.
	stop func()
	// loading: hay una lectura en camino. stopped: se dejó de leer antes
	// del final (límite, o se soltó el cursor para otra consulta).
	loading bool
	stopped bool
	err     error
}

const (
	// sheetPage son las filas de cada lectura.
	sheetPage = 500
	// maxSheetRows es lo más que se guarda en memoria de un resultado.
	maxSheetRows = 100_000
)

// sheetMsg trae la siguiente parte de las filas de una rejilla.
type sheetMsg struct {
	s    *sheet
	rows [][]Value
	err  error
}

// newSheet arma la rejilla con sus columnas y las primeras filas. Si el
// cursor no terminó, se queda abierto para pedir más.
func newSheet(cols []Column, rows [][]Value, cur *data.Cursor, empty string, stop func()) *sheet {
	v := newTableView("", 0)
	v.sheet, v.empty = true, empty
	v.schema = &Schema{Columns: cols}
	more := cur != nil && !cur.Done()
	v.res = &Result{Rows: rows, Total: -1, More: more}
	v.measure()
	s := &sheet{v: v, cursor: cur, stop: stop}
	if !more {
		s.close()
	}
	return s
}

// close cierra el cursor y termina su consulta.
func (s *sheet) close() {
	if s.cursor != nil {
		_ = s.cursor.Close()
		s.cursor = nil
	}
	if s.stop != nil {
		s.stop()
		s.stop = nil
	}
}

// resultColumns traduce las columnas de un resultado a las de la rejilla.
func resultColumns(cols []driver.ResultColumn) []Column {
	out := make([]Column, len(cols))
	for i, c := range cols {
		out[i] = Column{Name: c.Name, Type: c.Type, Kind: KindOf(c.Family), Nullable: true}
	}
	return out
}

// fetchFirst lee la primera parte de un cursor (dentro de la tarea que lo
// abrió, para que la rejilla llegue con filas).
func fetchFirst(cur *data.Cursor) ([][]Value, error) {
	if cur == nil {
		return nil, nil
	}
	return cur.Fetch(sheetPage)
}

// more pide la siguiente parte si el cursor sigue abierto.
func (s *sheet) more() tea.Cmd {
	if s == nil || s.cursor == nil || s.loading || !s.v.res.More {
		return nil
	}
	s.loading = true
	cur := s.cursor
	n := min(sheetPage, maxSheetRows-len(s.v.res.Rows))
	return func() tea.Msg {
		rows, err := cur.Fetch(n)
		return sheetMsg{s: s, rows: rows, err: err}
	}
}

// onMore agrega las filas que llegaron.
func (s *sheet) onMore(msg sheetMsg) {
	s.loading = false
	if s.cursor == nil {
		return // se soltó mientras leía
	}
	res := s.v.res
	res.Rows = append(res.Rows, msg.rows...)
	if len(res.Rows) <= 300 {
		s.v.measure()
	}
	switch {
	case msg.err != nil:
		s.err = msg.err
		s.release()
	case s.cursor.Done():
		res.More = false
		s.close()
	case len(res.Rows) >= maxSheetRows:
		s.release()
	}
}

// release cierra el cursor: lo leído se queda y se avisa que hay más.
func (s *sheet) release() {
	if s == nil || s.cursor == nil {
		return
	}
	s.close()
	if s.v.res.More {
		s.stopped = true
		s.v.res.More = false
	}
}

// countText dice cuántas filas hay: «1 234», «500+» mientras se leen, o
// «100 000 (se dejó de leer)».
func (s *sheet) countText() string {
	n := len(s.v.res.Rows)
	switch {
	case s.v.res.More:
		return grouped(n) + "+ filas"
	case s.stopped:
		return grouped(n) + " filas leídas (hay más)"
	case n == 1:
		return "1 fila"
	}
	return grouped(n) + " filas"
}

// keep mantiene el cursor de la rejilla a la vista en r.
func (m *Model) keepSheet(s *sheet, r rect) {
	v := s.v
	n := v.rowCount()
	v.row = min(max(v.row, 0), max(n-1, 0))
	v.col = min(max(v.col, 0), max(len(v.schema.Columns)-1, 0))
	rh := max(r.h-2, 1)
	if v.row < v.rowOff {
		v.rowOff = v.row
	}
	if v.row >= v.rowOff+rh {
		v.rowOff = v.row - rh + 1
	}
	v.rowOff = max(min(v.rowOff, n-rh), 0)
	m.fitCols(v, r.w)
}

// sheetKey mueve el cursor de la rejilla; devuelve false si la tecla no es
// de aquí. page son las filas que se ven.
func (m *Model) sheetKey(s *sheet, key string, page int) (tea.Cmd, bool) {
	v := s.v
	cols := len(v.schema.Columns)
	near := func() tea.Cmd {
		if v.row >= v.rowCount()-page {
			return s.more()
		}
		return nil
	}
	switch key {
	case "up", "k":
		v.row--
	case "down", "j":
		v.row++
		return near(), true
	case "left", "h":
		v.col = max(v.col-1, 0)
	case "right", "l":
		v.col = min(v.col+1, cols-1)
	case "pgup", "ctrl+u":
		v.row -= page
	case "pgdown", "ctrl+d":
		v.row += page
		return near(), true
	case "home", "g":
		v.row = 0
	case "end", "G":
		v.row = v.rowCount() - 1
		return s.more(), true
	case "0":
		v.col = 0
	case "$":
		v.col = cols - 1
	case "+":
		v.adjust[v.col] += 4
	case "-":
		v.adjust[v.col] -= 4
	case "=":
		delete(v.adjust, v.col)
	case "c":
		if v.rowCount() > 0 {
			val, _ := v.cell(v.row, v.col)
			return m.copy(val.S, "valor de "+v.schema.Columns[v.col].Name), true
		}
	case "C":
		if v.rowCount() > 0 {
			return m.copy(m.rowTSV(v, v.row, nil), "fila completa"), true
		}
	default:
		return nil, false
	}
	return nil, true
}

// previewSheet arma la rejilla de una vista previa: en un UPDATE, cada
// columna que cambia sale dos veces (antes y después) con su color.
func (m *Model) previewSheet(p *data.Preview, rows [][]Value, stop func()) *sheet {
	cols := make([]Column, len(p.Columns))
	for i, c := range p.Columns {
		cols[i] = Column{Name: c.Name, Kind: KindOf(c.Family), Nullable: true}
		switch c.Role {
		case data.RoleKey:
			cols[i].Primary = true
		case data.RoleBefore:
			cols[i].Name += " antes"
		case data.RoleAfter:
			cols[i].Name += " después"
		}
	}
	empty := "Ninguna fila cumple la condición: no cambiaría nada"
	if p.Action == data.ActionInsert {
		empty = "No se insertaría ninguna fila"
	}
	s := newSheet(cols, rows, p.Cursor, empty, stop)
	roles := p.Columns
	t := m.th
	// En la tabla completa, la primera columna marca las filas afectadas:
	// las demás se apagan y las que se borran van en rojo.
	marked := len(roles) > 0 && roles[0].Role == data.RoleMark
	hit := t.Warn.Bold(true)
	if p.Action == data.ActionDelete {
		hit = t.Danger.Bold(true)
	}
	s.v.paint = func(r, c int, val Value) (lipgloss.Style, bool) {
		if c >= len(roles) {
			return lipgloss.Style{}, false
		}
		if marked {
			rows := s.v.res.Rows
			switch {
			case r >= len(rows) || len(rows[r]) == 0:
			case rows[r][0].S == "":
				return t.Faint, true
			case c == 0:
				return hit, true
			case p.Action == data.ActionDelete:
				return t.Danger, true
			}
		}
		if val.Null {
			return lipgloss.Style{}, false
		}
		switch roles[c].Role {
		case data.RoleBefore:
			return t.Danger, true
		case data.RoleAfter:
			return t.Success, true
		case data.RoleKey:
			return t.Muted, true
		}
		return lipgloss.Style{}, false
	}
	return s
}
