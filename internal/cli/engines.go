// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package cli

import (
	"github.com/Abdiel130/sqlark/internal/complete"
	"github.com/Abdiel130/sqlark/internal/config"
	"github.com/Abdiel130/sqlark/internal/data"
	"github.com/Abdiel130/sqlark/internal/driver"
	"github.com/Abdiel130/sqlark/internal/dsn"
	"github.com/Abdiel130/sqlark/internal/schema"
	"github.com/Abdiel130/sqlark/internal/session"
	"github.com/Abdiel130/sqlark/internal/theme"
	"github.com/Abdiel130/sqlark/internal/transfer"
	"github.com/Abdiel130/sqlark/internal/tui"
	"github.com/Abdiel130/sqlark/internal/tunnel"
	"github.com/Abdiel130/sqlark/internal/vault"
)

// engine es un motor versionado de sqlark (ver docs/versiones.md).
type engine struct {
	dir     string // carpeta bajo internal/ con su archivo VERSION
	what    string
	version func() string
}

// engines lista los motores versionados que no son adaptadores. Los
// adaptadores de bases de datos (internal/drivers/<nombre>) no se listan
// aquí: se toman del registro con su Info.Version. Un motor nuevo con VERSION
// se agrega aquí; TestEngineVersions falla si falta o sobra alguno.
var engines = []engine{
	{"driver", "contrato de adaptadores: interfaces, capacidades, registro y drivertest", driver.EngineVersion},
	{"cli", "motor de comandos (sqlark ping, ls, drivers, conn, version)", EngineVersion},
	{"complete", "autocompletado de SQL: tablas, columnas, palabras clave y uniones según la posición", complete.EngineVersion},
	{"config", "conexiones guardadas (connections.toml) y origen de contraseñas", config.EngineVersion},
	{"dsn", "interpretación de URLs y rutas de archivo", dsn.EngineVersion},
	{"data", "motor de datos: páginas, guardado en transacción, SQL libre y vista previa", data.EngineVersion},
	{"schema", "motor de estructura: crear, editar y eliminar bases y tablas según el modo", schema.EngineVersion},
	{"session", "sesiones: abrir, reutilizar y cerrar conexiones; contraseñas y errores", session.EngineVersion},
	{"theme", "identidad visual: paleta Alba, estilos, glifos y color de cada motor", theme.EngineVersion},
	{"transfer", "importar y exportar: correr guiones .sql, respaldar bases y exportar a CSV o JSON", transfer.EngineVersion},
	{"tunnel", "túneles SSH: llegar a bases que solo se alcanzan desde un servidor", tunnel.EngineVersion},
	{"vault", "bóveda local cifrada (Argon2id + XChaCha20-Poly1305) y agente de llaves", vault.EngineVersion},
	{"tui", "interfaz interactiva: arranque animado y pantalla de conexiones", tui.EngineVersion},
}
