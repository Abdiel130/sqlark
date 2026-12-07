// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

//go:build integration

package dbview

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/Abdiel130/sqlark/internal/config"
	"github.com/Abdiel130/sqlark/internal/data"
	_ "github.com/Abdiel130/sqlark/internal/drivers/all"
	"github.com/Abdiel130/sqlark/internal/dsn"
	"github.com/Abdiel130/sqlark/internal/session"
	"github.com/Abdiel130/sqlark/internal/tunnel/tunneltest"
)

// Una base de producción a la que solo se llega por SSH: el sshd real del
// sistema y MariaDB de `make db-up`. Se edita desde la vista de base y cada
// escritura pasa por la revisión del modo producción.
func TestIntegrationProduccionPorSSH(t *testing.T) {
	raw := os.Getenv("SQLARK_TEST_MARIADB_DSN")
	if raw == "" {
		t.Skip("SQLARK_TEST_MARIADB_DSN no definida")
	}
	u, err := dsn.ParseURL(raw)
	if err != nil {
		t.Fatal(err)
	}
	srv := tunneltest.StartOpenSSH(t)
	home := tunneltest.Isolate(t)
	t.Setenv("SQLARK_DB_PW", u.Password)
	c := config.Connection{
		Name: "prod", Driver: u.Driver, Host: u.Host, Port: u.Port, User: u.User, Database: u.Database,
		PasswordEnv: "SQLARK_DB_PW",
		SSH:         &config.SSHTunnel{Host: "127.0.0.1", Port: srv.Port, User: srv.User, Key: srv.Key},
	}
	// Servidor de confianza.
	tg, _ := session.FromSaved(c)
	if _, err := session.Open(context.Background(), tg, session.Options{}); err == nil {
		t.Fatal("un servidor nuevo no debe conectar sin confirmar")
	} else if hk, ok := session.HostKey(err); !ok || hk.Trust() != nil {
		t.Fatalf("servidor nuevo: %v", err)
	}
	_ = home

	ctx := context.Background()
	mgr := session.NewManager(session.Options{})
	defer func() { _ = mgr.CloseAll() }()
	tg, _ = session.FromSaved(c)
	s, err := mgr.Open(ctx, tg)
	if err != nil {
		t.Fatal(err)
	}
	db, err := data.Open(s.Conn, s.Info(), u.Database, false)
	if err != nil {
		t.Fatal(err)
	}
	exec := func(sql string) {
		t.Helper()
		res, err := db.Run(ctx, db.Classify(sql))
		if err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		if res.Cursor != nil {
			_ = res.Cursor.Close()
		}
	}
	exec("DROP TABLE IF EXISTS sqlark_ssh_prod")
	defer func() { _, _ = db.Run(context.Background(), db.Classify("DROP TABLE IF EXISTS sqlark_ssh_prod")) }()
	exec("CREATE TABLE sqlark_ssh_prod (id INT PRIMARY KEY, nombre VARCHAR(40) NOT NULL, saldo INT NOT NULL)")
	exec("INSERT INTO sqlark_ssh_prod VALUES (1, 'Ana', 100), (2, 'Beto', 200), (3, 'Caro', 300)")
	value := func(sql string) string {
		t.Helper()
		// Se lee por otra conexión directa: lo que de verdad quedó en la base.
		d, _ := session.FromArg(nil, raw)
		conn, err := session.Open(ctx, d, session.Options{})
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		other, _ := data.Open(conn, d.Info(), u.Database, false)
		res, err := other.Run(ctx, other.Classify(sql))
		if err != nil {
			t.Fatal(err)
		}
		defer res.Cursor.Close()
		rows, err := res.Cursor.Fetch(1)
		if err != nil || len(rows) != 1 {
			t.Fatalf("%s: %v %v", sql, rows, err)
		}
		return rows[0][0].S
	}

	if !c.IsProduction() {
		t.Fatal("la conexión por túnel es de producción")
	}
	m := open(t, 140, 40, Options{
		Source: NewLiveSource(db), Conn: "prod", Database: u.Database, Table: "sqlark_ssh_prod",
		Production: c.IsProduction(),
	})
	t.Cleanup(m.Close)
	if !strings.Contains(screen(m), "producción") {
		t.Fatal("el encabezado avisa que es producción")
	}

	// Edición en la rejilla: ctrl+s revisa antes de guardar.
	v := m.view()
	v.col = v.schema.Col("nombre")
	press(m, "enter", "ctrl+u", "Anita", "enter")
	press(m, "ctrl+s")
	if _, ok := m.modal.(*reviewModal); !ok {
		t.Fatalf("en producción ctrl+s muestra los cambios: %T", m.modal)
	}
	if got := value("SELECT nombre FROM sqlark_ssh_prod WHERE id = 1"); got != "Ana" {
		t.Fatalf("revisar no debe escribir: %s", got)
	}
	press(m, "enter")
	if got := value("SELECT nombre FROM sqlark_ssh_prod WHERE id = 1"); got != "Anita" {
		t.Fatalf("tras confirmar se guarda por el túnel: %s", got)
	}

	// Consola: una escritura muestra la vista previa y no corre sin confirmar.
	press(m, "ctrl+e")
	typeSQL(m, "UPDATE sqlark_ssh_prod SET saldo = saldo + 1 WHERE id >= 2")
	press(m, "ctrl+r")
	if _, ok := m.modal.(*sqlPreview); !ok {
		t.Fatalf("vista previa en producción: %T", m.modal)
	}
	if !strings.Contains(screen(m), "2 filas cambiarían") {
		t.Errorf("vista previa:\n%s", screen(m))
	}
	press(m, "esc")
	if got := value("SELECT SUM(saldo) FROM sqlark_ssh_prod"); got != "600" {
		t.Fatalf("cancelar no escribe: %s", got)
	}
	press(m, "ctrl+r", "enter")
	if got := value("SELECT SUM(saldo) FROM sqlark_ssh_prod"); got != "602" {
		t.Fatalf("confirmar escribe: %s", got)
	}
}
