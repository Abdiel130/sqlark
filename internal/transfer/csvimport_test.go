// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package transfer

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Abdiel130/sqlark/internal/data"
	"github.com/Abdiel130/sqlark/internal/driver"
)

const csvSeed = `
CREATE TABLE productos (id INTEGER PRIMARY KEY, nombre TEXT NOT NULL, precio REAL, activo BOOLEAN,
  foto BLOB, nota TEXT DEFAULT 'sin nota');
INSERT INTO productos (id, nombre, precio) VALUES (1, 'Viejo', 9);
`

func csvFile(t *testing.T, name string, body []byte) FileInfo {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if strings.HasSuffix(name, ".gz") {
		var b bytes.Buffer
		z := gzip.NewWriter(&b)
		_, _ = z.Write(body)
		_ = z.Close()
		body = b.Bytes()
	}
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	fi, err := Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return fi
}

// csvEnv es una base en memoria con la tabla productos.
type csvEnv struct {
	c    driver.Conn
	info driver.Info
}

func productos(t *testing.T) *csvEnv {
	t.Helper()
	c, info := openMemory(t)
	load(t, c, info, csvSeed)
	return &csvEnv{c, info}
}

// importCSV lee la vista previa, empareja como lo haría la interfaz y carga.
func (e *csvEnv) importCSV(t *testing.T, fi FileInfo, o CSVOptions, mode data.LoadMode) (CSVResult, error) {
	t.Helper()
	p, err := PeekCSV(fi, o, 5)
	if err != nil {
		t.Fatalf("PeekCSV: %v", err)
	}
	o = p.Options
	cols := []string{"id", "nombre", "precio", "activo", "foto", "nota"}
	var pick []CSVColumn
	for i, f := range MatchColumns(cols, p, o.Header) {
		if f >= 0 {
			pick = append(pick, CSVColumn{Column: cols[i], Field: f})
		}
	}
	return ImportCSVFile(context.Background(), e.c, e.info, "", "productos", fi, CSVImportOptions{CSVOptions: o, Columns: pick, Mode: mode})
}

// rows es el resultado de sql en CSV, sin el encabezado.
func (e *csvEnv) rows(t *testing.T, sql string) string {
	t.Helper()
	_, out, _ := strings.Cut(query(t, e.c, e.info, sql), "\n")
	return out
}

func TestPeekCSV(t *testing.T) {
	fi := csvFile(t, "a.csv", []byte("\xEF\xBB\xBFid;nombre;precio\n1;\"Ana; O\"\"Neil\";1,5\n2;Beto;\n"))
	p, err := PeekCSV(fi, CSVOptions{Header: true}, 5)
	if err != nil {
		t.Fatal(err)
	}
	if p.Options.Comma != ';' || p.Fields != 3 || !p.LooksLikeHeader || p.Options.Latin1 {
		t.Errorf("vista previa: %+v", p)
	}
	if strings.Join(p.Header, "|") != "id|nombre|precio" || len(p.Rows) != 2 || p.Rows[0][1] != `Ana; O"Neil` {
		t.Errorf("filas: %q %q", p.Header, p.Rows)
	}
	if got := MatchColumns([]string{"Precio", "ID", "otra"}, p, true); got[0] != 2 || got[1] != 0 || got[2] != -1 {
		t.Errorf("emparejar: %v", got)
	}
	if got := MatchColumns([]string{"a", "b", "c", "d"}, p, false); got[0] != 0 || got[2] != 2 || got[3] != -1 {
		t.Errorf("por posición: %v", got)
	}
	if p.FieldName(1) != "nombre" || (CSVPreview{}).FieldName(0) != "campo 1" {
		t.Error("FieldName")
	}
}

func TestDetectarSeparador(t *testing.T) {
	for sample, want := range map[string]rune{
		"a,b,c\n1,2,3\n":         ',',
		"a;b;c\n1;2,5;3\n":       ';',
		"a\tb\n1\t2\n":           '\t',
		"a|b\n\"x|y\"|2\n":       '|',
		"\"a,b\";c\n\"1,2\";3\n": ';',
	} {
		if got := DetectComma(sample); got != want {
			t.Errorf("DetectComma(%q) = %q", sample, got)
		}
	}
}

func TestCSVLatin1(t *testing.T) {
	fi := csvFile(t, "a.csv", []byte("id,nombre\n1,Ni\xf1o \x80\n"))
	p, err := PeekCSV(fi, CSVOptions{Header: true}, 5)
	if err != nil {
		t.Fatal(err)
	}
	if !p.Options.Latin1 || p.Rows[0][1] != "Niño €" {
		t.Errorf("latin1: %+v", p)
	}
}

func TestNulos(t *testing.T) {
	for _, c := range []struct {
		r    NullRule
		s    string
		want bool
	}{
		{NullEmpty, "", true}, {NullEmpty, "NULL", false}, {NullWord, "null", true}, {NullWord, "", false},
		{NullBackslashN, `\N`, true}, {NullNever, "", false},
	} {
		if got := c.r.IsNull(c.s); got != c.want {
			t.Errorf("%s %q = %v", NullRuleNames[c.r], c.s, got)
		}
	}
}

func TestImportarCSV(t *testing.T) {
	fi := csvFile(t, "p.csv.gz", []byte("ID,Nombre,precio,activo,foto\n2,Pan,10.5,true,0x00ff\n3,\"Leche, entera\",,no,\n"))
	e := productos(t)
	res, err := e.importCSV(t, fi, CSVOptions{Header: true}, data.LoadInsert)
	if err != nil {
		t.Fatal(err)
	}
	if res.Rows != 2 || res.Inserted != 2 || res.Updated != 0 || res.Bytes == 0 {
		t.Errorf("resultado: %+v", res)
	}
	got := e.rows(t, "SELECT id, nombre, coalesce(precio, 'NULL') AS p, activo, hex(foto) AS f, nota FROM productos ORDER BY id")
	want := "1,Viejo,9,,,sin nota\n2,Pan,10.5,1,00FF,sin nota\n3,\"Leche, entera\",NULL,0,,sin nota\n"
	if got != want {
		t.Errorf("tabla:\n%s\nquería:\n%s", got, want)
	}
}

func TestImportarCSVFallaSinDejarNada(t *testing.T) {
	// La fila 3 repite la llave 1: no queda ninguna y se dice la línea.
	fi := csvFile(t, "p.csv", []byte("id,nombre\n5,Uno\n1,Repetido\n6,Dos\n"))
	e := productos(t)
	_, err := e.importCSV(t, fi, CSVOptions{Header: true}, data.LoadInsert)
	var re *data.RowError
	if !errors.As(err, &re) || re.Line != 3 {
		t.Fatalf("esperaba el error de la línea 3: %v", err)
	}
	if got := e.rows(t, "SELECT count(*) AS n FROM productos"); got != "1\n" {
		t.Errorf("no debe quedar nada: %s", got)
	}
}

func TestImportarCSVInsertarOActualizar(t *testing.T) {
	fi := csvFile(t, "p.csv", []byte("1,Nuevo nombre,12\n7,Otro,1\n"))
	e := productos(t)
	res, err := e.importCSV(t, fi, CSVOptions{}, data.LoadUpsert)
	if err != nil {
		t.Fatal(err)
	}
	if res.Inserted != 1 || res.Updated != 1 {
		t.Errorf("resultado: %+v", res)
	}
	if got := e.rows(t, "SELECT id, nombre, precio FROM productos ORDER BY id"); got != "1,Nuevo nombre,12\n7,Otro,1\n" {
		t.Errorf("tabla:\n%s", got)
	}
}

func TestImportarCSVCamposDeMenos(t *testing.T) {
	fi := csvFile(t, "p.csv", []byte("id,nombre,precio\n8,Uno,1\n9,Dos\n"))
	_, err := productos(t).importCSV(t, fi, CSVOptions{Header: true}, data.LoadInsert)
	var re *data.RowError
	if !errors.As(err, &re) || re.Line != 3 {
		t.Fatalf("esperaba el error de la línea 3: %v", err)
	}
}

func TestCargarSoloLlave(t *testing.T) {
	fi := csvFile(t, "p.csv", []byte("id\n1\n"))
	e := productos(t)
	p, _ := PeekCSV(fi, CSVOptions{Header: true}, 5)
	_, err := ImportCSVFile(context.Background(), e.c, e.info, "", "productos", fi, CSVImportOptions{
		CSVOptions: p.Options, Columns: []CSVColumn{{Column: "id", Field: 0}}, Mode: data.LoadUpsert,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := e.rows(t, "SELECT count(*) AS n FROM productos"); got != "1\n" {
		t.Errorf("la llave ya estaba: %s", got)
	}
}

func TestExportarCSVComprimido(t *testing.T) {
	e := productos(t)
	path := filepath.Join(t.TempDir(), "p.csv.gz")
	err := ExportFile(path, func(w io.Writer) error {
		_, err := ExportTable(context.Background(), e.c, e.info, "", "productos", FormatCSV, w)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	fi, _ := Stat(path)
	p, err := PeekCSV(fi, CSVOptions{}, 5)
	if err != nil || len(p.Rows) != 2 || p.Rows[1][1] != "Viejo" {
		t.Fatalf("el .csv.gz debe ir comprimido: %v %q", err, p.Rows)
	}
}
