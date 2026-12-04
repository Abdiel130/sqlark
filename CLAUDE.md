# sqlark — guía para agentes

Cliente TUI de bases de datos en Go. Proyecto personal de Abdiel Chávez
(GitHub `Abdiel130`), GPL-3.0-only + CLA.

## Comandos

- `make build` → `bin/sqlark`; `make test`; `make lint`
- `make db-up && make test-integration && make db-down` (MySQL 13306, MariaDB 13307)
- `./run.sh [args]` compila a `bin/sqlark-dev` y lo ejecuta sin instalar (`--no-splash`, `--empty`)
- `./install.sh` instala en `~/.local/bin`

## Reglas

- Documentación, comentarios, mensajes al usuario y nombres de pruebas en **español**; identificadores Go en inglés.
- Cabecera SPDX en cada `.go`: `// SPDX-License-Identifier: GPL-3.0-only` + `// Copyright (C) 2026 Abdiel Chávez`.
- La UI/CLI/features solo usan `internal/driver`; nunca importan un motor concreto (solo `drivers/all`) ni arman SQL de un motor.
- Capacidad nueva: constante + `knownCapabilities` + interfaz + verificación en `drivertest.capChecks`.
- Binario sin CGO: solo drivers de Go puro.
- Nunca contraseñas en texto plano (config, logs, errores).
- No mencionar productos o marcas de terceros en la documentación pública.
- TUI: colores, estilos y glifos solo desde `internal/theme` (nunca un color a mano); identidad en `docs/identidad.md`.
- Ver `docs/arquitectura.md`, `docs/agregar-un-driver.md` y `docs/versiones.md`.

## Motores versionados

Cada motor (`internal/driver`, `cli`, `config`, `dsn`, `theme`, `tui`, `drivers/<adaptador>`) tiene
`VERSION` + `engine_version.go`. La versión general es la primera línea de
`CHANGELOG.md` (`# version=X.Y.Z`) y **la pone el usuario**. Reglas completas,
tabla de motores y cómo crear uno nuevo: `docs/versiones.md`.
`TestEngineVersions` y `TestChangelog` vigilan que todo coincida.

## "Finalizamos"

Además de las instrucciones globales, en este repo:

1. Ver qué cambió: `git status`, `git diff`, `git log main..HEAD` (y `git diff main...HEAD`).
2. Subir la versión de los motores tocados, una sola vez por rama (si
   `git diff main...HEAD -- internal/<motor>/VERSION` ya cambió, no se vuelve a subir
   salvo que el trabajo pida un nivel mayor). Un adaptador nuevo se crea en `0.0.0`/`1.0.0`
   según su estado; no se "sube".
3. `go test ./...`.
4. Entregar juntas las tres redacciones:
   - entradas en `## [Unreleased]` con formato `- **Título**: …` citando las versiones de motor
     que subieron, p. ej. `(adaptador mysql 1.1.0)`;
   - commit en Conventional Commits `tipo(motor): …` con detalle técnico y versiones de motor;
   - reporte diario con encabezado `[sqlark]:`.

Nunca se hace commit, tag ni push; nunca se cambia `# version=` (lo decide el usuario).
