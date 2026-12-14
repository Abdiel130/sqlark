// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

// Package transfer es el motor de importar y exportar: correr un guion .sql
// en una base (o en la raíz del servidor), respaldar una base como guion .sql,
// exportar una tabla o una consulta a CSV, JSON o XLSX e importar un CSV a
// una tabla (las filas las carga internal/data).
//
// Solo usa el contrato de internal/driver (CapImport y CapExport): el
// adaptador da la sesión fija y describe los objetos de la base; aquí se lee
// el archivo, se arma el guion y se cuenta el avance. La interfaz y la línea
// de comandos lo usan igual.
//
// Los archivos se leen de una ruta de la máquina donde corre sqlark (los que
// terminan en .gz, comprimidos). Elegir un archivo de otra máquina con un
// explorador queda para después (ver docs/roadmap.md).
package transfer

import (
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Abdiel130/sqlark/internal/schema"
)

// ErrReadOnly: se pidió importar en una conexión de solo lectura.
var ErrReadOnly = errors.New("la conexión es de solo lectura: no se importa")

// ImportConfirm es cómo se confirma una importación según el modo: en
// producción se escribe el nombre (ver ImportTarget), en modo normal se
// pregunta y en solo lectura no se permite. Exportar no cambia nada: no se
// confirma en ningún modo.
func ImportConfirm(m schema.Mode) schema.Confirm {
	switch m {
	case schema.ModeReadOnly:
		return schema.ConfirmBlocked
	case schema.ModeProduction:
		return schema.ConfirmName
	}
	return schema.ConfirmYesNo
}

// ImportTarget es el nombre que se escribe para confirmar: la base donde se
// importa o, si es en la raíz del servidor, el nombre de la conexión.
func ImportTarget(database, connection string) string {
	if database != "" {
		return database
	}
	return connection
}

// Authorize revisa que una importación pueda correr: no en solo lectura y, en
// producción, con el nombre escrito tal cual.
func Authorize(m schema.Mode, target, typed string) error {
	switch ImportConfirm(m) {
	case schema.ConfirmBlocked:
		return ErrReadOnly
	case schema.ConfirmName:
		if !schema.NameMatches(typed, target) {
			return fmt.Errorf("la conexión es de producción: para importar escribe «%s» tal cual", target)
		}
	}
	return nil
}

// FileInfo describe un archivo a importar.
type FileInfo struct {
	Path string
	Size int64
	// Gzip: el archivo está comprimido (termina en .gz).
	Gzip bool
}

// Stat revisa que path sea un archivo que se pueda leer.
func Stat(path string) (FileInfo, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return FileInfo{}, errors.New("falta la ruta del archivo")
	}
	if strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			path = home + path[1:]
		}
	}
	st, err := os.Stat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return FileInfo{}, fmt.Errorf("no existe el archivo %q", path)
	case errors.Is(err, os.ErrPermission):
		return FileInfo{}, fmt.Errorf("sin permiso para leer %q", path)
	case err != nil:
		return FileInfo{}, err
	case st.IsDir():
		return FileInfo{}, fmt.Errorf("%q es una carpeta, no un archivo", path)
	}
	return FileInfo{Path: path, Size: st.Size(), Gzip: strings.HasSuffix(strings.ToLower(path), ".gz")}, nil
}

// counter cuenta los bytes leídos del archivo (antes de descomprimir).
type counter struct {
	r io.Reader
	n int64
}

func (c *counter) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

// openFile abre el archivo, descomprimiéndolo si hace falta.
func openFile(fi FileInfo) (io.Reader, *counter, func() error, error) {
	f, err := os.Open(fi.Path)
	if err != nil {
		return nil, nil, nil, err
	}
	cnt := &counter{r: f}
	if !fi.Gzip {
		return cnt, cnt, f.Close, nil
	}
	gz, err := gzip.NewReader(cnt)
	if err != nil {
		_ = f.Close()
		return nil, nil, nil, fmt.Errorf("%q no es un archivo gzip válido: %w", fi.Path, err)
	}
	return gz, cnt, func() error { return errors.Join(gz.Close(), f.Close()) }, nil
}

// excerpt recorta una sentencia para un mensaje: la primera línea, hasta n
// caracteres.
func excerpt(s string, n int) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = strings.TrimSpace(s[:i]) + " …"
	}
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// CheckOutput revisa que se pueda escribir en path: la carpeta existe y path
// no es una carpeta. exists dice si ya hay un archivo (que se reemplazaría).
func CheckOutput(path string) (exists bool, err error) {
	if strings.TrimSpace(path) == "" {
		return false, errors.New("falta la ruta del archivo")
	}
	dir := filepath.Dir(path)
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return false, fmt.Errorf("no existe la carpeta %s", dir)
	}
	st, err := os.Stat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return false, nil
	case err != nil:
		return false, err
	case st.IsDir():
		return false, fmt.Errorf("%s es una carpeta: escribe también el nombre del archivo", path)
	}
	return true, nil
}

// HumanSize muestra un tamaño en bytes de forma legible (1.5 MiB).
func HumanSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}
