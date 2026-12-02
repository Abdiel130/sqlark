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
