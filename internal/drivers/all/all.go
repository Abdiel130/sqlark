// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

// Package all registra todos los motores incluidos en el binario.
// Para agregar un motor nuevo basta con sumar su import aquí.
package all

import (
	_ "github.com/Abdiel130/sqlark/internal/drivers/mssql"
	_ "github.com/Abdiel130/sqlark/internal/drivers/mysql"
	_ "github.com/Abdiel130/sqlark/internal/drivers/postgres"
	_ "github.com/Abdiel130/sqlark/internal/drivers/sqlite"
)
