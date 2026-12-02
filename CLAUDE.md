# sqlark — guía para agentes

Cliente TUI de bases de datos en Go. Proyecto personal de Abdiel Chávez
(GitHub `Abdiel130`), GPL-3.0-only + CLA.

## Comandos

- `make build` → `bin/sqlark`; `make test`; `make lint`
- `make db-up && make test-integration && make db-down` (MySQL 13306, MariaDB 13307)
- `./install.sh` instala en `~/.local/bin`

## Reglas

- Documentación, comentarios, mensajes al usuario y nombres de pruebas en **español**; identificadores Go en inglés.
- Cabecera SPDX en cada `.go`: `// SPDX-License-Identifier: GPL-3.0-only` + `// Copyright (C) 2026 Abdiel Chávez`.
- La UI/CLI/features solo usan `internal/driver`; nunca importan un motor concreto (solo `drivers/all`) ni arman SQL de un motor.
- Capacidad nueva: constante + `knownCapabilities` + interfaz + verificación en `drivertest.capChecks`.
- Binario sin CGO: solo drivers de Go puro.
- Nunca contraseñas en texto plano (config, logs, errores).
- Cambios visibles al usuario → entrada en `CHANGELOG.md` bajo `## [Unreleased]`.
- Ver `docs/arquitectura.md` y `docs/agregar-un-driver.md`.
