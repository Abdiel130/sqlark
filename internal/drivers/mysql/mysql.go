// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

// Package mysql implementa los motores MySQL y MariaDB con
// github.com/go-sql-driver/mysql. Ambos comparten implementación; el sabor
// real del servidor se detecta al conectar (ServerInfo.Flavor).
package mysql

import (
	"context"
	"database/sql"
	sqldriver "database/sql/driver"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strconv"
	"strings"
	"sync"

	gomysql "github.com/go-sql-driver/mysql"

	"github.com/Abdiel130/sqlark/internal/driver"
	"github.com/Abdiel130/sqlark/internal/driver/sqlbase"
)

// DefaultPort es el puerto estándar de MySQL/MariaDB.
const DefaultPort = 3306

// Códigos de error de MySQL/MariaDB que sqlark distingue.
const (
	errDBAccessDenied   = 1044 // sin permiso sobre la base
	errAccessDenied     = 1045 // usuario o contraseña
	errBadDB            = 1049 // la base no existe
	errNoSuchTable      = 1146 // la tabla no existe
	errHostNotPrivilege = 1130 // el host no puede conectarse
	errUnknownSysVar    = 1193 // parámetro desconocido en la URL
	errWrongValueVar    = 1231 // valor inválido para un parámetro
	errNotSupportedAuth = 1251 // el cliente no soporta el método de autenticación
	errAccessDeniedNoPw = 1698 // acceso denegado (p. ej., root por socket)
	errTooManyConns     = 1040
	errHostBlocked      = 1129
	errUserLimit        = 1203
	errAccountLocked    = 3118
	errPasswordExpired  = 1820
	errPasswordExpired2 = 1862
)

// readOnlySession es la sentencia que pone cada conexión del pool en solo
// lectura. Funciona igual en MySQL y en MariaDB.
const readOnlySession = "SET SESSION TRANSACTION READ ONLY"

func init() {
	// El driver de Go escribe sus avisos (p. ej. «closing bad idle
	// connection» tras un corte de red) directo en la terminal, encima de la
	// interfaz. Se mandan al registro de depuración.
	_ = gomysql.SetLogger(slogLogger{})
	driver.Register(New())
}

// slogLogger lleva los avisos del driver de Go al registro de depuración.
type slogLogger struct{}

func (slogLogger) Print(v ...any) {
	slog.Debug("driver mysql", "msg", strings.TrimSpace(fmt.Sprint(v...)))
}

// Driver es el motor MySQL/MariaDB.
type Driver struct{}

// New crea el motor.
func New() *Driver { return &Driver{} }

// Info describe el motor.
func (*Driver) Info() driver.Info {
	return driver.Info{
		Name:        "mysql",
		Version:     EngineVersion(),
		DisplayName: "MySQL / MariaDB",
		Aliases:     []string{"mariadb"},
		Schemes:     []string{"mysql", "mariadb"},
		DefaultPort: DefaultPort,
		Status:      driver.StatusStable,
		Capabilities: []driver.Capability{driver.CapDatabases, driver.CapTables, driver.CapSchema, driver.CapQuery,
			driver.CapDDL, driver.CapDatabaseDDL, driver.CapImport, driver.CapExport},
	}
}

// Open conecta al servidor y hace ping.
func (d *Driver) Open(ctx context.Context, cfg driver.ConnConfig) (driver.Conn, error) {
	mc, err := buildConfig(cfg)
	if err != nil {
		return nil, err
	}
	var init []string
	if cfg.ReadOnly {
		init = append(init, readOnlySession)
	}
	// pool abre un pool con la misma configuración en otra base: cada
	// consulta va directo a su base, sin cambiar de base antes.
	pool := func(database string) (*sql.DB, error) {
		c := mc.Clone()
		c.DBName = database
		connector, err := gomysql.NewConnector(c)
		if err != nil {
			return nil, driver.Wrap(driver.ErrConfig, err)
		}
		return sql.OpenDB(sqlbase.WithInit(connector, init...)), nil
	}
	primary, err := pool(cfg.Database)
	if err != nil {
		return nil, err
	}
	db, err := sqlbase.Open(ctx, primary, sqlbase.Options{
		Classify: classify, Database: cfg.Database, OpenDatabase: pool, Family: family,
	})
	if err != nil {
		return nil, err
	}
	return &Conn{DB: db, database: cfg.Database}, nil
}

// buildConfig traduce la configuración genérica a la del driver de Go.
func buildConfig(cfg driver.ConnConfig) (*gomysql.Config, error) {
	mc := gomysql.NewConfig()
	mc.User = cfg.User
	mc.Passwd = cfg.Password
	mc.DBName = cfg.Database
	// Las fechas llegan como las escribe el servidor (también 0000-00-00).
	mc.ParseTime = false
	// Las filas afectadas cuentan las que coinciden aunque el valor no
	// cambie: así guardar una celda con el mismo valor no parece un fallo.
	mc.ClientFoundRows = true
	// Los parámetros se escriben en la sentencia del lado del cliente: un
	// viaje al servidor por sentencia en lugar de tres (preparar, correr y
	// cerrar). El driver escapa cada valor con el juego de caracteres de la
	// conexión.
	mc.InterpolateParams = true
	mc.Timeout = cfg.Timeout
	if mc.Timeout <= 0 {
		mc.Timeout = driver.DefaultTimeout
	}

	host := cfg.Host
	switch {
	case strings.HasPrefix(host, "/"): // socket unix
		mc.Net = "unix"
		mc.Addr = host
	default:
		if host == "" {
			host = "127.0.0.1"
		}
		port := cfg.Port
		if port == 0 {
			port = DefaultPort
		}
		if port < 1 || port > 65535 {
			return nil, driver.Errorf(driver.ErrConfig, "puerto fuera de rango: %d", port)
		}
		mc.Net = "tcp"
		mc.Addr = net.JoinHostPort(host, strconv.Itoa(port))
	}

	for k, v := range cfg.Params {
		switch k {
		case "tls":
			switch v {
			case "true", "false", "skip-verify", "preferred":
				mc.TLSConfig = v
			default:
				return nil, driver.Errorf(driver.ErrConfig, "tls=%q no es válido (true, false, skip-verify o preferred)", v)
			}
		case "socket":
			mc.Net, mc.Addr = "unix", v
		default:
			if mc.Params == nil {
				mc.Params = map[string]string{}
			}
			mc.Params[k] = v
		}
	}
	return mc, nil
}

// classify reconoce los códigos de MySQL/MariaDB.
func classify(err error) error {
	var me *gomysql.MySQLError
	if errors.As(err, &me) {
		switch me.Number {
		case errAccessDenied, errDBAccessDenied, errHostNotPrivilege, errNotSupportedAuth,
			errAccessDeniedNoPw, errAccountLocked, errPasswordExpired, errPasswordExpired2:
			return driver.ErrAuth
		case errBadDB:
			return driver.ErrNotFound
		case errNoSuchTable:
			return driver.ErrNoTable
		case errUnknownSysVar, errWrongValueVar:
			return driver.ErrConfig
		case errTooManyConns, errHostBlocked, errUserLimit:
			return driver.ErrUnreachable
		}
		return nil
	}
	if errors.Is(err, gomysql.ErrInvalidConn) || errors.Is(err, sqldriver.ErrBadConn) {
		return driver.ErrUnreachable
	}
	return nil
}

// Conn es una conexión MySQL/MariaDB.
type Conn struct {
	*sqlbase.DB
	database string

	flavorOnce sync.Once
	flavor     string
}

var (
	_ driver.Conn           = (*Conn)(nil)
	_ driver.DatabaseLister = (*Conn)(nil)
	_ driver.TableLister    = (*Conn)(nil)
	_ driver.Describer      = (*Conn)(nil)
	_ driver.Querier        = (*Conn)(nil)
)

// Server detecta si el servidor es MySQL o MariaDB y su versión.
func (c *Conn) Server(ctx context.Context) (driver.ServerInfo, error) {
	var version string
	var db sql.NullString
	if err := c.Row(ctx, "SELECT VERSION(), DATABASE()", nil, &version, &db); err != nil {
		return driver.ServerInfo{}, err
	}
	return driver.ServerInfo{Flavor: FlavorOf(version), Version: version, Database: db.String}, nil
}

// FlavorOf deduce el sabor a partir de la cadena de VERSION().
func FlavorOf(version string) string {
	if strings.Contains(strings.ToLower(version), "mariadb") {
		return "mariadb"
	}
	return "mysql"
}

// Dialect devuelve el dialecto MySQL.
func (c *Conn) Dialect() driver.Dialect { return Dialect{} }

// Databases lista las bases visibles para el usuario.
func (c *Conn) Databases(ctx context.Context) ([]string, error) {
	return c.Strings(ctx, "SHOW DATABASES")
}

// Tables lista tablas y vistas de database ("" = la base de la conexión).
func (c *Conn) Tables(ctx context.Context, database string) ([]driver.TableInfo, error) {
	if database == "" {
		database = c.database
	}
	if database == "" {
		return nil, driver.Errorf(driver.ErrConfig, "no hay base de datos seleccionada")
	}
	tables, err := c.DB.Tables(ctx, `SELECT TABLE_NAME, TABLE_TYPE, TABLE_ROWS, TABLE_COMMENT
		FROM information_schema.TABLES WHERE TABLE_SCHEMA = ? ORDER BY TABLE_NAME`, tableKind, database)
	if err != nil {
		return nil, err
	}
	if len(tables) == 0 {
		// information_schema no distingue «base vacía» de «base inexistente».
		var n int
		if err := c.Row(ctx, "SELECT COUNT(*) FROM information_schema.SCHEMATA WHERE SCHEMA_NAME = ?",
			[]any{database}, &n); err != nil {
			return nil, err
		}
		if n == 0 {
			return nil, driver.Errorf(driver.ErrNotFound, "%q", database)
		}
	}
	return tables, nil
}

func tableKind(t string) driver.TableKind {
	if strings.Contains(t, "VIEW") {
		return driver.KindView
	}
	return driver.KindTable
}

// Dialect es el dialecto SQL de MySQL/MariaDB.
type Dialect struct{}

// Name identifica el dialecto.
func (Dialect) Name() string { return "mysql" }

// QuoteIdent usa backticks y duplica los internos.
func (Dialect) QuoteIdent(name string) string {
	return "`" + strings.ReplaceAll(name, "`", "``") + "`"
}

// Placeholder usa "?".
func (Dialect) Placeholder(int) string { return "?" }

// Syntax: backticks, barra invertida en los textos, comentarios con # y SET
// que ve los valores ya asignados.
func (Dialect) Syntax() driver.Syntax {
	return driver.Syntax{Backtick: true, Backslash: true, HashComment: true, SequentialSet: true, ConditionalComments: true}
}

// InsertDefaults: MySQL no entiende DEFAULT VALUES.
func (Dialect) InsertDefaults(quotedTable string) string {
	return "INSERT INTO " + quotedTable + " () VALUES ()"
}

// QuoteString escapa también la barra invertida, que en MySQL es escape
// dentro de los textos.
func (Dialect) QuoteString(s string) string {
	return "'" + strings.NewReplacer(`\`, `\\`, "'", "''").Replace(s) + "'"
}

var (
	_ driver.SyntaxDialect = Dialect{}
	_ driver.EmptyInserter = Dialect{}
	_ driver.StringQuoter  = Dialect{}
)
