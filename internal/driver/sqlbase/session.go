// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package sqlbase

import (
	"context"
	"database/sql"
	sqldriver "database/sql/driver"
	"errors"
	"sync"

	"github.com/Abdiel130/sqlark/internal/driver"
)

// Sesiones fijas (driver.Session) para importar y exportar: una conexión del
// pool apartada para un guion. Al cerrarla se descarta, para que el USE, los
// SET o una transacción a medias del guion no le lleguen a la siguiente
// consulta de la interfaz.

var (
	_ driver.SessionOpener = (*DB)(nil)
	_ driver.Session       = (*session)(nil)
)

// Session aparta una conexión del pool de database.
func (b *DB) Session(ctx context.Context, database string) (driver.Session, error) {
	db, err := b.For(database)
	if err != nil {
		return nil, err
	}
	c, err := db.Conn(ctx)
	if err != nil {
		return nil, b.Err(err)
	}
	return &session{b: b, c: c, keep: b.keepSessions}, nil
}

type session struct {
	b    *DB
	c    *sql.Conn
	keep bool

	once sync.Once
	err  error
}

func (s *session) Exec(ctx context.Context, query string) (driver.ExecResult, error) {
	res, err := s.c.ExecContext(ctx, query)
	if err != nil {
		return driver.ExecResult{}, s.b.Err(err)
	}
	return execResult(res), nil
}

func (s *session) Query(ctx context.Context, query string) (driver.Rows, error) {
	r, err := s.c.QueryContext(ctx, query)
	if err != nil {
		return nil, s.b.Err(err)
	}
	return s.b.openRows(r, true)
}

// Close descarta la conexión. Si se conserva (bases en memoria), antes deshace
// lo que haya quedado abierto.
func (s *session) Close() error {
	s.once.Do(func() {
		if s.keep {
			_, _ = s.c.ExecContext(context.Background(), "ROLLBACK")
		} else {
			// Devolver ErrBadConn hace que database/sql cierre la conexión
			// en lugar de regresarla al pool.
			_ = s.c.Raw(func(any) error { return sqldriver.ErrBadConn })
		}
		if err := s.c.Close(); err != nil && !errors.Is(err, sql.ErrConnDone) {
			s.err = s.b.Err(err)
		}
	})
	return s.err
}
