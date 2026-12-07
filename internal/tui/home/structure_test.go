// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package home

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// connected abre la demostración y conecta el SQLite de inventario.
func connected(t *testing.T, production, readOnly bool) (*Model, string) {
	t.Helper()
	m := newDemo(t, 140, 40)
	const name = "inventario-casa"
	c, ok := m.file.Connection(name)
	if !ok {
		t.Fatal("falta la conexión de la demostración")
	}
	c.Production, c.ReadOnly = &production, readOnly
	selectName(t, m, name)
	press(m, "enter")
	if st := m.conns[name]; st == nil || st.status != statusConnected {
		t.Fatalf("debía conectar: %+v", st)
	}
	return m, name
}

func modalScreen(m *Model) string {
	title, body, _ := m.modal.view(m)
	return ansi.Strip(title + "\n" + strings.Join(body, "\n") + "\n" + m.modal.hints(m))
}

func TestCrearYEliminarTablaDesdeElArbol(t *testing.T) {
	m, conn := connected(t, false, false)
	selectName(t, m, conn)
	press(m, "c")
	if _, ok := m.modal.(*ddlModal); !ok {
		t.Fatalf("c en una conexión SQLite abre una tabla nueva:\n%s", screen(m))
	}
	press(m, "productos")
	ctrl(m, 's')
	if m.modal != nil {
		t.Fatalf("en modo normal se crea sin preguntar:\n%s", modalScreen(m))
	}
	if n := m.Selected(); n == nil || n.Kind != KindTable || n.Name != "productos" || n.Database != "main" {
		t.Fatalf("el cursor queda en la tabla nueva: %+v", n)
	}
	press(m, "d")
	if s := modalScreen(m); !strings.Contains(s, "¿Estás seguro?") {
		t.Fatalf("eliminar pregunta s/n:\n%s", s)
	}
	press(m, "s")
	if m.modal != nil || m.ws.find(tableID(conn, "main", "productos")) != nil {
		t.Fatal("la tabla debe desaparecer del árbol")
	}
	if n := m.Selected(); n == nil || n.ID != dbID(conn, "main") {
		t.Fatalf("el cursor queda en su base: %+v", n)
	}
}

func TestProduccionConfirmaAlCrearYPideNombreAlEliminar(t *testing.T) {
	m, conn := connected(t, true, false)
	selectName(t, m, "main")
	press(m, "c", "caja")
	ctrl(m, 's')
	if s := modalScreen(m); !strings.Contains(s, "CREATE TABLE") || !strings.Contains(s, "¿Aplicar") {
		t.Fatalf("producción muestra el SQL y pregunta:\n%s", s)
	}
	press(m, "s")
	if m.ws.find(tableID(conn, "main", "caja")) == nil {
		t.Fatal("s crea la tabla")
	}
	press(m, "d")
	if s := modalScreen(m); !strings.Contains(s, "nombre exacto") {
		t.Fatalf("producción pide el nombre para eliminar:\n%s", s)
	}
	press(m, "s", "enter")
	if m.modal == nil || m.ws.find(tableID(conn, "main", "caja")) == nil {
		t.Fatal("s no basta en producción")
	}
	press(m, "backspace", "caja", "enter")
	if m.modal != nil || m.ws.find(tableID(conn, "main", "caja")) != nil {
		t.Fatal("con el nombre exacto se elimina")
	}
}

func TestSoloLecturaNoCambiaLaEstructuraDesdeElArbol(t *testing.T) {
	m, _ := connected(t, false, true)
	selectName(t, m, "main")
	press(m, "c")
	if m.modal != nil || !strings.Contains(m.toast.text, "solo lectura") {
		t.Fatalf("solo lectura explica por qué: %q", m.toast.text)
	}
}

func TestBaseSinConectarPidePrimeroConectar(t *testing.T) {
	m := newDemo(t, 140, 40)
	selectName(t, m, "inventario-casa")
	press(m, "c")
	if m.modal != nil || !strings.Contains(m.toast.text, "conéctala primero") {
		t.Fatalf("sin conexión no se abre el editor: %q", m.toast.text)
	}
}
