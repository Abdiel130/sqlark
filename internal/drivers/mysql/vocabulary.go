// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package mysql

import "github.com/Abdiel130/sqlark/internal/driver"

// Vocabulary son las funciones, tipos y sentencias propias de MySQL y
// MariaDB, para el autocompletado.
func (Dialect) Vocabulary() driver.Vocabulary { return vocabulary }

var _ driver.VocabularyDialect = Dialect{}

func fn(name, args string) driver.Function { return driver.Function{Name: name, Args: args} }

func agg(name, args string) driver.Function {
	return driver.Function{Name: name, Args: args, Aggregate: true}
}

var vocabulary = driver.Vocabulary{
	Functions: []driver.Function{
		// Texto.
		fn("CONCAT_WS", "separador, texto, …"), fn("LOCATE", "buscar, texto"), fn("INSTR", "texto, buscar"),
		fn("LEFT", "texto, n"), fn("RIGHT", "texto, n"), fn("LPAD", "texto, largo, relleno"),
		fn("RPAD", "texto, largo, relleno"), fn("REPEAT", "texto, n"), fn("REVERSE", "texto"),
		fn("CHAR_LENGTH", "texto"), fn("FIND_IN_SET", "texto, lista"), fn("FORMAT", "número, decimales"),
		fn("SUBSTRING_INDEX", "texto, separador, n"), fn("FIELD", "valor, opción, …"), fn("ELT", "n, opción, …"),
		fn("REGEXP_REPLACE", "texto, patrón, reemplazo"), fn("REGEXP_LIKE", "texto, patrón"),
		fn("REGEXP_SUBSTR", "texto, patrón"), fn("SOUNDEX", "texto"), fn("SPACE", "n"), fn("STRCMP", "a, b"),
		fn("HEX", "valor"), fn("UNHEX", "texto"), fn("MD5", "texto"), fn("SHA1", "texto"), fn("SHA2", "texto, bits"),
		fn("UUID", ""), fn("TO_BASE64", "texto"), fn("FROM_BASE64", "texto"), fn("INET_ATON", "ip"),
		fn("INET_NTOA", "número"), fn("CONVERT", "expr, tipo"), fn("BIN", "n"), fn("CHAR", "n, …"),
		// Fechas.
		fn("NOW", ""), fn("CURDATE", ""), fn("CURTIME", ""), fn("SYSDATE", ""), fn("UTC_TIMESTAMP", ""),
		fn("UNIX_TIMESTAMP", "fecha"), fn("FROM_UNIXTIME", "segundos"), fn("DATE_FORMAT", "fecha, formato"),
		fn("STR_TO_DATE", "texto, formato"), fn("DATE_ADD", "fecha, INTERVAL n unidad"),
		fn("DATE_SUB", "fecha, INTERVAL n unidad"), fn("DATEDIFF", "fin, inicio"),
		fn("TIMESTAMPDIFF", "unidad, inicio, fin"), fn("TIMESTAMPADD", "unidad, n, fecha"),
		fn("ADDDATE", "fecha, días"), fn("SUBDATE", "fecha, días"), fn("ADDTIME", "hora, intervalo"),
		fn("TIMEDIFF", "fin, inicio"), fn("LAST_DAY", "fecha"), fn("DAYNAME", "fecha"), fn("MONTHNAME", "fecha"),
		fn("DAYOFWEEK", "fecha"), fn("DAYOFMONTH", "fecha"), fn("DAYOFYEAR", "fecha"), fn("WEEK", "fecha"),
		fn("WEEKDAY", "fecha"), fn("YEARWEEK", "fecha"), fn("QUARTER", "fecha"), fn("YEAR", "fecha"),
		fn("MONTH", "fecha"), fn("DAY", "fecha"), fn("HOUR", "hora"), fn("MINUTE", "hora"), fn("SECOND", "hora"),
		fn("DATE", "expr"), fn("TIME", "expr"), fn("TIME_FORMAT", "hora, formato"), fn("MAKEDATE", "año, día"),
		fn("CONVERT_TZ", "fecha, de, a"), fn("TO_DAYS", "fecha"), fn("FROM_DAYS", "n"),
		// Números.
		fn("TRUNCATE", "número, decimales"), fn("RAND", ""), fn("CEILING", "número"), fn("LOG2", "número"),
		fn("LOG10", "número"), fn("CONV", "número, de, a"), fn("CRC32", "texto"), fn("GREATEST", "a, b, …"),
		fn("LEAST", "a, b, …"),
		// Control y condiciones.
		fn("IF", "condición, sí, no"), fn("IFNULL", "expr, si_nulo"),
		// JSON.
		fn("JSON_EXTRACT", "json, ruta"), fn("JSON_UNQUOTE", "json"), fn("JSON_OBJECT", "llave, valor, …"),
		fn("JSON_ARRAY", "valor, …"), fn("JSON_CONTAINS", "json, valor"), fn("JSON_SET", "json, ruta, valor"),
		fn("JSON_REMOVE", "json, ruta"), fn("JSON_KEYS", "json"), fn("JSON_LENGTH", "json"),
		fn("JSON_VALID", "texto"), fn("JSON_SEARCH", "json, 'one', texto"), fn("JSON_TABLE", "json, ruta COLUMNS(…)"),
		agg("JSON_ARRAYAGG", "expr"), agg("JSON_OBJECTAGG", "llave, valor"),
		// Agregadas y de ventana.
		agg("GROUP_CONCAT", "expr SEPARATOR ','"), agg("BIT_AND", "expr"), agg("BIT_OR", "expr"),
		agg("STDDEV", "expr"), agg("VARIANCE", "expr"), agg("ANY_VALUE", "expr"),
		// Información.
		fn("DATABASE", ""), fn("USER", ""), fn("CURRENT_USER", ""), fn("VERSION", ""),
		fn("LAST_INSERT_ID", ""), fn("ROW_COUNT", ""), fn("FOUND_ROWS", ""), fn("CONNECTION_ID", ""),
		fn("SLEEP", "segundos"), fn("BENCHMARK", "veces, expr"),
	},
	Types: []string{
		"tinyint", "mediumint", "bigint", "float", "double", "bit", "year", "tinytext", "mediumtext",
		"longtext", "tinyblob", "mediumblob", "longblob", "varbinary", "binary", "enum", "set", "json",
		"datetime", "geometry", "point",
	},
	Statements: []string{
		"SHOW", "DESCRIBE", "USE", "REPLACE INTO", "INSERT IGNORE INTO", "LOCK TABLES", "UNLOCK TABLES",
		"OPTIMIZE TABLE", "ANALYZE TABLE", "CHECK TABLE", "SET", "CALL", "START TRANSACTION",
	},
	Keywords: []string{
		"ON DUPLICATE KEY UPDATE", "STRAIGHT_JOIN", "SQL_CALC_FOUND_ROWS", "HIGH_PRIORITY",
		"LOW_PRIORITY", "IGNORE", "REGEXP", "RLIKE", "SEPARATOR", "UNSIGNED", "ZEROFILL", "AUTO_INCREMENT",
		"ENGINE", "CHARSET", "COLLATE", "FORCE INDEX", "USE INDEX", "IGNORE INDEX", "FOR UPDATE",
		"LOCK IN SHARE MODE", "WITH ROLLUP", "DIV", "XOR",
	},
	Show: []string{
		"TABLES", "FULL TABLES", "DATABASES", "COLUMNS FROM", "FULL COLUMNS FROM", "INDEX FROM",
		"CREATE TABLE", "CREATE VIEW", "TABLE STATUS", "PROCESSLIST", "FULL PROCESSLIST", "VARIABLES",
		"GLOBAL VARIABLES", "STATUS", "GLOBAL STATUS", "GRANTS", "WARNINGS", "ERRORS", "TRIGGERS",
		"ENGINES", "CHARACTER SET", "COLLATION", "PROCEDURE STATUS", "FUNCTION STATUS", "ENGINE INNODB STATUS",
	},
}
