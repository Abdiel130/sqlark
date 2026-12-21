#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# Copyright (C) 2026 Abdiel Chávez
#
# Imprime las notas de una versión tal como están en CHANGELOG.md: todo lo
# que hay entre su cabecera "## [X.Y.Z]" y la siguiente "## [". Las usa el
# release de GitHub para que su descripción sea la del changelog.
#
#   scripts/release-notes.sh            → notas de la versión de "# version="
#   scripts/release-notes.sh 1.0.0      → notas de la 1.0.0

set -eu
cd "$(dirname "$0")/.."

v="${1:-$(scripts/version.sh --plain)}"
v="${v#v}"

notes=$(awk -v v="$v" '
  index($0, "## [" v "]") == 1 { on = 1; next }
  on && /^## \[/ { exit }
  on { print }
' CHANGELOG.md | sed -e '/./,$!d')

if [ -z "$notes" ]; then
  echo "CHANGELOG.md no tiene la sección '## [$v]' o está vacía." >&2
  exit 1
fi
printf '%s\n' "$notes"
