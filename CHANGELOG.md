# version=0.0.3

# Changelog

Todos los cambios notables de este proyecto se documentan aquí.

El formato sigue [Keep a Changelog](https://keepachangelog.com/es-ES/1.1.0/)
y el proyecto usa [Versionado Semántico](https://semver.org/lang/es/).

## [Unreleased]

## [0.0.3] - 2026-12-02

Reportar una falla de seguridad o un problema de conducta ahora se hace solo
por las vías privadas de GitHub, sin exponer correos personales. Las
versiones 0.x se siguen probando por completo al etiquetarlas, pero ya no se
publican como release: los binarios descargables llegarán con la primera
versión estable. Los releases que ya existen se quedan y el instalador sigue
descargando el más reciente. Además, subir de versión ya es un solo comando.

### Added
- **Subir versión en un paso**: `./up-version.sh` sugiere la siguiente
  versión según lo que hay en `[Unreleased]`, la aplica en el CHANGELOG y
  deja lista la sección del release. Con `--rollback` deshaces la última si
  te equivocaste, sin perder sus notas.

### Changed
- **Reportes de seguridad privados**: las vulnerabilidades se reportan solo
  con el reporte privado de GitHub, que únicamente ve el mantenedor.
- **Reportes de conducta**: los incidentes se reportan con la opción
  *Report content* de GitHub, que llega en privado a su equipo de
  moderación.
- **Sin releases de versiones 0.x**: etiquetar una versión 0.x corre todas
  las verificaciones y pruebas, pero no publica binarios. A partir de la 1.0
  los releases se publican solos.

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
