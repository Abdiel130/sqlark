// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package postgres

import (
	_ "embed"
	"strings"
)

//go:embed VERSION
var engineVersion string

// EngineVersion es la versión de este motor de sqlark (archivo VERSION, semver).
// Se sube al cerrar un cambio que lo toca; la versión general va en CHANGELOG.md.
func EngineVersion() string { return strings.TrimSpace(engineVersion) }
