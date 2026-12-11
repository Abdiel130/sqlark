// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

//go:build unix

package vault

import (
	"errors"
	"net"
	"path/filepath"
	"testing"
	"time"
)

func TestAgenteUnixPutGetClearYExpiracion(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "agent.sock")
	errCh := make(chan error, 1)
	go func() {
		errCh <- ServeAgent(sock)
	}()

	// Esperar a que el socket escuche.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if c, err := net.Dial("unix", sock); err == nil {
			_ = c.Close()
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	c := &AgentClient{Sock: sock}
	key := []byte("0123456789abcdef0123456789abcdef")
	if err := c.Put(key, time.Hour); err != nil {
		t.Fatalf("Put: %v", err)
	}
	got, err := c.Get()
	if err != nil || string(got) != string(key) {
		t.Fatalf("Get = %q %v", got, err)
	}
	exp, err := c.Status()
	if err != nil || exp.Before(time.Now().Add(30*time.Minute)) {
		t.Fatalf("Status = %v %v", exp, err)
	}

	// Expiración corta: tras pasar el TTL, Get falla.
	if err := c.Put(key, time.Second); err != nil {
		t.Fatalf("Put corto: %v", err)
	}
	time.Sleep(1100 * time.Millisecond)
	if _, err := c.Get(); err == nil {
		t.Fatal("esperaba error tras expirar el TTL")
	}

	if err := c.Clear(); err != nil && !errors.Is(err, ErrAgentUnavailable) {
		t.Fatalf("Clear: %v", err)
	}
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("ServeAgent terminó con error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("ServeAgent no cerró tras Clear")
	}
}
