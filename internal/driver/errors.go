// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package driver

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"syscall"
)

// Categorías de error comunes a todos los motores. La CLI y la TUI deciden
// qué mostrar o qué hacer (pedir la contraseña, sugerir --create…) según la
// categoría, sin conocer los códigos de cada motor.
var (
	// ErrNotImplemented: el motor está planeado pero aún no implementado.
	ErrNotImplemented = errors.New("motor planeado, aún no implementado")
	// ErrUnsupported: el motor no declara la capacidad pedida.
	ErrUnsupported = errors.New("operación no soportada por este motor")
	// ErrUnknownDriver: no hay motor registrado con ese nombre, esquema o extensión.
	ErrUnknownDriver = errors.New("motor desconocido")
	// ErrAuth: el servidor rechazó las credenciales o no da permiso.
	ErrAuth = errors.New("autenticación rechazada")
	// ErrUnreachable: no se pudo llegar al servidor o abrir el archivo.
	ErrUnreachable = errors.New("no se pudo conectar")
	// ErrTimeout: el servidor no respondió a tiempo.
	ErrTimeout = errors.New("tiempo de espera agotado")
	// ErrCanceled: la operación se canceló (Ctrl+C o el usuario la detuvo).
	ErrCanceled = errors.New("operación cancelada")
	// ErrNotFound: la base de datos pedida no existe en el servidor.
	ErrNotFound = errors.New("la base de datos no existe")
	// ErrTLS: falló la conexión cifrada (certificado o negociación).
	ErrTLS = errors.New("falló la conexión cifrada (TLS)")
	// ErrConfig: a la configuración le falta algo o trae un valor inválido.
	ErrConfig = errors.New("configuración inválida")
	// ErrClosed: la conexión ya se cerró.
	ErrClosed = errors.New("la conexión está cerrada")
	// ErrNoTable: la tabla o vista pedida no existe en la base.
	ErrNoTable = errors.New("la tabla no existe")
)

// categories son las categorías que KindOf reconoce, de la más específica a
// la más general (un error de TLS también suele ser de red).
var categories = []error{
	ErrNotImplemented, ErrUnsupported, ErrUnknownDriver, ErrCanceled, ErrTimeout,
	ErrAuth, ErrNotFound, ErrNoTable, ErrTLS, ErrConfig, ErrClosed, ErrUnreachable,
}

// ConnError envuelve un error de conexión con su categoría (ErrAuth,
// ErrUnreachable…) sin perder el error original del motor.
type ConnError struct {
	Kind  error
	Cause error
}

func (e *ConnError) Error() string { return fmt.Sprintf("%v: %v", e.Kind, e.Cause) }

// Unwrap permite errors.Is contra la categoría y contra la causa.
func (e *ConnError) Unwrap() []error { return []error{e.Kind, e.Cause} }

// Wrap crea un ConnError. Si cause es nil devuelve nil. Si cause ya trae esa
// misma categoría se devuelve tal cual, para no repetirla en el mensaje.
func Wrap(kind, cause error) error {
	if cause == nil {
		return nil
	}
	if errors.Is(cause, kind) {
		return cause
	}
	return &ConnError{Kind: kind, Cause: cause}
}

// Errorf crea un error de la categoría kind con un mensaje propio.
func Errorf(kind error, format string, args ...any) error {
	return &ConnError{Kind: kind, Cause: fmt.Errorf(format, args...)}
}

// Unsupported construye el error de capacidad no soportada.
func Unsupported(driverName string, c Capability) error {
	return fmt.Errorf("%w: %s no soporta %q", ErrUnsupported, driverName, c)
}

// KindOf devuelve la categoría de err (ErrAuth, ErrTimeout…) o nil si no
// pertenece a ninguna.
func KindOf(err error) error {
	if err == nil {
		return nil
	}
	for _, k := range categories {
		if errors.Is(err, k) {
			return k
		}
	}
	return nil
}

// ClassifyCommon reconoce los errores que no dependen del motor: contexto
// cancelado o vencido, red, DNS y TLS. Devuelve la categoría o nil si no la
// reconoce. Cada adaptador revisa primero sus propios códigos y después usa
// esta función.
func ClassifyCommon(err error) error {
	if err == nil {
		return nil
	}
	if k := KindOf(err); k != nil {
		return k
	}
	switch {
	case errors.Is(err, context.Canceled):
		return ErrCanceled
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, syscall.ETIMEDOUT):
		return ErrTimeout
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return ErrTimeout
	}
	if isTLS(err) {
		return ErrTLS
	}
	var (
		dns *net.DNSError
		op  *net.OpError
	)
	switch {
	case errors.As(err, &dns), errors.As(err, &op),
		errors.Is(err, syscall.ECONNREFUSED), errors.Is(err, syscall.ECONNRESET),
		errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH),
		errors.Is(err, syscall.EPIPE), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, io.EOF):
		return ErrUnreachable
	}
	return nil
}

func isTLS(err error) bool {
	var (
		unknown   x509.UnknownAuthorityError
		hostname  x509.HostnameError
		invalid   x509.CertificateInvalidError
		record    tls.RecordHeaderError
		alert     tls.AlertError
		verifyErr *tls.CertificateVerificationError
	)
	return errors.As(err, &unknown) || errors.As(err, &hostname) || errors.As(err, &invalid) ||
		errors.As(err, &record) || errors.As(err, &alert) || errors.As(err, &verifyErr)
}

// Classify envuelve err con su categoría: primero la que reconozca specific
// (los códigos propios del motor; puede ser nil), luego las comunes y, si
// ninguna aplica, fallback (nil deja el error sin categoría).
func Classify(err error, specific func(error) error, fallback error) error {
	if err == nil {
		return nil
	}
	if specific != nil {
		if k := specific(err); k != nil {
			return Wrap(k, err)
		}
	}
	if k := ClassifyCommon(err); k != nil {
		return Wrap(k, err)
	}
	if fallback != nil {
		return Wrap(fallback, err)
	}
	return err
}
