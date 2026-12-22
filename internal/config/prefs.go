// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package config

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/BurntSushi/toml"
)

// Preferencias de la vista de base: cómo se ordenan las tablas, cuáles están
// fijadas, el orden que armó el usuario y cuánto usa cada una. Viven en la
// carpeta de estado (prefs.toml), junto con las bases favoritas, porque son ayuda, no configuración: si el
// archivo falta o está dañado se empieza de cero y nunca impide abrir sqlark.

// Modos de orden de la lista de tablas.
const (
	SortSmart  = "inteligente" // fijadas, luego por uso (frecuencia y recencia), luego a-z
	SortRecent = "recientes"   // la última que se usó, arriba
	SortFreq   = "frecuentes"  // la que más se usa, arriba
	SortAlpha  = "a-z"
	SortCustom = "personalizado" // el orden que arma el usuario
)

// SortModes es el ciclo de modos de orden, en el orden en que se recorren.
var SortModes = []string{SortSmart, SortRecent, SortFreq, SortAlpha, SortCustom}

// DefaultVaultTTL es el tiempo por omisión que la bóveda permanece
// desbloqueada en el agente antes de volver a pedir la contraseña maestra.
const DefaultVaultTTL = 8 * time.Hour

// Prefs son las preferencias de la interfaz.
type Prefs struct {
	// SidebarWidth y VaultTTL se mudaron a config.toml (Settings); se leen
	// solo para pasarlos allá una vez (MigratePrefs).
	SidebarWidth int    `toml:"sidebar_width,omitempty"`
	VaultTTL     string `toml:"vault_ttl,omitempty"`
	// Bases guarda lo de cada base, con la clave «conexión/base».
	Bases map[string]*BasePrefs `toml:"bases,omitempty"`
	// Favorites son las bases favoritas de cada conexión: van arriba en el
	// árbol de conexiones.
	Favorites map[string][]string `toml:"favorites,omitempty"`
}

// IsFavorite dice si la base db de la conexión conn es favorita.
func (p *Prefs) IsFavorite(conn, db string) bool {
	return slices.Contains(p.Favorites[conn], db)
}

// ToggleFavorite marca o desmarca la base y devuelve si quedó favorita.
func (p *Prefs) ToggleFavorite(conn, db string) bool {
	if p.IsFavorite(conn, db) {
		p.ForgetFavorite(conn, db)
		return false
	}
	if p.Favorites == nil {
		p.Favorites = map[string][]string{}
	}
	p.Favorites[conn] = append(p.Favorites[conn], db)
	return true
}

// ForgetFavorite quita la base de las favoritas (por ejemplo, si se eliminó).
func (p *Prefs) ForgetFavorite(conn, db string) {
	list := slices.DeleteFunc(p.Favorites[conn], func(s string) bool { return s == db })
	if len(list) == 0 {
		delete(p.Favorites, conn)
		return
	}
	p.Favorites[conn] = list
}

// RenameFavorites pasa las favoritas de una conexión a su nombre nuevo.
func (p *Prefs) RenameFavorites(old, name string) {
	if list, ok := p.Favorites[old]; ok && old != name {
		delete(p.Favorites, old)
		p.Favorites[name] = list
	}
}

// ResolveVaultTTL devuelve la duración configurada para mantener la bóveda
// desbloqueada. Prioridad: SQLARK_VAULT_TTL > el ajuste de config.toml >
// DefaultVaultTTL.
func ResolveVaultTTL(s *Settings) time.Duration {
	if raw := os.Getenv("SQLARK_VAULT_TTL"); raw != "" {
		if d, err := time.ParseDuration(raw); err == nil && d > 0 {
			return d
		}
	}
	if s != nil && s.Connection.VaultTTL > 0 {
		return s.Connection.VaultTTL.D()
	}
	return DefaultVaultTTL
}

// BasePrefs son las preferencias de una base.
type BasePrefs struct {
	Sort   string                `toml:"sort,omitempty"`
	Pinned []string              `toml:"pinned,omitempty"`
	Custom []string              `toml:"custom,omitempty"`
	Usage  map[string]TableUsage `toml:"usage,omitempty"`
	// Views recuerda cómo se ve cada tabla: como tabla o un registro a la vez.
	Views map[string]string `toml:"views,omitempty"`
	// Space es el espacio de trabajo guardado al salir (nil: se empieza de cero).
	Space *Space `toml:"space,omitempty"`
}

// Space es el espacio de trabajo de una base: las pestañas abiertas y cómo
// se dejó cada una, para retomarlas tal cual al volver a abrir la base. Solo
// guarda lo que se ve (tablas, filtros, posición), nunca los datos ni los
// cambios sin guardar.
type Space struct {
	Saved time.Time `toml:"saved"`
	// Active es el índice de la pestaña que estaba al frente.
	Active int `toml:"active"`
	// Focus es el panel con el foco: «tablas» o «datos».
	Focus string `toml:"focus,omitempty"`
	// History son los filtros usados, del más viejo al más nuevo.
	History []string   `toml:"history,omitempty"`
	Tabs    []SpaceTab `toml:"tabs"`
}

// SpaceTab es una pestaña del espacio de trabajo. Las columnas se guardan por
// nombre: si la tabla cambió, lo que ya no existe se ignora.
type SpaceTab struct {
	Table string `toml:"table,omitempty"` // "" = pestaña vacía
	Pane  string `toml:"pane,omitempty"`  // datos, columnas, índices, relaciones, ddl, info
	Where string `toml:"where,omitempty"`
	Order string `toml:"order,omitempty"`
	Limit int    `toml:"limit,omitempty"`
	// Posición: fila y columna del cursor y primera fila a la vista.
	Row    int    `toml:"row,omitempty"`
	RowOff int    `toml:"row_off,omitempty"`
	Col    string `toml:"col,omitempty"`
	// Record es la ficha abierta al lado de la rejilla.
	Record bool `toml:"record,omitempty"`
	// Widths son los ajustes de ancho de cada columna (+/-).
	Widths map[string]int `toml:"widths,omitempty"`
	// Selected son las columnas elegidas para copiar.
	Selected []string `toml:"selected,omitempty"`
	// Lists es el cursor de cada pestaña de estructura, por nombre de pestaña.
	Lists map[string]int `toml:"lists,omitempty"`
	// Opener es la pestaña desde la que se abrió (índice + 1; 0: ninguna).
	Opener int `toml:"opener,omitempty"`
}

// Formas de ver los datos de una tabla.
const (
	ViewTable  = "tabla"
	ViewRecord = "registro"
)

// TableUsage es cuánto y cuándo se usó una tabla.
type TableUsage struct {
	Count int       `toml:"count"`
	Last  time.Time `toml:"last"`
}

// Base devuelve las preferencias de la base key, creándolas si no existen.
func (p *Prefs) Base(key string) *BasePrefs {
	if p.Bases == nil {
		p.Bases = map[string]*BasePrefs{}
	}
	b, ok := p.Bases[key]
	if !ok || b == nil {
		b = &BasePrefs{}
		p.Bases[key] = b
	}
	if b.Usage == nil {
		b.Usage = map[string]TableUsage{}
	}
	if !validSort(b.Sort) {
		b.Sort = SortSmart
	}
	return b
}

func validSort(s string) bool {
	for _, m := range SortModes {
		if m == s {
			return true
		}
	}
	return false
}

// Use registra que la tabla se acaba de usar.
func (b *BasePrefs) Use(table string, at time.Time) {
	if b.Usage == nil {
		b.Usage = map[string]TableUsage{}
	}
	u := b.Usage[table]
	u.Count++
	u.Last = at.UTC().Truncate(time.Second)
	b.Usage[table] = u
}

// IsPinned dice si la tabla está fijada.
func (b *BasePrefs) IsPinned(table string) bool {
	for _, t := range b.Pinned {
		if t == table {
			return true
		}
	}
	return false
}

// TogglePin fija o suelta la tabla y devuelve si quedó fijada.
func (b *BasePrefs) TogglePin(table string) bool {
	for i, t := range b.Pinned {
		if t == table {
			b.Pinned = append(b.Pinned[:i:i], b.Pinned[i+1:]...)
			return false
		}
	}
	b.Pinned = append(b.Pinned, table)
	return true
}

// RenameTable pasa lo que se recuerda de una tabla (fijada, uso, lugar en el
// orden propio, cómo se ve) a su nombre nuevo.
func (b *BasePrefs) RenameTable(old, name string) {
	for i, t := range b.Pinned {
		if t == old {
			b.Pinned[i] = name
		}
	}
	for i, t := range b.Custom {
		if t == old {
			b.Custom[i] = name
		}
	}
	if u, ok := b.Usage[old]; ok {
		delete(b.Usage, old)
		b.Usage[name] = u
	}
	if v, ok := b.Views[old]; ok {
		delete(b.Views, old)
		b.Views[name] = v
	}
}

// ForgetTable olvida lo que se recuerda de una tabla que ya no existe.
func (b *BasePrefs) ForgetTable(table string) {
	keep := func(list []string) []string {
		out := list[:0]
		for _, t := range list {
			if t != table {
				out = append(out, t)
			}
		}
		return out
	}
	b.Pinned, b.Custom = keep(b.Pinned), keep(b.Custom)
	delete(b.Usage, table)
	delete(b.Views, table)
}

// PrefsStore lee y guarda las preferencias.
type PrefsStore interface {
	LoadPrefs() (*Prefs, error)
	SavePrefs(*Prefs) error
}

// FilePrefs guarda las preferencias en un archivo TOML.
type FilePrefs struct {
	path string
	mu   sync.Mutex
}

// OpenPrefs usa $XDG_STATE_HOME/sqlark/prefs.toml.
func OpenPrefs() (*FilePrefs, error) {
	sd, err := StateDir()
	if err != nil {
		return nil, err
	}
	return NewFilePrefs(filepath.Join(sd, "prefs.toml")), nil
}

// NewFilePrefs usa una ruta concreta.
func NewFilePrefs(path string) *FilePrefs { return &FilePrefs{path: path} }

// LoadPrefs lee el archivo. Si no existe o está dañado devuelve preferencias
// vacías (y el error de lectura, solo informativo); uno dañado queda copiado
// en prefs.toml.bak antes de que el siguiente guardado lo reemplace.
func (s *FilePrefs) LoadPrefs() (*Prefs, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := &Prefs{}
	data, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return p, nil
	}
	if err != nil {
		return p, err
	}
	if _, err := toml.Decode(string(data), p); err != nil {
		keepDamaged(s.path, data)
		return &Prefs{}, nil
	}
	return p, nil
}

// SavePrefs guarda de forma atómica.
func (s *FilePrefs) SavePrefs(p *Prefs) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var b bytes.Buffer
	b.WriteString("# Preferencias de la interfaz: orden de tablas, fijadas y uso (lo escribe sqlark).\n\n")
	if err := toml.NewEncoder(&b).Encode(p); err != nil {
		return err
	}
	return WriteFileAtomic(s.path, b.Bytes(), 0o600)
}

// MemoryPrefs guarda las preferencias en memoria (demostración y pruebas).
type MemoryPrefs struct {
	mu   sync.Mutex
	data []byte
}

// NewMemoryPrefs crea un almacén vacío en memoria.
func NewMemoryPrefs() *MemoryPrefs { return &MemoryPrefs{} }

// LoadPrefs devuelve una copia de lo guardado.
func (s *MemoryPrefs) LoadPrefs() (*Prefs, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := &Prefs{}
	if len(s.data) > 0 {
		if _, err := toml.Decode(string(s.data), p); err != nil {
			return &Prefs{}, err
		}
	}
	return p, nil
}

// SavePrefs guarda una copia.
func (s *MemoryPrefs) SavePrefs(p *Prefs) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var b bytes.Buffer
	if err := toml.NewEncoder(&b).Encode(p); err != nil {
		return err
	}
	s.data = b.Bytes()
	return nil
}

var (
	_ PrefsStore = (*FilePrefs)(nil)
	_ PrefsStore = (*MemoryPrefs)(nil)
)
