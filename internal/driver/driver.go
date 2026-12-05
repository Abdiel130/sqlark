// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

// Package driver define el contrato que cada motor de base de datos implementa.
//
// La UI y los módulos de funcionalidad (export, import, edición…) solo hablan
// con estas interfaces, nunca con un motor concreto. Agregar un motor nuevo
// consiste en implementar Driver + Conn + Dialect y registrarlo con Register.
//
// El contrato tiene un núcleo mínimo (Driver, Conn, Dialect) y capacidades
// opcionales (DatabaseLister, TableLister, …) que se detectan con type
// assertion. Un motor declara en Info.Capabilities lo que soporta y la suite
// drivertest verifica que lo declarado esté realmente implementado.
package driver

import (
	"context"
	"log/slog"
	"maps"
	"net"
	"strconv"
	"strings"
	"time"
)

// Driver es la fábrica de conexiones de un motor.
type Driver interface {
	// Info describe al motor: nombre, esquemas de URL, estado y capacidades.
	Info() Info
	// Open abre una conexión y verifica que responde (ping).
	// Los motores en estado StatusPlanned devuelven ErrNotImplemented.
	Open(ctx context.Context, cfg ConnConfig) (Conn, error)
}

// Conn es una conexión abierta a un servidor o archivo de base de datos.
type Conn interface {
	// Ping verifica que la conexión sigue viva.
	Ping(ctx context.Context) error
	// Server devuelve el sabor y la versión del servidor.
	Server(ctx context.Context) (ServerInfo, error)
	// Dialect devuelve las reglas de SQL del motor (comillas, placeholders…).
	Dialect() Dialect
	// Close libera la conexión. Llamarlo más de una vez no es error.
	Close() error
}

// Dialect encapsula las diferencias de sintaxis SQL entre motores.
// La UI y los módulos nunca arman SQL a mano: se lo piden al Dialect.
type Dialect interface {
	// Name identifica el dialecto ("mysql", "sqlite"…).
	Name() string
	// QuoteIdent entrecomilla un identificador: `col` en MySQL, "col" en SQLite.
	QuoteIdent(name string) string
	// Placeholder devuelve el marcador del parámetro n (desde 1): ? o $1.
	Placeholder(n int) string
}

// DatabaseLister es la capacidad CapDatabases: listar bases de datos.
type DatabaseLister interface {
	Databases(ctx context.Context) ([]string, error)
}

// TableLister es la capacidad CapTables: listar tablas y vistas de una base.
type TableLister interface {
	Tables(ctx context.Context, database string) ([]TableInfo, error)
}

// ServerInfo describe el servidor al que se conectó.
type ServerInfo struct {
	// Flavor es el sabor real del servidor: "mysql", "mariadb", "sqlite"…
	// Puede diferir del nombre del driver (MariaDB usa el driver mysql).
	Flavor string
	// Version es la versión tal como la reporta el servidor.
	Version string
	// Database es la base activa al conectar (puede ir vacía).
	Database string
}

// TableKind distingue tablas de vistas.
type TableKind string

const (
	KindTable TableKind = "table"
	KindView  TableKind = "view"
)

// TableInfo describe una tabla o vista.
type TableInfo struct {
	Name string
	Kind TableKind
	// Rows es la cantidad aproximada de filas, cuando el motor la conoce
	// sin contarlas (RowsKnown).
	Rows      int64
	RowsKnown bool
	Comment   string
}

// ConnConfig es la configuración de una conexión, independiente del motor.
// Cada driver toma los campos que le aplican (host/puerto o ruta de archivo).
type ConnConfig struct {
	Driver   string
	Host     string
	Port     int
	User     string
	Password string
	Database string
	// Path es la ruta del archivo para motores embebidos (SQLite).
	Path string
	// Params son opciones propias del motor (tls, charset…), pasadas tal cual.
	Params map[string]string
	// ReadOnly pide abrir la conexión en solo lectura cuando el motor lo soporta.
	ReadOnly bool
	// Create permite crear el archivo si no existe (solo motores embebidos).
	Create bool
	// Timeout de conexión; cero usa el valor por defecto del driver.
	Timeout time.Duration
}

// Param devuelve el valor de un parámetro o "" si no existe.
func (c ConnConfig) Param(key string) string {
	if c.Params == nil {
		return ""
	}
	return c.Params[key]
}

// Clone devuelve una copia que no comparte el mapa de parámetros.
func (c ConnConfig) Clone() ConnConfig {
	c.Params = maps.Clone(c.Params)
	return c
}

// redacted es lo que se muestra en lugar de la contraseña.
const redacted = "xxxxx"

// String describe la conexión sin la contraseña: así una ConnConfig impresa
// por error (%v, %+v, logs) nunca la deja ver.
func (c ConnConfig) String() string {
	var b strings.Builder
	b.WriteString(c.Driver)
	b.WriteByte(' ')
	if c.Path != "" {
		b.WriteString(c.Path)
	} else {
		if c.User != "" {
			b.WriteString(c.User)
			if c.Password != "" {
				b.WriteString(":" + redacted)
			}
			b.WriteByte('@')
		}
		b.WriteString(c.Address())
		if c.Database != "" {
			b.WriteString("/" + c.Database)
		}
	}
	if c.ReadOnly {
		b.WriteString(" (solo lectura)")
	}
	return b.String()
}

// GoString evita que %#v muestre la contraseña.
func (c ConnConfig) GoString() string { return "driver.ConnConfig{" + c.String() + "}" }

// LogValue evita que slog registre la contraseña.
func (c ConnConfig) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("driver", c.Driver),
		slog.String("host", c.Host),
		slog.Int("port", c.Port),
		slog.String("user", c.User),
		slog.String("database", c.Database),
		slog.String("path", c.Path),
		slog.Bool("password", c.Password != ""),
		slog.Bool("read_only", c.ReadOnly),
	)
}

// Address es host:puerto (o la ruta del socket si Host es una ruta).
func (c ConnConfig) Address() string {
	if strings.HasPrefix(c.Host, "/") || c.Port == 0 {
		return c.Host
	}
	return net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
}
