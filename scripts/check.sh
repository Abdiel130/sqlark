#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# Copyright (C) 2026 Abdiel Chávez
#
# Validaciones del PR. Es el mismo script que corre el CI (.github/workflows/ci.yml),
# así lo que pasa aquí pasa allá. Lo usan `make check` y `./run.sh`.
#
#   ./scripts/check.sh          todas las validaciones
#   ./scripts/check.sh --fast   sin -race ni compilación cruzada (para ./run.sh)
#   ./scripts/check.sh --lint-only   solo golangci-lint (make lint)
#
# golangci-lint se instala en bin/tools con la versión fijada abajo; para
# actualizarlo basta cambiar GOLANGCI_LINT_VERSION.

set -eu
cd "$(dirname "$0")/.."

GOLANGCI_LINT_VERSION=v2.15.0
LINT=bin/tools/golangci-lint

FAST=0
LINT_ONLY=0
case "${1:-}" in
--fast) FAST=1 ;;
--lint-only) LINT_ONLY=1 ;;
"") ;;
*) echo "opción desconocida: $1" >&2; exit 2 ;;
esac

paso() { printf '\n\033[1m› %s\033[0m\n' "$1"; }

lint() {
	paso "golangci-lint $GOLANGCI_LINT_VERSION"
	if [ ! -x "$LINT" ] || ! "$LINT" version 2>/dev/null | grep -q "${GOLANGCI_LINT_VERSION#v}"; then
		echo "Instalando golangci-lint $GOLANGCI_LINT_VERSION en bin/tools…"
		GOBIN="$PWD/bin/tools" go install "github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$GOLANGCI_LINT_VERSION"
	fi
	"$LINT" run ./...
}

if [ "$LINT_ONLY" = 1 ]; then
	lint
	exit 0
fi

paso "Formato"
sin_formato=$(gofmt -l .)
if [ -n "$sin_formato" ]; then
	echo "Archivos sin formato (corre: make fmt):"
	echo "$sin_formato"
	exit 1
fi

paso "go vet"
go vet ./...

paso "Pruebas"
if [ "$FAST" = 1 ]; then
	go test ./...
else
	go test -race ./...
fi

lint

paso "Scripts de shell"
sh -n install.sh
bash -n up-version.sh
sh -n run.sh
sh -n scripts/check.sh

if [ "$FAST" = 0 ]; then
	paso "Compilación cruzada"
	for destino in linux/amd64 linux/arm64 darwin/arm64 windows/amd64; do
		echo "  $destino"
		CGO_ENABLED=0 GOOS=${destino%/*} GOARCH=${destino#*/} go build -trimpath -o /dev/null ./cmd/sqlark
	done
fi

printf '\n\033[1;32m✓ Validaciones del PR en orden\033[0m\n'
