#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# Copyright (C) 2026 Abdiel Chávez
#
# Compila sqlark desde el código y lo ejecuta sin instalarlo, para probar en
# desarrollo. El binario queda en bin/sqlark-dev (ignorado por git) y lleva la
# versión de desarrollo (X.Y.Z+g<commit>[.dirty]), así nunca se confunde con
# el instalado.
#
#   ./run.sh                       abre la interfaz
#   ./run.sh --no-splash           sin la animación de arranque
#   ./run.sh --demo                con conexiones de demostración (no toca tu configuración)
#   ./run.sh version               cualquier subcomando y sus opciones
#   ./run.sh ping ./datos.sqlite
#
# Antes de compilar corre las validaciones del PR (scripts/check.sh --fast:
# formato, vet, pruebas, golangci-lint y scripts). Si algo falla no arranca.
#
# Variables:
#   SQLARK_NO_SPLASH=1             igual que --no-splash
#   SQLARK_NO_CHECK=1              omite las validaciones (solo para iterar rápido)
#   COLORTERM=truecolor            fuerza color de 24 bits si la terminal no lo anuncia

set -eu
cd "$(dirname "$0")"

if [ "${SQLARK_NO_CHECK:-}" != 1 ]; then
  ./scripts/check.sh --fast
fi

PKG="github.com/Abdiel130/sqlark"
VERSION=$(./scripts/version.sh)
COMMIT=$(git rev-parse --short HEAD 2>/dev/null || echo desconocido)
DATE=$(date -u +%Y-%m-%dT%H:%M:%SZ)

CGO_ENABLED=0 go build -trimpath \
  -ldflags "-X $PKG/internal/buildinfo.Version=$VERSION -X $PKG/internal/buildinfo.Commit=$COMMIT -X $PKG/internal/buildinfo.Date=$DATE" \
  -o bin/sqlark-dev ./cmd/sqlark

exec ./bin/sqlark-dev "$@"
