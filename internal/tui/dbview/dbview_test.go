// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package dbview

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Abdiel130/sqlark/internal/config"
	"github.com/Abdiel130/sqlark/internal/theme"
)

// run corre las tareas como lo haría Bubble Tea, en orden y sin hilos. Las
// esperas (vista previa) se entregan de inmediato.
func run(m *Model, cmd tea.Cmd) {
	queue := []tea.Cmd{cmd}
	for len(queue) > 0 {
		c := queue[0]
		queue = queue[1:]
		if c == nil {
			continue
		}
		switch msg := c().(type) {
		case nil:
		case tea.BatchMsg:
			queue = append(queue, msg...)
		default:
			queue = append(queue, m.Update(msg))
		}
	}
}

var specialKeys = map[string]rune{
	"up": tea.KeyUp, "down": tea.KeyDown, "left": tea.KeyLeft, "right": tea.KeyRight,
	"enter": tea.KeyEnter, "esc": tea.KeyEscape, "tab": tea.KeyTab, "space": tea.KeySpace,
	"backspace": tea.KeyBackspace, "home": tea.KeyHome, "end": tea.KeyEnd,
}

// press simula teclas: nombres especiales, «ctrl+x», «ctrl+down» o texto.
func press(m *Model, keys ...string) {
	for _, k := range keys {
		switch {
		case specialKeys[k] != 0:
			run(m, m.Update(tea.KeyPressMsg{Code: specialKeys[k]}))
		case strings.HasPrefix(k, "ctrl+") && specialKeys[k[5:]] != 0:
			run(m, m.Update(tea.KeyPressMsg{Code: specialKeys[k[5:]], Mod: tea.ModCtrl}))
		case strings.HasPrefix(k, "ctrl+"):
			run(m, m.Update(tea.KeyPressMsg{Code: rune(k[5]), Mod: tea.ModCtrl}))
		default:
			for _, r := range k {
				run(m, m.Update(tea.KeyPressMsg{Code: r, Text: string(r)}))
			}
		}
	}
}

func clickAt(m *Model, x, y int) {
	run(m, m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}))
	run(m, m.Update(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft}))
}

func open(t *testing.T, w, h int, o Options) *Model {
	t.Helper()
	if o.Source == nil {
		o.Source = NewDemoSource(0)
	}
	if o.Conn == "" {
		o.Conn, o.Database = "plazas", "plazas"
	}
	m := New(theme.Default(), o)
	m.Resize(w, h)
	run(m, m.Init())
	return m
}

func screen(m *Model) string {
	m.now = m.now.Add(time.Minute) // sin animaciones a medias
	return ansi.Strip(strings.Join(m.Lines(), "\n"))
}

func (m *Model) mustTable(t *testing.T, name string) *tableView {
	t.Helper()
	if m.table != name {
		t.Fatalf("se esperaba la tabla %s, se muestra %q", name, m.table)
	}
	v := m.view()
	if v.schema == nil || v.res == nil {
		t.Fatalf("%s no cargó: %v %v", name, v.schemaErr, v.resErr)
	}
	return v
}

// goTo elige una tabla desde el panel de tablas, buscándola.
func goTo(m *Model, name string) {
	m.focus = focusTables
	press(m, "/", name, "enter")
}

func TestVistaMideLaTerminal(t *testing.T) {
	for _, size := range [][2]int{{60, 16}, {80, 24}, {100, 28}, {140, 40}, {220, 60}} {
		m := open(t, size[0], size[1], Options{Table: "reservaciones"})
		check := func(what string) {
			lines := m.Lines()
			if len(lines) != size[1] {
				t.Fatalf("%dx%d %s: %d líneas", size[0], size[1], what, len(lines))
			}
			for i, l := range lines {
				if w := ansi.StringWidth(l); w != size[0] {
					t.Fatalf("%dx%d %s: la línea %d mide %d\n%s", size[0], size[1], what, i, w, ansi.Strip(l))
				}
			}
		}
		check("datos")
		press(m, "space")
		check("ficha")
		press(m, "enter")
		check("editor")
		press(m, "esc", "space", "v")
		check("registro")
		press(m, "enter")
		check("editor en registro")
		press(m, "esc", "v")
		for _, tb := range []string{"2", "3", "4", "5", "6", "1"} {
			press(m, tb)
			check("pestaña " + tb)
		}
		press(m, "?")
		check("ayuda")
		press(m, "esc", "tab")
		check("tablas")
	}
}

func TestAbreEnLaTablaPedidaConElFocoEnLosDatos(t *testing.T) {
	m := open(t, 140, 36, Options{Table: "pagos"})
	m.mustTable(t, "pagos")
	if m.focus != focusMain {
		t.Error("al abrir una tabla desde el árbol, el foco va a los datos")
	}
	s := screen(m)
	for _, want := range []string{"plazas", "pagos", "2 104 filas", "reservacion_id", "Datos", "Relaciones", "where", "límite"} {
		if !strings.Contains(s, want) {
			t.Errorf("falta %q en la pantalla:\n%s", want, s)
		}
	}
}

func TestSinTablaPedidaAbreLaPrimeraDeLaLista(t *testing.T) {
	m := open(t, 140, 36, Options{})
	if m.focus != focusTables || m.table != m.side.firstTable() {
		t.Errorf("abre en la primera tabla con el foco en la lista: %q %v", m.table, m.focus)
	}
}

func TestOrdenInteligenteFijadasYUsoSeGuardan(t *testing.T) {
	prefs := config.NewMemoryPrefs()
	m := open(t, 140, 36, Options{Prefs: prefs})
	goTo(m, "pagos")
	goTo(m, "reservaciones")
	press(m, "tab") // al panel de tablas
	m.side.moveTo("huespedes")
	press(m, "p")

	// Al volver a abrir, la fijada va primero y luego lo que se usó.
	m2 := open(t, 140, 36, Options{Prefs: prefs})
	order := m2.visibleOrder()
	if len(order) < 3 || order[0] != "huespedes" {
		t.Fatalf("la fijada va arriba: %v", order)
	}
	if order[1] != "reservaciones" && order[1] != "pagos" {
		t.Errorf("después van las usadas: %v", order)
	}
	if m2.table != "huespedes" {
		t.Errorf("abre en la primera de la lista: %s", m2.table)
	}
	s := screen(m2)
	if !strings.Contains(s, secPinned) || !strings.Contains(s, secFreq) {
		t.Errorf("la lista muestra sus secciones:\n%s", s)
	}
}

func TestCambiarElOrdenSeGuarda(t *testing.T) {
	prefs := config.NewMemoryPrefs()
	m := open(t, 140, 36, Options{Prefs: prefs})
	press(m, "o")
	if m.base.Sort != config.SortRecent {
		t.Fatalf("o pasa al siguiente orden: %s", m.base.Sort)
	}
	press(m, "o", "o")
	if m.base.Sort != config.SortAlpha {
		t.Fatalf("orden: %s", m.base.Sort)
	}
	order := m.visibleOrder()
	for i := 1; i < len(order); i++ {
		a, b := m.tableInfo(order[i-1]), m.tableInfo(order[i])
		if a.View == b.View && strings.ToLower(order[i-1]) > strings.ToLower(order[i]) {
			t.Fatalf("a-z: %v", order)
		}
	}
	m2 := open(t, 140, 36, Options{Prefs: prefs})
	if m2.base.Sort != config.SortAlpha {
		t.Error("el orden elegido se recuerda")
	}
}

func TestOrdenPersonalizadoMoviendoTablas(t *testing.T) {
	prefs := config.NewMemoryPrefs()
	m := open(t, 140, 36, Options{Prefs: prefs})
	first := m.side.current()
	press(m, "J")
	if m.base.Sort != config.SortCustom {
		t.Fatal("mover una tabla activa el orden personalizado")
	}
	order := m.visibleOrder()
	if order[1] != first || m.side.current() != first {
		t.Fatalf("la tabla bajó un lugar y el cursor la sigue: %v", order)
	}
	press(m, "K")
	if m.visibleOrder()[0] != first {
		t.Error("K la sube")
	}
	press(m, "J", "J")
	m2 := open(t, 140, 36, Options{Prefs: prefs})
	if got := m2.visibleOrder(); got[2] != first {
		t.Errorf("el orden propio se guarda: %v", got)
	}
}

func TestBuscarTablaYAbrirla(t *testing.T) {
	m := open(t, 140, 36, Options{})
	press(m, "/", "tipos")
	if m.side.current() != "tipos_habitacion" {
		t.Fatalf("la búsqueda deja el cursor en la mejor coincidencia: %s", m.side.current())
	}
	if !strings.Contains(screen(m), secResults) {
		t.Error("al buscar se ven los resultados")
	}
	press(m, "enter")
	m.mustTable(t, "tipos_habitacion")
	if m.focus != focusMain || m.side.query != "" {
		t.Error("Enter abre la tabla y limpia la búsqueda")
	}
}

func TestBarraDeConsultaFiltraOrdenaYLimita(t *testing.T) {
	m := open(t, 140, 36, Options{Table: "reservaciones"})
	press(m, "/", "estado = 'cancelada'", "tab")
	if m.barField != 1 {
		t.Fatal("tab pasa al orden")
	}
	press(m, "total desc", "tab", "ctrl+u", "5", "enter")
	v := m.mustTable(t, "reservaciones")
	if m.focus != focusMain || len(v.res.Rows) != 5 || v.res.Total >= 1248 || v.res.Total == 0 {
		t.Fatalf("filtro y límite: foco %v, %d de %d", m.focus, len(v.res.Rows), v.res.Total)
	}
	est := v.schema.Col("estado")
	for _, r := range v.res.Rows {
		if r[est].S != "cancelada" {
			t.Fatalf("solo canceladas: %v", r[est])
		}
	}
	if !strings.Contains(screen(m), "de 1 248 filas") {
		t.Error("el título dice cuántas cumplen de cuántas hay")
	}
	press(m, "x")
	if v.where != "" || v.res.Total != 1248 {
		t.Error("x quita el filtro")
	}
	press(m, "/", "ctrl+u", "noexiste = 1", "enter")
	if v.resErr == nil || !strings.Contains(screen(m), "noexiste") {
		t.Error("un filtro con error se explica sobre la barra")
	}
}

func TestCompletarColumnasYValores(t *testing.T) {
	m := open(t, 140, 36, Options{Table: "reservaciones"})
	press(m, "/", "est", "tab")
	if got := m.view().whereIn.value(); got != "estado" {
		t.Fatalf("tab completa la columna: %q", got)
	}
	press(m, " = 'can", "tab")
	if got := m.view().whereIn.value(); got != "estado = 'cancelada'" {
		t.Fatalf("tab completa el valor del enum: %q", got)
	}
}

func TestFiltrarPorElValorDeLaCelda(t *testing.T) {
	m := open(t, 140, 36, Options{Table: "reservaciones"})
	v := m.view()
	v.col = v.schema.Col("canal")
	val := v.res.Rows[0][v.col].S
	press(m, "f")
	if v.where != "canal = '"+val+"'" {
		t.Fatalf("f filtra por el valor: %q", v.where)
	}
	for _, r := range v.res.Rows {
		if r[v.col].S != val {
			t.Fatal("todas las filas tienen ese valor")
		}
	}
	press(m, "x", "F")
	if !strings.Contains(v.where, "!=") {
		t.Errorf("F excluye el valor: %q", v.where)
	}
}

func TestOrdenarPorColumna(t *testing.T) {
	m := open(t, 140, 36, Options{Table: "huespedes"})
	v := m.view()
	v.col = v.schema.Col("nombre")
	press(m, "s")
	if v.order != "nombre" {
		t.Fatalf("s ordena ascendente: %q", v.order)
	}
	press(m, "s")
	if v.order != "nombre desc" {
		t.Fatalf("otra vez, descendente: %q", v.order)
	}
	for i := 1; i < len(v.res.Rows); i++ {
		if strings.ToLower(v.res.Rows[i-1][v.col].S) < strings.ToLower(v.res.Rows[i][v.col].S) {
			t.Fatal("las filas vienen en orden descendente")
		}
	}
	press(m, "s")
	if v.order != "" {
		t.Error("la tercera vez quita el orden")
	}
}

func TestEditarRevisarYGuardar(t *testing.T) {
	m := open(t, 140, 36, Options{Table: "huespedes", Production: true})
	v := m.view()
	v.col = v.schema.Col("nombre")
	press(m, "enter")
	if m.edit == nil {
		t.Fatal("Enter edita la celda")
	}
	press(m, "ctrl+u", "Renata", "enter")
	if m.edit != nil || v.pend.count() != 1 {
		t.Fatalf("el cambio queda pendiente: %d", v.pend.count())
	}
	if !strings.Contains(screen(m), "1 cambio sin guardar") {
		t.Error("se avisa que hay cambios sin guardar")
	}
	press(m, "ctrl+s")
	if _, ok := m.modal.(*reviewModal); !ok {
		t.Fatal("en producción ctrl+s muestra los cambios antes de guardar")
	}
	if !strings.Contains(screen(m), "Renata") {
		t.Error("la revisión muestra el valor nuevo")
	}
	press(m, "enter")
	if v.pend.count() != 0 || v.res.Rows[0][v.col].S != "Renata" {
		t.Fatalf("se guardó y se volvió a leer: %d %v", v.pend.count(), v.res.Rows[0][v.col])
	}
}

func TestGuardarDirectoFueraDeProduccion(t *testing.T) {
	m := open(t, 140, 36, Options{Table: "huespedes"})
	v := m.view()
	v.col = v.schema.Col("nombre")
	press(m, "enter", "ctrl+u", "Renata", "enter")
	if v.pend.count() != 1 {
		t.Fatalf("el cambio queda pendiente: %d", v.pend.count())
	}
	press(m, "ctrl+s")
	if m.modal != nil {
		t.Fatal("fuera de producción ctrl+s guarda sin preguntar")
	}
	if v.pend.count() != 0 || v.res.Rows[0][v.col].S != "Renata" {
		t.Fatalf("se guardó y se volvió a leer: %d %v", v.pend.count(), v.res.Rows[0][v.col])
	}
}

func TestProduccionEnElEncabezado(t *testing.T) {
	m := open(t, 140, 36, Options{Production: true})
	if !strings.Contains(screen(m), "producción") {
		t.Error("el encabezado avisa que la base es de producción")
	}
}

func TestEditorValidaTipoYNull(t *testing.T) {
	m := open(t, 140, 36, Options{Table: "huespedes"})
	v := m.view()
	v.col = v.schema.Col("vip")
	press(m, "enter", "ctrl+u", "x", "enter")
	if m.edit == nil {
		t.Fatal("un booleano no acepta texto: el editor sigue abierto")
	}
	press(m, "ctrl+u", "down", "enter")
	if v.pend.count() != 1 {
		t.Fatal("↓ elige una opción")
	}
	v.col = v.schema.Col("nombre")
	press(m, "enter", "ctrl+n")
	if m.edit == nil {
		t.Error("nombre no acepta NULL")
	}
	press(m, "esc")
	v.col = v.schema.Col("notas")
	press(m, "enter", "ctrl+n")
	if val, _ := v.cell(0, v.col); !val.Null {
		t.Error("ctrl+n deja NULL en una columna que lo admite")
	}
}

func TestNuevaFilaSeLlenaComoFormulario(t *testing.T) {
	m := open(t, 140, 36, Options{Table: "tipos_habitacion"})
	v := m.view()
	press(m, "n")
	if m.edit == nil || !m.edit.chain || v.schema.Columns[m.edit.col].Name != "nombre" {
		t.Fatal("n agrega una fila y edita la primera columna que hay que escribir")
	}
	press(m, "Penthouse", "enter", "4", "enter", "9800", "enter", "Vista total", "enter")
	if m.edit != nil {
		t.Fatal("al llegar a la última columna termina")
	}
	if v.rowMark(0) != markAdded || v.pend.count() != 1 {
		t.Fatal("la fila nueva queda arriba y pendiente")
	}
	press(m, "u", "u", "u", "u", "u")
	if v.pend.count() != 0 {
		t.Errorf("u deshace hasta quitar la fila: %d", v.pend.count())
	}
	press(m, "n", "Loft", "enter", "2", "enter", "1500", "enter", "esc", "ctrl+s", "enter")
	if v.res.Total != 7 {
		t.Errorf("se insertó: %d filas", v.res.Total)
	}
}

func TestBorrarYDeshacer(t *testing.T) {
	m := open(t, 140, 36, Options{Table: "productos"})
	v := m.view()
	press(m, "d")
	if v.rowMark(0) != markRemoved || v.row != 1 {
		t.Fatal("d marca la fila y baja")
	}
	press(m, "k", "d")
	if v.pend.count() != 0 {
		t.Fatal("d otra vez la desmarca")
	}
	press(m, "d", "u")
	if v.pend.count() != 0 {
		t.Error("u deshace el borrado")
	}
	press(m, "k", "d", "ctrl+s", "enter")
	if v.res.Total != 41 {
		t.Errorf("se borró al guardar: %d", v.res.Total)
	}
}

func TestSoloLecturaVistasYTablasSinLlave(t *testing.T) {
	m := open(t, 140, 36, Options{Table: "huespedes", ReadOnly: true})
	press(m, "enter", "n", "d")
	if m.edit != nil || m.view().pend.count() != 0 {
		t.Error("una conexión de solo lectura no edita")
	}
	if !strings.Contains(screen(m), "solo lectura") {
		t.Error("el encabezado lo dice")
	}
	for _, name := range []string{"v_ingresos_mes", "importaciones"} {
		m := open(t, 140, 36, Options{Table: name})
		press(m, "enter")
		if m.edit != nil {
			t.Errorf("%s no se edita", name)
		}
	}
}

func TestSeguirRelacionYVolver(t *testing.T) {
	m := open(t, 140, 36, Options{Table: "reservaciones"})
	v := m.view()
	v.col = v.schema.Col("huesped_id")
	id := v.res.Rows[0][v.col].S
	press(m, ">")
	h := m.mustTable(t, "huespedes")
	if h.where != "id = "+id || len(h.res.Rows) != 1 {
		t.Fatalf("> abre el huésped de la fila: %q %d", h.where, len(h.res.Rows))
	}
	press(m, "<")
	m.mustTable(t, "reservaciones")

	// Desde Relaciones: los pagos de esta reservación.
	press(m, "4")
	for i, r := range v.schema.Relations {
		if r.Incoming && r.Table == "pagos" {
			v.lcur[tabRelations] = i
		}
	}
	press(m, "enter")
	p := m.mustTable(t, "pagos")
	if p.where != "reservacion_id = "+v.res.Rows[0][0].S {
		t.Errorf("abre los pagos de la reservación: %q", p.where)
	}
}

func TestColumnaLlevaASusDatos(t *testing.T) {
	m := open(t, 140, 36, Options{Table: "reservaciones"})
	press(m, "2", "j", "j", "j", "enter")
	if m.tab != tabData || m.view().col != 3 {
		t.Errorf("Enter en una columna la muestra en los datos: %v %d", m.tab, m.view().col)
	}
}

func TestSalirConCambiosPregunta(t *testing.T) {
	m := open(t, 140, 36, Options{Table: "productos"})
	press(m, "d", "q")
	if _, ok := m.modal.(*leaveConfirm); !ok || m.Closed() {
		t.Fatal("con cambios pendientes, salir pregunta")
	}
	press(m, "esc")
	if m.Closed() {
		t.Fatal("esc se queda")
	}
	press(m, "q", "D")
	if _, ok := m.modal.(*spaceModal); !ok || m.view().pend.count() != 0 {
		t.Fatal("D descarta y pregunta si guardar el espacio")
	}
	press(m, "n")
	if !m.Closed() {
		t.Error("y sale")
	}
	m = open(t, 140, 36, Options{})
	press(m, "esc", "n")
	if !m.Closed() {
		t.Error("sin cambios, esc en la lista vuelve a las conexiones")
	}
}

func TestRaton(t *testing.T) {
	m := open(t, 140, 36, Options{})
	g := m.geom()
	// Clic en una tabla de la lista.
	for i, r := range m.side.rows {
		if r.table == "pagos" {
			clickAt(m, g.side.x+4, g.side.y+3+i-m.side.off)
		}
	}
	m.mustTable(t, "pagos")
	// Clic en la pestaña Índices.
	x, _ := m.tabSlot(g, tabIndexes)
	clickAt(m, g.main.x+x+2, g.tabsY)
	if m.tab != tabIndexes {
		t.Fatal("clic en una pestaña la abre")
	}
	press(m, "1")
	g = m.geom()
	// Doble clic en una celda: edita.
	v := m.view()
	s := m.slots(v, g.grid.w)[2]
	clickAt(m, g.grid.x+s.x+1, g.grid.y+4)
	clickAt(m, g.grid.x+s.x+1, g.grid.y+4)
	if v.row != 2 || v.col != s.c || m.edit == nil {
		t.Fatalf("doble clic en una celda la edita: fila %d col %d editor %v", v.row, v.col, m.edit != nil)
	}
	press(m, "esc")
	// Clic en el encabezado: ordena.
	clickAt(m, g.grid.x+s.x+1, g.grid.y)
	if !strings.HasPrefix(v.order, v.schema.Columns[s.c].Name) {
		t.Errorf("clic en el encabezado ordena: %q", v.order)
	}
	// Rueda: baja tres filas.
	before := v.row
	run(m, m.Update(tea.MouseWheelMsg{X: g.grid.x + 5, Y: g.grid.y + 5, Button: tea.MouseWheelDown}))
	if v.row != before+3 {
		t.Errorf("la rueda baja: %d → %d", before, v.row)
	}
	// Arrastrar el separador cambia el ancho del panel de tablas.
	run(m, m.Update(tea.MouseClickMsg{X: g.sep, Y: g.side.y + 2, Button: tea.MouseLeft}))
	run(m, m.Update(tea.MouseMotionMsg{X: g.sep + 6, Y: g.side.y + 2, Button: tea.MouseLeft}))
	run(m, m.Update(tea.MouseReleaseMsg{X: g.sep + 6, Y: g.side.y + 2, Button: tea.MouseLeft}))
	if m.geom().side.w <= g.side.w {
		t.Errorf("arrastrar ensancha el panel: %d → %d", g.side.w, m.geom().side.w)
	}
	// Clic en el where de la barra.
	clickAt(m, g.main.x+12, g.barY)
	if m.focus != focusBar || m.barField != 0 {
		t.Error("clic en el where lo enfoca")
	}
}

func TestPantallaAngostaUnPanelALaVez(t *testing.T) {
	m := open(t, 70, 22, Options{Table: "pagos"})
	if !m.geom().single || !strings.Contains(screen(m), "reservacion_id") {
		t.Fatal("en angosto se ven los datos")
	}
	press(m, "tab")
	s := screen(m)
	if !strings.Contains(s, "TABLAS") || strings.Contains(s, "reservacion_id") {
		t.Errorf("tab cambia al panel de tablas:\n%s", s)
	}
}

func TestFiltroDeDemostracion(t *testing.T) {
	cols := demoSchema()[0].cols
	for _, c := range []struct {
		where string
		ok    bool
	}{
		{"estado = 'cerrada'", true},
		{"total >= 1000 and canal in ('booking', 'expedia')", true},
		{"notas is null or notas like '%tarde%'", true},
		{"folio like 'R-1%' and notas = 'and or like'", true},
		{"noexiste = 1", false},
		{"estado", false},
		{"total >", false},
	} {
		_, err := parseWhere(c.where, cols)
		if (err == nil) != c.ok {
			t.Errorf("%q: %v", c.where, err)
		}
	}
	src := NewDemoSource(0)
	r, err := src.Query(context.Background(), Query{Table: "reservaciones", Where: "notas like '%tarde%'"})
	if err != nil || r.Total == 0 {
		t.Fatalf("like: %v %d", err, r.Total)
	}
	for _, row := range r.Rows {
		if !strings.Contains(strings.ToLower(row[12].S), "tarde") {
			t.Fatal("like filtra")
		}
	}
}

func TestVistaDeRegistroUnaFilaALaVez(t *testing.T) {
	prefs := config.NewMemoryPrefs()
	m := open(t, 140, 36, Options{Table: "reservaciones", Prefs: prefs})
	v := m.view()
	press(m, "v")
	if !v.vertical || m.geom().grid.w != 0 {
		t.Fatal("v muestra un registro a todo el panel")
	}
	press(m, "right", "right", "down", "down")
	if v.row != 2 || v.col != 2 {
		t.Fatalf("←→ cambian de fila y ↑↓ de columna: fila %d col %d", v.row, v.col)
	}
	s := screen(m)
	for _, want := range []string{"REGISTRO 3 de 1 248", v.res.Rows[2][1].S, "→ huespedes", "ver tabla"} {
		if !strings.Contains(s, want) {
			t.Errorf("falta %q:\n%s", want, s)
		}
	}
	press(m, "left")
	if v.row != 1 {
		t.Error("← regresa una fila")
	}
	// Editar en el registro cambia la fila que se ve.
	v.col = v.schema.Col("notas")
	press(m, "enter", "ctrl+u", "Llega a medianoche", "enter")
	if val, mark := v.cell(1, v.col); mark != markEdited || val.S != "Llega a medianoche" {
		t.Errorf("se edita la fila del registro: %v %v", val, mark)
	}
	// La forma de ver la tabla se recuerda.
	m2 := open(t, 140, 36, Options{Table: "reservaciones", Prefs: prefs})
	if !m2.view().vertical {
		t.Error("al volver, la tabla se ve como se dejó")
	}
	press(m2, "v")
	m3 := open(t, 140, 36, Options{Table: "reservaciones", Prefs: prefs})
	if m3.view().vertical {
		t.Error("y vuelve a tabla si así se dejó")
	}
}

func TestTablaDeUnaSolaFilaSeVeComoRegistro(t *testing.T) {
	prefs := config.NewMemoryPrefs()
	m := open(t, 140, 36, Options{Table: "ajustes", Prefs: prefs})
	if !m.view().vertical || !strings.Contains(screen(m), "una sola fila") {
		t.Fatal("una tabla de una sola fila abre como registro")
	}
	press(m, "v")
	m2 := open(t, 140, 36, Options{Table: "ajustes", Prefs: prefs})
	if m2.view().vertical {
		t.Error("si se eligió ver como tabla, se respeta")
	}
}

func TestCtrlClicSigueLaRelacion(t *testing.T) {
	ctrlClick := func(m *Model, x, y int) {
		run(m, m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft, Mod: tea.ModCtrl}))
	}
	// En la rejilla, sobre una llave foránea.
	m := open(t, 160, 36, Options{Table: "reservaciones"})
	v := m.view()
	g := m.geom()
	c := v.schema.Col("huesped_id")
	id := v.res.Rows[1][c].S
	for _, s := range m.slots(v, g.grid.w) {
		if s.c == c {
			ctrlClick(m, g.grid.x+s.x+1, g.grid.y+3)
		}
	}
	if h := m.mustTable(t, "huespedes"); h.where != "id = "+id {
		t.Fatalf("ctrl+clic en la celda abre su referencia: %q", h.where)
	}
	// En la vista de registro, sobre el renglón de la columna.
	press(m, "<", "v")
	g = m.geom()
	screen(m)
	for line, col := range v.recMap {
		if col == v.schema.Col("habitacion_id") {
			ctrlClick(m, g.rec.x+5, g.rec.y+line)
			break
		}
	}
	m.mustTable(t, "habitaciones")
	// En Relaciones, sobre una relación.
	press(m, "<", "v", "4")
	g = m.geom()
	ctrlClick(m, g.content.x+5, g.content.y+2)
	if m.table == "reservaciones" {
		t.Error("ctrl+clic en una relación la sigue")
	}
}

func TestCtrlFlechaVaAlExtremo(t *testing.T) {
	// Tabla: ctrl+↓ llega al último registro de verdad, aunque no estuviera cargado.
	m := open(t, 140, 36, Options{Table: "bitacora"})
	v := m.view()
	if len(v.res.Rows) >= v.res.Total {
		t.Fatal("la prueba necesita una tabla con más filas que el límite")
	}
	press(m, "ctrl+down")
	if v.row != v.res.Total-1 || len(v.res.Rows) != v.res.Total {
		t.Fatalf("ctrl+↓ va al último registro: fila %d de %d (cargadas %d)", v.row, v.res.Total, len(v.res.Rows))
	}
	press(m, "ctrl+up")
	if v.row != 0 {
		t.Error("ctrl+↑ vuelve al primero")
	}
	press(m, "ctrl+right")
	if v.col != len(v.schema.Columns)-1 {
		t.Error("en la tabla, ctrl+→ va a la última columna")
	}
	press(m, "ctrl+left")
	if v.col != 0 {
		t.Error("ctrl+← a la primera")
	}
	// Registro: los ejes cambian; ←→ son filas.
	press(m, "v", "ctrl+right")
	if v.row != v.res.Total-1 {
		t.Error("en el registro, ctrl+→ va al último registro")
	}
	press(m, "ctrl+left", "ctrl+down")
	if v.row != 0 || v.col != len(v.schema.Columns)-1 {
		t.Errorf("ctrl+← al primero y ctrl+↓ a la última columna: fila %d col %d", v.row, v.col)
	}
	// Lista de tablas: ctrl+↓ a la última.
	press(m, "tab", "ctrl+down")
	order := m.visibleOrder()
	if m.side.current() != order[len(order)-1] {
		t.Error("en la lista, ctrl+↓ va a la última tabla")
	}
	press(m, "ctrl+up")
	if m.side.current() != order[0] {
		t.Error("ctrl+↑ a la primera")
	}
}
