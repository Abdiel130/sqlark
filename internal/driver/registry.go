// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package driver

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

// Registry guarda los motores disponibles. La app usa el registro global
// (Register, Lookup…); los tests pueden crear registros propios.
type Registry struct {
	mu       sync.RWMutex
	byName   map[string]Driver // nombre y alias
	byScheme map[string]Driver
	byExt    map[string]Driver
	drivers  []Driver
}

// NewRegistry crea un registro vacío.
func NewRegistry() *Registry {
	return &Registry{
		byName:   map[string]Driver{},
		byScheme: map[string]Driver{},
		byExt:    map[string]Driver{},
	}
}

// Register agrega un motor. Devuelve error si su Info es inválida o si
// choca algún nombre, alias, esquema o extensión con otro motor.
func (r *Registry) Register(d Driver) error {
	info := d.Info()
	if err := info.Validate(); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	names := append([]string{info.Name}, info.Aliases...)
	for _, n := range names {
		if other, ok := r.byName[n]; ok {
			return fmt.Errorf("driver %q: el nombre %q ya lo usa %q", info.Name, n, other.Info().Name)
		}
	}
	for _, s := range info.Schemes {
		if other, ok := r.byScheme[s]; ok {
			return fmt.Errorf("driver %q: el esquema %q ya lo usa %q", info.Name, s, other.Info().Name)
		}
	}
	for _, e := range info.FileExtensions {
		if other, ok := r.byExt[e]; ok {
			return fmt.Errorf("driver %q: la extensión %q ya la usa %q", info.Name, e, other.Info().Name)
		}
	}
	for _, n := range names {
		r.byName[n] = d
	}
	for _, s := range info.Schemes {
		r.byScheme[s] = d
	}
	for _, e := range info.FileExtensions {
		r.byExt[e] = d
	}
	r.drivers = append(r.drivers, d)
	return nil
}

// Lookup busca por nombre o alias (sin distinguir mayúsculas).
func (r *Registry) Lookup(name string) (Driver, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if d, ok := r.byName[strings.ToLower(name)]; ok {
		return d, nil
	}
	return nil, fmt.Errorf("%w: %q", ErrUnknownDriver, name)
}

// ByScheme busca por esquema de URL ("mysql", "sqlite").
func (r *Registry) ByScheme(scheme string) (Driver, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if d, ok := r.byScheme[strings.ToLower(scheme)]; ok {
		return d, nil
	}
	return nil, fmt.Errorf("%w: esquema %q", ErrUnknownDriver, scheme)
}

// ByPath busca por la extensión de un archivo ("datos.sqlite").
func (r *Registry) ByPath(path string) (Driver, error) {
	ext := strings.ToLower(filepath.Ext(path))
	r.mu.RLock()
	defer r.mu.RUnlock()
	if d, ok := r.byExt[ext]; ok && ext != "" {
		return d, nil
	}
	return nil, fmt.Errorf("%w: no hay motor para la extensión %q", ErrUnknownDriver, ext)
}

// All devuelve los motores ordenados: primero los más listos, luego por nombre.
func (r *Registry) All() []Driver {
	r.mu.RLock()
	out := slices.Clone(r.drivers)
	r.mu.RUnlock()
	slices.SortFunc(out, func(a, b Driver) int {
		ai, bi := a.Info(), b.Info()
		if c := cmp.Compare(bi.Status, ai.Status); c != 0 {
			return c
		}
		return cmp.Compare(ai.Name, bi.Name)
	})
	return out
}

var global = NewRegistry()

// Register agrega un motor al registro global. Pensado para llamarse desde
// init(); entra en pánico ante un conflicto porque es un error de programación.
func Register(d Driver) {
	if err := global.Register(d); err != nil {
		panic("sqlark: " + err.Error())
	}
}

// Lookup busca en el registro global por nombre o alias.
func Lookup(name string) (Driver, error) { return global.Lookup(name) }

// ByScheme busca en el registro global por esquema de URL.
func ByScheme(scheme string) (Driver, error) { return global.ByScheme(scheme) }

// ByPath busca en el registro global por extensión de archivo.
func ByPath(path string) (Driver, error) { return global.ByPath(path) }

// All devuelve los motores del registro global.
func All() []Driver { return global.All() }
