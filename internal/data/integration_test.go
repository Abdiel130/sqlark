// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

//go:build integration

package data

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/Abdiel130/sqlark/internal/driver"
	"github.com/Abdiel130/sqlark/internal/drivers/mysql"
	"github.com/Abdiel130/sqlark/internal/dsn"
)

// Pruebas del motor de datos contra MySQL y MariaDB (`make db-up`).
func TestIntegrationMySQL(t *testing.T) {
	for _, env := range []string{"SQLARK_TEST_MYSQL_DSN", "SQLARK_TEST_MARIADB_DSN"} {
		t.Run(env, func(t *testing.T) {
			raw := os.Getenv(env)
			if raw == "" {
				t.Skipf("%s no definida", env)
			}
			cfg, err := dsn.ParseURL(raw)
			if err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			d := mysql.New()
			// La conexión se abre sin base: la de trabajo va por su propio pool.
			base := cfg.Database
			cfg.Database = ""
			c, err := d.Open(ctx, cfg)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			db, err := Open(c, d.Info(), base, false)
			if err != nil {
				t.Fatal(err)
			}
			mustRun := func(sql string) {
				t.Helper()
				if _, err := db.Run(ctx, db.Classify(sql)); err != nil {
					t.Fatalf("%s: %v", sql, err)
				}
			}
			mustRun("DROP TABLE IF EXISTS sqlark_d_det, sqlark_d_cab")
			mustRun(`CREATE TABLE sqlark_d_cab (id INT PRIMARY KEY AUTO_INCREMENT, nombre VARCHAR(40) NOT NULL,
				saldo DECIMAL(10,2) NOT NULL DEFAULT 0, activo TINYINT(1) NOT NULL DEFAULT 1,
				alta DATE, foto BLOB, datos JSON, tipo ENUM('a','b') NOT NULL DEFAULT 'a',
				doble DECIMAL(10,2) GENERATED ALWAYS AS (saldo * 2) VIRTUAL)`)
			mustRun(`CREATE TABLE sqlark_d_det (id INT PRIMARY KEY, cab_id INT NOT NULL, monto INT,
				FOREIGN KEY (cab_id) REFERENCES sqlark_d_cab(id))`)
			defer func() {
				_, _ = db.Run(context.Background(), db.Classify("DROP TABLE IF EXISTS sqlark_d_det, sqlark_d_cab"))
			}()
			mustRun(`INSERT INTO sqlark_d_cab (nombre, saldo, alta, foto, datos) VALUES
				('uno', 10, '2026-01-02', X'00FF', '{"a": 1}'), ('dos', 20, NULL, NULL, NULL), ('tres', 30, '1999-12-31', NULL, NULL)`)
			mustRun(`INSERT INTO sqlark_d_det VALUES (1, 1, 5), (2, 1, 7), (3, 2, 9)`)

			s, err := db.Describe(ctx, "sqlark_d_cab")
			if err != nil {
				t.Fatal(err)
			}
			fam := map[string]driver.Family{}
			for _, col := range s.Columns {
				fam[col.Name] = col.Family
			}
			if fam["activo"] != driver.FamilyBool || fam["foto"] != driver.FamilyBinary || fam["datos"] != driver.FamilyJSON ||
				fam["tipo"] != driver.FamilyEnum || fam["alta"] != driver.FamilyTime || fam["saldo"] != driver.FamilyNumber {
				t.Errorf("familias: %v", fam)
			}
			if !s.Columns[0].AutoIncrement || !s.Columns[len(s.Columns)-1].Generated || len(s.Referenced) != 1 {
				t.Errorf("estructura: %+v", s)
			}
			if s.Columns[3].Default != "1" || s.Columns[7].Default != "a" {
				t.Errorf("valores por omisión: activo=%q tipo=%q", s.Columns[3].Default, s.Columns[7].Default)
			}

			p, err := db.Page(ctx, s, PageQuery{Order: "id", Limit: 2, Count: true})
			if err != nil {
				t.Fatal(err)
			}
			if p.Total != 3 || !p.More || p.Rows[0][4].S != "2026-01-02" || p.Rows[0][5].S != "0x00ff" {
				t.Fatalf("página: %+v", p)
			}

			// Guardar el mismo valor que ya tiene no es un error.
			v := func(s string) driver.Value { return driver.Value{S: s} }
			if _, err := db.Apply(ctx, s, []Change{{Kind: ChangeUpdate, Key: []driver.Value{v("2")},
				Values: map[string]driver.Value{"nombre": v("dos")}}}); err != nil {
				t.Fatalf("guardar sin cambio: %v", err)
			}
			if _, err := db.Apply(ctx, s, []Change{{Kind: ChangeInsert}}); err == nil {
				t.Fatal("insertar sin nombre (obligatorio) debía fallar")
			}

			// UPDATE con JOIN y SET que ve lo ya asignado.
			pv := db.Preview(ctx, db.Classify(`UPDATE sqlark_d_cab c JOIN sqlark_d_det d ON d.cab_id = c.id
				SET c.saldo = c.saldo + d.monto, c.nombre = CONCAT(c.nombre, '-', c.saldo) WHERE d.monto > 6`))
			if pv.Err != nil {
				t.Fatal(pv.Err)
			}
			rows, err := pv.Cursor.Fetch(10)
			pv.Close()
			if err != nil || pv.Count != 2 || len(rows) != 2 || !pv.Approx {
				t.Fatalf("vista previa del JOIN: count=%d filas=%v err=%v", pv.Count, rows, err)
			}
			// Fila de cab 1 con monto 7: saldo 10 → 17 y el nombre usa el saldo nuevo.
			var got []driver.Value
			for _, r := range rows {
				if r[0].S == "1" {
					got = r
				}
			}
			if got == nil || got[2].S != "17.00" || !strings.HasSuffix(got[4].S, "-17.00") {
				t.Fatalf("antes/después: %+v", rows)
			}
			// Vistas completas del mismo UPDATE con JOIN.
			for _, sc := range []Scope{ScopeRows, ScopeTable} {
				w, err := db.Widen(ctx, pv, sc)
				if err != nil {
					t.Fatalf("vista completa %d: %v", sc, err)
				}
				wr, err := w.Cursor.Fetch(10)
				w.Close()
				hits := 0
				for _, r := range wr {
					if sc == ScopeRows || r[0].S == "cambia" {
						hits++
					}
				}
				if err != nil || hits != 2 || sc == ScopeTable && len(wr) != 3 {
					t.Fatalf("vista completa %d: filas=%v err=%v", sc, wr, err)
				}
			}
			res, err := db.Run(ctx, pv.Stmt)
			if err != nil || res.Affected != 2 {
				t.Fatalf("ejecutar: %+v %v", res, err)
			}

			// DELETE de varias tablas.
			pv = db.Preview(ctx, db.Classify("DELETE d FROM sqlark_d_det d JOIN sqlark_d_cab c ON c.id = d.cab_id WHERE c.nombre LIKE 'dos%'"))
			if pv.Err != nil {
				t.Fatal(pv.Err)
			}
			rows, _ = pv.Cursor.Fetch(10)
			pv.Close()
			if pv.Count != 1 || len(rows) != 1 || rows[0][0].S != "3" || pv.Table != "d" {
				t.Fatalf("DELETE multitabla: count=%d filas=%v tabla=%s", pv.Count, rows, pv.Table)
			}
			w, err := db.Widen(ctx, pv, ScopeTable)
			if err != nil {
				t.Fatal(err)
			}
			rows, _ = w.Cursor.Fetch(10)
			w.Close()
			if len(rows) != 3 || rows[2][0].S != "se borra" || rows[0][0].S != "" {
				t.Fatalf("DELETE multitabla, tabla completa: %v", rows)
			}
		})
	}
}
