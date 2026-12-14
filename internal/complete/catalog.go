// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package complete

import (
	"strings"
	"sync"
)

// Table es una tabla o vista que se puede sugerir.
type Table struct {
	Name string
	View bool
	// Weight sube la tabla en la lista (cuánto se usa); 0 si no se sabe.
	Weight int
	// Detail es un dato corto para mostrar a la derecha (filas, por ejemplo).
	Detail  string
	Comment string
}

// Column es una columna de una tabla.
type Column struct {
	Name     string
	Type     string // como lo muestra el motor: varchar(80)
	Primary  bool
	Nullable bool
	Auto     bool // la pone la base (autoincremento o calculada)
	Enum     []string
	Bool     bool
	Comment  string
}

// Link es una llave foránea entre la tabla y otra: Column de esta tabla
// apunta a RefColumn de Table (saliente) o Column de Table apunta a
// RefColumn de esta (Incoming).
type Link struct {
	Column    string
	Table     string
	RefColumn string
	Incoming  bool
}

// Schema es lo que se sabe de una tabla para completar: sus columnas y sus
// llaves foráneas en los dos sentidos.
type Schema struct {
	Columns []Column
	Links   []Link
}

// Col busca la columna name sin distinguir mayúsculas (nil si no existe).
func (s *Schema) Col(name string) *Column {
	for i := range s.Columns {
		if strings.EqualFold(s.Columns[i].Name, name) {
			return &s.Columns[i]
		}
	}
	return nil
}

// Catalog es lo que el autocompletado sabe de la base. Tables y Lookup deben
// responder al instante; Schema puede no saber todavía la estructura de una
// tabla (false): el resultado la pide en Missing y quien llama la lee aparte.
type Catalog interface {
	Tables() []Table
	Lookup(name string) (Table, bool)
	Schema(table string) (*Schema, bool)
}

// MemCatalog es un catálogo en memoria, seguro para usar desde varias
// rutinas: la interfaz lo llena según llegan las tablas y estructuras.
type MemCatalog struct {
	mu      sync.RWMutex
	tables  []Table
	byName  map[string]int
	schemas map[string]*Schema
	pending map[string]bool
}

// NewMemCatalog crea un catálogo vacío.
func NewMemCatalog() *MemCatalog {
	return &MemCatalog{byName: map[string]int{}, schemas: map[string]*Schema{}, pending: map[string]bool{}}
}

func key(name string) string { return strings.ToLower(name) }

// SetTables reemplaza la lista de tablas. Las estructuras de tablas que ya
// no existen se olvidan.
func (c *MemCatalog) SetTables(ts []Table) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.tables = ts
	c.byName = make(map[string]int, len(ts))
	for i, t := range ts {
		c.byName[key(t.Name)] = i
	}
	for k := range c.schemas {
		if _, ok := c.byName[k]; !ok {
			delete(c.schemas, k)
		}
	}
}

// SetSchema guarda la estructura de una tabla.
func (c *MemCatalog) SetSchema(table string, s *Schema) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.schemas[key(table)] = s
	delete(c.pending, key(table))
}

// Forget olvida todas las estructuras (cambió la base): se vuelven a pedir
// cuando hagan falta.
func (c *MemCatalog) Forget() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.schemas = map[string]*Schema{}
	c.pending = map[string]bool{}
}

// Claim marca las tablas de names que hay que leer y devuelve solo las que
// nadie está leyendo ya: así una estructura se pide una sola vez aunque se
// escriba rápido.
func (c *MemCatalog) Claim(names []string) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for _, n := range names {
		k := key(n)
		if c.pending[k] || c.schemas[k] != nil {
			continue
		}
		c.pending[k] = true
		out = append(out, n)
	}
	return out
}

// Release quita la marca de lectura de una tabla que no se pudo leer, para
// intentarlo de nuevo más tarde.
func (c *MemCatalog) Release(table string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.pending, key(table))
}

// Tables implementa Catalog.
func (c *MemCatalog) Tables() []Table {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.tables
}

// Lookup implementa Catalog.
func (c *MemCatalog) Lookup(name string) (Table, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	i, ok := c.byName[key(name)]
	if !ok {
		return Table{}, false
	}
	return c.tables[i], true
}

// Schema implementa Catalog.
func (c *MemCatalog) Schema(table string) (*Schema, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	s, ok := c.schemas[key(table)]
	return s, ok
}
