# version=0.0.2

# Changelog

Todos los cambios notables de este proyecto se documentan aquí.

El formato sigue [Keep a Changelog](https://keepachangelog.com/es-ES/1.1.0/)
y el proyecto usa [Versionado Semántico](https://semver.org/lang/es/).

## [Unreleased]

## [0.0.2] - 2026-12-02
### Added
- **Versión de cada motor**: `sqlark version` muestra, además de la versión general, la versión de cada parte de sqlark (comandos, conexiones, contrato de adaptadores y cada adaptador de base de datos); `sqlark drivers` y `sqlark ping` muestran la versión del adaptador usado, y cada error de conexión indica qué adaptador y qué versión falló.

## [0.0.1] - 2026-12-02
### Added

- Conexión a MySQL, MariaDB y SQLite desde la línea de comandos: `sqlark ping` prueba la conexión y muestra el servidor y su versión, distinguiendo MySQL de MariaDB.
- Listado de bases de datos y tablas con `sqlark ls`.
- Lista de motores con `sqlark drivers`, que muestra su estado (estable, experimental o planeado); PostgreSQL y SQL Server ya se reconocen como planeados.
- Conexiones guardadas en `~/.config/sqlark/connections.toml`, con la contraseña tomada de una variable de entorno, de un comando o pedida al conectar; nunca en texto plano.
- Instalador `install.sh` que compila desde el código o descarga un release verificado y deja `sqlark` disponible en todo el sistema.
