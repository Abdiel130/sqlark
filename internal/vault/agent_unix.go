// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

//go:build unix

package vault

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

type request struct {
	Op  string `json:"op"` // get | put | clear | status
	Key []byte `json:"key,omitempty"`
	TTL int64  `json:"ttl,omitempty"` // segundos
}

type response struct {
	OK        bool   `json:"ok"`
	Err       string `json:"err,omitempty"`
	Key       []byte `json:"key,omitempty"`
	ExpiresAt int64  `json:"expires_at,omitempty"`
}

// ServeAgent ejecuta el agente de llaves de la bóveda sobre un socket Unix
// privado (0600 en carpeta 0700). Bloquea la llave en RAM y se cierra al
// expirar o recibir «clear».
func ServeAgent(sock string) error {
	if err := os.MkdirAll(filepath.Dir(sock), 0o700); err != nil {
		return err
	}
	if c, err := net.Dial("unix", sock); err == nil {
		_ = c.Close()
		return errors.New("ya hay un agente ejecutándose")
	}
	_ = os.Remove(sock)
	old := unix.Umask(0o177)
	ln, err := net.Listen("unix", sock)
	unix.Umask(old)
	if err != nil {
		return err
	}
	defer os.Remove(sock)
	_ = os.Chmod(sock, 0o600)

	s := &agentServer{ln: ln, uid: os.Getuid(), done: make(chan struct{})}
	go s.reaper()
	for {
		conn, err := ln.Accept()
		if err != nil {
			select {
			case <-s.done:
				return nil
			default:
				return err
			}
		}
		uc, ok := conn.(*net.UnixConn)
		if !ok {
			_ = conn.Close()
			continue
		}
		go s.handle(uc)
	}
}

type agentServer struct {
	ln   net.Listener
	uid  int
	done chan struct{}
	once sync.Once

	mu      sync.Mutex
	key     []byte
	expires time.Time
}

func (s *agentServer) stop() {
	s.once.Do(func() {
		s.mu.Lock()
		s.wipeLocked()
		s.mu.Unlock()
		close(s.done)
		_ = s.ln.Close()
	})
}

func (s *agentServer) wipeLocked() {
	if s.key != nil {
		wipe(s.key)
		_ = unix.Munlock(s.key)
		s.key = nil
	}
}

// reaper borra la llave al expirar y termina el proceso; también sale si nunca
// recibe llave durante un minuto.
func (s *agentServer) reaper() {
	started := time.Now()
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-s.done:
			return
		case <-t.C:
			s.mu.Lock()
			expired := s.key != nil && time.Now().After(s.expires)
			empty := s.key == nil && time.Since(started) > time.Minute
			s.mu.Unlock()
			if expired || empty {
				s.stop()
				return
			}
		}
	}
}

func (s *agentServer) handle(conn *net.UnixConn) {
	defer conn.Close()
	if !s.peerAllowed(conn) {
		return
	}
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	var req request
	if err := json.NewDecoder(bufio.NewReader(conn)).Decode(&req); err != nil {
		return
	}
	resp := s.dispatch(req)
	_ = json.NewEncoder(conn).Encode(resp)
	if req.Op == "clear" {
		go s.stop()
	}
}

func (s *agentServer) peerAllowed(conn *net.UnixConn) bool {
	uid, ok := peerUID(conn)
	return ok && uid == s.uid
}

func (s *agentServer) dispatch(req request) response {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch req.Op {
	case "get":
		if s.key == nil || time.Now().After(s.expires) {
			return response{Err: "locked"}
		}
		return response{OK: true, Key: s.key, ExpiresAt: s.expires.Unix()}
	case "put":
		if len(req.Key) == 0 {
			return response{Err: "llave vacía"}
		}
		s.wipeLocked()
		s.key = append([]byte(nil), req.Key...)
		_ = unix.Mlock(s.key)
		ttl := time.Duration(req.TTL) * time.Second
		if ttl <= 0 {
			ttl = DefaultTTL
		}
		s.expires = time.Now().Add(ttl)
		return response{OK: true, ExpiresAt: s.expires.Unix()}
	case "status":
		if s.key == nil || time.Now().After(s.expires) {
			return response{Err: "locked"}
		}
		return response{OK: true, ExpiresAt: s.expires.Unix()}
	case "clear":
		s.wipeLocked()
		return response{OK: true}
	}
	return response{Err: "operación desconocida"}
}

// AgentClient habla con el agente local de la bóveda e implementa KeyCache.
type AgentClient struct {
	Sock string
	Exe  string
}

func (c *AgentClient) call(req request) (response, error) {
	if c.Sock == "" {
		return response{}, ErrAgentUnavailable
	}
	conn, err := net.DialTimeout("unix", c.Sock, time.Second)
	if err != nil {
		return response{}, ErrAgentUnavailable
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	if err := json.NewEncoder(conn).Encode(req); err != nil {
		return response{}, err
	}
	var resp response
	if err := json.NewDecoder(conn).Decode(&resp); err != nil {
		return response{}, err
	}
	if !resp.OK {
		return resp, errors.New(resp.Err)
	}
	return resp, nil
}

// Get pide la llave al agente.
func (c *AgentClient) Get() ([]byte, error) {
	resp, err := c.call(request{Op: "get"})
	if err != nil {
		return nil, err
	}
	return resp.Key, nil
}

// Put guarda la llave en el agente con el TTL dado; si no corre, lo lanza.
func (c *AgentClient) Put(key []byte, ttl time.Duration) error {
	secs := int64(ttl.Seconds())
	if secs < 1 {
		secs = 1
	}
	req := request{Op: "put", Key: key, TTL: secs}
	if _, err := c.call(req); err == nil {
		return nil
	} else if !errors.Is(err, ErrAgentUnavailable) {
		return err
	}
	if err := c.spawn(); err != nil {
		return ErrAgentUnavailable
	}
	_, err := c.call(req)
	return err
}

// Clear borra la llave del agente y le pide terminar.
func (c *AgentClient) Clear() error {
	_, err := c.call(request{Op: "clear"})
	if errors.Is(err, ErrAgentUnavailable) {
		return nil
	}
	return err
}

// Status devuelve cuándo expira la llave del agente.
func (c *AgentClient) Status() (time.Time, error) {
	resp, err := c.call(request{Op: "status"})
	if err != nil {
		return time.Time{}, err
	}
	return time.Unix(resp.ExpiresAt, 0), nil
}

func (c *AgentClient) spawn() error {
	if c.Exe == "" {
		return ErrAgentUnavailable
	}
	devnull, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer devnull.Close()
	cmd := exec.Command(c.Exe, "vault", "_agent")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = devnull, devnull, devnull
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("no se pudo iniciar el agente: %w", err)
	}
	_ = cmd.Process.Release()
	for range 40 {
		if conn, err := net.Dial("unix", c.Sock); err == nil {
			_ = conn.Close()
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return ErrAgentUnavailable
}

var _ KeyCache = (*AgentClient)(nil)
