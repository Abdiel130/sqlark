// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package config

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/Abdiel130/sqlark/internal/dsn"
)

// File es todo lo que guarda connections.toml: carpetas de proyectos, grupos
// manuales y conexiones.
type File struct {
	Folders     []Folder     `toml:"folder,omitempty"`
	Groups      []Group      `toml:"group,omitempty"`
	Connections []Connection `toml:"connection,omitempty"`
}

// Folder es una carpeta de proyectos: sus subcarpetas con .env se agregan
// como proyectos.
type Folder struct {
	Path string `toml:"path"`
	// Omitted son las subcarpetas que no tienen conexiones (sin .env).
	Omitted []string `toml:"omitted,omitempty"`
	// Ignored son los proyectos que el usuario quitó: revisar de nuevo no
	// los vuelve a agregar.
	Ignored   []string  `toml:"ignored,omitempty"`
	ScannedAt time.Time `toml:"scanned_at,omitempty"`
}

// Group es un grupo manual de conexiones.
type Group struct {
	Name string `toml:"name"`
}

// Errores de las operaciones sobre File.
var (
	ErrNameTaken = errors.New("ya existe")
	ErrNotFound  = errors.New("no existe")
)

// LoadConnections lee connections.toml. Si no existe devuelve lista vacía.
func LoadConnections() ([]Connection, error) {
	p, err := ConnectionsPath()
	if err != nil {
		return nil, err
	}
	return LoadConnectionsFrom(p)
}

// LoadConnectionsFrom lee las conexiones de un archivo concreto.
func LoadConnectionsFrom(path string) ([]Connection, error) {
	f, err := LoadFile(path)
	if err != nil {
		return nil, err
	}
	return f.Connections, nil
}

// LoadFile lee un archivo de conexiones. Si no existe devuelve uno vacío.
func LoadFile(path string) (*File, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return &File{}, nil
	}
	if err != nil {
		return nil, err
	}
	f, err := Parse(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return f, nil
}

// Parse interpreta el contenido de connections.toml y lo valida.
func Parse(data []byte) (*File, error) {
	var f File
	md, err := toml.Decode(string(data), &f)
	if err != nil {
		return nil, err
	}
	if undecoded := md.Undecoded(); len(undecoded) > 0 {
		k := undecoded[0]
		if k[len(k)-1] == "password" {
			return nil, fmt.Errorf("no se permiten contraseñas en texto plano (%s); usa password_env o password_cmd", k)
		}
		return nil, fmt.Errorf("clave desconocida %q", k.String())
	}
	if err := f.Validate(); err != nil {
		return nil, err
	}
	return &f, nil
}

// Validate revisa que el archivo sea coherente: nombres presentes y únicos y
// ninguna contraseña en texto plano.
func (f *File) Validate() error {
	seen := map[string]bool{}
	for i, c := range f.Connections {
		if strings.TrimSpace(c.Name) == "" {
			return fmt.Errorf("la conexión #%d no tiene name", i+1)
		}
		if seen[c.Name] {
			return fmt.Errorf("conexión duplicada %q", c.Name)
		}
		seen[c.Name] = true
		if c.URL != "" && dsn.HasPassword(c.URL) {
			return fmt.Errorf("la conexión %q trae contraseña en la URL; usa password_env o password_cmd", c.Name)
		}
		if err := c.validateSSH(); err != nil {
			return err
		}
	}
	groups := map[string]bool{}
	for i, g := range f.Groups {
		key := strings.ToLower(strings.TrimSpace(g.Name))
		if key == "" {
			return fmt.Errorf("el grupo #%d no tiene name", i+1)
		}
		if groups[key] {
			return fmt.Errorf("grupo duplicado %q", g.Name)
		}
		groups[key] = true
	}
	folders := map[string]bool{}
	for i, d := range f.Folders {
		key := ExpandHome(d.Path)
		if strings.TrimSpace(d.Path) == "" {
			return fmt.Errorf("la carpeta #%d no tiene path", i+1)
		}
		if folders[key] {
			return fmt.Errorf("carpeta duplicada %q", d.Path)
		}
		folders[key] = true
	}
	return nil
}

// header encabeza el archivo que escribe sqlark.
const header = `# Conexiones de sqlark. sqlark mantiene este archivo cuando agregas, mueves
# o quitas conexiones desde la interfaz; también puedes editarlo a mano
# (ver docs/configuracion.md). Nunca guardes contraseñas aquí: usa
# password_env, password_cmd o la variable del .env del proyecto.

`

// Encode convierte el archivo a TOML con su encabezado.
func (f *File) Encode() ([]byte, error) {
	var b bytes.Buffer
	b.WriteString(header)
	enc := toml.NewEncoder(&b)
	enc.Indent = ""
	if err := enc.Encode(f); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// Clone devuelve una copia profunda.
func (f *File) Clone() *File {
	out := &File{
		Folders:     slices.Clone(f.Folders),
		Groups:      slices.Clone(f.Groups),
		Connections: slices.Clone(f.Connections),
	}
	for i := range out.Folders {
		out.Folders[i].Omitted = slices.Clone(out.Folders[i].Omitted)
		out.Folders[i].Ignored = slices.Clone(out.Folders[i].Ignored)
	}
	for i := range out.Connections {
		if p := out.Connections[i].Params; p != nil {
			out.Connections[i].Params = make(map[string]string, len(p))
			for k, v := range p {
				out.Connections[i].Params[k] = v
			}
		}
		if s := out.Connections[i].SSH; s != nil {
			cp := *s
			out.Connections[i].SSH = &cp
		}
		if p := out.Connections[i].Production; p != nil {
			out.Connections[i].Production = new(*p)
		}
	}
	return out
}

// --- Conexiones ----------------------------------------------------------------

// Connection busca una conexión por nombre.
func (f *File) Connection(name string) (*Connection, bool) {
	for i := range f.Connections {
		if f.Connections[i].Name == name {
			return &f.Connections[i], true
		}
	}
	return nil, false
}

// UniqueName devuelve base si nadie lo usa; si no, base-2, base-3…
func (f *File) UniqueName(base string) string {
	base = strings.TrimSpace(base)
	if base == "" {
		base = "conexion"
	}
	if _, taken := f.Connection(base); !taken {
		return base
	}
	for i := 2; ; i++ {
		n := base + "-" + strconv.Itoa(i)
		if _, taken := f.Connection(n); !taken {
			return n
		}
	}
}

// AddConnection agrega una conexión nueva. Si trae grupo y no existe, lo crea.
func (f *File) AddConnection(c Connection) error {
	c.Name = strings.TrimSpace(c.Name)
	if c.Name == "" {
		return errors.New("la conexión necesita un nombre")
	}
	if _, taken := f.Connection(c.Name); taken {
		return fmt.Errorf("la conexión %q %w", c.Name, ErrNameTaken)
	}
	if c.URL != "" && dsn.HasPassword(c.URL) {
		return errors.New("quita la contraseña de la URL: indica de dónde leerla")
	}
	if err := c.validateSSH(); err != nil {
		return err
	}
	if c.Group != "" {
		c.Group = f.ensureGroup(c.Group)
	}
	f.Connections = append(f.Connections, c)
	return nil
}

// UpdateConnection reemplaza la conexión name por c (que puede traer otro
// nombre). Si trae grupo y no existe, lo crea.
func (f *File) UpdateConnection(name string, c Connection) error {
	i := slices.IndexFunc(f.Connections, func(x Connection) bool { return x.Name == name })
	if i < 0 {
		return fmt.Errorf("la conexión %q %w", name, ErrNotFound)
	}
	c.Name = strings.TrimSpace(c.Name)
	if c.Name == "" {
		return errors.New("la conexión necesita un nombre")
	}
	if c.Name != name {
		if _, taken := f.Connection(c.Name); taken {
			return fmt.Errorf("la conexión %q %w", c.Name, ErrNameTaken)
		}
	}
	if c.URL != "" && dsn.HasPassword(c.URL) {
		return errors.New("quita la contraseña de la URL: indica de dónde leerla")
	}
	if err := c.validateSSH(); err != nil {
		return err
	}
	if c.Group != "" {
		c.Group = f.ensureGroup(c.Group)
	}
	f.Connections[i] = c
	return nil
}

// RemoveConnection quita una conexión. Si salía de una carpeta de proyectos,
// su proyecto se recuerda como quitado solo cuando ya no le queda ninguna.
func (f *File) RemoveConnection(name string) error {
	i := slices.IndexFunc(f.Connections, func(c Connection) bool { return c.Name == name })
	if i < 0 {
		return fmt.Errorf("la conexión %q %w", name, ErrNotFound)
	}
	f.Connections = slices.Delete(f.Connections, i, i+1)
	return nil
}

// MoveConnection pone la conexión en un grupo ("" = sin grupo). Si el grupo
// no existe, lo crea.
func (f *File) MoveConnection(name, group string) error {
	c, ok := f.Connection(name)
	if !ok {
		return fmt.Errorf("la conexión %q %w", name, ErrNotFound)
	}
	if group != "" {
		group = f.ensureGroup(group)
	}
	c.Group = group
	return nil
}

// --- Grupos --------------------------------------------------------------------

// GroupIndex busca un grupo sin distinguir mayúsculas.
func (f *File) GroupIndex(name string) int {
	return slices.IndexFunc(f.Groups, func(g Group) bool { return strings.EqualFold(g.Name, strings.TrimSpace(name)) })
}

// AddGroup crea un grupo vacío.
func (f *File) AddGroup(name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("el grupo necesita un nombre")
	}
	if f.GroupIndex(name) >= 0 {
		return fmt.Errorf("el grupo %q %w", name, ErrNameTaken)
	}
	f.Groups = append(f.Groups, Group{Name: name})
	return nil
}

// ensureGroup devuelve el nombre del grupo tal como está guardado y lo crea
// si no existe.
func (f *File) ensureGroup(name string) string {
	name = strings.TrimSpace(name)
	if i := f.GroupIndex(name); i >= 0 {
		return f.Groups[i].Name
	}
	f.Groups = append(f.Groups, Group{Name: name})
	return name
}

// RemoveGroup quita un grupo; sus conexiones quedan sin grupo (no se borran).
func (f *File) RemoveGroup(name string) error {
	i := f.GroupIndex(name)
	if i < 0 {
		return fmt.Errorf("el grupo %q %w", name, ErrNotFound)
	}
	stored := f.Groups[i].Name
	f.Groups = slices.Delete(f.Groups, i, i+1)
	for j := range f.Connections {
		if strings.EqualFold(f.Connections[j].Group, stored) {
			f.Connections[j].Group = ""
		}
	}
	return nil
}

// --- Carpetas de proyectos -----------------------------------------------------

// FolderIndex busca una carpeta por ruta (acepta ~ o ruta completa).
func (f *File) FolderIndex(path string) int {
	key := ExpandHome(strings.TrimRight(path, "/"))
	return slices.IndexFunc(f.Folders, func(d Folder) bool {
		return ExpandHome(strings.TrimRight(d.Path, "/")) == key
	})
}

// RemoveFolder quita una carpeta y las conexiones de sus proyectos que no
// estén en un grupo (las que el usuario agrupó se quedan). Nunca toca los
// archivos del disco.
func (f *File) RemoveFolder(path string) error {
	i := f.FolderIndex(path)
	if i < 0 {
		return fmt.Errorf("la carpeta %q %w", path, ErrNotFound)
	}
	stored := f.Folders[i].Path
	f.Folders = slices.Delete(f.Folders, i, i+1)
	f.Connections = slices.DeleteFunc(f.Connections, func(c Connection) bool {
		return c.Group == "" && c.Folder == stored
	})
	return nil
}

// RemoveProject quita las conexiones sin grupo de un proyecto y lo recuerda
// en la carpeta para que revisar de nuevo no lo vuelva a agregar.
func (f *File) RemoveProject(folder, project string) error {
	i := f.FolderIndex(folder)
	if i < 0 {
		return fmt.Errorf("la carpeta %q %w", folder, ErrNotFound)
	}
	stored := f.Folders[i].Path
	f.Connections = slices.DeleteFunc(f.Connections, func(c Connection) bool {
		return c.Group == "" && c.Folder == stored && c.Project == project
	})
	if !slices.Contains(f.Folders[i].Ignored, project) {
		f.Folders[i].Ignored = append(f.Folders[i].Ignored, project)
	}
	return nil
}

// ScanResult resume lo que agregó una revisión de carpeta.
type ScanResult struct {
	Projects    int // proyectos con al menos una conexión nueva
	Connections int // conexiones nuevas
}

// ApplyScan agrega a la carpeta lo nuevo de una revisión: crea la carpeta si
// no existe y agrega solo las conexiones que aún no están (por su .env y su
// variable principal). Nunca quita ni cambia lo que ya está. include decide
// qué proyectos agregar (nil = todos); los quitados antes se respetan.
func (f *File) ApplyScan(folder string, projects []Project, include func(Project) bool, now time.Time) ScanResult {
	folder = AbbrevHome(strings.TrimRight(ExpandHome(folder), "/"))
	i := f.FolderIndex(folder)
	if i < 0 {
		f.Folders = append(f.Folders, Folder{Path: folder})
		i = len(f.Folders) - 1
	}
	d := &f.Folders[i]
	d.ScannedAt = now.UTC().Truncate(time.Second)

	known := map[string]bool{}
	for _, c := range f.Connections {
		if k := c.EnvKey(); k != "" {
			known[k] = true
		}
	}
	var res ScanResult
	var omitted []string
	for _, p := range projects {
		if len(p.Conns) == 0 {
			omitted = append(omitted, p.Name)
			continue
		}
		if slices.Contains(d.Ignored, p.Name) || (include != nil && !include(p)) {
			continue
		}
		added := 0
		for _, det := range p.Conns {
			c := det.Connection(d.Path, p)
			if known[c.EnvKey()] {
				continue
			}
			// Si el nombre ya lo usa otra conexión, se distingue con el proyecto.
			if _, taken := f.Connection(c.Name); taken && c.Name != p.Name {
				c.Name = p.Name + "-" + c.Name
			}
			c.Name = f.UniqueName(c.Name)
			f.Connections = append(f.Connections, c)
			known[c.EnvKey()] = true
			added++
		}
		if added > 0 {
			res.Projects++
			res.Connections += added
		}
	}
	d.Omitted = omitted
	return res
}
