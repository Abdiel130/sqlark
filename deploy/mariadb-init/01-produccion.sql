-- Base de ejemplo para probar el modo producción (conexión «mariadb-produccion»
-- de la demostración). Se crea al levantar el contenedor con `make db-up`.
CREATE DATABASE IF NOT EXISTS hotel_produccion CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;
USE hotel_produccion;

CREATE TABLE habitaciones (
  id INT PRIMARY KEY AUTO_INCREMENT,
  numero VARCHAR(10) NOT NULL UNIQUE,
  tipo ENUM('sencilla', 'doble', 'suite') NOT NULL DEFAULT 'sencilla',
  tarifa DECIMAL(10,2) NOT NULL,
  activa BOOLEAN NOT NULL DEFAULT TRUE
);

CREATE TABLE huespedes (
  id INT PRIMARY KEY AUTO_INCREMENT,
  nombre VARCHAR(120) NOT NULL,
  correo VARCHAR(160),
  telefono VARCHAR(20),
  vip BOOLEAN NOT NULL DEFAULT FALSE,
  creado TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE reservaciones (
  id INT PRIMARY KEY AUTO_INCREMENT,
  huesped_id INT NOT NULL,
  habitacion_id INT NOT NULL,
  entrada DATE NOT NULL,
  salida DATE NOT NULL,
  estado ENUM('pendiente', 'confirmada', 'hospedado', 'cerrada', 'cancelada') NOT NULL DEFAULT 'pendiente',
  total DECIMAL(10,2) NOT NULL DEFAULT 0,
  FOREIGN KEY (huesped_id) REFERENCES huespedes(id),
  FOREIGN KEY (habitacion_id) REFERENCES habitaciones(id)
);

INSERT INTO habitaciones (numero, tipo, tarifa) VALUES
  ('101', 'sencilla', 850.00), ('102', 'sencilla', 850.00), ('201', 'doble', 1250.00),
  ('202', 'doble', 1250.00), ('301', 'suite', 2400.00);

INSERT INTO huespedes (nombre, correo, telefono, vip) VALUES
  ('Renata Ortiz', 'renata@ejemplo.com', '5550001001', TRUE),
  ('Mateo Salinas', 'mateo@ejemplo.com', '5550001002', FALSE),
  ('Lucía Herrera', 'lucia@ejemplo.com', NULL, FALSE),
  ('Diego Campos', NULL, '5550001004', TRUE),
  ('Sofía Medina', 'sofia@ejemplo.com', '5550001005', FALSE);

INSERT INTO reservaciones (huesped_id, habitacion_id, entrada, salida, estado, total) VALUES
  (1, 5, '2026-12-01', '2026-12-04', 'hospedado', 7200.00),
  (2, 1, '2026-12-03', '2026-12-04', 'confirmada', 850.00),
  (3, 3, '2026-11-28', '2026-11-30', 'cerrada', 2500.00),
  (4, 4, '2026-12-10', '2026-12-12', 'pendiente', 2500.00),
  (5, 2, '2026-11-20', '2026-11-21', 'cancelada', 0.00);
