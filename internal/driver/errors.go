// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package driver

import (
	"errors"
	"fmt"
)

var (
	// ErrNotImplemented: el motor está planeado pero aún no implementado.
	ErrNotImplemented = errors.New("motor planeado, aún no implementado")
	// ErrUnsupported: el motor no declara la capacidad pedida.
	ErrUnsupported = errors.New("operación no soportada por este motor")
	// ErrUnknownDriver: no hay motor registrado con ese nombre, esquema o extensión.
	ErrUnknownDriver = errors.New("motor desconocido")
	// ErrAuth: el servidor rechazó las credenciales.
	ErrAuth = errors.New("autenticación rechazada")
	// ErrUnreachable: no se pudo llegar al servidor o abrir el archivo.
	ErrUnreachable = errors.New("no se pudo conectar")
)

// ConnError envuelve un error de conexión con su categoría (ErrAuth,
// ErrUnreachable…) sin perder el error original del motor.
type ConnError struct {
	Kind  error
	Cause error
}

func (e *ConnError) Error() string { return fmt.Sprintf("%v: %v", e.Kind, e.Cause) }

// Unwrap permite errors.Is contra la categoría y contra la causa.
func (e *ConnError) Unwrap() []error { return []error{e.Kind, e.Cause} }

// Wrap crea un ConnError. Si cause es nil devuelve nil.
func Wrap(kind, cause error) error {
	if cause == nil {
		return nil
	}
	return &ConnError{Kind: kind, Cause: cause}
}

// Unsupported construye el error de capacidad no soportada.
func Unsupported(driverName string, c Capability) error {
	return fmt.Errorf("%w: %s no soporta %q", ErrUnsupported, driverName, c)
}
