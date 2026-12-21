// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package home

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Abdiel130/sqlark/internal/config"
	_ "github.com/Abdiel130/sqlark/internal/drivers/all"
	"github.com/Abdiel130/sqlark/internal/theme"
	"github.com/Abdiel130/sqlark/internal/tui/keys"
	"github.com/Abdiel130/sqlark/internal/vault"
)

// drain corre las tareas como lo haría Bubble Tea, pero en orden y sin
// hilos, y entrega sus resultados al modelo.
func drain(m *Model, cmd tea.Cmd) {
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

// press simula una tecla: nombres especiales ("down", "enter"…) o texto.
func press(m *Model, keys ...string) {
	special := map[string]rune{
		"up": tea.KeyUp, "down": tea.KeyDown, "left": tea.KeyLeft, "right": tea.KeyRight,
		"enter": tea.KeyEnter, "esc": tea.KeyEscape, "tab": tea.KeyTab, "space": tea.KeySpace,
		"backspace": tea.KeyBackspace, "home": tea.KeyHome, "end": tea.KeyEnd,
	}
	for _, k := range keys {
		if code, ok := special[k]; ok {
			drain(m, m.Update(tea.KeyPressMsg{Code: code}))
			continue
		}
		for _, r := range k {
			drain(m, m.Update(tea.KeyPressMsg{Code: r, Text: string(r)}))
		}
	}
}

func ctrl(m *Model, r rune) { drain(m, m.Update(tea.KeyPressMsg{Code: r, Mod: tea.ModCtrl})) }

// demo arma la demostración en una carpeta temporal que hace de HOME, así
// las rutas se ven como «~/proyectos».
func demo(t *testing.T) (*Model, string) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("HOME", root)
	now := time.Now()
	f, err := Demo(root, now)
	if err != nil {
		t.Fatal(err)
	}
	store := config.NewMemoryStore(f)
	for name, at := range DemoUsage(now) {
		_ = store.Touch(name, at)
	}
	m := New(theme.Default(), "0.0.0", Options{Store: store, Timeout: 2 * time.Second})
	t.Cleanup(func() { _ = m.Close() })
	return m, root
}

func newDemo(t *testing.T, w, h int) *Model {
	t.Helper()
	m, _ := demo(t)
	m.Resize(w, h)
	return m
}

func screen(m *Model) string { return ansi.Strip(strings.Join(m.Lines(), "\n")) }

// selectName mueve el cursor hasta el nodo con ese nombre.
func selectName(t *testing.T, m *Model, name string) *Node {
	t.Helper()
	press(m, "home")
	for range len(m.rows) {
		if n := m.Selected(); n != nil && n.Name == name {
			return n
		}
		press(m, "down")
	}
	t.Fatalf("no se encontró %q en el árbol:\n%s", name, screen(m))
	return nil
}

// TestPantallaMideLaTerminal: en cualquier tamaño, con o sin ventanas, la
// pantalla mide exactamente la terminal.
func TestPantallaMideLaTerminal(t *testing.T) {
	m0, _ := demo(t)
	for _, sz := range [][2]int{{30, 8}, {60, 20}, {80, 24}, {120, 40}, {220, 60}} {
		for _, keys := range [][]string{nil, {"a"}, {"?"}, {"p"}, {"n"}, {"g"}, {"down", "down", "m"}, {"down", "down", "d"}} {
			m := New(theme.Default(), "0.0.0", Options{Store: m0.store})
			m.Resize(sz[0], sz[1])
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
	s := screen(newDemo(t, 120, 40))
	for _, want := range []string{SectionFolders, SectionGroups, SectionLoose, "~/proyectos", "hotel-plazas", "Producción", "inventario-casa"} {
		if !strings.Contains(s, want) {
			t.Errorf("falta %q en la pantalla:\n%s", want, s)
		}
	}
	if strings.Contains(s, "nuevo-servicio") {
		t.Error("nuevo-servicio no se agregó en la demostración: lo encuentra «revisar de nuevo»")
	}
}

func TestCursorSaltaSeccionesYEspacios(t *testing.T) {
	m := newDemo(t, 120, 40)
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
	m := newDemo(t, 120, 40)
	press(m, "down") // facturacion-api (cerrado; los proyectos van en orden)
	p := selectName(t, m, "hotel-plazas")
	if p.Open {
		t.Fatal("los proyectos empiezan cerrados")
	}
	press(m, "right")
	if !m.Selected().Open {
		t.Error("→ abre el proyecto")
	}
	press(m, "left")
	if m.Selected().Open {
		t.Error("← cierra el proyecto")
	}
	press(m, "left")
	if m.Selected().Name != "~/proyectos" {
		t.Error("← sobre un nodo cerrado va al padre")
	}
	selectName(t, m, "hotel-plazas")
	press(m, "right", "right")
	if m.Selected().Name != "plazas" {
		t.Errorf("→ abre y luego entra al primer hijo; quedó en %s", m.Selected().Name)
	}
	// Cerrar y abrir sobrevive a reconstruir el árbol.
	m.rebuild("")
	if n := selectName(t, m, "hotel-plazas"); !n.Open {
		t.Error("lo abierto sigue abierto tras reconstruir")
	}
}

func TestBusquedaFiltraYResalta(t *testing.T) {
	m := newDemo(t, 120, 40)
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

func TestMoverConexionAGrupoSeGuarda(t *testing.T) {
	m := newDemo(t, 120, 40)
	selectName(t, m, "hotel-plazas")
	press(m, "right", "down") // plazas
	if m.Selected().Name != "plazas" {
		t.Fatalf("seleccionado %s", m.Selected().Name)
	}
	press(m, "m", "enter") // primer grupo: Producción
	n := m.Selected()
	if n.Name != "plazas" || n.parent == nil || n.parent.Name != "Producción" {
		t.Fatalf("plazas debe estar en Producción y con el cursor encima: %v en %v", n.Name, n.parent)
	}
	f, _ := m.store.Load()
	if c, _ := f.Connection("plazas"); c.Group != "Producción" || c.Project != "hotel-plazas" {
		t.Errorf("se guarda en el grupo y conserva su origen: %+v", c)
	}
	// Mover a un grupo nuevo desde el selector.
	press(m, "m", "up", "enter", "Clientes", "enter")
	if n := m.Selected(); n.parent == nil || n.parent.Name != "Clientes" {
		t.Errorf("plazas debe estar en el grupo nuevo Clientes, está en %v", n.parent)
	}
	// Sin grupo: vuelve a su proyecto.
	press(m, "m")
	for range len(m.ws.Groups) {
		press(m, "down")
	}
	press(m, "enter")
	if n := m.Selected(); n.parent == nil || n.parent.Name != "hotel-plazas" {
		t.Errorf("sin grupo vuelve a su proyecto, está en %v", n.parent)
	}
}

func TestRevisarCarpetaSoloAgrega(t *testing.T) {
	m := newDemo(t, 120, 40)
	folder := m.Selected()
	before := len(folder.Children)
	press(m, "r")
	folder = m.ws.find(folder.ID)
	if len(folder.Children) != before+1 || m.ws.find(projectID(folder.FolderPath, "nuevo-servicio")) == nil {
		t.Fatalf("revisar debe agregar nuevo-servicio: %d → %d", before, len(folder.Children))
	}
	press(m, "home", "r")
	if len(m.ws.find(folder.ID).Children) != before+1 {
		t.Error("revisar otra vez no debe duplicar ni quitar")
	}
}

func TestAgregarCarpetaDeProyectos(t *testing.T) {
	m, root := demo(t)
	m.Resize(120, 40)
	dir := filepath.Join(root, "codigo")
	for name, body := range map[string]string{
		"tienda/.env":  "DB_HOST=127.0.0.1\nDB_DATABASE=tienda\nQUEUE_DB_DATABASE=tienda_colas\n",
		"crm/.env":     "DATABASE_URL=mariadb://crm@10.0.0.20/crm\n",
		"diseno/x.txt": "",
	} {
		p := filepath.Join(dir, name)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, []byte(body), 0o600)
	}
	before := len(m.ws.Folders)
	press(m, "a", "enter", "~/codigo", "enter") // menú → carpeta → revisar
	sm := m.modal.(*scanModal)
	sm.started = sm.started.Add(-10 * time.Second) // termina la animación
	m.now = time.Now()
	press(m, "space", "enter") // desmarca crm (el primero, por orden)
	if len(m.ws.Folders) != before+1 {
		t.Fatal("no se agregó la carpeta")
	}
	f := m.Selected()
	if f.Kind != KindFolder || len(f.Children) != 1 || f.Children[0].Name != "tienda" || len(f.Omitted) != 1 {
		t.Fatalf("carpeta: %+v", f)
	}
	if f.Children[0].Conns() != 2 {
		t.Errorf("tienda trae dos conexiones (principal y colas): %d", f.Children[0].Conns())
	}
	// La misma carpeta no se agrega dos veces.
	press(m, "p", "~/codigo", "enter")
	if sm, ok := m.modal.(*scanModal); !ok || !strings.Contains(sm.err, "ya está") {
		t.Errorf("debe avisar que la carpeta ya está: %+v", m.modal)
	}
}

// formTo lleva el cursor del formulario al campo id.
func formTo(t *testing.T, m *Model, id int) {
	t.Helper()
	f := m.modal.(*connForm)
	for range 20 {
		if f.cur() == id {
			return
		}
		press(m, "tab")
	}
	t.Fatalf("el formulario no tiene el campo %d", id)
}

// engineTo elige el motor por nombre en el formulario.
func engineTo(t *testing.T, m *Model, name string) {
	t.Helper()
	formTo(t, m, fEngine)
	f := m.modal.(*connForm)
	for range len(f.engines) {
		if f.info().Name == name {
			return
		}
		press(m, "right")
	}
	t.Fatalf("no está el motor %s", name)
}

func TestConexionManualPorCampos(t *testing.T) {
	m := newDemo(t, 120, 40)
	press(m, "n", "local")
	engineTo(t, m, "mysql")
	formTo(t, m, fHost)
	press(m, "db.local")
	formTo(t, m, fPort)
	press(m, "33a07") // la letra se ignora
	formTo(t, m, fUser)
	press(m, "root")
	formTo(t, m, fDatabase)
	press(m, "app")
	formTo(t, m, fPwMode)
	press(m, "right") // variable de entorno
	formTo(t, m, fPwValue)
	press(m, "mi clave")
	ctrl(m, 's')
	if f, ok := m.modal.(*connForm); !ok || !strings.Contains(f.err, "nombre de la variable") || f.cur() != fPwValue {
		t.Fatalf("una contraseña escrita en lugar del nombre de la variable se rechaza: %+v", m.modal)
	}
	for range len("mi clave") {
		press(m, "backspace")
	}
	press(m, "LOCAL_PW")
	formTo(t, m, fMode)
	press(m, "left") // de lectura y escritura a solo lectura (da la vuelta)
	ctrl(m, 's')
	if m.modal != nil {
		t.Fatalf("debió guardarse; err=%q", m.modal.(*connForm).err)
	}
	n := m.Selected()
	if n == nil || n.Name != "local" || n.Conn.Host != "db.local" || n.Conn.Port != 3307 || !n.Conn.ReadOnly {
		t.Errorf("conexión mal: %+v", n.Conn)
	}
	saved, _ := m.store.Load()
	c, _ := saved.Connection("local")
	if c.Driver != "mysql" || c.User != "root" || c.Database != "app" || c.PasswordEnv != "LOCAL_PW" || c.URL != "" {
		t.Errorf("guardada: %+v", c)
	}

	// Sin puerto ni servidor se usan los de siempre.
	press(m, "n", "otra")
	engineTo(t, m, "mysql")
	ctrl(m, 's')
	saved, _ = m.store.Load()
	otra, _ := saved.Connection("otra")
	if otra.Host != defaultHost || otra.Port != 0 {
		t.Errorf("valores por defecto: %+v", otra)
	}
	if cfg, _ := otra.Config(); cfg.Port != 3306 {
		t.Errorf("el puerto por defecto sale del motor: %+v", cfg)
	}
}

func TestConexionManualArchivoYPrueba(t *testing.T) {
	m, root := demo(t)
	m.Resize(120, 40)
	press(m, "n", "inv2")
	engineTo(t, m, "sqlite")
	if fs := m.modal.(*connForm).fields(); slices.Contains(fs, fHost) || !slices.Contains(fs, fFile) {
		t.Fatalf("un motor de archivo pide la ruta, no el servidor: %v", fs)
	}
	formTo(t, m, fFile)
	press(m, "~/no-existe.sqlite")
	ctrl(m, 's')
	if f := m.modal.(*connForm); !strings.Contains(f.err, "No se encontró") {
		t.Errorf("archivo inexistente: %q", f.err)
	}
	for range len("~/no-existe.sqlite") {
		press(m, "backspace")
	}
	press(m, "~/datos/inventario.sqlite")
	ctrl(m, 't')
	if f := m.modal.(*connForm); !f.testOK || !strings.Contains(f.testText, "sqlite") {
		t.Errorf("probar debe conectar: %+v", f)
	}
	ctrl(m, 's')
	saved, _ := m.store.Load()
	if c, ok := saved.Connection("inv2"); !ok || c.Path != "~/datos/inventario.sqlite" || c.Driver != "sqlite" {
		t.Errorf("guardada: %+v (root %s)", c, root)
	}
}

func TestProbarConexionFallida(t *testing.T) {
	m := newDemo(t, 120, 40)
	press(m, "n", "x")
	engineTo(t, m, "mysql")
	formTo(t, m, fPort)
	press(m, "1") // puerto cerrado: falla de inmediato
	ctrl(m, 't')
	f := m.modal.(*connForm)
	if f.testOK || !strings.Contains(f.testText, "revisa") {
		t.Errorf("el error de la prueba trae qué revisar: %+v", f)
	}
	if s := screen(m); !strings.Contains(s, "Probando") && !strings.Contains(s, "revisa") {
		t.Errorf("se ve el resultado:\n%s", s)
	}
}

func TestConectarSQLiteMuestraBasesYTablas(t *testing.T) {
	m := newDemo(t, 140, 40)
	n := selectName(t, m, "inventario-casa")
	press(m, "enter")
	st := m.conns[n.Name]
	if st == nil || st.status != statusConnected {
		t.Fatalf("debía conectar: %+v", st)
	}
	n = m.Selected()
	if !n.Open || len(n.Children) == 0 || n.Children[0].Name != "main" {
		t.Fatalf("debe mostrar la base main: %+v", n.Children)
	}
	s := screen(m)
	if !strings.Contains(s, "Conectada") || !strings.Contains(s, "sqlite") {
		t.Errorf("el detalle muestra el estado:\n%s", s)
	}
	if _, ok := st.tables["main"]; !ok || !m.ws.find(dbID(n.Name, "main")).Open {
		t.Error("la única base se abre sola y se leen sus tablas")
	}
	press(m, "x")
	if m.conns[n.Name].status != statusIdle || m.mgr.Len() != 0 {
		t.Error("x desconecta y cierra la sesión")
	}
	if used, _ := m.store.LastUsed(); used[n.Name].IsZero() {
		t.Error("conectar registra el último uso")
	}
}

func TestErrorDeConexionSeMuestra(t *testing.T) {
	m := newDemo(t, 140, 40)
	// El servidor de la demostración no existe: el error se ve con su sugerencia.
	selectName(t, m, "Pruebas locales")
	press(m, "down")
	name := m.Selected().Name
	t.Setenv("SQLARK_TEST_PASSWORD", "x")
	// Se apunta a un puerto cerrado para que falle rápido.
	if !m.save(func(f *config.File) error {
		c, _ := f.Connection(name)
		c.URL = "mysql://root@127.0.0.1:1/sqlark"
		return nil
	}) {
		t.Fatal("no se guardó")
	}
	m.rebuild("")
	press(m, "enter")
	if st := m.conns[name]; st == nil || st.status != statusFailed {
		t.Fatalf("debía fallar: %+v", st)
	}
	if s := screen(m); !strings.Contains(s, "No se pudo conectar") || !strings.Contains(s, "revisa") {
		t.Errorf("el detalle explica el error:\n%s", s)
	}
}

func TestQuitarConexionYGrupo(t *testing.T) {
	m := newDemo(t, 120, 40)
	selectName(t, m, "ventas")
	press(m, "d", "enter")
	f, _ := m.store.Load()
	if _, ok := f.Connection("ventas"); ok {
		t.Error("ventas debía quitarse")
	}
	selectName(t, m, "Producción")
	press(m, "d", "enter")
	f, _ = m.store.Load()
	if c, _ := f.Connection("nomina"); c.Group != "" || f.GroupIndex("Producción") >= 0 {
		t.Errorf("al quitar el grupo, nomina queda sin grupo: %+v", c)
	}
	if !strings.Contains(screen(m), "nomina") {
		t.Error("nomina sigue en el árbol")
	}
}

func TestBienvenidaSinConexiones(t *testing.T) {
	m := New(theme.Default(), "0.0.0", Options{})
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

func TestArchivoDanadoNoSeSobrescribe(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "connections.toml")
	_ = os.WriteFile(p, []byte("[[connection]]\nname = 'x'\npassword = 'no'\n"), 0o600)
	m := New(theme.Default(), "0.0.0", Options{Store: config.NewFileStore(p, filepath.Join(dir, "h.toml"))})
	m.Resize(100, 30)
	if s := screen(m); !strings.Contains(s, "No se pudo leer connections.toml") {
		t.Fatalf("debe explicar el error:\n%s", s)
	}
	press(m, "g", "G", "enter")
	data, _ := os.ReadFile(p)
	if !strings.Contains(string(data), "password = 'no'") {
		t.Error("con el archivo dañado no se guarda nada")
	}
}

func TestDetalleNoMuestraContrasenas(t *testing.T) {
	m := newDemo(t, 140, 40)
	selectName(t, m, "hotel-plazas")
	press(m, "right", "down")
	s := screen(m)
	if !strings.Contains(s, "DB_PASSWORD") || !strings.Contains(s, "nunca guarda contraseñas") {
		t.Errorf("el detalle debe decir de dónde sale la contraseña:\n%s", s)
	}
}

func TestPedirAlConectarPideAntesDeIntentar(t *testing.T) {
	m := newDemo(t, 120, 40)
	if !m.save(func(f *config.File) error {
		return f.AddConnection(config.Connection{Name: "pide", Driver: "mysql", Host: "127.0.0.1", Port: 1, User: "root"})
	}) {
		t.Fatal("no se guardó")
	}
	m.rebuild(connID("pide"))
	selectName(t, m, "pide")
	press(m, "enter")
	p, ok := m.modal.(*passwordModal)
	if !ok || !p.asked || p.wrong {
		t.Fatalf("debe pedir la contraseña antes de conectar: %#v", m.modal)
	}
	if st := m.conns["pide"]; st != nil && st.status != statusIdle {
		t.Errorf("no se intenta conectar antes de tener la contraseña: %+v", st)
	}
	if s := screen(m); !strings.Contains(s, "vacía si el usuario no tiene") {
		t.Errorf("la ventana explica que puede ir vacía:\n%s", s)
	}
	press(m, "enter") // vacía: ahora sí intenta (y falla: puerto cerrado)
	if st := m.conns["pide"]; st == nil || st.status != statusFailed {
		t.Errorf("con la contraseña escrita se conecta: %+v", st)
	}
}

func TestEditarConexion(t *testing.T) {
	m := newDemo(t, 120, 40)
	selectName(t, m, "mysql-docker")
	press(m, "e")
	f, ok := m.modal.(*connForm)
	if !ok || f.editing != "mysql-docker" {
		t.Fatalf("e abre el formulario de edición: %#v", m.modal)
	}
	// La URL guardada se reparte en sus campos.
	if f.info().Name != "mysql" || f.host.value != "127.0.0.1" || f.port.value != "13306" || f.user.value != "root" ||
		f.database.value != "sqlark" || f.pwMode != pwEnv || f.pwValue.value != "SQLARK_TEST_PASSWORD" || f.group == 0 {
		t.Fatalf("datos precargados: %+v", f)
	}
	if !strings.Contains(screen(m), "Editar conexión") {
		t.Error("el título dice que se edita")
	}
	formTo(t, m, fName)
	press(m, "-2")
	formTo(t, m, fHost)
	for range len("127.0.0.1") {
		press(m, "backspace")
	}
	press(m, "db.local")
	ctrl(m, 's')
	if m.modal != nil {
		t.Fatalf("debió guardarse: %q", m.modal.(*connForm).err)
	}
	saved, _ := m.store.Load()
	c, ok := saved.Connection("mysql-docker-2")
	if _, viejo := saved.Connection("mysql-docker"); !ok || viejo {
		t.Fatalf("renombrada: %+v", saved.Connections)
	}
	if c.URL != "" || c.Host != "db.local" || c.Port != 13306 || c.Database != "sqlark" || c.Group != "Pruebas locales" {
		t.Errorf("editada: %+v", c)
	}
	if n := m.Selected(); n == nil || n.Name != "mysql-docker-2" {
		t.Errorf("queda seleccionada la conexión editada: %+v", n)
	}
	if _, ok := m.used["mysql-docker-2"]; !ok {
		t.Error("el último uso sigue a la conexión renombrada")
	}

	// Otro nombre ocupado no se acepta.
	press(m, "e")
	formTo(t, m, fName)
	for range len("mysql-docker-2") {
		press(m, "backspace")
	}
	press(m, "mariadb-docker")
	ctrl(m, 's')
	if f, ok := m.modal.(*connForm); !ok || !strings.Contains(f.err, "Ya hay") {
		t.Errorf("nombre ocupado: %#v", m.modal)
	}
}

func TestEditarConexionDeEnvSoloNombreModoYGrupo(t *testing.T) {
	m := newDemo(t, 120, 40)
	saved, _ := m.store.Load()
	var name string
	for _, c := range saved.Connections {
		if c.FromEnv() {
			name = c.Name
			break
		}
	}
	selectName(t, m, "hotel-plazas")
	press(m, "right")
	for range 10 {
		if n := m.Selected(); n != nil && n.Kind == KindConn {
			name = n.Name
			break
		}
		press(m, "down")
	}
	orig, _ := saved.Connection(name)
	press(m, "e")
	f := m.modal.(*connForm)
	if !f.fromEnv || slices.Contains(f.fields(), fHost) {
		t.Fatalf("de .env solo se editan nombre, modo y grupo: %v", f.fields())
	}
	if !strings.Contains(screen(m), ".env") {
		t.Error("explica dónde se cambian los datos")
	}
	formTo(t, m, fMode)
	press(m, "right") // producción
	ctrl(m, 's')
	saved, _ = m.store.Load()
	c, _ := saved.Connection(name)
	if !c.IsProduction() || c.ReadOnly || c.EnvFile != orig.EnvFile || c.Env != orig.Env || c.Project != orig.Project {
		t.Errorf("conserva el origen: %+v", c)
	}
}

func TestEnterConectaYPideAbrirLaBase(t *testing.T) {
	m := newDemo(t, 140, 40)
	selectName(t, m, "inventario-casa")
	press(m, "enter")
	req, ok := m.TakeOpen()
	if !ok || req.Conn != "inventario-casa" || req.Database != "main" || req.Engine != "sqlite" {
		t.Fatalf("Enter conecta y pide abrir su base: %+v %v", req, ok)
	}
	if req.Y != m.CursorY() || req.Y < bodyTop {
		t.Errorf("el telón se abre desde la fila del cursor: %d", req.Y)
	}
	if _, ok := m.TakeOpen(); ok {
		t.Error("el pedido se entrega una sola vez")
	}
	// En la base y en una tabla, Enter también abre (la tabla, ya elegida).
	selectName(t, m, "main")
	press(m, "enter")
	if req, ok := m.TakeOpen(); !ok || req.Database != "main" || req.Table != "" {
		t.Errorf("Enter en la base: %+v", req)
	}
	// → solo conecta, sin abrir.
	press(m, "x")
	selectName(t, m, "inventario-casa")
	press(m, "right")
	if _, ok := m.TakeOpen(); ok {
		t.Error("→ conecta sin abrir la base")
	}
}

func TestRatonEnElArbol(t *testing.T) {
	m := newDemo(t, 140, 40)
	selectName(t, m, "inventario-casa")
	y := m.CursorY()
	press(m, "home")
	drain(m, m.Mouse(tea.MouseClickMsg{X: 6, Y: y, Button: tea.MouseLeft}))
	if n := m.Selected(); n == nil || n.Name != "inventario-casa" {
		t.Fatalf("clic elige la fila: %+v", n)
	}
	drain(m, m.Mouse(tea.MouseClickMsg{X: 6, Y: y, Button: tea.MouseLeft}))
	if _, ok := m.TakeOpen(); !ok {
		t.Error("doble clic hace lo mismo que Enter")
	}
	before := m.cur
	drain(m, m.Mouse(tea.MouseWheelMsg{X: 6, Y: 10, Button: tea.MouseWheelUp}))
	if m.cur >= before {
		t.Error("la rueda sube")
	}
}

func TestDetalleRenombrarYQuitarEnBoveda(t *testing.T) {
	v := vault.New(filepath.Join(t.TempDir(), "vault.enc"), vault.NewMemoryCache(), time.Hour)
	if err := v.Create("maestra-123456"); err != nil {
		t.Fatal(err)
	}
	_ = v.SetDB("mi-db", "secreto-99")

	store := config.NewMemoryStore(&config.File{
		Connections: []config.Connection{{
			Name: "mi-db", Driver: "mysql", Host: "127.0.0.1", User: "root",
		}},
	})
	m := New(theme.Default(), "0.0.0", Options{Store: store, Vault: v, Timeout: 2 * time.Second})
	t.Cleanup(func() { _ = m.Close() })
	m.Resize(120, 40)

	selectName(t, m, "mi-db")
	if s := screen(m); !strings.Contains(s, "guardada en la bóveda") {
		t.Errorf("el detalle debe indicar que la contraseña está en la bóveda:\n%s", s)
	}

	// Renombrar la conexión mueve el secreto en la bóveda.
	press(m, "e")
	formTo(t, m, fName)
	press(m, "-2")
	ctrl(m, 's')
	if m.modal != nil {
		t.Fatalf("error al renombrar: %q", m.modal.(*connForm).err)
	}
	if _, ok := v.GetDB("mi-db"); ok {
		t.Error("el nombre viejo no debe quedar en la bóveda")
	}
	if pw, ok := v.GetDB("mi-db-2"); !ok || pw != "secreto-99" {
		t.Errorf("el secreto debe seguir bajo el nombre nuevo: %q %v", pw, ok)
	}

	// Quitar la conexión borra el secreto de la bóveda.
	selectName(t, m, "mi-db-2")
	press(m, "d", "enter")
	if _, ok := v.GetDB("mi-db-2"); ok {
		t.Error("al quitar la conexión debe borrarse su secreto de la bóveda")
	}
}

func TestPieSigueLosAtajosDelUsuario(t *testing.T) {
	m := newDemo(t, 160, 40)
	if err := m.o.Keys.Replace(keys.Home, keys.Quit, "y"); err != nil {
		t.Fatal(err)
	}
	if s := screen(m); !strings.Contains(s, "y salir") || strings.Contains(s, "q salir") {
		t.Errorf("el pie muestra la tecla nueva de salir:\n%s", s)
	}
}
