// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package driver

// Vocabulary son las palabras propias del SQL de un motor: funciones, tipos y
// sentencias que el SQL común no tiene. Las usa el autocompletado de la
// consola; las del estándar (SELECT, COUNT, VARCHAR…) ya las conoce, así que
// un dialecto declara solo lo suyo.
type Vocabulary struct {
	// Functions son las funciones del motor.
	Functions []Function
	// Types son los tipos de columna del motor (en minúsculas, sin tamaño).
	Types []string
	// Statements son sentencias o frases que abren una sentencia
	// («SHOW TABLES», «PRAGMA»).
	Statements []string
	// Keywords son palabras clave que pueden seguir a otras dentro de una
	// sentencia («ON DUPLICATE KEY UPDATE», «STRAIGHT_JOIN»).
	Keywords []string
	// Pragmas son los nombres que siguen a PRAGMA (SQLite).
	Pragmas []string
	// Show son las palabras que siguen a SHOW (MySQL).
	Show []string
}

// Function es una función de SQL. Args describe sus argumentos tal como se
// muestran al sugerirla («expr, separador»); NoParens indica que se escribe
// sin paréntesis (CURRENT_DATE).
type Function struct {
	Name     string
	Args     string
	NoParens bool
	// Aggregate: resume varias filas (COUNT, SUM…).
	Aggregate bool
}

// VocabularyDialect es un Dialect con palabras propias.
type VocabularyDialect interface {
	Vocabulary() Vocabulary
}

// VocabularyOf devuelve las palabras propias del dialecto (ninguna si no
// declara).
func VocabularyOf(d Dialect) Vocabulary {
	if v, ok := d.(VocabularyDialect); ok {
		return v.Vocabulary()
	}
	return Vocabulary{}
}
