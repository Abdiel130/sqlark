// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package data

import (
	"context"
	"errors"
	"strconv"
	"testing"

	"github.com/Abdiel130/sqlark/internal/driver"
)

func count(t *testing.T, db *DB, s *driver.TableSchema, where string) int64 {
	t.Helper()
	p, err := db.Page(context.Background(), s, PageQuery{Limit: 1, Count: true, Where: where})
	if err != nil {
		t.Fatal(err)
	}
	return p.Total
}

func val(s string) driver.Value { return driver.Value{S: s} }

func TestCargarRevisaLasColumnas(t *testing.T) {
	ctx := context.Background()
	s := describe(t, openTest(t, true), "clientes")
	if _, err := openTest(t, true).Load(ctx, s, []string{"id"}, LoadInsert); err == nil {
		t.Error("en solo lectura no se carga")
	}
	db := openTest(t, false)
	for _, c := range []struct {
		cols []string
		mode LoadMode
		want error
	}{
		{nil, LoadInsert, ErrLoadNoColumns},
		{[]string{"nombre"}, LoadUpsert, ErrLoadKey},
	} {
		if _, err := db.Load(ctx, s, c.cols, c.mode); !errors.Is(err, c.want) {
			t.Errorf("%v: %v", c.cols, err)
		}
	}
	for _, cols := range [][]string{{"no_existe"}, {"id", "ID"}} {
		if _, err := db.Load(ctx, s, cols, LoadInsert); err == nil {
			t.Errorf("%v debía fallar", cols)
		}
	}
}

func TestCargarEnLotes(t *testing.T) {
	ctx := context.Background()
	db := openTest(t, false)
	s := describe(t, db, "clientes")
	l, err := db.Load(ctx, s, []string{"id", "nombre", "año"}, LoadInsert)
	if err != nil {
		t.Fatal(err)
	}
	for i := 100; i < 1300; i++ { // más de dos lotes
		if err := l.Row(ctx, i, []driver.Value{val(strconv.Itoa(i)), val("n"), {Null: true}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := l.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if l.Inserted != 1200 || count(t, db, s, "nombre = 'n' AND \"año\" IS NULL") != 1200 {
		t.Errorf("insertadas: %d", l.Inserted)
	}
}

func TestCargarFallaEnUnLoteYDiceLaLinea(t *testing.T) {
	ctx := context.Background()
	db := openTest(t, false)
	s := describe(t, db, "clientes")
	l, err := db.Load(ctx, s, []string{"id", "nombre"}, LoadInsert)
	if err != nil {
		t.Fatal(err)
	}
	var got error
	for i := 0; i < 900 && got == nil; i++ {
		id := strconv.Itoa(1000 + i)
		if i == 700 {
			id = "5" // ya existe
		}
		got = l.Row(ctx, i+2, []driver.Value{val(id), val("x")})
	}
	if got == nil {
		got = l.Commit(ctx)
	}
	var re *RowError
	if !errors.As(got, &re) || re.Line != 702 {
		t.Fatalf("error: %v", got)
	}
	_ = l.Rollback()
	if n := count(t, db, s, ""); n != 20 {
		t.Errorf("quedaron %d filas, quería las 20 de antes", n)
	}
}

func TestCargarInsertarOActualizar(t *testing.T) {
	ctx := context.Background()
	db := openTest(t, false)
	s := describe(t, db, "clientes")
	l, err := db.Load(ctx, s, []string{"ciudad", "id"}, LoadUpsert)
	if err != nil {
		t.Fatal(err)
	}
	_ = l.Row(ctx, 1, []driver.Value{val("Mérida"), val("3")})
	err = l.Row(ctx, 2, []driver.Value{val("Mérida"), val("50")})
	var re *RowError
	if !errors.As(err, &re) || re.Line != 2 {
		t.Fatalf("la fila nueva sin nombre debe fallar en la línea 2: %v", err)
	}
	_ = l.Rollback()

	l, _ = db.Load(ctx, s, []string{"id", "nombre", "ciudad"}, LoadUpsert)
	for i, id := range []string{"3", "50"} {
		if err := l.Row(ctx, i+1, []driver.Value{val(id), val("nuevo"), val("Mérida")}); err != nil {
			t.Fatal(err)
		}
	}
	if err := l.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if l.Inserted != 1 || l.Updated != 1 || count(t, db, s, "ciudad = 'Mérida' AND nombre = 'nuevo'") != 2 {
		t.Errorf("insertadas %d, actualizadas %d", l.Inserted, l.Updated)
	}
	if count(t, db, s, "id = 3 AND saldo = 30") != 1 {
		t.Error("lo que no se carga se queda como estaba")
	}
}
