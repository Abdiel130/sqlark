// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

//go:build integration

package transfer

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Abdiel130/sqlark/internal/driver"
	"github.com/Abdiel130/sqlark/internal/drivers/mysql"
	"github.com/Abdiel130/sqlark/internal/dsn"
)

// Respaldo y carga contra servidores reales (ver `make db-up`):
//
//	SQLARK_TEST_MYSQL_DSN=mysql://root:sqlark@127.0.0.1:13306/sqlark
//	SQLARK_TEST_MARIADB_DSN=mariadb://root:sqlark@127.0.0.1:13307/sqlark

const mysqlSeed = `
SET NAMES utf8mb4;
CREATE TABLE clientes (
  id INT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
  nombre VARCHAR(80) NOT NULL,
  nota TEXT,
  saldo DECIMAL(12,4) DEFAULT 0,
  ratio DOUBLE,
  f FLOAT,
  grande BIGINT UNSIGNED,
  chico TINYINT,
  alta DATETIME(6),
  dia DATE,
  hora TIME,
  anio YEAR,
  cuando TIMESTAMP NULL DEFAULT NULL,
  foto BLOB,
  datos JSON,
  tipo ENUM('a','b','c'),
  etiquetas SET('x','y','z'),
  bandera BIT(8),
  doble INT GENERATED ALWAYS AS (chico * 2) VIRTUAL,
  KEY idx_nombre (nombre)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE pedidos (
  id INT PRIMARY KEY,
  cliente INT UNSIGNED,
  total DECIMAL(10,2),
  CONSTRAINT fk_cliente FOREIGN KEY (cliente) REFERENCES clientes(id)
) ENGINE=InnoDB;

CREATE TABLE bitacora (id INT AUTO_INCREMENT PRIMARY KEY, msg VARCHAR(100));

INSERT INTO clientes (id, nombre, nota, saldo, ratio, f, grande, chico, alta, dia, hora, anio, cuando, foto, datos, tipo, etiquetas, bandera) VALUES
  (1, 'Ana; O''Neil', 'línea 1\nlínea 2\\ fin \t tab', 1234.5678, 0.1, 1.5, 18446744073709551615, -128,
   '2024-01-02 03:04:05.123456', '2024-02-29', '-12:30:00', 2024, '2024-03-01 00:00:00', X'00FF5C27220A', '{"a": [1, "dos"], "b": null}',
   'b', 'x,z', b'10100101'),
  (2, 'Ñandú 🐦 "x"', NULL, -0.0001, -1e300, NULL, 0, 0, NULL, '0001-01-01', '838:59:59', 1901, NULL, X'', '[]', NULL, '', b'0'),
  (5, '/*! no es comentario */ -- tampoco', '# ni esto; DELIMITER ;;', NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, 'a', NULL, NULL);
INSERT INTO pedidos VALUES (1, 1, 10.50), (2, 2, 0), (3, NULL, NULL);

CREATE VIEW v2 AS SELECT nombre FROM clientes WHERE id > 1;
CREATE VIEW v3 AS SELECT * FROM v2;

DELIMITER ;;
CREATE TRIGGER t_pedido AFTER INSERT ON pedidos FOR EACH ROW BEGIN
  INSERT INTO bitacora (msg) VALUES (CONCAT('pedido ', NEW.id));
  INSERT INTO bitacora (msg) VALUES ('fin;');
END;;
CREATE PROCEDURE p_cuenta(OUT n INT) BEGIN
  SELECT COUNT(*) INTO n FROM clientes;
  SELECT 'texto ;; con delimitador';
END;;
CREATE FUNCTION f_doble(x INT) RETURNS INT DETERMINISTIC RETURN x * 2;;
DELIMITER ;
INSERT INTO pedidos VALUES (4, 5, 1);
`

func TestIntegracionMySQL(t *testing.T) {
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
			cfg.Database = ""
			ctx := context.Background()
			d := mysql.New()
			c, err := d.Open(ctx, cfg)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = c.Close() })
			info := d.Info()
			sql := func(db, s string) {
				t.Helper()
				if _, err := Import(ctx, c, info, strings.NewReader(s), 0, ImportOptions{Database: db}); err != nil {
					t.Fatalf("%s: %v", s, err)
				}
			}
			sql("", "DROP DATABASE IF EXISTS sqlark_xfer_a; DROP DATABASE IF EXISTS sqlark_xfer_b; CREATE DATABASE sqlark_xfer_a; CREATE DATABASE sqlark_xfer_b;")
			t.Cleanup(func() {
				_, _ = Import(context.Background(), c, info, strings.NewReader("DROP DATABASE IF EXISTS sqlark_xfer_a; DROP DATABASE IF EXISTS sqlark_xfer_b;"), 0, ImportOptions{})
			})
			sql("sqlark_xfer_a", mysqlSeed)

			// Respaldo de la base y carga en otra base (lo de todos los días).
			path := filepath.Join(t.TempDir(), "a.sql.gz")
			res, err := DumpFile(ctx, c, info, "sqlark_xfer_a", path, DumpOptions{BatchBytes: 200})
			if err != nil {
				t.Fatalf("Dump: %v", err)
			}
			if res.Rows == 0 {
				t.Fatal("respaldo sin filas")
			}
			if _, err := ImportFile(ctx, c, info, path, ImportOptions{Database: "sqlark_xfer_b"}); err != nil {
				t.Fatalf("Import: %v", err)
			}
			same(t, c, info, "sqlark_xfer_a", "sqlark_xfer_b")

			// El disparador viaja y sigue funcionando en la copia.
			sql("sqlark_xfer_b", "INSERT INTO pedidos VALUES (9, 1, 1);")
			if got := asCSV(t, c, info, "sqlark_xfer_b", "SELECT COUNT(*) AS n FROM bitacora"); got != "n\n4\n" {
				t.Errorf("bitácora tras el disparador: %q", got)
			}
			if got := asCSV(t, c, info, "sqlark_xfer_b", "SELECT f_doble(21) AS n"); got != "n\n42\n" {
				t.Errorf("función: %q", got)
			}
			// AUTO_INCREMENT sigue donde iba.
			sql("sqlark_xfer_b", "INSERT INTO clientes (nombre) VALUES ('nuevo');")
			if got := asCSV(t, c, info, "sqlark_xfer_b", "SELECT MAX(id) AS n FROM clientes"); got != "n\n6\n" {
				t.Errorf("AUTO_INCREMENT: %q", got)
			}

			// Respaldo con CREATE DATABASE cargado en la raíz del servidor.
			var b bytes.Buffer
			if _, err := Dump(ctx, c, info, "sqlark_xfer_a", &b, DumpOptions{CreateDatabase: true}); err != nil {
				t.Fatal(err)
			}
			sql("", "DROP DATABASE sqlark_xfer_b;")
			script := strings.ReplaceAll(b.String(), "sqlark_xfer_a", "sqlark_xfer_b")
			if _, err := Import(ctx, c, info, strings.NewReader(script), 0, ImportOptions{}); err != nil {
				t.Fatalf("Import en la raíz: %v", err)
			}
			same(t, c, info, "sqlark_xfer_a", "sqlark_xfer_b")

			// Una tabla sola, y CSV/JSON de una tabla con binarios y JSON.
			b.Reset()
			if _, err := Dump(ctx, c, info, "sqlark_xfer_a", &b, DumpOptions{Tables: []string{"pedidos"}}); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(b.String(), "PROCEDURE") || !strings.Contains(b.String(), "TRIGGER") {
				t.Errorf("una tabla lleva sus disparadores y no las rutinas:\n%s", b.String())
			}
			b.Reset()
			if _, err := ExportTable(ctx, c, info, "sqlark_xfer_a", "clientes", FormatJSON, &b); err != nil {
				t.Fatal(err)
			}
			// En MariaDB JSON es un alias de LONGTEXT: sale como texto.
			json := strings.Contains(b.String(), `"datos": {"a": [1, "dos"], "b": null}`) ||
				strings.Contains(b.String(), `"datos": "{\"a\": [1, \"dos\"], \"b\": null}"`)
			if !json || !strings.Contains(b.String(), `"foto": "0x00ff5c27220a"`) {
				t.Errorf("JSON:\n%s", b.String())
			}
		})
	}
}

// same compara tablas, datos y objetos de dos bases.
func same(t *testing.T, c driver.Conn, info driver.Info, a, b string) {
	t.Helper()
	for _, q := range []string{
		"SELECT * FROM clientes ORDER BY id",
		"SELECT * FROM pedidos ORDER BY id",
		"SELECT * FROM bitacora ORDER BY id",
		"SELECT * FROM v3 ORDER BY nombre",
		"SELECT HEX(foto), HEX(bandera), CAST(datos AS CHAR) FROM clientes ORDER BY id",
		"SELECT TABLE_NAME, TABLE_TYPE, AUTO_INCREMENT FROM information_schema.TABLES WHERE TABLE_SCHEMA = DATABASE() ORDER BY 1",
		"SELECT ROUTINE_NAME, ROUTINE_TYPE FROM information_schema.ROUTINES WHERE ROUTINE_SCHEMA = DATABASE() ORDER BY 1",
		"SELECT TRIGGER_NAME FROM information_schema.TRIGGERS WHERE TRIGGER_SCHEMA = DATABASE() ORDER BY 1",
		"SELECT INDEX_NAME, COLUMN_NAME FROM information_schema.STATISTICS WHERE TABLE_SCHEMA = DATABASE() ORDER BY 1, 2",
		"SELECT CONSTRAINT_NAME, REFERENCED_TABLE_NAME FROM information_schema.REFERENTIAL_CONSTRAINTS WHERE CONSTRAINT_SCHEMA = DATABASE() ORDER BY 1",
	} {
		if x, y := asCSV(t, c, info, a, q), asCSV(t, c, info, b, q); x != y {
			t.Errorf("%s\n%s:\n%s\n%s:\n%s", q, a, x, b, y)
		}
	}
}

func asCSV(t *testing.T, c driver.Conn, info driver.Info, db, q string) string {
	t.Helper()
	var b bytes.Buffer
	if _, err := ExportQuery(context.Background(), c, info, db, q, FormatCSV, &b); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return b.String()
}
