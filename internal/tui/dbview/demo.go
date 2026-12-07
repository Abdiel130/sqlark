// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package dbview

import (
	"context"
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Demostración: una base de hotel en memoria con datos inventados pero
// creíbles, para diseñar y probar la vista sin conectar a nada. Entiende un
// filtro sencillo (comparaciones unidas con and/or) y un orden por columnas,
// y guarda los cambios en memoria mientras la vista está abierta.

// DemoSource es la fuente de demostración.
type DemoSource struct {
	// Latency simula lo que tarda el servidor en responder.
	Latency time.Duration

	mu     sync.Mutex
	defs   []*demoTable
	rows   map[string][][]Value
	nextID map[string]int
}

type demoTable struct {
	Table
	cols []Column
	gen  func(r *rand.Rand, i int, ctx *demoCtx) []Value
	n    int
}

// demoCtx da a los generadores el número de filas de las tablas a las que
// apuntan, para que las llaves foráneas existan.
type demoCtx struct{ n map[string]int }

// NewDemoSource crea la fuente de demostración.
func NewDemoSource(latency time.Duration) *DemoSource {
	s := &DemoSource{Latency: latency, rows: map[string][][]Value{}, nextID: map[string]int{}}
	s.defs = demoSchema()
	return s
}

func (s *DemoSource) wait(ctx context.Context) error {
	if s.Latency <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(s.Latency)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (s *DemoSource) def(name string) *demoTable {
	for _, d := range s.defs {
		if d.Name == name {
			return d
		}
	}
	return nil
}

// data genera (una sola vez) las filas de la tabla.
func (s *DemoSource) data(d *demoTable) [][]Value {
	if rows, ok := s.rows[d.Name]; ok {
		return rows
	}
	ctx := &demoCtx{n: map[string]int{}}
	for _, o := range s.defs {
		ctx.n[o.Name] = o.n
	}
	seed := uint64(0)
	for _, r := range d.Name {
		seed = seed*31 + uint64(r)
	}
	r := rand.New(rand.NewPCG(seed, 2026))
	rows := make([][]Value, 0, d.n)
	for i := range d.n {
		rows = append(rows, d.gen(r, i, ctx))
	}
	s.rows[d.Name] = rows
	s.nextID[d.Name] = d.n + 1
	return rows
}

// Tables lista las tablas y vistas.
func (s *DemoSource) Tables(ctx context.Context) ([]Table, error) {
	if err := s.wait(ctx); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Table, 0, len(s.defs))
	for _, d := range s.defs {
		t := d.Table
		t.Rows = d.n
		if rows, ok := s.rows[d.Name]; ok {
			t.Rows = len(rows)
		}
		out = append(out, t)
	}
	return out, nil
}

// Describe devuelve la estructura de una tabla.
func (s *DemoSource) Describe(ctx context.Context, table string) (*Schema, error) {
	if err := s.wait(ctx); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.def(table)
	if d == nil {
		return nil, fmt.Errorf("la tabla «%s» no existe", table)
	}
	sc := &Schema{Table: d.Table, Columns: slices.Clone(d.cols)}
	sc.Table.Rows = len(s.data(d))
	// Índices: la llave primaria, las únicas y las foráneas.
	var pk []string
	for _, c := range d.cols {
		if c.Primary {
			pk = append(pk, c.Name)
		}
	}
	if len(pk) > 0 {
		sc.Indexes = append(sc.Indexes, Index{Name: "PRIMARY", Columns: pk, Unique: true, Primary: true, Method: "BTREE"})
	}
	for _, c := range d.cols {
		switch {
		case c.Unique:
			sc.Indexes = append(sc.Indexes, Index{Name: d.Name + "_" + c.Name + "_unique", Columns: []string{c.Name}, Unique: true, Method: "BTREE"})
		case c.Ref != nil:
			sc.Indexes = append(sc.Indexes, Index{Name: d.Name + "_" + c.Name + "_foreign", Columns: []string{c.Name}, Method: "BTREE"})
		}
		if c.Ref != nil {
			sc.Relations = append(sc.Relations, Relation{
				Name: d.Name + "_" + c.Name + "_foreign", Table: c.Ref.Table, Column: c.Name, RefCol: c.Ref.Column,
				OnDelete: "RESTRICT", OnUpdate: "CASCADE",
			})
		}
	}
	for _, o := range s.defs {
		for _, c := range o.cols {
			if c.Ref != nil && c.Ref.Table == d.Name {
				sc.Relations = append(sc.Relations, Relation{
					Name: o.Name + "_" + c.Name + "_foreign", Incoming: true, Table: o.Name, Column: c.Name, RefCol: c.Ref.Column,
					OnDelete: "RESTRICT", OnUpdate: "CASCADE",
				})
			}
		}
	}
	sc.DDL = demoDDL(d)
	rows := len(s.data(d))
	kind := "BASE TABLE"
	if d.View {
		kind = "VIEW"
	}
	sc.Info = [][2]string{
		{"Tipo", kind},
		{"Motor", "InnoDB"},
		{"Filas", strconv.Itoa(rows)},
		{"Datos", humanBytes(rows * (90 + 14*len(d.cols)))},
		{"Índices", humanBytes(rows * 24 * max(len(sc.Indexes), 1))},
		{"Siguiente id", strconv.Itoa(s.nextID[d.Name])},
		{"Cotejamiento", "utf8mb4_0900_ai_ci"},
		{"Creada", "2025-03-14 09:12:40"},
		{"Actualizada", "2026-12-04 08:41:03"},
		{"Comentario", d.Comment},
	}
	if d.View {
		sc.Info = [][2]string{{"Tipo", kind}, {"Filas", strconv.Itoa(rows)}, {"Comentario", d.Comment}}
	}
	return sc, nil
}

func humanBytes(n int) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f KiB", float64(n)/(1<<10))
	}
	return strconv.Itoa(n) + " B"
}

func demoDDL(d *demoTable) string {
	var b strings.Builder
	if d.View {
		fmt.Fprintf(&b, "CREATE VIEW `%s` AS\nSELECT\n", d.Name)
		for i, c := range d.cols {
			sep := ","
			if i == len(d.cols)-1 {
				sep = ""
			}
			fmt.Fprintf(&b, "  `%s`%s\n", c.Name, sep)
		}
		b.WriteString("FROM `reservaciones`\nGROUP BY 1;\n")
		return b.String()
	}
	fmt.Fprintf(&b, "CREATE TABLE `%s` (\n", d.Name)
	var lines []string
	var pk []string
	for _, c := range d.cols {
		l := fmt.Sprintf("  `%s` %s", c.Name, c.Type)
		if !c.Nullable {
			l += " NOT NULL"
		}
		if c.Auto {
			l += " AUTO_INCREMENT"
		}
		if c.HasDef {
			if c.Kind == KindNumber || c.Kind == KindBool || strings.HasPrefix(c.Default, "CURRENT_") {
				l += " DEFAULT " + c.Default
			} else {
				l += " DEFAULT '" + c.Default + "'"
			}
		}
		if c.Comment != "" {
			l += " COMMENT '" + c.Comment + "'"
		}
		lines = append(lines, l)
		if c.Primary {
			pk = append(pk, "`"+c.Name+"`")
		}
	}
	if len(pk) > 0 {
		lines = append(lines, "  PRIMARY KEY ("+strings.Join(pk, ", ")+")")
	}
	for _, c := range d.cols {
		if c.Unique {
			lines = append(lines, fmt.Sprintf("  UNIQUE KEY `%s_%s_unique` (`%s`)", d.Name, c.Name, c.Name))
		}
	}
	for _, c := range d.cols {
		if c.Ref != nil {
			lines = append(lines, fmt.Sprintf("  KEY `%s_%s_foreign` (`%s`)", d.Name, c.Name, c.Name))
		}
	}
	for _, c := range d.cols {
		if c.Ref != nil {
			lines = append(lines, fmt.Sprintf("  CONSTRAINT `%s_%s_foreign` FOREIGN KEY (`%s`) REFERENCES `%s` (`%s`) ON DELETE RESTRICT ON UPDATE CASCADE",
				d.Name, c.Name, c.Name, c.Ref.Table, c.Ref.Column))
		}
	}
	b.WriteString(strings.Join(lines, ",\n"))
	b.WriteString("\n) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci")
	if d.Comment != "" {
		b.WriteString(" COMMENT='" + d.Comment + "'")
	}
	b.WriteString(";\n")
	return b.String()
}

// Query filtra, ordena y pagina.
func (s *DemoSource) Query(ctx context.Context, q Query) (*Result, error) {
	start := time.Now()
	if err := s.wait(ctx); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.def(q.Table)
	if d == nil {
		return nil, fmt.Errorf("la tabla «%s» no existe", q.Table)
	}
	all := s.data(d)
	where, err := parseWhere(q.Where, d.cols)
	if err != nil {
		return nil, err
	}
	var rows [][]Value
	for _, r := range all {
		if where.match(r) {
			rows = append(rows, r)
		}
	}
	order, err := parseOrder(q.Order, d.cols)
	if err != nil {
		return nil, err
	}
	if len(order) > 0 {
		rows = slices.Clone(rows)
		slices.SortStableFunc(rows, func(a, b []Value) int {
			for _, o := range order {
				if c := compare(a[o.col], b[o.col], d.cols[o.col].Kind); c != 0 {
					if o.desc {
						return -c
					}
					return c
				}
			}
			return 0
		})
	}
	total := len(rows)
	lo := min(max(q.Offset, 0), total)
	hi := total
	if q.Limit > 0 {
		hi = min(lo+q.Limit, total)
	}
	page := make([][]Value, hi-lo)
	for i, r := range rows[lo:hi] {
		page[i] = slices.Clone(r)
	}
	return &Result{Rows: page, Total: total, More: hi < total, Elapsed: time.Since(start)}, nil
}

// Ident escribe el nombre tal cual: los de la demostración son simples.
func (s *DemoSource) Ident(name string) string { return name }

// Literal escribe un texto entre comillas simples.
func (s *DemoSource) Literal(v string) string { return "'" + strings.ReplaceAll(v, "'", "''") + "'" }

// Apply guarda los cambios en memoria.
func (s *DemoSource) Apply(ctx context.Context, table string, changes []Change) error {
	if err := s.wait(ctx); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.def(table)
	if d == nil {
		return fmt.Errorf("la tabla «%s» no existe", table)
	}
	if d.View {
		return fmt.Errorf("«%s» es una vista: no se puede modificar", table)
	}
	rows := s.data(d)
	var key []int
	for i, c := range d.cols {
		if c.Primary {
			key = append(key, i)
		}
	}
	find := func(k []Value) int {
		for i, r := range rows {
			ok := len(k) == len(key)
			for j, c := range key {
				if !ok || r[c] != k[j] {
					ok = false
					break
				}
			}
			if ok {
				return i
			}
		}
		return -1
	}
	for _, ch := range changes {
		switch ch.Kind {
		case ChangeEdit:
			i := find(ch.Key)
			if i < 0 {
				return fmt.Errorf("la fila ya no existe")
			}
			for name, v := range ch.Values {
				for j, c := range d.cols {
					if c.Name == name {
						if v.Null && !c.Nullable {
							return fmt.Errorf("«%s» no acepta NULL", name)
						}
						rows[i][j] = v
					}
				}
			}
		case ChangeDelete:
			i := find(ch.Key)
			if i < 0 {
				return fmt.Errorf("la fila ya no existe")
			}
			rows = slices.Delete(rows, i, i+1)
		case ChangeInsert:
			r := make([]Value, len(d.cols))
			for j, c := range d.cols {
				v, ok := ch.Values[c.Name]
				switch {
				case c.Auto && (!ok || v.S == ""):
					r[j] = V(strconv.Itoa(s.nextID[d.Name]))
					s.nextID[d.Name]++
				case ok:
					r[j] = v
				case c.HasDef:
					r[j] = V(c.Default)
					if strings.HasPrefix(c.Default, "CURRENT_") {
						r[j] = V(time.Now().Format("2006-01-02 15:04:05"))
					}
				case c.Nullable:
					r[j] = Null
				default:
					return fmt.Errorf("falta «%s»: no acepta NULL ni tiene valor por omisión", c.Name)
				}
			}
			rows = append(rows, r)
		}
	}
	s.rows[d.Name] = rows
	return nil
}

// --- Filtro y orden ----------------------------------------------------------

type cond struct {
	col  int
	op   string
	val  string
	list []string
	kind ValueKind
}

// whereExpr es una disyunción de conjunciones: (a and b) or (c).
type whereExpr [][]cond

func (w whereExpr) match(r []Value) bool {
	if len(w) == 0 {
		return true
	}
	for _, and := range w {
		ok := true
		for _, c := range and {
			if !c.match(r[c.col]) {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

func (c cond) match(v Value) bool {
	switch c.op {
	case "is null":
		return v.Null
	case "is not null":
		return !v.Null
	}
	if v.Null {
		return false
	}
	switch c.op {
	case "like":
		return like(strings.ToLower(v.S), strings.ToLower(c.val))
	case "not like":
		return !like(strings.ToLower(v.S), strings.ToLower(c.val))
	case "in":
		for _, x := range c.list {
			if compare(v, V(x), c.kind) == 0 {
				return true
			}
		}
		return false
	}
	cmp := compare(v, V(c.val), c.kind)
	switch c.op {
	case "=":
		return cmp == 0
	case "!=", "<>":
		return cmp != 0
	case ">":
		return cmp > 0
	case "<":
		return cmp < 0
	case ">=":
		return cmp >= 0
	case "<=":
		return cmp <= 0
	}
	return false
}

// compare ordena dos valores según la familia de la columna. NULL va primero.
func compare(a, b Value, k ValueKind) int {
	switch {
	case a.Null && b.Null:
		return 0
	case a.Null:
		return -1
	case b.Null:
		return 1
	}
	if k == KindNumber || k == KindBool {
		x, e1 := strconv.ParseFloat(a.S, 64)
		y, e2 := strconv.ParseFloat(b.S, 64)
		if e1 == nil && e2 == nil {
			switch {
			case x < y:
				return -1
			case x > y:
				return 1
			}
			return 0
		}
	}
	return strings.Compare(strings.ToLower(a.S), strings.ToLower(b.S))
}

// like compara con comodines % (cualquier texto) y _ (una letra).
func like(s, p string) bool {
	sr, pr := []rune(s), []rune(p)
	var rec func(i, j int) bool
	memo := map[[2]int]bool{}
	rec = func(i, j int) bool {
		k := [2]int{i, j}
		if v, ok := memo[k]; ok {
			return v
		}
		var ok bool
		switch {
		case j == len(pr):
			ok = i == len(sr)
		case pr[j] == '%':
			ok = rec(i, j+1) || (i < len(sr) && rec(i+1, j))
		case i < len(sr) && (pr[j] == '_' || pr[j] == sr[i]):
			ok = rec(i+1, j+1)
		}
		memo[k] = ok
		return ok
	}
	return rec(0, 0)
}

var whereOps = []string{"is not null", "is null", "not like", "like", " in ", ">=", "<=", "!=", "<>", "=", ">", "<"}

// parseWhere entiende comparaciones simples unidas con and/or:
//
//	estado = 'activa' and total > 1000 or notas is null
func parseWhere(src string, cols []Column) (whereExpr, error) {
	src = strings.TrimSpace(src)
	if src == "" {
		return nil, nil
	}
	var out whereExpr
	for _, part := range splitWord(src, "or") {
		var and []cond
		for _, raw := range splitWord(part, "and") {
			c, err := parseCond(raw, cols)
			if err != nil {
				return nil, err
			}
			and = append(and, c)
		}
		out = append(out, and)
	}
	return out, nil
}

// splitWord parte s por la palabra w (sin distinguir mayúsculas) fuera de comillas.
func splitWord(s, w string) []string {
	var out []string
	lower := strings.ToLower(s)
	quote := rune(0)
	last := 0
	for i, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '\'' || r == '"':
			quote = r
		case i > 0 && s[i-1] == ' ' && strings.HasPrefix(lower[i:], w+" "):
			out = append(out, s[last:i])
			last = i + len(w) + 1
		}
	}
	return append(out, s[last:])
}

func parseCond(raw string, cols []Column) (cond, error) {
	s := strings.TrimSpace(raw)
	lower := strings.ToLower(s)
	// El operador es el primero que aparece (en empate, el más largo): así
	// un valor que contiene «like» o «=» no confunde al filtro.
	best, op := -1, ""
	for _, o := range whereOps {
		i := strings.Index(lower, o)
		if i > 0 && (best < 0 || i < best || i == best && len(o) > len(op)) {
			best, op = i, o
		}
	}
	if i := best; i > 0 {
		name := strings.Trim(strings.TrimSpace(s[:i]), "`\"")
		col := -1
		for j, c := range cols {
			if strings.EqualFold(c.Name, name) {
				col = j
			}
		}
		if col < 0 {
			return cond{}, fmt.Errorf("la columna «%s» no existe", name)
		}
		c := cond{col: col, op: strings.TrimSpace(op), kind: cols[col].Kind}
		rest := strings.TrimSpace(s[i+len(op):])
		switch c.op {
		case "is null", "is not null":
			if rest != "" {
				return cond{}, fmt.Errorf("sobra «%s»", rest)
			}
		case "in":
			rest = strings.TrimSuffix(strings.TrimPrefix(rest, "("), ")")
			for _, x := range strings.Split(rest, ",") {
				c.list = append(c.list, unquote(strings.TrimSpace(x)))
			}
		default:
			if rest == "" {
				return cond{}, fmt.Errorf("falta el valor después de «%s»", c.op)
			}
			c.val = unquote(rest)
		}
		return c, nil
	}
	return cond{}, fmt.Errorf("no entiendo «%s»: usa columna = valor", s)
}

func unquote(s string) string {
	if len(s) >= 2 && (s[0] == '\'' || s[0] == '"') && s[len(s)-1] == s[0] {
		return s[1 : len(s)-1]
	}
	return s
}

type orderBy struct {
	col  int
	desc bool
}

func parseOrder(src string, cols []Column) ([]orderBy, error) {
	var out []orderBy
	for _, part := range strings.Split(src, ",") {
		f := strings.Fields(part)
		if len(f) == 0 {
			continue
		}
		name := strings.Trim(f[0], "`\"")
		col := -1
		for j, c := range cols {
			if strings.EqualFold(c.Name, name) {
				col = j
			}
		}
		if col < 0 {
			return nil, fmt.Errorf("no se puede ordenar: la columna «%s» no existe", name)
		}
		desc := len(f) > 1 && strings.EqualFold(f[1], "desc")
		out = append(out, orderBy{col: col, desc: desc})
	}
	return out, nil
}

// --- Esquema de ejemplo ------------------------------------------------------

var (
	demoNames   = []string{"Ana", "Luis", "María", "José", "Lucía", "Carlos", "Fernanda", "Jorge", "Valeria", "Miguel", "Sofía", "Diego", "Camila", "Andrés", "Paola", "Ricardo", "Daniela", "Héctor", "Regina", "Emilio", "Ximena", "Óscar", "Renata", "Iván"}
	demoLast    = []string{"García", "Hernández", "López", "Martínez", "González", "Pérez", "Rodríguez", "Sánchez", "Ramírez", "Torres", "Flores", "Rivera", "Gómez", "Díaz", "Cruz", "Morales", "Reyes", "Jiménez", "Ortiz", "Castillo", "Vargas", "Mendoza"}
	demoCountry = []string{"MX", "MX", "MX", "MX", "US", "CA", "ES", "CO", "AR", "FR"}
	demoProd    = []string{"Agua mineral", "Refresco", "Cerveza", "Botana", "Chocolate", "Café americano", "Desayuno buffet", "Lavandería", "Toalla extra", "Kit de aseo", "Vino tinto", "Papas", "Jugo de naranja", "Sándwich"}
	demoActions = []string{"crear", "editar", "borrar", "check-in", "check-out", "cobro", "corte", "login"}
)

func pick[T any](r *rand.Rand, xs []T) T { return xs[r.IntN(len(xs))] }

func id(i int) Value { return V(strconv.Itoa(i + 1)) }

func fk(r *rand.Rand, ctx *demoCtx, table string) Value {
	return V(strconv.Itoa(1 + r.IntN(max(ctx.n[table], 1))))
}

func money(r *rand.Rand, lo, hi int) Value {
	c := lo*100 + r.IntN((hi-lo)*100+1)
	return V(fmt.Sprintf("%d.%02d", c/100, c%100))
}

var demoEpoch = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func day(r *rand.Rand, span int) time.Time {
	return demoEpoch.AddDate(0, 0, r.IntN(span))
}

func dt(t time.Time) Value   { return V(t.Format("2006-01-02 15:04:05")) }
func date(t time.Time) Value { return V(t.Format("2006-01-02")) }

func maybe(r *rand.Rand, p float64, v Value) Value {
	if r.Float64() < p {
		return Null
	}
	return v
}

func boolv(b bool) Value {
	if b {
		return V("1")
	}
	return V("0")
}

func pk(name string) Column {
	return Column{Name: name, Type: "bigint unsigned", Kind: KindNumber, Primary: true, Auto: true}
}

func fkCol(name, table string) Column {
	return Column{Name: name, Type: "bigint unsigned", Kind: KindNumber, Ref: &Ref{Table: table, Column: "id"}}
}

func col(name, typ string, k ValueKind) Column { return Column{Name: name, Type: typ, Kind: k} }

func nullable(c Column) Column { c.Nullable = true; return c }

func def(c Column, v string) Column { c.Default, c.HasDef = v, true; return c }

func enum(name string, opts ...string) Column {
	return Column{Name: name, Type: "enum('" + strings.Join(opts, "','") + "')", Kind: KindEnum, Enum: opts}
}

func timestamps() []Column {
	return []Column{
		def(col("creado", "timestamp", KindTime), "CURRENT_TIMESTAMP"),
		nullable(col("actualizado", "timestamp", KindTime)),
	}
}

func demoSchema() []*demoTable {
	return []*demoTable{
		{
			Table: Table{Name: "reservaciones", Comment: "Reservaciones y estancias"}, n: 1248,
			cols: append([]Column{
				pk("id"),
				func() Column { c := col("folio", "varchar(12)", KindText); c.Unique = true; return c }(),
				fkCol("huesped_id", "huespedes"), fkCol("habitacion_id", "habitaciones"),
				col("llegada", "date", KindTime), col("salida", "date", KindTime),
				def(col("adultos", "tinyint unsigned", KindNumber), "1"), def(col("ninos", "tinyint unsigned", KindNumber), "0"),
				def(enum("estado", "pendiente", "confirmada", "hospedado", "cerrada", "cancelada"), "pendiente"),
				enum("canal", "directo", "telefono", "booking", "expedia"),
				col("total", "decimal(10,2)", KindNumber), def(col("pagado", "decimal(10,2)", KindNumber), "0.00"),
				nullable(col("notas", "text", KindText)),
			}, timestamps()...),
			gen: func(r *rand.Rand, i int, ctx *demoCtx) []Value {
				in := day(r, 340)
				nights := 1 + r.IntN(6)
				total := 950 * nights * (1 + r.IntN(3))
				st := pick(r, []string{"pendiente", "confirmada", "confirmada", "hospedado", "cerrada", "cerrada", "cerrada", "cancelada"})
				paid := V("0.00")
				if st == "cerrada" || st == "hospedado" {
					paid = V(fmt.Sprintf("%d.00", total))
				}
				return []Value{
					id(i), V(fmt.Sprintf("R-%06d", 104000+i*7)), fk(r, ctx, "huespedes"), fk(r, ctx, "habitaciones"),
					date(in), date(in.AddDate(0, 0, nights)), V(strconv.Itoa(1 + r.IntN(3))), V(strconv.Itoa(r.IntN(3))),
					V(st), V(pick(r, []string{"directo", "directo", "telefono", "booking", "expedia"})),
					V(fmt.Sprintf("%d.00", total)), paid,
					maybe(r, 0.8, V(pick(r, []string{"Llega tarde", "Cuna en la habitación", "Aniversario", "Factura a empresa", "Piso alto, por favor"}))),
					dt(in.Add(-time.Duration(r.IntN(30*24)) * time.Hour)), maybe(r, 0.4, dt(in.Add(time.Duration(r.IntN(48))*time.Hour))),
				}
			},
		},
		{
			Table: Table{Name: "huespedes", Comment: "Datos de contacto de los huéspedes"}, n: 842,
			cols: append([]Column{
				pk("id"), col("nombre", "varchar(80)", KindText), col("apellidos", "varchar(120)", KindText),
				func() Column { c := nullable(col("email", "varchar(160)", KindText)); c.Unique = true; return c }(),
				nullable(col("telefono", "varchar(20)", KindText)), def(col("pais", "char(2)", KindText), "MX"),
				nullable(col("documento", "varchar(30)", KindText)), def(col("vip", "tinyint(1)", KindBool), "0"),
				nullable(col("notas", "text", KindText)),
			}, timestamps()...),
			gen: func(r *rand.Rand, i int, _ *demoCtx) []Value {
				n, a := pick(r, demoNames), pick(r, demoLast)+" "+pick(r, demoLast)
				mail := strings.ToLower(strings.NewReplacer("á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u", "Ó", "o").Replace(n)) +
					"." + strconv.Itoa(i+10) + "@correo.mx"
				return []Value{
					id(i), V(n), V(a), maybe(r, 0.1, V(mail)), maybe(r, 0.15, V(fmt.Sprintf("+52 %03d %03d %04d", 200+r.IntN(800), r.IntN(1000), r.IntN(10000)))),
					V(pick(r, demoCountry)), maybe(r, 0.3, V(fmt.Sprintf("INE%010d", r.IntN(1e9)))), boolv(r.IntN(9) == 0),
					maybe(r, 0.85, V(pick(r, []string{"Alergia a nueces", "Cliente frecuente", "Prefiere planta baja", "Pide factura siempre"}))),
					dt(day(r, 300)), maybe(r, 0.5, dt(day(r, 330))),
				}
			},
		},
		{
			Table: Table{Name: "habitaciones", Comment: "Inventario de habitaciones"}, n: 64,
			cols: []Column{
				pk("id"), func() Column { c := col("numero", "varchar(6)", KindText); c.Unique = true; return c }(),
				col("piso", "tinyint unsigned", KindNumber), fkCol("tipo_id", "tipos_habitacion"),
				def(enum("estado", "libre", "ocupada", "limpieza", "mantenimiento"), "libre"),
				def(col("camas", "tinyint unsigned", KindNumber), "1"), def(col("vista_mar", "tinyint(1)", KindBool), "0"),
				nullable(col("actualizada", "datetime", KindTime)),
			},
			gen: func(r *rand.Rand, i int, ctx *demoCtx) []Value {
				floor := 1 + i/16
				return []Value{
					id(i), V(fmt.Sprintf("%d%02d", floor, i%16+1)), V(strconv.Itoa(floor)), fk(r, ctx, "tipos_habitacion"),
					V(pick(r, []string{"libre", "libre", "ocupada", "ocupada", "ocupada", "limpieza", "mantenimiento"})),
					V(strconv.Itoa(1 + r.IntN(2))), boolv(floor >= 3 && r.IntN(2) == 0), maybe(r, 0.2, dt(day(r, 337))),
				}
			},
		},
		{
			Table: Table{Name: "tipos_habitacion", Comment: "Catálogo de tipos y capacidad"}, n: 6,
			cols: []Column{
				pk("id"), col("nombre", "varchar(40)", KindText), col("capacidad", "tinyint unsigned", KindNumber),
				col("tarifa_base", "decimal(10,2)", KindNumber), nullable(col("descripcion", "text", KindText)),
			},
			gen: func(_ *rand.Rand, i int, _ *demoCtx) []Value {
				n := []string{"Sencilla", "Doble", "Doble superior", "Junior suite", "Suite", "Suite presidencial"}[i]
				return []Value{id(i), V(n), V(strconv.Itoa(1 + i/2*2 + 1)), V(fmt.Sprintf("%d.00", 950+i*450)),
					V("Habitación " + strings.ToLower(n) + " con baño completo, aire acondicionado y wifi.")}
			},
		},
		{
			Table: Table{Name: "tarifas", Comment: "Tarifas por tipo de habitación"}, n: 28,
			cols: []Column{
				pk("id"), fkCol("tipo_id", "tipos_habitacion"), col("nombre", "varchar(60)", KindText),
				col("precio", "decimal(10,2)", KindNumber), def(col("con_factura", "tinyint(1)", KindBool), "0"),
				col("vigente_desde", "date", KindTime), nullable(col("vigente_hasta", "date", KindTime)),
			},
			gen: func(r *rand.Rand, i int, ctx *demoCtx) []Value {
				from := day(r, 200)
				return []Value{id(i), fk(r, ctx, "tipos_habitacion"),
					V(pick(r, []string{"Rack", "Fin de semana", "Corporativa", "Temporada alta", "Promoción", "Larga estancia"})),
					money(r, 700, 4200), boolv(r.IntN(2) == 0), date(from), maybe(r, 0.5, date(from.AddDate(0, 3, 0)))}
			},
		},
		{
			Table: Table{Name: "pagos", Comment: "Pagos recibidos por reservación"}, n: 2104,
			cols: append([]Column{
				pk("id"), fkCol("reservacion_id", "reservaciones"),
				enum("metodo", "efectivo", "tarjeta", "transferencia"), col("importe", "decimal(10,2)", KindNumber),
				nullable(col("referencia", "varchar(40)", KindText)), fkCol("cobrado_por", "usuarios"),
			}, timestamps()...),
			gen: func(r *rand.Rand, i int, ctx *demoCtx) []Value {
				m := pick(r, []string{"efectivo", "tarjeta", "tarjeta", "transferencia"})
				ref := Null
				if m != "efectivo" {
					ref = V(fmt.Sprintf("%s-%08d", strings.ToUpper(m[:3]), r.IntN(1e8)))
				}
				return []Value{id(i), fk(r, ctx, "reservaciones"), V(m), money(r, 300, 9000), ref, fk(r, ctx, "usuarios"),
					dt(day(r, 337).Add(time.Duration(r.IntN(24*60)) * time.Minute)), Null}
			},
		},
		{
			Table: Table{Name: "usuarios", Comment: "Personal con acceso al sistema"}, n: 14,
			cols: []Column{
				pk("id"), func() Column { c := col("usuario", "varchar(30)", KindText); c.Unique = true; return c }(),
				col("nombre", "varchar(120)", KindText),
				enum("rol", "admin", "recepcion", "limpieza", "gerencia"), def(col("activo", "tinyint(1)", KindBool), "1"),
				nullable(col("ultimo_acceso", "datetime", KindTime)),
			},
			gen: func(r *rand.Rand, i int, _ *demoCtx) []Value {
				n, a := pick(r, demoNames), pick(r, demoLast)
				u := strings.ToLower(strings.NewReplacer("á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u", "Ó", "o").Replace(n[:1] + a))
				return []Value{id(i), V(u + strconv.Itoa(i)), V(n + " " + a),
					V(pick(r, []string{"recepcion", "recepcion", "limpieza", "limpieza", "gerencia", "admin"})),
					boolv(r.IntN(6) != 0), maybe(r, 0.1, dt(day(r, 337)))}
			},
		},
		{
			Table: Table{Name: "cortes", Comment: "Cortes de caja por turno"}, n: 410,
			cols: []Column{
				pk("id"), enum("turno", "matutino", "vespertino", "nocturno"), fkCol("usuario_id", "usuarios"),
				col("abierto", "datetime", KindTime), nullable(col("cerrado", "datetime", KindTime)),
				col("efectivo", "decimal(10,2)", KindNumber), col("tarjeta", "decimal(10,2)", KindNumber),
				def(col("diferencia", "decimal(10,2)", KindNumber), "0.00"),
			},
			gen: func(r *rand.Rand, i int, ctx *demoCtx) []Value {
				t := demoEpoch.Add(time.Duration(i*8) * time.Hour)
				diff := V("0.00")
				if r.IntN(7) == 0 {
					diff = V(fmt.Sprintf("-%d.%02d", r.IntN(300), r.IntN(100)))
				}
				return []Value{id(i), V([]string{"matutino", "vespertino", "nocturno"}[i%3]), fk(r, ctx, "usuarios"),
					dt(t), maybe(r, 0.02, dt(t.Add(8*time.Hour))), money(r, 2000, 30000), money(r, 1000, 45000), diff}
			},
		},
		{
			Table: Table{Name: "productos", Comment: "Minibar y servicios"}, n: 42,
			cols: []Column{
				pk("id"), func() Column { c := col("sku", "varchar(20)", KindText); c.Unique = true; return c }(),
				col("nombre", "varchar(80)", KindText), enum("categoria", "minibar", "alimentos", "servicios"),
				col("precio", "decimal(10,2)", KindNumber), def(col("existencia", "int", KindNumber), "0"),
			},
			gen: func(r *rand.Rand, i int, _ *demoCtx) []Value {
				return []Value{id(i), V(fmt.Sprintf("SKU-%04d", 1000+i*3)), V(pick(r, demoProd)),
					V(pick(r, []string{"minibar", "alimentos", "servicios"})), money(r, 20, 450), V(strconv.Itoa(r.IntN(120)))}
			},
		},
		{
			Table: Table{Name: "consumos", Comment: "Cargos a la habitación"}, n: 3480,
			cols: []Column{
				pk("id"), fkCol("reservacion_id", "reservaciones"), fkCol("producto_id", "productos"),
				def(col("cantidad", "smallint unsigned", KindNumber), "1"), col("importe", "decimal(10,2)", KindNumber),
				def(col("creado", "timestamp", KindTime), "CURRENT_TIMESTAMP"),
			},
			gen: func(r *rand.Rand, i int, ctx *demoCtx) []Value {
				return []Value{id(i), fk(r, ctx, "reservaciones"), fk(r, ctx, "productos"), V(strconv.Itoa(1 + r.IntN(4))),
					money(r, 20, 1800), dt(day(r, 337).Add(time.Duration(r.IntN(24*60)) * time.Minute))}
			},
		},
		{
			Table: Table{Name: "limpiezas", Comment: "Registro de limpieza por habitación"}, n: 918,
			cols: []Column{
				pk("id"), fkCol("habitacion_id", "habitaciones"), fkCol("usuario_id", "usuarios"),
				col("inicio", "datetime", KindTime), nullable(col("fin", "datetime", KindTime)),
				nullable(col("observaciones", "varchar(255)", KindText)),
			},
			gen: func(r *rand.Rand, i int, ctx *demoCtx) []Value {
				t := day(r, 337).Add(time.Duration(8*60+r.IntN(8*60)) * time.Minute)
				return []Value{id(i), fk(r, ctx, "habitaciones"), fk(r, ctx, "usuarios"), dt(t),
					maybe(r, 0.05, dt(t.Add(time.Duration(20+r.IntN(40))*time.Minute))),
					maybe(r, 0.8, V(pick(r, []string{"Falta foco en el baño", "Se repuso minibar", "Control de TV sin pilas", "Manchas en alfombra"})))}
			},
		},
		{
			Table: Table{Name: "facturas", Comment: "Facturas emitidas"}, n: 596,
			cols: []Column{
				pk("id"), fkCol("reservacion_id", "reservaciones"), col("rfc", "varchar(13)", KindText),
				col("razon_social", "varchar(200)", KindText), def(col("uso_cfdi", "char(4)", KindText), "G03"),
				col("total", "decimal(10,2)", KindNumber), nullable(col("uuid", "char(36)", KindText)),
				def(col("timbrada", "tinyint(1)", KindBool), "0"), def(col("creada", "timestamp", KindTime), "CURRENT_TIMESTAMP"),
			},
			gen: func(r *rand.Rand, i int, ctx *demoCtx) []Value {
				ok := r.IntN(10) != 0
				uuid := Null
				if ok {
					uuid = V(fmt.Sprintf("%08x-%04x-4%03x-a%03x-%012x", r.Uint32(), r.IntN(1<<16), r.IntN(1<<12), r.IntN(1<<12), r.Uint64()&(1<<48-1)))
				}
				return []Value{id(i), fk(r, ctx, "reservaciones"),
					V(fmt.Sprintf("%s%06d%s", strings.ToUpper(pick(r, []string{"ABC", "GOM", "HER", "TRA", "SER"})), r.IntN(1e6), "A1B")),
					V(pick(r, []string{"Servicios Turísticos del Golfo SA de CV", "Constructora Peninsular SA", "Juan Pérez López", "Logística Express SC", "Grupo Comercial Maya"})),
					V(pick(r, []string{"G03", "G03", "P01", "S01"})), money(r, 800, 25000), uuid, boolv(ok), dt(day(r, 337))}
			},
		},
		{
			Table: Table{Name: "bitacora", Comment: "Quién hizo qué y cuándo"}, n: 15230,
			cols: []Column{
				pk("id"), nullable(fkCol("usuario_id", "usuarios")), col("accion", "varchar(20)", KindText),
				col("tabla", "varchar(40)", KindText), nullable(col("registro_id", "bigint unsigned", KindNumber)),
				nullable(col("detalle", "json", KindJSON)), def(col("creado", "timestamp", KindTime), "CURRENT_TIMESTAMP"),
			},
			gen: func(r *rand.Rand, i int, ctx *demoCtx) []Value {
				a := pick(r, demoActions)
				tbl := pick(r, []string{"reservaciones", "pagos", "huespedes", "habitaciones", "cortes"})
				return []Value{id(i), maybe(r, 0.05, fk(r, ctx, "usuarios")), V(a), V(tbl), V(strconv.Itoa(1 + r.IntN(1200))),
					maybe(r, 0.3, V(fmt.Sprintf(`{"ip":"10.0.0.%d","campo":"estado","antes":"pendiente","despues":"confirmada"}`, r.IntN(255)))),
					dt(demoEpoch.Add(time.Duration(i*31) * time.Minute))}
			},
		},
		{
			Table: Table{Name: "configuracion", Comment: "Parámetros del sistema"}, n: 12,
			cols: []Column{
				func() Column { c := col("clave", "varchar(60)", KindText); c.Primary = true; return c }(),
				col("valor", "text", KindText), nullable(col("actualizado", "timestamp", KindTime)),
			},
			gen: func(r *rand.Rand, i int, _ *demoCtx) []Value {
				kv := [][2]string{{"hotel.nombre", "Hotel Plazas"}, {"hotel.rfc", "HPL010203AB1"}, {"checkin.hora", "15:00"},
					{"checkout.hora", "12:00"}, {"iva", "16"}, {"ish", "3"}, {"moneda", "MXN"}, {"ticket.pie", "¡Gracias por su visita!"},
					{"corte.turnos", "3"}, {"factura.serie", "A"}, {"limpieza.minutos", "35"}, {"tema", "alba"}}[i]
				return []Value{V(kv[0]), V(kv[1]), maybe(r, 0.3, dt(day(r, 337)))}
			},
		},
		{
			Table: Table{Name: "ajustes", Comment: "Configuración general del hotel (una sola fila)"}, n: 1,
			cols: []Column{
				pk("id"), col("nombre_hotel", "varchar(120)", KindText), col("razon_social", "varchar(200)", KindText),
				col("rfc", "varchar(13)", KindText), col("direccion", "varchar(255)", KindText),
				nullable(col("telefono", "varchar(20)", KindText)), nullable(col("email", "varchar(160)", KindText)),
				def(col("hora_checkin", "time", KindTime), "15:00:00"), def(col("hora_checkout", "time", KindTime), "12:00:00"),
				def(col("iva", "decimal(5,2)", KindNumber), "16.00"), def(col("ish", "decimal(5,2)", KindNumber), "3.00"),
				def(enum("moneda", "MXN", "USD"), "MXN"), def(col("zona_horaria", "varchar(40)", KindText), "America/Mexico_City"),
				nullable(col("ticket_encabezado", "text", KindText)), nullable(col("ticket_pie", "text", KindText)),
				def(col("factura_serie", "varchar(5)", KindText), "A"), def(col("factura_folio", "int unsigned", KindNumber), "1"),
				nullable(col("logo_url", "varchar(255)", KindText)), def(col("limpieza_minutos", "smallint unsigned", KindNumber), "35"),
				def(col("permite_sobreventa", "tinyint(1)", KindBool), "0"), def(col("tarifa_con_factura", "tinyint(1)", KindBool), "1"),
				nullable(col("opciones", "json", KindJSON)), nullable(col("actualizado", "timestamp", KindTime)),
			},
			gen: func(_ *rand.Rand, _ int, _ *demoCtx) []Value {
				return []Value{
					V("1"), V("Hotel Plazas"), V("Operadora Hotelera Plazas SA de CV"), V("OHP0102031A2"),
					V("Av. Reforma 1250, Col. Centro, CP 97000, Mérida, Yucatán"), V("+52 999 123 4567"), V("recepcion@hotelplazas.mx"),
					V("15:00:00"), V("12:00:00"), V("16.00"), V("3.00"), V("MXN"), V("America/Merida"),
					V("HOTEL PLAZAS\nAv. Reforma 1250, Mérida\nRFC OHP0102031A2"), V("¡Gracias por su visita! Lo esperamos pronto."),
					V("A"), V("18342"), Null, V("35"), V("0"), V("1"),
					V(`{"recordatorio_checkout":true,"minutos_tolerancia":30,"impresora":"termica-80mm","copias_ticket":2}`),
					V("2026-11-28 18:22:07"),
				}
			},
		},
		{
			Table: Table{Name: "importaciones", Comment: "Registro crudo de importaciones (sin llave primaria)"}, n: 30,
			cols: []Column{
				col("archivo", "varchar(120)", KindText), col("filas", "int", KindNumber), nullable(col("error", "text", KindText)),
				col("cuando", "datetime", KindTime),
			},
			gen: func(r *rand.Rand, i int, _ *demoCtx) []Value {
				return []Value{V(fmt.Sprintf("reservas_%02d.csv", i+1)), V(strconv.Itoa(r.IntN(400))),
					maybe(r, 0.85, V("línea 12: fecha inválida")), dt(day(r, 337))}
			},
		},
		{
			Table: Table{Name: "v_ocupacion_diaria", View: true, Comment: "Ocupación por día"}, n: 90,
			cols: []Column{
				col("fecha", "date", KindTime), col("ocupadas", "bigint", KindNumber), col("libres", "bigint", KindNumber),
				col("porcentaje", "decimal(5,2)", KindNumber),
			},
			gen: func(r *rand.Rand, i int, _ *demoCtx) []Value {
				occ := 20 + r.IntN(44)
				return []Value{date(demoEpoch.AddDate(0, 0, 250+i)), V(strconv.Itoa(occ)), V(strconv.Itoa(64 - occ)),
					V(fmt.Sprintf("%.2f", float64(occ)*100/64))}
			},
		},
		{
			Table: Table{Name: "v_ingresos_mes", View: true, Comment: "Ingresos por mes y canal"}, n: 12,
			cols: []Column{
				col("mes", "char(7)", KindText), col("directo", "decimal(12,2)", KindNumber), col("ota", "decimal(12,2)", KindNumber),
				col("total", "decimal(12,2)", KindNumber),
			},
			gen: func(r *rand.Rand, i int, _ *demoCtx) []Value {
				d, o := 180000+r.IntN(250000), 90000+r.IntN(160000)
				return []Value{V(fmt.Sprintf("2026-%02d", i+1)), V(fmt.Sprintf("%d.00", d)), V(fmt.Sprintf("%d.00", o)), V(fmt.Sprintf("%d.00", d+o))}
			},
		},
	}
}
