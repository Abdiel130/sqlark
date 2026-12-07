// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

//go:build integration

package session_test

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/Abdiel130/sqlark/internal/config"
	"github.com/Abdiel130/sqlark/internal/data"
	"github.com/Abdiel130/sqlark/internal/dsn"
	"github.com/Abdiel130/sqlark/internal/session"
	"github.com/Abdiel130/sqlark/internal/tunnel/tunneltest"
)

// Pruebas de punta a punta: el sshd real del sistema y MySQL/MariaDB de
// `make db-up`. La base se busca desde el servidor SSH (aquí, el mismo
// equipo), como en un servidor de producción.
func TestIntegrationSSH(t *testing.T) {
	for _, env := range []string{"SQLARK_TEST_MYSQL_DSN", "SQLARK_TEST_MARIADB_DSN"} {
		t.Run(env, func(t *testing.T) {
			raw := os.Getenv(env)
			if raw == "" {
				t.Skipf("%s no definida", env)
			}
			u, err := dsn.ParseURL(raw)
			if err != nil {
				t.Fatal(err)
			}
			srv := tunneltest.StartOpenSSH(t)
			tunneltest.Isolate(t) // known_hosts vacío y sin agente
			t.Setenv("SQLARK_DB_PW", u.Password)
			c := config.Connection{
				Name: "prod", Driver: u.Driver, Host: u.Host, Port: u.Port, User: u.User, Database: u.Database,
				PasswordEnv: "SQLARK_DB_PW",
				SSH:         &config.SSHTunnel{Host: "127.0.0.1", Port: srv.Port, User: srv.User, Key: srv.Key},
			}
			if !c.IsProduction() {
				t.Fatal("por túnel es producción")
			}
			ctx := context.Background()

			// 1. Servidor nuevo: no conecta hasta confiar; la huella es la real.
			tg, err := session.FromSaved(c)
			if err != nil {
				t.Fatal(err)
			}
			_, err = session.Open(ctx, tg, session.Options{})
			hk, ok := session.HostKey(err)
			if !ok || hk.Fingerprint() != sshFingerprint(srv) {
				t.Fatalf("servidor nuevo: %v", err)
			}
			if err := hk.Trust(); err != nil {
				t.Fatal(err)
			}

			// 2. Con el servidor conocido, conecta y la base responde.
			m := session.NewManager(session.Options{})
			defer func() { _ = m.CloseAll() }()
			s, err := m.Open(ctx, tg)
			if err != nil {
				t.Fatal(err)
			}
			if s.Tunnel == nil || !s.Tunnel.Alive() {
				t.Fatal("la sesión debe ir por el túnel")
			}
			if s.Server.Flavor == "" || s.Server.Version == "" {
				t.Fatalf("servidor: %+v", s.Server)
			}
			dbs, err := s.Databases(ctx)
			if err != nil || !contains(dbs, u.Database) {
				t.Fatalf("bases por el túnel: %v %v", dbs, err)
			}

			// 3. Escribir y leer con el motor de datos (como la vista de base).
			db, err := data.Open(s.Conn, s.Info(), u.Database, false)
			if err != nil {
				t.Fatal(err)
			}
			run := func(sql string) {
				t.Helper()
				res, err := db.Run(ctx, db.Classify(sql))
				if err != nil {
					t.Fatalf("%s: %v", sql, err)
				}
				if res.Cursor != nil {
					_ = res.Cursor.Close()
				}
			}
			run("DROP TABLE IF EXISTS sqlark_ssh")
			defer func() { _, _ = db.Run(context.Background(), db.Classify("DROP TABLE IF EXISTS sqlark_ssh")) }()
			run("CREATE TABLE sqlark_ssh (id INT PRIMARY KEY, nombre VARCHAR(40), datos LONGTEXT)")
			big := strings.Repeat("ñ", 300_000) // más que un búfer del túnel
			run(fmt.Sprintf("INSERT INTO sqlark_ssh VALUES (1, 'uno', '%s')", big))
			run("INSERT INTO sqlark_ssh SELECT seq, CONCAT('fila ', seq), NULL FROM (SELECT 2 seq UNION SELECT 3 UNION SELECT 4) x")
			schema, err := db.Describe(ctx, "sqlark_ssh")
			if err != nil {
				t.Fatal(err)
			}
			page, err := db.Page(ctx, schema, data.PageQuery{Order: "id", Limit: 10, Count: true})
			if err != nil {
				t.Fatal(err)
			}
			if len(page.Rows) != 4 || page.Rows[0][2].S != big || page.Rows[3][1].S != "fila 4" || page.Total != 4 {
				t.Fatalf("página por el túnel: %d filas, total %d", len(page.Rows), page.Total)
			}

			// 4. Varias consultas a la vez (el pool abre varias conexiones por el túnel).
			var wg sync.WaitGroup
			errs := make(chan error, 16)
			for range 16 {
				wg.Go(func() {
					res, err := db.Run(ctx, db.Classify("SELECT COUNT(*) FROM sqlark_ssh"))
					if err != nil {
						errs <- err
						return
					}
					rows, err := res.Cursor.Fetch(10)
					_ = res.Cursor.Close()
					if err != nil || len(rows) != 1 || rows[0][0].S != "4" {
						errs <- fmt.Errorf("conteo: %v %v", rows, err)
					}
				})
			}
			wg.Wait()
			close(errs)
			for err := range errs {
				t.Fatalf("consulta en paralelo: %v", err)
			}

			// 5. El servidor SSH se reinicia (corta todo): la misma base abierta
			// se recupera sola por el mismo puerto local.
			srv.Restart()
			count := func() string {
				t.Helper()
				res, err := db.Run(ctx, db.Classify("SELECT COUNT(*) FROM sqlark_ssh"))
				if err != nil {
					t.Fatalf("tras reiniciar el SSH: %v", err)
				}
				defer res.Cursor.Close()
				rows, err := res.Cursor.Fetch(1)
				if err != nil {
					t.Fatal(err)
				}
				return rows[0][0].S
			}
			if got := count(); got != "4" {
				t.Fatalf("conteo tras reiniciar: %s", got)
			}
			if s.Tunnel.Reconnects() < 1 {
				t.Fatal("el túnel debió reconectar")
			}
			if again, err := m.Open(ctx, tg); err != nil || again != s {
				t.Fatalf("la sesión sigue siendo la misma: %v", err)
			}

			// 6. Cerrar la sesión cierra el túnel.
			tun := s.Tunnel
			if err := m.Close("prod"); err != nil {
				t.Fatal(err)
			}
			if tun.Alive() {
				t.Fatal("cerrar la sesión debe cerrar el túnel")
			}

			// 7. Una base que el servidor SSH no alcanza se explica.
			c.Port = 1
			tg, _ = session.FromSaved(c)
			_, err = session.Open(ctx, tg, session.Options{})
			if !session.IsTunnelError(err) || !strings.Contains(tg.Hint(err), "desde el servidor SSH") {
				t.Fatalf("base inalcanzable: %v", err)
			}
		})
	}
}

func sshFingerprint(o *tunneltest.OpenSSH) string { return ssh.FingerprintSHA256(o.HostKey) }

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
