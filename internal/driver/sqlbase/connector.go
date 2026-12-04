// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package sqlbase

import (
	"context"
	sqldriver "database/sql/driver"
	"fmt"
)

// WithInit envuelve un conector para que cada conexión nueva del pool corra
// statements antes de usarse (por ejemplo, abrir la sesión en solo lectura).
// Así la regla vale para todas las conexiones, no solo para la primera.
func WithInit(c sqldriver.Connector, statements ...string) sqldriver.Connector {
	if len(statements) == 0 {
		return c
	}
	return &initConnector{Connector: c, statements: statements}
}

type initConnector struct {
	sqldriver.Connector
	statements []string
}

func (c *initConnector) Connect(ctx context.Context) (sqldriver.Conn, error) {
	conn, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	ex, ok := conn.(sqldriver.ExecerContext)
	if !ok {
		_ = conn.Close()
		return nil, fmt.Errorf("el driver no permite preparar la sesión")
	}
	for _, s := range c.statements {
		if _, err := ex.ExecContext(ctx, s, nil); err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("al preparar la sesión (%s): %w", s, err)
		}
	}
	return conn, nil
}
