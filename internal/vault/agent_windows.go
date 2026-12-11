// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

//go:build windows

package vault

import "time"

// ServeAgent no está disponible en Windows (la llave vive solo en el proceso).
func ServeAgent(string) error { return ErrAgentUnavailable }

// AgentClient en Windows degrada a caché inactivo: la llave vive solo durante
// la sesión abierta.
type AgentClient struct {
	Sock string
	Exe  string
}

// Get indica que no hay agente en segundo plano.
func (*AgentClient) Get() ([]byte, error) { return nil, ErrAgentUnavailable }

// Put indica que no hay agente en segundo plano.
func (*AgentClient) Put([]byte, time.Duration) error { return ErrAgentUnavailable }

// Clear no hace nada sin agente.
func (*AgentClient) Clear() error { return nil }

// Status indica que no hay agente en segundo plano.
func (*AgentClient) Status() (time.Time, error) { return time.Time{}, ErrAgentUnavailable }

var _ KeyCache = (*AgentClient)(nil)
