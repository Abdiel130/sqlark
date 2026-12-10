// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package driver

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Status indica qué tan listo está un motor.
type Status int

const (
	// StatusPlanned: el motor está registrado para que la app lo conozca,
	// pero Open devuelve ErrNotImplemented.
	StatusPlanned Status = iota
	// StatusExperimental: funciona con las capacidades declaradas, pero
	// puede cambiar o tener huecos.
	StatusExperimental
	// StatusStable: soportado y probado en CI.
	StatusStable
)

// String devuelve el nombre del estado en español, para mostrar al usuario.
func (s Status) String() string {
	switch s {
	case StatusPlanned:
		return "planeado"
	case StatusExperimental:
		return "experimental"
	case StatusStable:
		return "estable"
	default:
		return fmt.Sprintf("Status(%d)", int(s))
	}
}

// Capability es una funcionalidad opcional que un motor puede declarar.
type Capability string

const (
	// CapDatabases: la conexión implementa DatabaseLister.
	CapDatabases Capability = "databases"
	// CapTables: la conexión implementa TableLister.
	CapTables Capability = "tables"
	// CapSchema: la conexión implementa Describer (columnas, índices,
	// relaciones, definición e información de una tabla).
	CapSchema Capability = "schema"
	// CapQuery: la conexión implementa Querier (consultas por partes,
	// escrituras y transacciones).
	CapQuery Capability = "query"
	// CapDDL: la conexión implementa TableEditor (crear, editar y eliminar
	// tablas).
	CapDDL Capability = "ddl"
	// CapDatabaseDDL: la conexión implementa DatabaseEditor (crear, editar y
	// eliminar bases de datos).
	CapDatabaseDDL Capability = "database-ddl"
	// CapImport: la conexión implementa SessionOpener (correr un guion .sql
	// en una sesión fija).
	CapImport Capability = "import"
	// CapExport: la conexión implementa SessionOpener y Dumper (respaldar
	// una base y leer valores exactos para exportarlos).
	CapExport Capability = "export"
)

// knownCapabilities lista las capacidades que la app entiende hoy.
// Al agregar una capacidad nueva: declararla aquí, crear su interfaz y
// agregar su verificación en drivertest.
var knownCapabilities = []Capability{CapDatabases, CapTables, CapSchema, CapQuery, CapDDL, CapDatabaseDDL, CapImport, CapExport}

// KnownCapabilities devuelve una copia de las capacidades conocidas.
func KnownCapabilities() []Capability { return slices.Clone(knownCapabilities) }

// Info describe un motor.
type Info struct {
	// Name es el identificador único, en minúsculas ("mysql", "sqlite").
	Name string
	// DisplayName es el nombre para mostrar ("MySQL / MariaDB").
	DisplayName string
	// Version es la versión del adaptador: la de su archivo VERSION
	// (EngineVersion() del paquete del motor). Sirve para saber qué versión
	// del adaptador funcionó o falló.
	Version string
	// Aliases son nombres alternos que resuelven a este motor ("mariadb").
	Aliases []string
	// Schemes son los esquemas de URL que abre este motor ("mysql", "mariadb").
	Schemes []string
	// FileExtensions permite abrir archivos directo (".db", ".sqlite").
	FileExtensions []string
	// DefaultPort es el puerto por defecto para motores de red (0 si no aplica).
	DefaultPort int
	Status      Status
	// Capabilities declara las capacidades opcionales implementadas.
	Capabilities []Capability
}

// Label identifica al adaptador con su versión: "mysql 1.0.0".
func (i Info) Label() string { return i.Name + " " + i.Version }

// FileBased indica si el motor abre archivos (SQLite) en lugar de
// servidores: declara extensiones de archivo y no tiene puerto.
func (i Info) FileBased() bool { return len(i.FileExtensions) > 0 && i.DefaultPort == 0 }

// Has indica si el motor declara la capacidad c.
func (i Info) Has(c Capability) bool { return slices.Contains(i.Capabilities, c) }

var (
	identRE  = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)
	semverRE = regexp.MustCompile(`^\d+\.\d+\.\d+$`)
)

// Validate revisa que la descripción del motor sea coherente.
func (i Info) Validate() error {
	if !identRE.MatchString(i.Name) {
		return fmt.Errorf("nombre de driver inválido %q (minúsculas, dígitos, - o _)", i.Name)
	}
	if strings.TrimSpace(i.DisplayName) == "" {
		return fmt.Errorf("driver %q: DisplayName vacío", i.Name)
	}
	if !semverRE.MatchString(i.Version) {
		return fmt.Errorf("driver %q: Version %q debe ser x.y.z (archivo VERSION del adaptador)", i.Name, i.Version)
	}
	if len(i.Schemes) == 0 && len(i.FileExtensions) == 0 {
		return fmt.Errorf("driver %q: necesita al menos un esquema de URL o extensión de archivo", i.Name)
	}
	for _, a := range i.Aliases {
		if !identRE.MatchString(a) {
			return fmt.Errorf("driver %q: alias inválido %q", i.Name, a)
		}
	}
	for _, s := range i.Schemes {
		if !identRE.MatchString(s) {
			return fmt.Errorf("driver %q: esquema inválido %q", i.Name, s)
		}
	}
	for _, e := range i.FileExtensions {
		if !strings.HasPrefix(e, ".") || e != strings.ToLower(e) {
			return fmt.Errorf("driver %q: extensión inválida %q (debe iniciar con '.' y estar en minúsculas)", i.Name, e)
		}
	}
	if i.Status < StatusPlanned || i.Status > StatusStable {
		return fmt.Errorf("driver %q: estado desconocido %d", i.Name, int(i.Status))
	}
	seen := map[Capability]bool{}
	for _, c := range i.Capabilities {
		if !slices.Contains(knownCapabilities, c) {
			return fmt.Errorf("driver %q: capacidad desconocida %q", i.Name, c)
		}
		if seen[c] {
			return fmt.Errorf("driver %q: capacidad duplicada %q", i.Name, c)
		}
		seen[c] = true
	}
	if i.DefaultPort < 0 || i.DefaultPort > 65535 {
		return fmt.Errorf("driver %q: puerto por defecto fuera de rango", i.Name)
	}
	return nil
}
