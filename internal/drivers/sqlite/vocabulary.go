// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package sqlite

import "github.com/Abdiel130/sqlark/internal/driver"

// Vocabulary son las funciones, tipos y sentencias propias de SQLite, para
// el autocompletado.
func (Dialect) Vocabulary() driver.Vocabulary { return vocabulary }

var _ driver.VocabularyDialect = Dialect{}

func fn(name, args string) driver.Function { return driver.Function{Name: name, Args: args} }

func agg(name, args string) driver.Function {
	return driver.Function{Name: name, Args: args, Aggregate: true}
}

var vocabulary = driver.Vocabulary{
	Functions: []driver.Function{
		// Texto.
		fn("INSTR", "texto, buscar"), fn("SUBSTR", "texto, inicio, largo"), fn("PRINTF", "formato, …"),
		fn("FORMAT", "formato, …"), fn("UNICODE", "texto"), fn("CHAR", "n, …"), fn("HEX", "valor"),
		fn("UNHEX", "texto"), fn("QUOTE", "valor"), fn("GLOB", "patrón, texto"), fn("LIKELY", "expr"),
		fn("UNLIKELY", "expr"), fn("SOUNDEX", "texto"), fn("ZEROBLOB", "n"), fn("RANDOMBLOB", "n"),
		fn("OCTET_LENGTH", "valor"), fn("CONCAT_WS", "separador, texto, …"),
		// Fechas.
		fn("DATE", "valor, modificador, …"), fn("TIME", "valor, modificador, …"),
		fn("DATETIME", "valor, modificador, …"), fn("JULIANDAY", "valor, modificador, …"),
		fn("UNIXEPOCH", "valor, modificador, …"), fn("STRFTIME", "formato, valor, modificador, …"),
		fn("TIMEDIFF", "fin, inicio"),
		// Números.
		fn("RANDOM", ""), fn("SIGN", "número"), fn("LOG2", "número"), fn("LOG10", "número"),
		fn("TRUNC", "número"),
		// Control.
		fn("IIF", "condición, sí, no"), fn("IFNULL", "expr, si_nulo"), fn("TYPEOF", "expr"),
		fn("MAX", "a, b, …"), fn("MIN", "a, b, …"),
		// JSON.
		fn("JSON", "texto"), fn("JSON_EXTRACT", "json, ruta"), fn("JSON_OBJECT", "llave, valor, …"),
		fn("JSON_ARRAY", "valor, …"), fn("JSON_SET", "json, ruta, valor"), fn("JSON_INSERT", "json, ruta, valor"),
		fn("JSON_REPLACE", "json, ruta, valor"), fn("JSON_REMOVE", "json, ruta"), fn("JSON_TYPE", "json, ruta"),
		fn("JSON_VALID", "texto"), fn("JSON_ARRAY_LENGTH", "json"), fn("JSON_EACH", "json"),
		fn("JSON_TREE", "json"), fn("JSON_PATCH", "json, cambios"), fn("JSON_QUOTE", "valor"),
		agg("JSON_GROUP_ARRAY", "expr"), agg("JSON_GROUP_OBJECT", "llave, valor"),
		// Agregadas.
		agg("GROUP_CONCAT", "expr, separador"), agg("TOTAL", "expr"),
		// Información.
		fn("LAST_INSERT_ROWID", ""), fn("CHANGES", ""), fn("TOTAL_CHANGES", ""), fn("SQLITE_VERSION", ""),
	},
	Types: []string{"integer", "real", "blob", "numeric", "any"},
	Statements: []string{
		"PRAGMA", "VACUUM", "ATTACH DATABASE", "DETACH DATABASE", "REINDEX", "ANALYZE",
		"INSERT OR REPLACE INTO", "INSERT OR IGNORE INTO", "REPLACE INTO", "BEGIN IMMEDIATE",
	},
	Keywords: []string{
		"ON CONFLICT", "DO NOTHING", "DO UPDATE SET", "WITHOUT ROWID", "STRICT", "AUTOINCREMENT",
		"GLOB", "INDEXED BY", "NOT INDEXED", "OR REPLACE", "OR IGNORE", "RETURNING",
	},
	Pragmas: []string{
		"table_info", "table_xinfo", "index_list", "index_info", "foreign_key_list", "foreign_keys",
		"journal_mode", "synchronous", "user_version", "schema_version", "integrity_check",
		"quick_check", "page_size", "page_count", "cache_size", "busy_timeout", "database_list",
		"compile_options", "optimize", "wal_checkpoint", "encoding", "auto_vacuum", "table_list",
		"foreign_key_check", "recursive_triggers", "temp_store",
	},
}
