// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package home

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExportarEImportarDesdeElArbol(t *testing.T) {
	m, conn := connected(t, true, false)
	selectName(t, m, "main")
	press(m, "E")
	if s := modalScreen(m); !strings.Contains(s, "Exportar la base main") || !strings.Contains(s, "~/inventario-casa-") {
		t.Fatalf("E abre exportar con un nombre en la carpeta personal:\n%s", s)
	}
	press(m, "enter")
	if s := modalScreen(m); !strings.Contains(s, "Se guardó") {
		t.Fatalf("exportar:\n%s", s)
	}
	press(m, "enter")
	if m.modal != nil {
		t.Fatal("⏎ cierra el resultado")
	}
	files, _ := filepath.Glob(filepath.Join(os.Getenv("HOME"), "inventario-casa-*.sql"))
	if len(files) != 1 {
		t.Fatalf("respaldos: %v", files)
	}

	selectName(t, m, conn)
	press(m, "i")
	ctrl(m, 'u')
	press(m, files[0], "enter")
	if s := modalScreen(m); !strings.Contains(s, "Escribe "+conn) {
		t.Fatalf("producción en la raíz pide el nombre de la conexión:\n%s", s)
	}
	press(m, conn, "enter")
	if s := modalScreen(m); !strings.Contains(s, "Listo") {
		t.Fatalf("importar:\n%s", s)
	}
	press(m, "enter")
	if m.modal != nil {
		t.Fatal("⏎ cierra el resultado")
	}
}

func TestImportarSinConectarAvisa(t *testing.T) {
	m := newDemo(t, 140, 40)
	selectName(t, m, "inventario-casa")
	press(m, "i")
	if m.modal != nil {
		t.Fatal("sin conexión no abre la ventana")
	}
}
