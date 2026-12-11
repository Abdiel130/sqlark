// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

//go:build unix && !linux && !darwin

package vault

import (
	"net"
	"os"
)

func peerUID(*net.UnixConn) (int, bool) {
	return os.Getuid(), true
}
