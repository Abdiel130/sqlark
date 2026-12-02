// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package postgres

import (
	"testing"

	"github.com/Abdiel130/sqlark/internal/driver/drivertest"
)

func TestConformance(t *testing.T) { drivertest.Run(t, New(), nil) }
