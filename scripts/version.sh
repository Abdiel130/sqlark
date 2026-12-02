#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# Copyright (C) 2026 Abdiel Chávez
#
# Imprime la versión general de sqlark para compilar.
#
# La única fuente es la primera línea de CHANGELOG.md: "# version=X.Y.Z".
# Si el código no es exactamente el tag vX.Y.Z (hay commits encima o cambios
# sin commit) se agrega +g<commit> y .dirty, para que un binario de desarrollo
# nunca se confunda con el liberado.
#
#   scripts/version.sh          → 0.0.2  |  0.0.2+gabc1234  |  0.0.2+gabc1234.dirty
#   scripts/version.sh --plain  → 0.0.2  (solo la del CHANGELOG)

set -eu
cd "$(dirname "$0")/.."

v=$(sed -n '1s/^# version=//p' CHANGELOG.md)
case "$v" in
  [0-9]*.[0-9]*.[0-9]*) ;;
  *) echo "CHANGELOG.md debe empezar con '# version=x.y.z'" >&2; exit 1 ;;
esac

if [ "${1:-}" = "--plain" ]; then
  echo "$v"; exit 0
fi

if git rev-parse --git-dir >/dev/null 2>&1; then
  dirty=""
  [ -n "$(git status --porcelain 2>/dev/null)" ] && dirty=".dirty"
  tag=$(git rev-parse -q --verify "refs/tags/v$v^{commit}" 2>/dev/null || true)
  if [ "$tag" != "$(git rev-parse HEAD 2>/dev/null)" ] || [ -n "$dirty" ]; then
    v="$v+g$(git rev-parse --short HEAD 2>/dev/null || echo 0000000)$dirty"
  fi
fi
echo "$v"
