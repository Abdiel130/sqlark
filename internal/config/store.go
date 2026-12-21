// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package config

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/BurntSushi/toml"
)

// Store guarda las conexiones y el historial de uso. La interfaz trabaja
// contra esta interfaz: en disco (FileStore) o en memoria (MemoryStore, para
// la demostración y las pruebas).
type Store interface {
	// Path es la ruta del archivo ("" si vive en memoria).
	Path() string
	// Load lee el estado actual.
	Load() (*File, error)
	// Update lee el estado actual, aplica fn y, si fn no falla y el resultado
	// es válido, lo guarda. Devuelve el estado guardado.
	Update(fn func(*File) error) (*File, error)
	// LastUsed devuelve cuándo se usó por última vez cada conexión.
	LastUsed() (map[string]time.Time, error)
	// Touch registra que la conexión se acaba de usar.
	Touch(name string, at time.Time) error
}

// FileStore guarda en connections.toml y el historial en la carpeta de estado.
// Cada cambio relee el archivo antes de aplicarse, así no se pierden las
// ediciones hechas a mano mientras sqlark estaba abierto.
type FileStore struct {
	path, historyPath string
	mu                sync.Mutex
}

// OpenStore usa las rutas XDG por defecto.
func OpenStore() (*FileStore, error) {
	p, err := ConnectionsPath()
	if err != nil {
		return nil, err
	}
	sd, err := StateDir()
	if err != nil {
		return nil, err
	}
	return NewFileStore(p, filepath.Join(sd, "history.toml")), nil
}

// NewFileStore usa rutas concretas.
func NewFileStore(path, historyPath string) *FileStore {
	return &FileStore{path: path, historyPath: historyPath}
}

// Path es la ruta de connections.toml.
func (s *FileStore) Path() string { return s.path }

// Load lee connections.toml (vacío si no existe).
func (s *FileStore) Load() (*File, error) { return LoadFile(s.path) }

// Update aplica fn y guarda el resultado de forma atómica.
func (s *FileStore) Update(fn func(*File) error) (*File, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := LoadFile(s.path)
	if err != nil {
		return nil, err
	}
	if err := fn(f); err != nil {
		return nil, err
	}
	if err := f.Validate(); err != nil {
		return nil, err
	}
	data, err := f.Encode()
	if err != nil {
		return nil, err
	}
	if err := s.backupHandWritten(); err != nil {
		return nil, err
	}
	if err := WriteFileAtomic(s.path, data, 0o600); err != nil {
		return nil, err
	}
	return f, nil
}

// backupHandWritten guarda una copia (.bak) la primera vez que sqlark
// reescribe un archivo escrito a mano, porque al reescribirlo se pierden
// sus comentarios.
func (s *FileStore) backupHandWritten() error {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) || len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	if err != nil {
		return err
	}
	if bytes.HasPrefix(data, []byte(header[:40])) {
		return nil
	}
	bak := s.path + ".bak"
	if _, err := os.Stat(bak); err == nil {
		return nil
	}
	return WriteFileAtomic(bak, data, 0o600)
}

type history struct {
	LastUsed map[string]time.Time `toml:"last_used"`
}

// LastUsed lee el historial (vacío si no existe o está dañado: es solo un dato
// de ayuda y nunca debe impedir abrir sqlark).
func (s *FileStore) LastUsed() (map[string]time.Time, error) {
	var h history
	data, err := os.ReadFile(s.historyPath)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]time.Time{}, nil
	}
	if err != nil {
		return map[string]time.Time{}, err
	}
	if _, err := toml.Decode(string(data), &h); err != nil || h.LastUsed == nil {
		return map[string]time.Time{}, nil
	}
	return h.LastUsed, nil
}

// Touch registra el uso de una conexión.
func (s *FileStore) Touch(name string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	used, _ := s.LastUsed()
	used[name] = at.UTC().Truncate(time.Second)
	var b bytes.Buffer
	b.WriteString("# Último uso de cada conexión (lo escribe sqlark).\n\n")
	if err := toml.NewEncoder(&b).Encode(history{LastUsed: used}); err != nil {
		return err
	}
	return WriteFileAtomic(s.historyPath, b.Bytes(), 0o600)
}

// keepDamaged guarda una copia de un archivo que no se pudo leer en
// «archivo.bak», antes de que sqlark lo reescriba con lo que sí entiende.
// Devuelve el texto que se agrega al error para avisar dónde quedó.
func keepDamaged(path string, data []byte) string {
	bak := path + ".bak"
	if err := WriteFileAtomic(bak, data, 0o600); err != nil {
		return ""
	}
	return " (se guardó una copia en " + AbbrevHome(bak) + ")"
}

// WriteFileAtomic escribe en un archivo temporal de la misma carpeta y lo
// renombra: si algo falla a medias, el archivo anterior queda intacto.
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name) // no hace nada si ya se renombró
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(name, path); err != nil {
		return fmt.Errorf("no se pudo guardar %s: %w", path, err)
	}
	return nil
}

// MemoryStore guarda todo en memoria: nada toca el disco.
type MemoryStore struct {
	mu   sync.Mutex
	file *File
	used map[string]time.Time
}

// NewMemoryStore crea un almacén en memoria con una copia de f (nil = vacío).
func NewMemoryStore(f *File) *MemoryStore {
	if f == nil {
		f = &File{}
	}
	return &MemoryStore{file: f.Clone(), used: map[string]time.Time{}}
}

// Path es "" en memoria.
func (s *MemoryStore) Path() string { return "" }

// Load devuelve una copia del estado.
func (s *MemoryStore) Load() (*File, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.file.Clone(), nil
}

// Update aplica fn sobre una copia y la guarda si es válida.
func (s *MemoryStore) Update(fn func(*File) error) (*File, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.file.Clone()
	if err := fn(f); err != nil {
		return nil, err
	}
	if err := f.Validate(); err != nil {
		return nil, err
	}
	s.file = f
	return f.Clone(), nil
}

// LastUsed devuelve una copia del historial.
func (s *MemoryStore) LastUsed() (map[string]time.Time, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return maps.Clone(s.used), nil
}

// Touch registra el uso.
func (s *MemoryStore) Touch(name string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.used[name] = at
	return nil
}

var (
	_ Store = (*FileStore)(nil)
	_ Store = (*MemoryStore)(nil)
)
