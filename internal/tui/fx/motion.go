// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package fx

import (
	"sync/atomic"
	"time"
)

// still apaga las animaciones (ajuste «Animaciones»): las transiciones,
// brillos y deslizamientos duran cero y todo cambia de golpe.
var still atomic.Bool

// SetMotion enciende o apaga las animaciones.
func SetMotion(on bool) { still.Store(!on) }

// Motion dice si las animaciones están encendidas.
func Motion() bool { return !still.Load() }

// Dur es la duración de una animación: cero si están apagadas. Con cero,
// Progress ya devuelve 1 (terminada).
func Dur(d time.Duration) time.Duration {
	if still.Load() {
		return 0
	}
	return d
}
