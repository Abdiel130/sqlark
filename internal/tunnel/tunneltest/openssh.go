// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package tunneltest

import (
	"bytes"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

// OpenSSH es un servidor SSH real (el sshd del sistema) corriendo con el
// usuario actual en un puerto libre, solo con llave.
type OpenSSH struct {
	Port int
	// User es el usuario con que se entra (el del sistema).
	User string
	// Key es la llave privada autorizada.
	Key string
	// HostKey es la llave del servidor.
	HostKey ssh.PublicKey

	t    testing.TB
	bin  string
	conf string
	cmd  *exec.Cmd
}

// Addr es 127.0.0.1:puerto.
func (o *OpenSSH) Addr() string { return "127.0.0.1:" + strconv.Itoa(o.Port) }

// StartOpenSSH arranca el sshd del sistema. Si no está instalado, la prueba
// se salta. Se detiene al terminar la prueba.
func StartOpenSSH(t testing.TB) *OpenSSH {
	t.Helper()
	sshd, err := exec.LookPath("sshd")
	if err != nil {
		sshd = "/usr/sbin/sshd"
		if _, err := os.Stat(sshd); err != nil {
			t.Skip("no hay sshd en el sistema")
		}
	}
	dir := t.TempDir()
	hostKey := filepath.Join(dir, "host_ed25519")
	userKey := filepath.Join(dir, "user_ed25519")
	for _, k := range []string{hostKey, userKey} {
		if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", k).CombinedOutput(); err != nil {
			t.Skipf("no se pudo crear una llave con ssh-keygen: %v %s", err, out)
		}
	}
	pub, err := os.ReadFile(userKey + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "authorized_keys"), pub, 0o600); err != nil {
		t.Fatal(err)
	}
	hostPub, err := os.ReadFile(hostKey + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	hk, _, _, _, err := ssh.ParseAuthorizedKey(hostPub)
	if err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	_ = l.Close()
	conf := fmt.Sprintf(`Port %d
ListenAddress 127.0.0.1
HostKey %s
PidFile %s
AuthorizedKeysFile %s
PubkeyAuthentication yes
PasswordAuthentication no
KbdInteractiveAuthentication no
UsePAM no
StrictModes no
AllowTcpForwarding yes
AllowStreamLocalForwarding yes
LogLevel ERROR
`, port, hostKey, filepath.Join(dir, "sshd.pid"), filepath.Join(dir, "authorized_keys"))
	cfgFile := filepath.Join(dir, "sshd_config")
	if err := os.WriteFile(cfgFile, []byte(conf), 0o600); err != nil {
		t.Fatal(err)
	}
	user := os.Getenv("USER")
	if user == "" {
		out, _ := exec.Command("id", "-un").Output()
		user = string(bytes.TrimSpace(out))
	}
	o := &OpenSSH{Port: port, User: user, Key: userKey, HostKey: hk, t: t, bin: sshd, conf: cfgFile}
	if err := o.start(); err != nil {
		t.Skip(err.Error())
	}
	t.Cleanup(o.Stop)
	return o
}

func (o *OpenSSH) start() error {
	logFile := o.conf + ".log"
	cmd := exec.Command(o.bin, "-D", "-E", logFile, "-f", o.conf)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("no se pudo arrancar sshd: %w", err)
	}
	o.cmd = cmd
	deadline := time.Now().Add(5 * time.Second)
	for {
		c, err := net.DialTimeout("tcp", o.Addr(), 200*time.Millisecond)
		if err == nil {
			_ = c.Close()
			return nil
		}
		if time.Now().After(deadline) {
			msg, _ := os.ReadFile(logFile)
			return fmt.Errorf("sshd no arrancó: %s", msg)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// Stop detiene sshd y corta las conexiones que atiende.
func (o *OpenSSH) Stop() {
	if o.cmd == nil {
		return
	}
	// sshd atiende cada conexión en procesos hijos: se corta todo el árbol.
	killTree(o.cmd.Process.Pid)
	_ = o.cmd.Wait()
	o.cmd = nil
}

// Restart detiene sshd (cortando las conexiones) y lo vuelve a arrancar en
// el mismo puerto, como un servidor que se reinicia.
func (o *OpenSSH) Restart() {
	o.t.Helper()
	o.Stop()
	if err := o.start(); err != nil {
		o.t.Fatal(err)
	}
}

// killTree mata un proceso y todos sus descendientes.
func killTree(pid int) {
	out, _ := exec.Command("pgrep", "-P", strconv.Itoa(pid)).Output()
	for _, f := range bytes.Fields(out) {
		if child, err := strconv.Atoi(string(f)); err == nil {
			killTree(child)
		}
	}
	if p, err := os.FindProcess(pid); err == nil {
		_ = p.Kill()
	}
}
