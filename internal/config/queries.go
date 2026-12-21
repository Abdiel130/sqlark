// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package config

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// Historial de consultas de la consola (queries.jsonl, en la carpeta de
// estado): cada sentencia que se ejecuta se agrega como una línea JSON, con
// su conexión, base, hora, duración y resultado. Al leerlo, las sentencias
// iguales de la misma base se juntan en una sola entrada (la hora y el
// resultado de la última vez, y cuántas veces se ejecutó). Cuando el archivo
// crece más que el límite, se reescribe solo con las más recientes.
//
// Nunca se guarda una sentencia que lleve una contraseña (CREATE USER …
// IDENTIFIED BY, SET PASSWORD, …): el historial es texto plano.

// MaxQueryBytes es el tamaño más grande de una sentencia que se guarda.
const MaxQueryBytes = 64 << 10

// QueryEntry es una sentencia del historial.
type QueryEntry struct {
	Conn string    `json:"conn"`
	DB   string    `json:"db,omitempty"`
	SQL  string    `json:"sql"`
	At   time.Time `json:"at"`
	// Took es lo que tardó la última vez.
	Took time.Duration `json:"took,omitempty"`
	// Rows son las filas que leyó o tocó la última vez (-1: no se sabe).
	Rows int64 `json:"rows,omitempty"`
	// Err es el error de la última vez (vacío: salió bien).
	Err string `json:"err,omitempty"`
	// Count son las veces que se ejecutó (0 en el archivo cuenta como 1).
	Count int `json:"count,omitempty"`
}

// Key identifica la entrada al juntar repetidas: conexión, base y sentencia.
func (e QueryEntry) Key() string { return e.Conn + "\x00" + e.DB + "\x00" + e.SQL }

func (e QueryEntry) count() int {
	if e.Count < 1 {
		return 1
	}
	return e.Count
}

// QueryLog guarda y lee el historial de consultas.
type QueryLog interface {
	// Add agrega una ejecución. Si la sentencia no se puede guardar (lleva
	// una contraseña o es enorme) no hace nada.
	Add(QueryEntry) error
	// List devuelve el historial ya juntado, de la más reciente a la más
	// vieja.
	List() ([]QueryEntry, error)
	// Delete borra una entrada (por su Key) del historial.
	Delete(key string) error
	// SetLimit cambia cuántas sentencias distintas se conservan.
	SetLimit(n int)
}

var secretSQL = regexp.MustCompile(`(?is)\bidentified\b.*\b(by|as)\b|\bpassword\s*[(=]|\bset\s+password\b|\bmaster_password\b|\bpassword\s+'`)

// Storable dice si una sentencia se puede guardar en el historial: no vacía,
// no enorme y sin contraseñas.
func Storable(sql string) bool {
	s := strings.TrimSpace(sql)
	return s != "" && len(s) <= MaxQueryBytes && !secretSQL.MatchString(s)
}

// MergeQueries junta las entradas repetidas (misma Key): queda la hora, la
// duración y el resultado de la más reciente y la suma de veces. Devuelve de
// la más reciente a la más vieja y, con limit > 0, solo las limit primeras.
func MergeQueries(in []QueryEntry, limit int) []QueryEntry {
	by := make(map[string]int, len(in))
	out := make([]QueryEntry, 0, len(in))
	for _, e := range in {
		e.Count = e.count()
		i, ok := by[e.Key()]
		if !ok {
			by[e.Key()] = len(out)
			out = append(out, e)
			continue
		}
		cur := &out[i]
		n := cur.Count + e.Count
		if !e.At.Before(cur.At) {
			*cur = e
		}
		cur.Count = n
	}
	slices.SortStableFunc(out, func(a, b QueryEntry) int { return b.At.Compare(a.At) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// FileQueryLog guarda el historial en queries.jsonl.
type FileQueryLog struct {
	path  string
	mu    sync.Mutex
	limit int
	// lines es cuántas líneas tiene el archivo (-1: no se ha contado).
	lines int
}

// OpenQueryLog usa $XDG_STATE_HOME/sqlark/queries.jsonl.
func OpenQueryLog(limit int) (*FileQueryLog, error) {
	d, err := StateDir()
	if err != nil {
		return nil, err
	}
	return NewFileQueryLog(filepath.Join(d, "queries.jsonl"), limit), nil
}

// NewFileQueryLog usa una ruta concreta.
func NewFileQueryLog(path string, limit int) *FileQueryLog {
	if limit <= 0 {
		limit = DefaultHistoryLimit
	}
	return &FileQueryLog{path: path, limit: limit, lines: -1}
}

// Path es la ruta del archivo.
func (l *FileQueryLog) Path() string { return l.path }

// SetLimit cambia el límite; se aplica en la siguiente compactación.
func (l *FileQueryLog) SetLimit(n int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if n > 0 {
		l.limit = n
	}
}

// Add agrega la ejecución al final del archivo y lo compacta si ya creció
// más de lo debido.
func (l *FileQueryLog) Add(e QueryEntry) error {
	if !Storable(e.SQL) {
		return nil
	}
	e.SQL = strings.TrimSpace(e.SQL)
	if e.At.IsZero() {
		e.At = time.Now()
	}
	e.Count = 0
	line, err := json.Marshal(e)
	if err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(l.path), 0o700); err != nil {
		return err
	}
	if l.lines < 0 {
		l.lines = countLines(l.path)
	}
	f, err := os.OpenFile(l.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, werr := f.Write(append(line, '\n'))
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return werr
	}
	l.lines++
	if l.lines > l.limit+l.limit/5 {
		return l.compactLocked(nil)
	}
	return nil
}

// List lee y junta el historial.
func (l *FileQueryLog) List() ([]QueryEntry, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	raw, n, err := l.readLocked()
	l.lines = n
	return MergeQueries(raw, l.limit), err
}

// Delete reescribe el historial sin esa entrada.
func (l *FileQueryLog) Delete(key string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.compactLocked(func(e QueryEntry) bool { return e.Key() != key })
}

// readLocked lee las líneas válidas; las dañadas se saltan.
func (l *FileQueryLog) readLocked() ([]QueryEntry, int, error) {
	f, err := os.Open(l.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = f.Close() }()
	var out []QueryEntry
	n := 0
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64<<10), MaxQueryBytes*2)
	for sc.Scan() {
		n++
		var e QueryEntry
		if json.Unmarshal(sc.Bytes(), &e) == nil && e.SQL != "" {
			out = append(out, e)
		}
	}
	return out, n, sc.Err()
}

// compactLocked reescribe el archivo ya juntado, con las limit más
// recientes (y solo las que pasen keep).
func (l *FileQueryLog) compactLocked(keep func(QueryEntry) bool) error {
	raw, _, err := l.readLocked()
	if err != nil {
		return err
	}
	merged := MergeQueries(raw, l.limit)
	var b bytes.Buffer
	n := 0
	// Se escriben de la más vieja a la más nueva, como al agregar.
	for i := len(merged) - 1; i >= 0; i-- {
		if keep != nil && !keep(merged[i]) {
			continue
		}
		line, err := json.Marshal(merged[i])
		if err != nil {
			return err
		}
		b.Write(line)
		b.WriteByte('\n')
		n++
	}
	if err := WriteFileAtomic(l.path, b.Bytes(), 0o600); err != nil {
		return err
	}
	l.lines = n
	return nil
}

func countLines(path string) int {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	return bytes.Count(data, []byte{'\n'})
}

// MemoryQueryLog guarda el historial en memoria (demostración y pruebas).
type MemoryQueryLog struct {
	mu      sync.Mutex
	limit   int
	entries []QueryEntry
}

// NewMemoryQueryLog crea un historial vacío.
func NewMemoryQueryLog() *MemoryQueryLog { return &MemoryQueryLog{limit: DefaultHistoryLimit} }

// Add agrega una ejecución.
func (l *MemoryQueryLog) Add(e QueryEntry) error {
	if !Storable(e.SQL) {
		return nil
	}
	e.SQL = strings.TrimSpace(e.SQL)
	if e.At.IsZero() {
		e.At = time.Now()
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.entries = append(l.entries, e)
	return nil
}

// List devuelve el historial juntado.
func (l *MemoryQueryLog) List() ([]QueryEntry, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return MergeQueries(l.entries, l.limit), nil
}

// Delete borra una entrada.
func (l *MemoryQueryLog) Delete(key string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.entries = slices.DeleteFunc(l.entries, func(e QueryEntry) bool { return e.Key() == key })
	return nil
}

// SetLimit cambia el límite.
func (l *MemoryQueryLog) SetLimit(n int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if n > 0 {
		l.limit = n
	}
}

var (
	_ QueryLog = (*FileQueryLog)(nil)
	_ QueryLog = (*MemoryQueryLog)(nil)
)
