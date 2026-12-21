// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

// Package all registra todos los motores incluidos en el binario.
// Para agregar un motor nuevo basta con sumar su import aquí.
//
// PostgreSQL (drivers/postgres) y SQL Server (drivers/mssql) siguen en el
// repositorio como adaptadores planeados, pero quedan fuera del binario hasta
// después de la 1.0: la 1.0 sale solo con MySQL/MariaDB y SQLite.
package all

// Imports en blanco a propósito: cada motor se registra en su init().
import (
	_ "github.com/Abdiel130/sqlark/internal/drivers/mysql"  // registra el motor
	_ "github.com/Abdiel130/sqlark/internal/drivers/sqlite" // registra el motor
)
