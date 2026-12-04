// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package envfile_test

import (
	"strings"
	"testing"

	"github.com/Abdiel130/sqlark/internal/config/envfile"
)

func TestParse(t *testing.T) {
	t.Setenv("SQLARK_DEL_ENTORNO", "entorno")
	src := "\uFEFF# comentario\r\n" + `
APP_NAME=Hotel Plazas
export DB_HOST=127.0.0.1
DB_PORT = 3306 # puerto
DB_DATABASE="plazas"
DB_USERNAME='root'
DB_PASSWORD=pa$$word#sin-espacio
QUOTED="línea\nsegunda \"citada\" \$HOME"
SINGLE='literal ${DB_HOST}'
URL="mysql://${DB_USERNAME}@${DB_HOST}:${DB_PORT}/${DB_DATABASE}"
DEF=${NO_EXISTE:-por-defecto}
ENTORNO=${SQLARK_DEL_ENTORNO}
MULTI="uno
dos"
VACIA=
DB_HOST=127.0.0.2
`
	env, err := envfile.Parse(strings.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"APP_NAME":    "Hotel Plazas",
		"DB_HOST":     "127.0.0.2",
		"DB_PORT":     "3306",
		"DB_DATABASE": "plazas",
		"DB_USERNAME": "root",
		"DB_PASSWORD": "pa$$word#sin-espacio",
		"QUOTED":      "línea\nsegunda \"citada\" $HOME",
		"SINGLE":      "literal ${DB_HOST}",
		"URL":         "mysql://root@127.0.0.1:3306/plazas",
		"DEF":         "por-defecto",
		"ENTORNO":     "entorno",
		"MULTI":       "uno\ndos",
		"VACIA":       "",
	}
	for k, v := range want {
		if got, ok := env.Get(k); !ok || got != v {
			t.Errorf("%s = %q (%v), esperaba %q", k, got, ok, v)
		}
	}
	if env.Keys[0] != "APP_NAME" || env.Keys[1] != "DB_HOST" || len(env.Keys) != len(want) {
		t.Errorf("orden o duplicados: %v", env.Keys)
	}
}

func TestParseErrores(t *testing.T) {
	for _, src := range []string{"SIN_IGUAL\n", "1MAL=x\n", "ABIERTA=\"sin cerrar\nX=1\n"} {
		if _, err := envfile.Parse(strings.NewReader(src)); err == nil || !strings.Contains(err.Error(), "línea") {
			t.Errorf("%q debía fallar con el número de línea: %v", src, err)
		}
	}
}

func TestParseTamano(t *testing.T) {
	big := strings.Repeat("X=1\n", envfile.MaxSize/4+10)
	if _, err := envfile.Parse(strings.NewReader(big)); err == nil {
		t.Error("un archivo enorme no se toma como .env")
	}
}
