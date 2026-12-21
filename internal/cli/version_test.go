// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/Abdiel130/sqlark/internal/driver"
)

var semverRe = regexp.MustCompile(`^\d+\.\d+\.\d+$`)

func readVersion(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	v := strings.TrimSpace(string(b))
	if !semverRe.MatchString(v) {
		t.Errorf("%s = %q: debe ser x.y.z", path, v)
	}
	return v
}

// TestEngineVersions: cada internal/<motor>/VERSION está en `engines` y
// coincide con su EngineVersion(); cada internal/drivers/<nombre>/VERSION
// corresponde a un adaptador registrado con ese nombre y esa Info.Version.
func TestEngineVersions(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join("..", "*", "VERSION"))
	onDisk := map[string]string{}
	for _, f := range files {
		onDisk[filepath.Base(filepath.Dir(f))] = readVersion(t, f)
	}
	seen := map[string]bool{}
	for _, e := range engines {
		seen[e.dir] = true
		v, ok := onDisk[e.dir]
		if !ok {
			t.Errorf("motor %s sin internal/%s/VERSION", e.dir, e.dir)
			continue
		}
		if got := e.version(); got != v {
			t.Errorf("%s.EngineVersion() = %q, VERSION dice %q", e.dir, got, v)
		}
	}
	for dir := range onDisk {
		if !seen[dir] {
			t.Errorf("internal/%s/VERSION existe pero %s no está en `engines` (internal/cli/engines.go)", dir, dir)
		}
	}

	adapters, _ := filepath.Glob(filepath.Join("..", "drivers", "*", "VERSION"))
	registered := map[string]bool{}
	for _, f := range adapters {
		name := filepath.Base(filepath.Dir(f))
		v := readVersion(t, f)
		d, err := driver.Lookup(name)
		if err != nil {
			// Un adaptador planeado (0.0.0) puede quedar fuera del binario
			// (PostgreSQL y SQL Server hasta después de la 1.0); uno que ya
			// funciona tiene que estar en drivers/all.
			if v != "0.0.0" {
				t.Errorf("internal/drivers/%s tiene VERSION %s pero no hay adaptador registrado con ese nombre (¿falta en drivers/all?)", name, v)
			}
			continue
		}
		registered[d.Info().Name] = true
		if d.Info().Name != name {
			t.Errorf("la carpeta internal/drivers/%s debe llamarse como el adaptador (%s)", name, d.Info().Name)
		}
		if d.Info().Version != v {
			t.Errorf("adaptador %s: Info.Version = %q, VERSION dice %q", name, d.Info().Version, v)
		}
	}
	for _, d := range driver.All() {
		if !registered[d.Info().Name] {
			t.Errorf("adaptador %s sin internal/drivers/%s/VERSION", d.Info().Name, d.Info().Name)
		}
	}
}

// TestChangelog: la primera línea de CHANGELOG.md es la versión general
// (# version=x.y.z) y existe la sección [Unreleased].
func TestChangelog(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "CHANGELOG.md"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	first, _, _ := strings.Cut(s, "\n")
	if !regexp.MustCompile(`^# version=\d+\.\d+\.\d+$`).MatchString(first) {
		t.Errorf("CHANGELOG.md debe empezar con '# version=x.y.z', empieza con %q", first)
	}
	if !strings.Contains(s, "\n## [Unreleased]\n") {
		t.Error("CHANGELOG.md debe tener la sección ## [Unreleased]")
	}
}

// La versión que muestra README.md es la de CHANGELOG.md; ./up-version.sh
// cambia las dos.
func TestReadmeVersion(t *testing.T) {
	changelog, err := os.ReadFile(filepath.Join("..", "..", "CHANGELOG.md"))
	if err != nil {
		t.Fatal(err)
	}
	readme, err := os.ReadFile(filepath.Join("..", "..", "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	want := regexp.MustCompile(`\A# version=(\S+)`).FindSubmatch(changelog)
	got := regexp.MustCompile(`<!-- version -->([^<]+)<!-- /version -->`).FindAllSubmatch(readme, -1)
	if want == nil || len(got) != 1 {
		t.Fatalf("README.md debe tener una sola versión entre <!-- version --> y <!-- /version --> (hay %d)", len(got))
	}
	if string(got[0][1]) != string(want[1]) {
		t.Errorf("README.md muestra la versión %s y CHANGELOG.md la %s: usar ./up-version.sh", got[0][1], want[1])
	}
}
