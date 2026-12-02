// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

// Package mysql implementa los motores MySQL y MariaDB con
// github.com/go-sql-driver/mysql. Ambos comparten implementación; el sabor
// real del servidor se detecta al conectar (ServerInfo.Flavor).
package mysql

import (
	"context"
	"database/sql"
	"errors"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	gomysql "github.com/go-sql-driver/mysql"

	"github.com/Abdiel130/sqlark/internal/driver"
)

// DefaultPort es el puerto estándar de MySQL/MariaDB.
const DefaultPort = 3306

const defaultTimeout = 5 * time.Second

// Código de error de MySQL/MariaDB para "Access denied".
const errAccessDenied = 1045

func init() { driver.Register(New()) }

// Driver es el motor MySQL/MariaDB.
type Driver struct{}

// New crea el motor.
func New() *Driver { return &Driver{} }

// Info describe el motor.
func (*Driver) Info() driver.Info {
	return driver.Info{
		Name:         "mysql",
		Version:      EngineVersion(),
		DisplayName:  "MySQL / MariaDB",
		Aliases:      []string{"mariadb"},
		Schemes:      []string{"mysql", "mariadb"},
		DefaultPort:  DefaultPort,
		Status:       driver.StatusStable,
		Capabilities: []driver.Capability{driver.CapDatabases, driver.CapTables},
	}
}

// Open conecta al servidor y hace ping.
func (d *Driver) Open(ctx context.Context, cfg driver.ConnConfig) (driver.Conn, error) {
	mc, err := buildConfig(cfg)
	if err != nil {
		return nil, driver.Wrap(driver.ErrUnreachable, err)
	}
	connector, err := gomysql.NewConnector(mc)
	if err != nil {
		return nil, driver.Wrap(driver.ErrUnreachable, err)
	}
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(2)
	db.SetConnMaxIdleTime(5 * time.Minute)

	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, classify(err)
	}
	return &Conn{db: db, database: cfg.Database}, nil
}

// buildConfig traduce la configuración genérica a la del driver de Go.
func buildConfig(cfg driver.ConnConfig) (*gomysql.Config, error) {
	mc := gomysql.NewConfig()
	mc.User = cfg.User
	mc.Passwd = cfg.Password
	mc.DBName = cfg.Database
	mc.ParseTime = true
	mc.Timeout = cfg.Timeout
	if mc.Timeout == 0 {
		mc.Timeout = defaultTimeout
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
		mc.Net = "tcp"
		mc.Addr = net.JoinHostPort(host, strconv.Itoa(port))
	}

	for k, v := range cfg.Params {
		switch k {
		case "tls":
			mc.TLSConfig = v // true, false, skip-verify, preferred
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

// classify convierte errores del driver en categorías de sqlark.
func classify(err error) error {
	var me *gomysql.MySQLError
	if errors.As(err, &me) && me.Number == errAccessDenied {
		return driver.Wrap(driver.ErrAuth, err)
	}
	return driver.Wrap(driver.ErrUnreachable, err)
}

// Conn es una conexión MySQL/MariaDB.
type Conn struct {
	db        *sql.DB
	database  string
	closeOnce sync.Once
	closeErr  error
}

var (
	_ driver.Conn           = (*Conn)(nil)
	_ driver.DatabaseLister = (*Conn)(nil)
	_ driver.TableLister    = (*Conn)(nil)
)

// Ping verifica la conexión.
func (c *Conn) Ping(ctx context.Context) error { return c.db.PingContext(ctx) }

// Server detecta si el servidor es MySQL o MariaDB y su versión.
func (c *Conn) Server(ctx context.Context) (driver.ServerInfo, error) {
	var version string
	var db sql.NullString
	if err := c.db.QueryRowContext(ctx, "SELECT VERSION(), DATABASE()").Scan(&version, &db); err != nil {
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

// Close cierra la conexión.
func (c *Conn) Close() error {
	c.closeOnce.Do(func() { c.closeErr = c.db.Close() })
	return c.closeErr
}

// Databases lista las bases visibles para el usuario.
func (c *Conn) Databases(ctx context.Context) ([]string, error) {
	rows, err := c.db.QueryContext(ctx, "SHOW DATABASES")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

// Tables lista tablas y vistas de database ("" = la base de la conexión).
func (c *Conn) Tables(ctx context.Context, database string) ([]driver.TableInfo, error) {
	if database == "" {
		database = c.database
	}
	if database == "" {
		return nil, errors.New("no hay base de datos seleccionada")
	}
	rows, err := c.db.QueryContext(ctx, `SELECT TABLE_NAME, TABLE_TYPE
		FROM information_schema.TABLES WHERE TABLE_SCHEMA = ? ORDER BY TABLE_NAME`, database)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []driver.TableInfo{}
	for rows.Next() {
		var t driver.TableInfo
		var kind string
		if err := rows.Scan(&t.Name, &kind); err != nil {
			return nil, err
		}
		t.Kind = driver.KindTable
		if strings.Contains(kind, "VIEW") {
			t.Kind = driver.KindView
		}
		out = append(out, t)
	}
	return out, rows.Err()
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
