// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

// Package all registra todos los motores incluidos en el binario.
// Para agregar un motor nuevo basta con sumar su import aquí.
package all

// Imports en blanco a propósito: cada motor se registra en su init().
import (
	_ "github.com/Abdiel130/sqlark/internal/drivers/mssql"    // registra el motor
	_ "github.com/Abdiel130/sqlark/internal/drivers/mysql"    // registra el motor
	_ "github.com/Abdiel130/sqlark/internal/drivers/postgres" // registra el motor
	_ "github.com/Abdiel130/sqlark/internal/drivers/sqlite"   // registra el motor
)
