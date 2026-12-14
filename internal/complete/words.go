// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package complete

import "github.com/Abdiel130/sqlark/internal/driver"

// El SQL común a todos los motores. Cada dialecto agrega lo suyo con
// driver.Vocabulary.

func fn(name, args string) driver.Function { return driver.Function{Name: name, Args: args} }

func agg(name, args string) driver.Function {
	return driver.Function{Name: name, Args: args, Aggregate: true}
}

func bare(name string) driver.Function { return driver.Function{Name: name, NoParens: true} }

// commonFunctions son las funciones que entienden todos los motores.
var commonFunctions = []driver.Function{
	agg("COUNT", "expr"), agg("SUM", "expr"), agg("AVG", "expr"), agg("MIN", "expr"), agg("MAX", "expr"),
	fn("COALESCE", "a, b, …"), fn("NULLIF", "a, b"), fn("CAST", "expr AS tipo"),
	fn("LOWER", "texto"), fn("UPPER", "texto"), fn("LENGTH", "texto"), fn("TRIM", "texto"),
	fn("LTRIM", "texto"), fn("RTRIM", "texto"), fn("REPLACE", "texto, buscar, reemplazo"),
	fn("SUBSTRING", "texto, inicio, largo"), fn("CONCAT", "texto, …"),
	fn("ABS", "número"), fn("ROUND", "número, decimales"), fn("CEIL", "número"), fn("FLOOR", "número"),
	fn("MOD", "a, b"), fn("POWER", "base, exponente"), fn("SQRT", "número"),
	fn("ROW_NUMBER", ""), fn("RANK", ""), fn("DENSE_RANK", ""), fn("NTILE", "n"),
	fn("LAG", "expr, n"), fn("LEAD", "expr, n"), fn("FIRST_VALUE", "expr"), fn("LAST_VALUE", "expr"),
	bare("CURRENT_TIMESTAMP"), bare("CURRENT_DATE"), bare("CURRENT_TIME"),
}

// commonTypes son los tipos de columna del estándar.
var commonTypes = []string{
	"int", "integer", "smallint", "bigint", "decimal", "numeric", "real", "float", "double precision",
	"boolean", "char", "varchar", "text", "date", "time", "timestamp", "blob",
}

// starts son las frases que abren una sentencia.
var starts = []string{
	"SELECT", "SELECT * FROM", "INSERT INTO", "UPDATE", "DELETE FROM", "WITH", "CREATE TABLE",
	"CREATE VIEW", "CREATE INDEX", "CREATE UNIQUE INDEX", "ALTER TABLE", "DROP TABLE", "DROP VIEW",
	"DROP INDEX", "TRUNCATE TABLE", "EXPLAIN", "BEGIN", "COMMIT", "ROLLBACK",
}

// joins son las formas de unir tablas.
var joins = []string{"JOIN", "INNER JOIN", "LEFT JOIN", "RIGHT JOIN", "CROSS JOIN", "LEFT OUTER JOIN", "NATURAL JOIN"}

// operators son lo que sigue a un operando en una condición.
var operators = []string{
	"=", "<>", "!=", "<", ">", "<=", ">=", "LIKE", "NOT LIKE", "IN ()", "NOT IN ()",
	"IS NULL", "IS NOT NULL", "BETWEEN", "AND", "OR",
}

// operandWords son las palabras que pueden empezar un operando.
var operandWords = []string{"NULL", "NOT", "EXISTS ()", "CASE", "TRUE", "FALSE"}

// spaced son las palabras clave detrás de las que siempre sigue algo más:
// al completarlas se agrega un espacio para seguir escribiendo.
var spaced = map[string]bool{
	"SELECT": true, "FROM": true, "WHERE": true, "AND": true, "OR": true, "NOT": true, "ON": true,
	"SET": true, "INTO": true, "VALUES": true, "UPDATE": true, "AS": true, "LIKE": true, "BETWEEN": true,
	"LIMIT": true, "OFFSET": true, "HAVING": true, "BY": true, "JOIN": true, "USING": true, "CASE": true,
	"WHEN": true, "THEN": true, "ELSE": true, "TABLE": true, "VIEW": true, "INDEX": true, "WITH": true,
	"DISTINCT": true, "UNION": true, "ALL": true, "EXPLAIN": true, "DESCRIBE": true, "SHOW": true,
	"PRAGMA": true, "IS": true, "RETURNING": true, "ADD": true, "COLUMN": true, "DROP": true, "MODIFY": true,
	"CHANGE": true, "RENAME": true, "TO": true, "TRUNCATE": true, "CREATE": true, "ALTER": true, "DELETE": true,
	"INSERT": true, "REPLACE": true, "USE": true, "CALL": true, "DEFAULT": true, "REFERENCES": true,
	"COMMENT": true, "AFTER": true, "EXISTS": true, "RECURSIVE": true, "PARTITION": true, "OVER": true,
	"=": true, "<>": true, "!=": true, "<": true, ">": true, "<=": true, ">=": true, "IGNORE": true,
	"STRAIGHT_JOIN": true, "UNIQUE": true, "CONSTRAINT": true, "PRIMARY": true, "KEY": true, "UPDATE SET": true,
}
