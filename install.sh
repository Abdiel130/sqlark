#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only
# Copyright (C) 2026 Abdiel Chávez
#
# Instalador de sqlark.
#
#   ./install.sh                      # dentro del repo: compila e instala
#   curl -fsSL https://raw.githubusercontent.com/Abdiel130/sqlark/main/install.sh | sh
#                                     # fuera del repo: descarga el último release
#
# Opciones:
#   --from-source        compilar con Go aunque se corra fuera del repo (usa el repo actual)
#   --from-release       descargar el binario aunque se corra dentro del repo
#   --version vX.Y.Z     versión del release a descargar (por defecto: la última)
#   --prefix DIR         instalar en DIR/bin (por defecto: ~/.local → ~/.local/bin)
#   --uninstall          quitar el binario instalado
#   -h, --help           esta ayuda
#
# Variables: SQLARK_PREFIX (igual que --prefix), SQLARK_VERSION (igual que --version).

set -eu

REPO="Abdiel130/sqlark"
BINARY="sqlark"
PKG="github.com/Abdiel130/sqlark"

prefix="${SQLARK_PREFIX:-$HOME/.local}"
version="${SQLARK_VERSION:-latest}"
mode="auto"
action="install"

say()  { printf '%s\n' "$*"; }
warn() { printf 'aviso: %s\n' "$*" >&2; }
die()  { printf 'error: %s\n' "$*" >&2; exit 1; }

usage() { if [ -f "$0" ]; then sed -n '4,20p' "$0" | sed 's/^# \{0,1\}//'; else say "Ver https://github.com/$REPO#instalación"; fi; }

while [ $# -gt 0 ]; do
  case "$1" in
    --from-source)  mode="source" ;;
    --from-release) mode="release" ;;
    --version)      [ $# -ge 2 ] || die "--version requiere un valor"; version="$2"; shift ;;
    --version=*)    version="${1#*=}" ;;
    --prefix)       [ $# -ge 2 ] || die "--prefix requiere un valor"; prefix="$2"; shift ;;
    --prefix=*)     prefix="${1#*=}" ;;
    --uninstall)    action="uninstall" ;;
    -h|--help)      usage; exit 0 ;;
    *)              die "opción desconocida: $1 (usa --help)" ;;
  esac
  shift
done

bindir="${prefix%/}/bin"
target="$bindir/$BINARY"

# Usa sudo solo si el destino no es escribible por el usuario.
SUDO=""
need_sudo() {
  dir="$1"
  while [ ! -d "$dir" ]; do dir=$(dirname "$dir"); done
  if [ ! -w "$dir" ]; then
    command -v sudo >/dev/null 2>&1 || die "no hay permiso de escritura en $1 y no existe sudo"
    SUDO="sudo"
    say "Se necesitan permisos de administrador para escribir en $1"
  fi
}

if [ "$action" = "uninstall" ]; then
  [ -e "$target" ] || { say "$target no existe; nada que quitar."; exit 0; }
  need_sudo "$bindir"
  $SUDO rm -f "$target"
  say "Quitado $target"
  say "La configuración en ~/.config/sqlark no se borró."
  exit 0
fi

# --- plataforma ---------------------------------------------------------------
os=$(uname -s | tr '[:upper:]' '[:lower:]')
case "$os" in
  linux|darwin) ;;
  *) die "sistema no soportado por este instalador: $os (en Windows usa WSL o descarga el .zip del release)" ;;
esac
arch=$(uname -m)
case "$arch" in
  x86_64|amd64)  arch="amd64" ;;
  aarch64|arm64) arch="arm64" ;;
  *) die "arquitectura no soportada: $arch" ;;
esac
if grep -qi microsoft /proc/version 2>/dev/null; then
  say "Detectado WSL ($os/$arch)"
fi

# --- elegir modo ---------------------------------------------------------------
script_dir=$(CDPATH= cd -- "$(dirname -- "$0")" 2>/dev/null && pwd || echo "")
in_repo=false
if [ -n "$script_dir" ] && [ -f "$script_dir/go.mod" ] && grep -q "^module $PKG\$" "$script_dir/go.mod"; then
  in_repo=true
fi
if [ "$mode" = "auto" ]; then
  if $in_repo; then mode="source"; else mode="release"; fi
fi

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT INT TERM

# --- compilar desde el código --------------------------------------------------
build_from_source() {
  $in_repo || die "--from-source debe correrse desde el repo (no se encontró go.mod de $PKG)"
  command -v go >/dev/null 2>&1 || die "Go no está instalado (https://go.dev/dl/)"
  cd "$script_dir"
  ver=$(./scripts/version.sh) || die "no se pudo leer la versión de CHANGELOG.md"
  commit=$(git rev-parse --short HEAD 2>/dev/null || echo "")
  date=$(date -u +%Y-%m-%dT%H:%M:%SZ)
  say "Compilando $BINARY $ver con $(go version | cut -d' ' -f3)…"
  CGO_ENABLED=0 go build -trimpath \
    -ldflags "-s -w -X $PKG/internal/buildinfo.Version=$ver -X $PKG/internal/buildinfo.Commit=$commit -X $PKG/internal/buildinfo.Date=$date" \
    -o "$tmp/$BINARY" ./cmd/sqlark
}

# --- descargar release ---------------------------------------------------------
fetch() { # fetch URL DESTINO
  if command -v curl >/dev/null 2>&1; then
    curl -fsSL --retry 3 -o "$2" "$1"
  elif command -v wget >/dev/null 2>&1; then
    wget -q -O "$2" "$1"
  else
    die "se necesita curl o wget"
  fi
}

sha256() {
  if command -v sha256sum >/dev/null 2>&1; then sha256sum "$1" | cut -d' ' -f1
  elif command -v shasum >/dev/null 2>&1; then shasum -a 256 "$1" | cut -d' ' -f1
  else die "se necesita sha256sum o shasum para verificar la descarga"
  fi
}

download_release() {
  asset="${BINARY}_${os}_${arch}.tar.gz"
  if [ "$version" = "latest" ]; then
    base="https://github.com/$REPO/releases/latest/download"
  else
    case "$version" in v*) ;; *) version="v$version" ;; esac
    base="https://github.com/$REPO/releases/download/$version"
  fi
  say "Descargando $asset ($version)…"
  fetch "$base/$asset" "$tmp/$asset" || die "no se pudo descargar $base/$asset (¿existe ese release?)"
  fetch "$base/checksums.txt" "$tmp/checksums.txt" || die "no se pudo descargar checksums.txt"

  expected=$(grep " $asset\$" "$tmp/checksums.txt" | cut -d' ' -f1)
  [ -n "$expected" ] || die "$asset no aparece en checksums.txt"
  actual=$(sha256 "$tmp/$asset")
  [ "$expected" = "$actual" ] || die "checksum incorrecto para $asset (esperado $expected, obtenido $actual)"
  say "Checksum verificado."

  tar -xzf "$tmp/$asset" -C "$tmp" "$BINARY"
}

case "$mode" in
  source)  build_from_source ;;
  release) download_release ;;
esac

# --- instalar ------------------------------------------------------------------
need_sudo "$bindir"
$SUDO mkdir -p "$bindir"
$SUDO install -m 0755 "$tmp/$BINARY" "$target"
say "Instalado: $target"
"$target" version || true

case ":$PATH:" in
  *":$bindir:"*) ;;
  *)
    warn "$bindir no está en tu PATH. Agrega a tu ~/.bashrc o ~/.zshrc:"
    printf '\n  export PATH="%s:$PATH"\n\n' "$bindir" >&2
    ;;
esac

say ""
say "Autocompletado (opcional):"
say "  bash: $BINARY completion bash > ~/.local/share/bash-completion/completions/$BINARY"
say "  zsh:  $BINARY completion zsh > \"\${fpath[1]}/_$BINARY\""
