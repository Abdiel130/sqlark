// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Abdiel130/sqlark/internal/config"
)

// Un archivo que sqlark no puede leer no se pierde: antes de que el siguiente
// guardado lo reemplace, queda copiado en «archivo.bak».
func TestArchivosDanadosQuedanCopiados(t *testing.T) {
	const roto = "[data\npage_rows = "
	cases := []struct {
		name string
		load func(path string) error
	}{
		{"config.toml", func(p string) error { _, err := config.NewFileSettings(p).LoadSettings(); return err }},
		{"keymap.toml", func(p string) error { _, err := config.NewFileKeymap(p).LoadKeymap(); return err }},
		{"prefs.toml", func(p string) error { _, _ = config.NewFilePrefs(p).LoadPrefs(); return nil }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), c.name)
			if err := os.WriteFile(path, []byte(roto), 0o600); err != nil {
				t.Fatal(err)
			}
			_ = c.load(path)
			data, err := os.ReadFile(path + ".bak")
			if err != nil || string(data) != roto {
				t.Fatalf("la copia debe tener el archivo original: %q, %v", data, err)
			}
		})
	}
}
