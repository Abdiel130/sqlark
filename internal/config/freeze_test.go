// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package config_test

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Abdiel130/sqlark/internal/config"
	"github.com/Abdiel130/sqlark/internal/config/golden"
)

// Formatos congelados desde la 1.0: lo que sqlark guarda en disco. Si una de
// estas pruebas falla, se cambió una clave que ya existe en archivos de los
// usuarios. Ver «Compatibilidad» en docs/configuracion.md.

func TestFormatoConnectionsToml(t *testing.T) {
	golden.Check(t, "connections.toml.txt", golden.Schema("toml", config.File{}))
}

func TestFormatoConfigToml(t *testing.T) {
	var keys []string
	for _, d := range config.SettingDefs {
		keys = append(keys, d.Key)
	}
	golden.Check(t, "config.toml.txt", strings.Join(keys, "\n")+"\n")
}

// El espacio de trabajo vive en prefs.toml.
func TestFormatoPrefsYEspacioDeTrabajo(t *testing.T) {
	golden.Check(t, "prefs.toml.txt", golden.Schema("toml", config.Prefs{}))
}

func TestFormatoHistorialDeConsultas(t *testing.T) {
	golden.Check(t, "queries.jsonl.txt", golden.Schema("json", config.QueryEntry{}))
}

// Las variables de entorno SQLARK_* que lee sqlark están congeladas desde la
// 1.0 y documentadas en docs/configuracion.md.
func TestFormatoVariablesDeEntorno(t *testing.T) {
	re := regexp.MustCompile(`"(SQLARK_[A-Z0-9_]+)"`)
	found := map[string]bool{}
	err := filepath.WalkDir("../..", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == "testdata" || strings.HasPrefix(d.Name(), ".")) && path != "../.." {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, m := range re.FindAllStringSubmatch(string(data), -1) {
			// Las de las pruebas no son del usuario.
			if strings.HasPrefix(m[1], "SQLARK_TEST_") || m[1] == "SQLARK_UPDATE_GOLDEN" {
				continue
			}
			found[m[1]] = true
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	names := slices.Sorted(maps.Keys(found))
	golden.Check(t, "env.txt", strings.Join(names, "\n")+"\n")
	doc, err := os.ReadFile("../../docs/configuracion.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range names {
		if !strings.Contains(string(doc), n) {
			t.Errorf("%s no está documentada en docs/configuracion.md", n)
		}
	}
}
