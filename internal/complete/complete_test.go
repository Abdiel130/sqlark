// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package complete

import (
	"slices"
	"strings"
	"testing"

	"github.com/Abdiel130/sqlark/internal/driver"
)

var testSyntax = driver.Syntax{Backtick: true, Backslash: true, HashComment: true}

func testCatalog() *MemCatalog {
	c := NewMemCatalog()
	c.SetTables([]Table{{Name: "users"}, {Name: "orders"}, {Name: "order_items"}, {Name: "active_users", View: true}})
	c.SetSchema("users", &Schema{
		Columns: []Column{
			{Name: "id", Type: "int", Primary: true, Auto: true},
			{Name: "name", Type: "varchar(80)"},
			{Name: "email", Type: "varchar(120)", Nullable: true},
			{Name: "status", Type: "enum('active','banned')", Enum: []string{"active", "banned"}},
			{Name: "is_admin", Type: "tinyint(1)", Bool: true},
		},
		Links: []Link{{Column: "user_id", Table: "orders", RefColumn: "id", Incoming: true}},
	})
	c.SetSchema("orders", &Schema{
		Columns: []Column{
			{Name: "id", Type: "int", Primary: true, Auto: true},
			{Name: "user_id", Type: "int"},
			{Name: "total", Type: "decimal(10,2)"},
			{Name: "created_at", Type: "datetime"},
		},
		Links: []Link{{Column: "user_id", Table: "users", RefColumn: "id"}},
	})
	return c
}

func quoteTest(s string) string {
	if strings.ContainsAny(s, " -") {
		return "`" + s + "`"
	}
	return s
}

// run completa el texto en la posición de «|».
func run(t *testing.T, text string, mod ...func(*Request)) Result {
	t.Helper()
	cur := strings.Index(text, "|")
	if cur < 0 {
		t.Fatalf("falta el cursor | en %q", text)
	}
	r := Request{
		Text: text[:cur] + text[cur+1:], Cursor: cur, Syntax: testSyntax,
		Vocab:   driver.Vocabulary{Functions: []driver.Function{{Name: "GROUP_CONCAT", Args: "expr", Aggregate: true}}},
		Catalog: testCatalog(), Quote: quoteTest,
	}
	for _, m := range mod {
		m(&r)
	}
	return Complete(r)
}

func labels(r Result) []string {
	out := make([]string, len(r.Items))
	for i, it := range r.Items {
		out[i] = it.Label
	}
	return out
}

func has(t *testing.T, r Result, want ...string) {
	t.Helper()
	l := labels(r)
	for _, w := range want {
		if !slices.Contains(l, w) {
			t.Errorf("falta %q en %v", w, head(l))
		}
	}
}

func lacks(t *testing.T, r Result, bad ...string) {
	t.Helper()
	l := labels(r)
	for _, b := range bad {
		if slices.Contains(l, b) {
			t.Errorf("sobra %q en %v", b, head(l))
		}
	}
}

func first(t *testing.T, r Result, want string) {
	t.Helper()
	if len(r.Items) == 0 || r.Items[0].Label != want {
		t.Errorf("primera sugerencia: se esperaba %q; lista %v", want, head(labels(r)))
	}
}

func head(l []string) []string { return l[:min(len(l), 15)] }

func item(r Result, label string) *Item {
	for i := range r.Items {
		if r.Items[i].Label == label {
			return &r.Items[i]
		}
	}
	return nil
}

func TestTablasDespuesDeFrom(t *testing.T) {
	r := run(t, "SELECT * FROM |")
	has(t, r, "users", "orders", "active_users")
	if !r.Slot {
		t.Error("después de FROM se espera una tabla: Slot")
	}
	r = run(t, "select * from ord|")
	first(t, r, "orders")
	if r.From != 14 || r.To != 17 || r.Prefix != "ord" {
		t.Errorf("rango %d…%d %q", r.From, r.To, r.Prefix)
	}
	if it := item(run(t, "SELECT * FROM |"), "active_users"); it == nil || it.Kind != KindView {
		t.Error("una vista se marca como vista")
	}
}

func TestReemplazaLaPalabraCompleta(t *testing.T) {
	r := run(t, "SELECT * FROM us|ers WHERE")
	if r.From != 14 || r.To != 19 {
		t.Errorf("rango %d…%d", r.From, r.To)
	}
}

func TestColumnasConAlias(t *testing.T) {
	r := run(t, "SELECT u.| FROM users u")
	has(t, r, "id", "name", "email")
	lacks(t, r, "user_id", "FROM")
	r = run(t, "SELECT * FROM users u JOIN orders o ON o.user_id = u.id WHERE o.t|")
	first(t, r, "total")
}

func TestColumnasRepetidasSeCalifican(t *testing.T) {
	r := run(t, "SELECT | FROM users u JOIN orders o ON o.user_id = u.id")
	has(t, r, "u.id", "o.id", "name", "total", "u", "o")
	lacks(t, r, "id")
	if it := item(r, "u"); it == nil || it.Insert != "u." {
		t.Error("el alias se escribe con el punto")
	}
}

func TestSelectSinFromYaCompletaAlEscribirlo(t *testing.T) {
	r := run(t, "SELECT na| FROM users")
	first(t, r, "name")
	if len(r.Missing) != 0 {
		t.Errorf("no falta nada: %v", r.Missing)
	}
}

func TestOperadoresDespuesDeUnaColumna(t *testing.T) {
	r := run(t, "SELECT * FROM users WHERE name |")
	has(t, r, "=", "LIKE", "IS NULL", "IN (…)")
	r = run(t, "SELECT * FROM users WHERE name = 'x' |")
	has(t, r, "AND", "OR", "ORDER BY", "GROUP BY", "LIMIT")
	if r.Items[0].Label != "AND" && r.Items[0].Label != "OR" {
		t.Errorf("después de una comparación completa va AND/OR: %v", head(labels(r)))
	}
}

func TestValoresDeEnumYBooleanos(t *testing.T) {
	r := run(t, "SELECT * FROM users WHERE status = |")
	first(t, r, "active")
	if it := item(r, "active"); it.Insert != "'active'" {
		t.Errorf("inserta %q", it.Insert)
	}
	r = run(t, "SELECT * FROM users WHERE status = 'ba|")
	first(t, r, "banned")
	if it := item(r, "banned"); it.Insert != "banned'" {
		t.Errorf("dentro del texto cierra la comilla: %q", it.Insert)
	}
	r = run(t, "SELECT * FROM users WHERE status IN ('active', |")
	has(t, r, "banned")
	r = run(t, "UPDATE users SET is_admin = |")
	has(t, r, "1", "0")
}

func TestUnionesPorLlaveForanea(t *testing.T) {
	r := run(t, "SELECT * FROM users u JOIN |")
	first(t, r, "orders o ON o.user_id = u.id")
	if it := item(r, "orders"); it == nil || !strings.Contains(it.Detail, "users") {
		t.Error("la tabla relacionada dice con cuál se une")
	}
	r = run(t, "SELECT * FROM users u JOIN orders o ON |")
	first(t, r, "o.user_id = u.id")
	r = run(t, "SELECT * FROM users u LEFT |")
	first(t, r, "JOIN")
}

func TestInsertColumnas(t *testing.T) {
	r := run(t, "INSERT INTO users |")
	first(t, r, "(name, email, status, is_admin) VALUES (…)")
	r = run(t, "INSERT INTO users (name, |")
	has(t, r, "email", "status")
	lacks(t, r, "name")
	r = run(t, "INSERT INTO users (name, status) VALUES ('x', |")
	first(t, r, "active")
	r = run(t, "INSERT INTO users |")
	if it := r.Items[0]; it.Cursor != len(it.Insert)-1 {
		t.Error("el cursor queda dentro de VALUES ()")
	}
}

func TestUpdateSet(t *testing.T) {
	r := run(t, "UPDATE users SET name = 'x', |")
	has(t, r, "email", "status")
	lacks(t, r, "name")
	r = run(t, "UPDATE users SET email |")
	first(t, r, "=")
	r = run(t, "UPDATE users |")
	first(t, r, "SET")
}

func TestWithYDerivadas(t *testing.T) {
	r := run(t, "WITH big AS (SELECT id, total AS monto FROM orders) SELECT | FROM big")
	has(t, r, "id", "monto")
	r = run(t, "WITH big AS (SELECT id FROM orders) SELECT * FROM |")
	first(t, r, "big")
	r = run(t, "SELECT t.| FROM (SELECT name, email AS correo FROM users) t")
	has(t, r, "name", "correo")
	r = run(t, "SELECT x.| FROM (SELECT * FROM orders) x")
	has(t, r, "total", "user_id")
}

func TestSubconsultaVeTablasDeAfuera(t *testing.T) {
	r := run(t, "SELECT * FROM users u WHERE EXISTS (SELECT 1 FROM orders o WHERE o.user_id = u.|)")
	has(t, r, "id", "name")
}

func TestMayusculasComoLaSentencia(t *testing.T) {
	r := run(t, "select * from users wh|")
	first(t, r, "where")
	r = run(t, "SELECT * FROM users wh|")
	first(t, r, "WHERE")
	r = run(t, "SELECT * FROM users |")
	if it := item(r, "WHERE"); it == nil || it.Insert != "WHERE " {
		t.Errorf("WHERE lleva espacio: %+v", it)
	}
	r = run(t, "select * from users order |")
	first(t, r, "by")
}

func TestFuncionesDejanElCursorDentro(t *testing.T) {
	r := run(t, "SELECT cou| FROM users")
	it := item(r, "COUNT")
	if it == nil || it.Insert != "COUNT()" || it.Cursor != 6 {
		t.Fatalf("COUNT: %+v", it)
	}
	r = run(t, "SELECT cou|(*) FROM users")
	if it := item(r, "COUNT"); it.Insert != "COUNT" {
		t.Errorf("con el paréntesis ya escrito: %q", it.Insert)
	}
	has(t, run(t, "SELECT group|"), "GROUP_CONCAT")
}

func TestNombresEntreComillas(t *testing.T) {
	r := run(t, "SELECT * FROM `ord|")
	first(t, r, "orders")
	if it := r.Items[0]; it.Insert != "orders`" {
		t.Errorf("cierra la comilla: %q", it.Insert)
	}
	if r.From != 15 {
		t.Errorf("reemplaza dentro de la comilla: %d", r.From)
	}
	r = run(t, "SELECT * FROM `ord|`")
	if it := r.Items[0]; it.Insert != "orders" {
		t.Errorf("ya cerrada: %q", it.Insert)
	}
	lacks(t, r, "WHERE")
}

func TestSinSugerenciasEnComentariosYNumeros(t *testing.T) {
	for _, s := range []string{"SELECT 12|", "SELECT * -- us|", "SELECT 'hola|'"} {
		if r := run(t, s); len(r.Items) != 0 {
			t.Errorf("%q: %v", s, head(labels(r)))
		}
	}
}

func TestPideLasTablasQueFaltan(t *testing.T) {
	c := testCatalog()
	c.SetTables([]Table{{Name: "users"}, {Name: "orders"}, {Name: "order_items"}})
	r := run(t, "SELECT * FROM order_items oi WHERE oi.|", func(r *Request) { r.Catalog = c })
	if !slices.Equal(r.Missing, []string{"order_items"}) {
		t.Errorf("Missing: %v", r.Missing)
	}
	if got := c.Claim(r.Missing); len(got) != 1 {
		t.Error("Claim reparte la tabla una vez")
	}
	if got := c.Claim(r.Missing); len(got) != 0 {
		t.Error("una tabla pedida no se vuelve a pedir")
	}
}

func TestVariasSentencias(t *testing.T) {
	r := run(t, "SELECT * FROM orders; SELECT * FROM users WHERE st|")
	first(t, r, "status")
	r = run(t, "SELECT 1; |")
	has(t, r, "SELECT", "INSERT INTO", "UPDATE")
	if r.Slot {
		t.Error("al empezar una sentencia no se abre sola la lista")
	}
}

func TestPrefijoVirtual(t *testing.T) {
	r := run(t, "st|", func(r *Request) { r.Prefix = "SELECT * FROM users WHERE " })
	first(t, r, "status")
	if r.From != 0 || r.To != 2 {
		t.Errorf("rango relativo a Text: %d…%d", r.From, r.To)
	}
	r = run(t, "|", func(r *Request) { r.Prefix = "SELECT * FROM users ORDER BY " })
	has(t, r, "name", "email")
}

func TestTablaPorOmision(t *testing.T) {
	r := run(t, "SELECT na|", func(r *Request) { r.Table = "users" })
	first(t, r, "name")
}

func TestCrearTabla(t *testing.T) {
	r := run(t, "CREATE TABLE t (id |")
	has(t, r, "INT", "VARCHAR")
	if it := item(r, "VARCHAR"); it == nil || it.Insert != "VARCHAR()" {
		t.Errorf("varchar lleva tamaño: %q", it.Insert)
	}
	r = run(t, "CREATE TABLE t (id int |")
	has(t, r, "NOT NULL", "PRIMARY KEY", "DEFAULT")
	r = run(t, "CREATE |")
	has(t, r, "TABLE", "VIEW", "INDEX")
}

func TestAlterTable(t *testing.T) {
	r := run(t, "ALTER TABLE users |")
	has(t, r, "ADD COLUMN", "DROP COLUMN")
	r = run(t, "ALTER TABLE users DROP COLUMN |")
	has(t, r, "email", "status")
}

func TestOrdenarYAgrupar(t *testing.T) {
	r := run(t, "SELECT * FROM users ORDER BY name |")
	has(t, r, "ASC", "DESC", "LIMIT")
	r = run(t, "SELECT status, COUNT(*) FROM users GROUP BY |")
	has(t, r, "status")
}

func TestMatch(t *testing.T) {
	cases := []struct {
		p, l string
		ok   bool
	}{
		{"ord", "orders", true}, {"ORD", "orders", true}, {"oi", "order_items", true},
		{"items", "order_items", true}, {"xyz", "orders", false}, {"", "orders", true},
	}
	for _, c := range cases {
		if s, _ := Match(c.p, c.l); (s > 0) != c.ok {
			t.Errorf("Match(%q, %q) = %d", c.p, c.l, s)
		}
	}
	ex, _ := Match("orders", "orders")
	pre, _ := Match("ord", "orders")
	seg, _ := Match("items", "order_items")
	fz, _ := Match("oi", "order_items")
	if ex <= pre || pre <= seg || seg <= fz {
		t.Errorf("orden de calidad: %d %d %d %d", ex, pre, seg, fz)
	}
	_, pos := Match("oi", "order_items")
	if !slices.Equal(pos, []int{0, 6}) {
		t.Errorf("posiciones %v", pos)
	}
}

func TestList(t *testing.T) {
	out := List("vch", []Item{{Label: "int"}, {Label: "varchar"}, {Label: "char"}})
	if len(out) != 1 || out[0].Label != "varchar" {
		t.Errorf("%v", out)
	}
}
