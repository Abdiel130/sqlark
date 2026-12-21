#!/usr/bin/env bash
# SPDX-License-Identifier: GPL-3.0-only
# Copyright (C) 2026 Abdiel Chávez
# =============================================================================
# up-version.sh — Sube la versión general de sqlark en un solo paso
#
# Uso:
#   ./up-version.sh 1.3.0          # Pasando la versión por parámetro
#   ./up-version.sh                # Sugiere la siguiente y pide confirmarla (Y/n)
#   ./up-version.sh --rollback     # Deshace la última versión (pide confirmarlo)
#
# Sugerencia (según lo que hay en [Unreleased]):
#   - Menciona "breaking"/"incompatible"          → major (2.0.0); en 0.x, minor
#   - Trae Added, Changed, Deprecated o Removed   → minor (1.6.0)
#   - Solo Fixed/Security                         → patch (1.5.1)
#   - La actual es pre-release (1.6.0-rc.1)       → su versión final (1.6.0)
#
# Archivos actualizados:
#   - CHANGELOG.md   primera línea "# version=X.Y.Z" (única fuente de la versión
#                    general, ver docs/versiones.md) y versiona lo escrito en
#                    [Unreleased]. Las versiones de cada motor no se tocan.
#   - README.md      la versión del aviso de estado, entre
#                    <!-- version --> y <!-- /version -->.
#
# Las versiones 0.x se etiquetan y se prueban, pero el workflow de release no
# las publica: los releases se publican a partir de la 1.0.
#
# --rollback vuelve a la versión anterior: regresa las notas de la última
# versión a [Unreleased], restaura los archivos (y los contadores) y quita su
# enlace de comparación. Solo deshace la última versión y exige que
# [Unreleased] esté vacío para no mezclar notas nuevas.
#
# Es todo o nada: primero calcula el contenido nuevo de TODOS los archivos y
# solo si ninguno falla los escribe.
# =============================================================================
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
NEW_VERSION="${1:-}"

# Configuración propia de este proyecto; el resto del script es igual al de
# kinlo-android y kinlo-desktop.
read -r -d '' PROJECT_CONFIG << 'EOF' || true
NAME = "sqlark"
CURRENT = ("CHANGELOG.md", r"\A# version=(\S+)")
TARGETS = [
    ("CHANGELOG.md", r"\A(# version=)\S+()", 1),
    ("README.md", r"(<!-- version -->)[^<]+(<!-- /version -->)", 1),
]
EOF

run_python() {
  PROJECT_CONFIG="$PROJECT_CONFIG" python3 - "$ROOT_DIR" "$@" << 'PYEOF'
import os
import re
import sys
from datetime import date
from pathlib import Path

exec(os.environ["PROJECT_CONFIG"])

root = Path(sys.argv[1]).resolve()
mode = sys.argv[2]
UNRELEASED = r"^##\s*\[Unreleased\][ \t]*\n(.*?)(?=^##\s*\[|\Z)"


def current_version() -> str:
    path, pattern = CURRENT
    match = re.search(pattern, (root / path).read_text(encoding="utf-8"))
    if not match:
        sys.exit(f"No se encontró la versión actual en {path}")
    return match.group(1)


def core(version: str) -> tuple[int, ...]:
    return tuple(int(part) for part in version.split("-", 1)[0].split("."))


if mode == "suggest":
    try:
        current = current_version()
        changelog = (root / "CHANGELOG.md").read_text(encoding="utf-8")
    except (OSError, SystemExit):
        sys.exit(0)
    match = re.match(r"^(\d+)\.(\d+)\.(\d+)(-.+)?$", current)
    unreleased = re.search(UNRELEASED, changelog, re.MULTILINE | re.DOTALL)
    if not match or not unreleased or not unreleased.group(1).strip():
        sys.exit(0)
    major, minor, patch = (int(part) for part in match.group(1, 2, 3))
    body = unreleased.group(1)
    sections = {name.lower(): name for name in re.findall(r"^###\s*(\w+)", body, re.MULTILINE)}
    minor_kinds = [sections[k] for k in ("added", "changed", "deprecated", "removed") if k in sections]
    if match.group(4):
        version, reason = f"{major}.{minor}.{patch}", f"la actual es pre-release ({current})"
    elif re.search(r"breaking|incompatible", body, re.IGNORECASE) and major == 0:
        # En 0.x un cambio incompatible sube el MENOR (ver docs/versiones.md).
        version, reason = f"0.{minor + 1}.0", "[Unreleased] menciona un cambio incompatible (en 0.x sube el menor)"
    elif re.search(r"breaking|incompatible", body, re.IGNORECASE):
        version, reason = f"{major + 1}.0.0", "[Unreleased] menciona un cambio incompatible"
    elif minor_kinds:
        version, reason = f"{major}.{minor + 1}.0", f"[Unreleased] trae {', '.join(minor_kinds)}"
    else:
        version, reason = f"{major}.{minor}.{patch + 1}", "[Unreleased] solo trae correcciones"
    print(f"{version}|{current} → {version}: {reason}")
    sys.exit(0)

if mode == "rollback":
    # Deshace la última versión: la primera sección ## [X] del CHANGELOG,
    # que debe coincidir con la versión actual de los archivos.
    pending: dict[Path, str] = {}
    problems: list[str] = []
    current = current_version()
    previous = ""
    changelog = root / "CHANGELOG.md"
    content = changelog.read_text(encoding="utf-8")
    unreleased = re.search(UNRELEASED, content, re.MULTILINE | re.DOTALL)
    releases = [m for m in re.finditer(r"^##\s*\[([^\]]+)\][^\n]*\n", content, re.MULTILINE)
                if m.group(1).lower() != "unreleased"]
    if not unreleased:
        problems.append("CHANGELOG.md no tiene sección ## [Unreleased]")
    elif unreleased.group(1).strip():
        problems.append("[Unreleased] ya tiene notas: muévelas o bórralas antes de deshacer la versión")
    elif not releases or releases[0].group(1) != current:
        last = releases[0].group(1) if releases else "ninguna"
        problems.append(f"La última versión del CHANGELOG ({last}) no coincide con la actual ({current})")
    elif len(releases) < 2:
        problems.append(f"No hay una versión anterior a {current} a la cual volver")
    elif unreleased.end() != releases[0].start():
        problems.append("Hay texto entre [Unreleased] y la última versión del CHANGELOG")
    else:
        previous = releases[1].group(1)
        body = content[releases[0].end(): releases[1].start()].strip("\n")
        content = (content[: unreleased.start()] + f"## [Unreleased]\n\n{body}\n\n"
                   + content[releases[1].start():])
        # Enlaces de comparación al pie, si el CHANGELOG los usa.
        link = re.search(
            rf"^\[Unreleased\]:\s*(\S+/compare/)v{re.escape(current)}\.\.\.HEAD\n"
            rf"\[{re.escape(current)}\]:\s*\S+/compare/(\S+)\.\.\.v{re.escape(current)}$",
            content, re.MULTILINE)
        if link:
            content = (content[: link.start()]
                       + f"[Unreleased]: {link.group(1)}{link.group(2)}...HEAD"
                       + content[link.end():])
        pending[changelog] = content

    if previous:
        for rel_path, pattern, expected in TARGETS:
            path = root / rel_path
            if not path.is_file():
                problems.append(f"No existe {rel_path}")
                continue
            text = pending.get(path, path.read_text(encoding="utf-8"))
            new_text, count = re.subn(pattern, rf"\g<1>{previous}\g<2>", text)
            if count != expected:
                problems.append(f"{rel_path}: se esperaban {expected} coincidencia(s) y hubo {count}")
                continue
            pending[path] = new_text

        # Los contadores (p. ej. versionCode de Android) bajan en uno.
        for rel_path, pattern in globals().get("INCREMENTS", []):
            path = root / rel_path
            if not path.is_file():
                problems.append(f"No existe {rel_path}")
                continue
            text = pending.get(path, path.read_text(encoding="utf-8"))
            values = [int(m.group(2)) for m in re.finditer(pattern, text)]
            if len(values) != 1 or values[0] < 2:
                problems.append(f"{rel_path}: no hay un contador que se pueda bajar")
                continue
            pending[path] = re.sub(
                pattern, lambda m: f"{m.group(1)}{int(m.group(2)) - 1}{m.group(3)}", text
            )

    if problems:
        print("❌ No se modificó ningún archivo:", file=sys.stderr)
        for problem in problems:
            print(f"   - {problem}", file=sys.stderr)
        sys.exit(1)

    if sys.argv[3] == "check":
        print(f"{current}|{previous}")
        sys.exit(0)

    for path, new_content in pending.items():
        path.write_text(new_content, encoding="utf-8")
        print(f"  ✓ {path.relative_to(root)}")
    print(f"\n  {current} → {previous}")
    sys.exit(0)

new_version = sys.argv[3]
pending: dict[Path, str] = {}
problems: list[str] = []
current = current_version()

if new_version == current:
    problems.append(f"La versión {new_version} ya es la actual")
elif core(new_version) < core(current):
    problems.append(f"La versión {new_version} es menor que la actual ({current})")

for rel_path, pattern, expected in TARGETS:
    path = root / rel_path
    if not path.is_file():
        problems.append(f"No existe {rel_path}")
        continue
    content = pending.get(path, path.read_text(encoding="utf-8"))
    new_content, count = re.subn(pattern, rf"\g<1>{new_version}\g<2>", content)
    if count != expected:
        problems.append(f"{rel_path}: se esperaban {expected} coincidencia(s) y hubo {count}")
        continue
    pending[path] = new_content

# Contadores enteros que suben en uno con cada versión (p. ej. versionCode de Android).
for rel_path, pattern in globals().get("INCREMENTS", []):
    path = root / rel_path
    if not path.is_file():
        problems.append(f"No existe {rel_path}")
        continue
    content = pending.get(path, path.read_text(encoding="utf-8"))
    new_content, count = re.subn(
        pattern, lambda m: f"{m.group(1)}{int(m.group(2)) + 1}{m.group(3)}", content
    )
    if count != 1:
        problems.append(f"{rel_path}: se esperaba 1 contador y hubo {count}")
        continue
    pending[path] = new_content

changelog = root / "CHANGELOG.md"
content = pending.get(changelog, changelog.read_text(encoding="utf-8"))
if re.search(rf"^##\s*\[{re.escape(new_version)}\]", content, re.MULTILINE):
    problems.append(f"CHANGELOG.md ya tiene una sección [{new_version}]")
else:
    unreleased = re.search(UNRELEASED, content, re.MULTILINE | re.DOTALL)
    if not unreleased:
        problems.append("CHANGELOG.md no tiene sección ## [Unreleased]")
    elif not unreleased.group(1).strip():
        problems.append("[Unreleased] está vacío: escribe las notas del release antes de versionar")
    else:
        body = unreleased.group(1).strip("\n")
        section = f"## [Unreleased]\n\n## [{new_version}] - {date.today().isoformat()}\n\n{body}\n\n"
        content = content[: unreleased.start()] + section + content[unreleased.end():]
        # Enlaces de comparación al pie, si el CHANGELOG los usa.
        link = re.search(r"^\[Unreleased\]:\s*(\S+/compare/)(v[^.\s]+\.[^.\s]+\.[^.\s]+)\.\.\.HEAD$",
                         content, re.MULTILINE)
        if link:
            base, previous = link.group(1), link.group(2)
            content = (content[: link.start()]
                       + f"[Unreleased]: {base}v{new_version}...HEAD\n"
                       + f"[{new_version}]: {base}{previous}...v{new_version}"
                       + content[link.end():])
        pending[changelog] = content

if problems:
    print("❌ No se modificó ningún archivo:", file=sys.stderr)
    for problem in problems:
        print(f"   - {problem}", file=sys.stderr)
    sys.exit(1)

for path, new_content in pending.items():
    path.write_text(new_content, encoding="utf-8")
    print(f"  ✓ {path.relative_to(root)}")
print(f"\n  {current} → {new_version}")
PYEOF
}

if [[ "$NEW_VERSION" == "--rollback" ]]; then
  PLAN="$(run_python rollback check)"
  echo "⏪ Se deshará la versión ${PLAN%%|*} y se volverá a ${PLAN#*|}."
  echo "   Sus notas regresan a [Unreleased] del CHANGELOG."
  echo -n "¿Continuar? [y/N]: "
  read -r ANSWER
  if [[ ! "$ANSWER" =~ ^[YySs]$ ]]; then
    echo "Cancelado: no se modificó ningún archivo."
    exit 0
  fi
  run_python rollback apply
  echo ""
  echo "✨ Versión ${PLAN%%|*} deshecha; vuelves a ${PLAN#*|}."
  echo "💡 Si ya habías creado el tag v${PLAN%%|*}, bórralo tú (git tag -d)."
  exit 0
fi

if [[ -z "$NEW_VERSION" ]]; then
  SUGGESTION="$(run_python suggest)"
  if [[ -n "$SUGGESTION" ]]; then
    echo "💡 Sugerencia: ${SUGGESTION#*|}"
    echo -n "¿Usar ${SUGGESTION%%|*}? [Y/n]: "
    read -r ANSWER
    if [[ -z "$ANSWER" || "$ANSWER" =~ ^[YySs]$ ]]; then
      NEW_VERSION="${SUGGESTION%%|*}"
    fi
  fi
fi

if [[ -z "$NEW_VERSION" ]]; then
  echo -n "Ingresa la nueva versión (ej. 1.3.0): "
  read -r NEW_VERSION
fi

NEW_VERSION="${NEW_VERSION#[vV]}"
NEW_VERSION="$(echo -e "${NEW_VERSION}" | tr -d '[:space:]')"

if [[ ! "$NEW_VERSION" =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[a-zA-Z0-9.-]+)?$ ]]; then
  echo "❌ Error: '$NEW_VERSION' no cumple SemVer (ej. 1.3.0 o 1.3.0-rc.1)." >&2
  exit 1
fi

echo "🚀 Subiendo a la versión $NEW_VERSION..."
run_python apply "$NEW_VERSION"
echo ""
echo "✨ Versión $NEW_VERSION aplicada en todos los archivos."
if [[ "$NEW_VERSION" == 0.* ]]; then
  echo "ℹ️  Es una versión 0.x: al etiquetarla se prueba, pero no se publica release."
fi
echo "💡 Revisa los cambios con 'git diff' antes de hacer commit."
