// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package driver_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"strings"
	"syscall"
	"testing"

	"github.com/Abdiel130/sqlark/internal/driver"
)

func TestClassifyCommon(t *testing.T) {
	cases := []struct {
		err  error
		want error
	}{
		{context.Canceled, driver.ErrCanceled},
		{fmt.Errorf("x: %w", context.DeadlineExceeded), driver.ErrTimeout},
		{&net.OpError{Op: "dial", Err: syscall.ECONNREFUSED}, driver.ErrUnreachable},
		{&net.DNSError{Err: "no such host", Name: "x"}, driver.ErrUnreachable},
		{&net.DNSError{Err: "timeout", Name: "x", IsTimeout: true}, driver.ErrTimeout},
		{io.ErrUnexpectedEOF, driver.ErrUnreachable},
		{driver.Wrap(driver.ErrAuth, errors.New("x")), driver.ErrAuth},
		{errors.New("error de sintaxis"), nil},
	}
	for _, c := range cases {
		if got := driver.ClassifyCommon(c.err); got != c.want { //nolint:errorlint // se compara la categoría exacta
			t.Errorf("ClassifyCommon(%v) = %v, esperaba %v", c.err, got, c.want)
		}
	}
}

func TestClassifyUsaPrimeroElMotor(t *testing.T) {
	cause := errors.New("código 1045")
	specific := func(error) error { return driver.ErrAuth }
	err := driver.Classify(cause, specific, driver.ErrUnreachable)
	if !errors.Is(err, driver.ErrAuth) || !errors.Is(err, cause) {
		t.Fatalf("debe conservar la categoría del motor y la causa: %v", err)
	}
	if err := driver.Classify(errors.New("x"), nil, nil); driver.KindOf(err) != nil {
		t.Errorf("sin fallback el error queda sin categoría: %v", err)
	}
	if driver.Classify(nil, specific, driver.ErrUnreachable) != nil {
		t.Error("nil sigue siendo nil")
	}
}

func TestWrapNoRepiteLaCategoria(t *testing.T) {
	err := driver.Wrap(driver.ErrAuth, driver.Wrap(driver.ErrAuth, errors.New("x")))
	if strings.Count(err.Error(), driver.ErrAuth.Error()) != 1 {
		t.Errorf("la categoría se repite: %v", err)
	}
}

func TestConnConfigNuncaMuestraLaContrasena(t *testing.T) {
	cfg := driver.ConnConfig{Driver: "mysql", Host: "db", Port: 3306, User: "app", Password: "s3cr3ta", Database: "x"}
	var logs strings.Builder
	slog.New(slog.NewTextHandler(&logs, nil)).Info("conectando", "cfg", cfg)
	for _, s := range []string{cfg.String(), fmt.Sprintf("%v", cfg), fmt.Sprintf("%+v", cfg), fmt.Sprintf("%#v", cfg), logs.String()} {
		if strings.Contains(s, "s3cr3ta") {
			t.Errorf("se ve la contraseña: %s", s)
		}
	}
	if got := cfg.String(); got != "mysql app:xxxxx@db:3306/x" {
		t.Errorf("String = %q", got)
	}
}

func TestCloneNoCompartePametros(t *testing.T) {
	a := driver.ConnConfig{Params: map[string]string{"tls": "true"}}
	b := a.Clone()
	b.Params["tls"] = "false"
	if a.Params["tls"] != "true" {
		t.Error("Clone debe copiar los parámetros")
	}
}

type fakeDriver struct{ err error }

func (f fakeDriver) Info() driver.Info {
	return driver.Info{Name: "falso", Version: "1.2.3", DisplayName: "Falso", Schemes: []string{"falso"}, Status: driver.StatusStable}
}

func (f fakeDriver) Open(ctx context.Context, cfg driver.ConnConfig) (driver.Conn, error) {
	if cfg.Timeout <= 0 {
		return nil, errors.New("sin timeout")
	}
	if _, ok := ctx.Deadline(); !ok {
		return nil, errors.New("sin fecha límite")
	}
	return nil, f.err
}

func TestOpenAgregaAdaptadorYCategoria(t *testing.T) {
	_, err := driver.Open(context.Background(), fakeDriver{err: errors.New("se cayó")}, driver.ConnConfig{})
	if !errors.Is(err, driver.ErrUnreachable) {
		t.Errorf("un error sin categoría se toma como ErrUnreachable: %v", err)
	}
	if !strings.Contains(err.Error(), "[adaptador falso 1.2.3]") {
		t.Errorf("falta la versión del adaptador: %v", err)
	}
	_, err = driver.Open(context.Background(), fakeDriver{err: driver.Wrap(driver.ErrAuth, errors.New("no"))}, driver.ConnConfig{})
	if !errors.Is(err, driver.ErrAuth) {
		t.Errorf("conserva la categoría del motor: %v", err)
	}
}
