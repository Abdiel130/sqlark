// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package home

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Abdiel130/sqlark/internal/theme"
)

// press simula una tecla: nombres especiales ("down", "enter"…) o texto.
func press(m *Model, keys ...string) {
	special := map[string]rune{
		"up": tea.KeyUp, "down": tea.KeyDown, "left": tea.KeyLeft, "right": tea.KeyRight,
		"enter": tea.KeyEnter, "esc": tea.KeyEscape, "tab": tea.KeyTab, "space": tea.KeySpace,
		"backspace": tea.KeyBackspace, "home": tea.KeyHome, "end": tea.KeyEnd,
	}
	for _, k := range keys {
		if code, ok := special[k]; ok {
			m.Update(tea.KeyPressMsg{Code: code})
			continue
		}
		for _, r := range k {
			m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
		}
	}
}

func newDemo(w, h int) *Model {
	m := New(theme.Default(), "0.0.0", DemoWorkspace())
	m.Resize(w, h)
	return m
}

func screen(m *Model) string { return ansi.Strip(strings.Join(m.Lines(), "\n")) }

// TestPantallaMideLaTerminal: en cualquier tamaño, con o sin ventanas, la
// pantalla mide exactamente la terminal.
func TestPantallaMideLaTerminal(t *testing.T) {
	for _, sz := range [][2]int{{30, 8}, {60, 20}, {80, 24}, {120, 40}, {220, 60}} {
		for _, keys := range [][]string{nil, {"a"}, {"?"}, {"p"}, {"n"}, {"g"}, {"down", "down", "m"}} {
			m := newDemo(sz[0], sz[1])
			press(m, keys...)
			lines := m.Lines()
			if len(lines) != sz[1] {
				t.Fatalf("%v %v: %d filas", sz, keys, len(lines))
			}
			for i, l := range lines {
				if w := ansi.StringWidth(l); w != sz[0] {
					t.Fatalf("%v %v: la fila %d mide %d", sz, keys, i, w)
				}
			}
		}
	}
}

func TestArbolMuestraLasTresSecciones(t *testing.T) {
	s := screen(newDemo(120, 40))
	for _, want := range []string{SectionFolders, SectionGroups, SectionLoose, "~/proyectos", "hotel-plazas", "Producción", "inventario-casa"} {
		if !strings.Contains(s, want) {
			t.Errorf("falta %q en la pantalla", want)
		}
	}
	if strings.Contains(s, "visitas") && !strings.Contains(s, "▸ visitas") {
		t.Error("visitas empieza cerrado")
	}
}

func TestCursorSaltaSeccionesYEspacios(t *testing.T) {
	m := newDemo(120, 40)
	if n := m.Selected(); n == nil || n.Name != "~/proyectos" {
		t.Fatalf("el cursor debe empezar en la primera carpeta, está en %v", n)
	}
	for range 50 {
		press(m, "down")
		if m.Selected() == nil {
			t.Fatal("el cursor quedó en una fila no seleccionable")
		}
	}
	if m.Selected().Name != "inventario-casa" {
		t.Errorf("al bajar todo debe quedar en la última conexión, quedó en %s", m.Selected().Name)
	}
	press(m, "home")
	if m.Selected().Name != "~/proyectos" {
		t.Error("inicio vuelve a la primera")
	}
}

func TestAbrirCerrarEIrAlPadre(t *testing.T) {
	m := newDemo(120, 40)
	press(m, "down") // hotel-plazas (abierto)
	if m.Selected().Name != "hotel-plazas" {
		t.Fatalf("seleccionado %s", m.Selected().Name)
	}
	press(m, "left")
	if m.Selected().Open {
		t.Error("← cierra el proyecto")
	}
	press(m, "left")
	if m.Selected().Name != "~/proyectos" {
		t.Error("← sobre un nodo cerrado va al padre")
	}
	press(m, "down", "right", "right")
	if m.Selected().Name != "plazas" {
		t.Errorf("→ abre y luego entra al primer hijo; quedó en %s", m.Selected().Name)
	}
}

func TestBusquedaFiltraYResalta(t *testing.T) {
	m := newDemo(120, 40)
	press(m, "/", "vnt")
	s := screen(m)
	if !strings.Contains(s, "ventas") || strings.Contains(s, "hotel-plazas") {
		t.Errorf("la búsqueda debe dejar solo lo que coincide:\n%s", s)
	}
	if n := m.Selected(); n == nil || !m.rows[m.cur].hit {
		t.Errorf("el cursor debe quedar en una coincidencia, está en %v", m.Selected())
	}
	press(m, "esc")
	if m.query != "" || !strings.Contains(screen(m), "hotel-plazas") {
		t.Error("esc limpia la búsqueda")
	}
	if _, ok := fuzzy("xyz", "ventas"); ok {
		t.Error("fuzzy no debe coincidir")
	}
}

func TestMoverConexionAGrupo(t *testing.T) {
	m := newDemo(120, 40)
	press(m, "down", "down") // plazas
	conn := m.Selected()
	if conn.Name != "plazas" {
		t.Fatalf("seleccionado %s", conn.Name)
	}
	press(m, "m", "enter") // primer grupo: Producción
	if conn.parent == nil || conn.parent.Name != "Producción" {
		t.Fatalf("plazas debe estar en Producción, está en %v", conn.parent)
	}
	if m.Selected() != conn {
		t.Error("el cursor sigue a la conexión movida")
	}
	if conn.Conn.Project != "hotel-plazas" {
		t.Error("la conexión conserva su origen")
	}
	// Mover a un grupo nuevo desde el selector.
	press(m, "m", "up", "enter", "Clientes", "enter")
	if conn.parent == nil || conn.parent.Name != "Clientes" {
		t.Errorf("plazas debe estar en el grupo nuevo Clientes, está en %v", conn.parent)
	}
}

func TestRevisarCarpetaSoloAgrega(t *testing.T) {
	m := newDemo(120, 40)
	folder := m.Selected()
	before := len(folder.Children)
	press(m, "r")
	if len(folder.Children) != before+1 {
		t.Fatalf("revisar debe agregar un proyecto nuevo: %d → %d", before, len(folder.Children))
	}
	press(m, "home", "r")
	if len(folder.Children) != before+1 {
		t.Error("revisar otra vez no debe duplicar ni quitar")
	}
}

func TestAgregarCarpetaDeProyectos(t *testing.T) {
	m := newDemo(120, 40)
	before := len(m.ws.Folders)
	press(m, "a", "enter", "enter") // menú → carpeta → revisar ~/codigo
	sm := m.modal.(*scanModal)
	sm.started = sm.started.Add(-10 * time.Second) // termina la animación de revisión
	press(m, "down", "space", "enter")             // desmarca crm-interno
	if len(m.ws.Folders) != before+1 {
		t.Fatal("no se agregó la carpeta")
	}
	f := m.ws.Folders[len(m.ws.Folders)-1]
	if len(f.Children) != 2 || len(f.Omitted) != 2 {
		t.Errorf("proyectos %d (esperaba 2), omitidas %v", len(f.Children), f.Omitted)
	}
	for _, p := range f.Children {
		if p.Name == "hotel-plazas" || p.Name == "crm-interno" {
			t.Errorf("%s no debía agregarse", p.Name)
		}
	}
	if m.Selected() != f {
		t.Error("el cursor va a la carpeta nueva")
	}
}

func TestConexionManualRechazaContrasenaEnURL(t *testing.T) {
	m := newDemo(120, 40)
	press(m, "n", "local", "tab", "tab", "mysql://root:secreta@127.0.0.1/app")
	m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	f, ok := m.modal.(*connForm)
	if !ok || !strings.Contains(f.err, "contraseña") {
		t.Fatalf("debe rechazar la contraseña en la URL; err=%q", f.err)
	}
	for range len(":secreta@127.0.0.1/app") {
		press(m, "backspace")
	}
	press(m, "@127.0.0.1/app")
	m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	if m.modal != nil {
		t.Fatalf("debió guardarse; err=%q", m.modal.(*connForm).err)
	}
	n := m.Selected()
	if n == nil || n.Name != "local" || n.Conn.User != "root" || n.Conn.Database != "app" {
		t.Errorf("conexión guardada mal: %+v", n)
	}
}

func TestBienvenidaSinConexiones(t *testing.T) {
	m := New(theme.Default(), "0.0.0", &Workspace{})
	m.Resize(100, 30)
	s := screen(m)
	for _, want := range []string{"Aún no hay conexiones", "Carpeta de proyectos", "Conexión manual", "Grupo"} {
		if !strings.Contains(s, want) {
			t.Errorf("la bienvenida debe mostrar %q", want)
		}
	}
	press(m, "g", "Mío", "enter")
	if len(m.ws.Groups) != 1 || m.Selected() == nil {
		t.Error("crear un grupo desde la bienvenida")
	}
}

func TestDetalleNoMuestraContrasenas(t *testing.T) {
	m := newDemo(140, 40)
	press(m, "down", "down")
	s := screen(m)
	if !strings.Contains(s, "DB_PASSWORD") || !strings.Contains(s, "nunca guarda contraseñas") {
		t.Errorf("el detalle debe decir de dónde sale la contraseña:\n%s", s)
	}
}
