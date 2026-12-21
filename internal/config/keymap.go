// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package config

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/BurntSushi/toml"
)

// Keymap son los atajos que la persona cambió (keymap.toml, en la carpeta de
// configuración), por pantalla y acción: solo se guarda lo que difiere de lo
// predeterminado, así las acciones nuevas llegan con su tecla. Una lista
// vacía deja la acción sin tecla. Qué pantallas y acciones existen lo sabe la
// interfaz; aquí solo se lee y escribe el archivo.
//
//	[datos]
//	filter_value = ["z"]
type Keymap map[string]map[string][]string

// Clone devuelve una copia.
func (k Keymap) Clone() Keymap {
	c := Keymap{}
	for scope, acts := range k {
		c[scope] = map[string][]string{}
		for a, keys := range acts {
			c[scope][a] = slices.Clone(keys)
		}
	}
	return c
}

// KeymapStore lee y guarda los atajos.
type KeymapStore interface {
	LoadKeymap() (Keymap, error)
	SaveKeymap(Keymap) error
}

// FileKeymap guarda los atajos en keymap.toml.
type FileKeymap struct {
	path string
	mu   sync.Mutex
}

// KeymapPath devuelve la ruta de keymap.toml.
func KeymapPath() (string, error) {
	d, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "keymap.toml"), nil
}

// OpenKeymap usa $XDG_CONFIG_HOME/sqlark/keymap.toml.
func OpenKeymap() (*FileKeymap, error) {
	p, err := KeymapPath()
	if err != nil {
		return nil, err
	}
	return NewFileKeymap(p), nil
}

// NewFileKeymap usa una ruta concreta.
func NewFileKeymap(path string) *FileKeymap { return &FileKeymap{path: path} }

// Path es la ruta del archivo.
func (s *FileKeymap) Path() string { return s.path }

// LoadKeymap lee el archivo. Si no existe devuelve un mapa vacío; si está
// dañado, un mapa vacío y el error para avisar, y el archivo queda copiado
// en keymap.toml.bak.
func (s *FileKeymap) LoadKeymap() (Keymap, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return Keymap{}, nil
	}
	if err != nil {
		return Keymap{}, err
	}
	k := Keymap{}
	if _, err := toml.Decode(string(data), &k); err != nil {
		return Keymap{}, fmt.Errorf("%s: %w%s", AbbrevHome(s.path), err, keepDamaged(s.path, data))
	}
	return k, nil
}

// SaveKeymap guarda de forma atómica; sin cambios, borra el archivo.
func (s *FileKeymap) SaveKeymap(k Keymap) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(k) == 0 {
		if err := os.Remove(s.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	return WriteFileAtomic(s.path, EncodeKeymap(k), 0o600)
}

// EncodeKeymap escribe los atajos en orden estable.
func EncodeKeymap(k Keymap) []byte {
	var b bytes.Buffer
	b.WriteString("# Atajos cambiados de sqlark (lo demás usa los predeterminados).\n")
	b.WriteString("# Se cambian desde la paleta de comandos (F1 › Atajos) o aquí.\n")
	b.WriteString("# Una lista vacía deja la acción sin tecla.\n")
	scopes := make([]string, 0, len(k))
	for s := range k {
		scopes = append(scopes, s)
	}
	slices.Sort(scopes)
	for _, scope := range scopes {
		acts := k[scope]
		if len(acts) == 0 {
			continue
		}
		b.WriteString("\n[" + scope + "]\n")
		names := make([]string, 0, len(acts))
		for a := range acts {
			names = append(names, a)
		}
		slices.Sort(names)
		for _, a := range names {
			q := make([]string, len(acts[a]))
			for i, key := range acts[a] {
				q[i] = strconv.Quote(key)
			}
			b.WriteString(a + " = [" + strings.Join(q, ", ") + "]\n")
		}
	}
	return b.Bytes()
}

// MemoryKeymap guarda los atajos en memoria (demostración y pruebas).
type MemoryKeymap struct {
	mu sync.Mutex
	k  Keymap
}

// NewMemoryKeymap crea un almacén vacío.
func NewMemoryKeymap() *MemoryKeymap { return &MemoryKeymap{} }

// LoadKeymap devuelve una copia.
func (s *MemoryKeymap) LoadKeymap() (Keymap, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.k == nil {
		return Keymap{}, nil
	}
	return s.k.Clone(), nil
}

// SaveKeymap guarda una copia.
func (s *MemoryKeymap) SaveKeymap(k Keymap) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.k = k.Clone()
	return nil
}

var (
	_ KeymapStore = (*FileKeymap)(nil)
	_ KeymapStore = (*MemoryKeymap)(nil)
)
