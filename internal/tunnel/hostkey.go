// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package tunnel

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// globalKnownHosts es la lista de servidores conocidos de todo el equipo.
const globalKnownHosts = "/etc/ssh/ssh_known_hosts"

// HostKeyError es un servidor SSH cuya llave no se puede verificar: es
// nuevo (no está en known_hosts) o su llave cambió. Nunca se conecta a un
// servidor así sin que el usuario lo decida.
type HostKeyError struct {
	// Address es el servidor tal como se verificó (host:puerto).
	Address string
	// Key es la llave que presentó el servidor.
	Key ssh.PublicKey
	// File es el known_hosts donde se agregaría al confiar en él.
	File string
	// Changed: el servidor ya era conocido con otra llave. Puede ser una
	// reinstalación o alguien haciéndose pasar por él; no se ofrece confiar.
	Changed bool
}

// Fingerprint es la huella SHA256 de la llave, como la muestra el servidor.
func (e *HostKeyError) Fingerprint() string { return ssh.FingerprintSHA256(e.Key) }

// KeyType es el tipo de la llave (ssh-ed25519, ecdsa-sha2-nistp256…).
func (e *HostKeyError) KeyType() string { return e.Key.Type() }

func (e *HostKeyError) Error() string {
	if e.Changed {
		return fmt.Sprintf("¡la llave del servidor SSH %s cambió! (%s %s); puede ser una reinstalación o alguien haciéndose pasar por él: verifícalo con quien administra el servidor y quita la línea vieja de %s",
			e.Address, e.KeyType(), e.Fingerprint(), e.File)
	}
	return fmt.Sprintf("el servidor SSH %s no es conocido (%s %s)", e.Address, e.KeyType(), e.Fingerprint())
}

// Trust agrega la llave del servidor a su known_hosts, para que las próximas
// conexiones lo reconozcan. Se niega si la llave cambió.
func (e *HostKeyError) Trust() error {
	if e.Changed {
		return errors.New("la llave del servidor cambió: no se puede confiar desde sqlark")
	}
	return AddKnownHost(e.File, e.Address, e.Key)
}

// AddKnownHost agrega address con su llave al archivo known_hosts (lo crea
// con permisos 600 si no existe).
func AddKnownHost(file, address string, key ssh.PublicKey) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	line := knownhosts.Line([]string{knownhosts.Normalize(address)}, key)
	// Si el archivo no termina en salto de línea, se agrega uno antes.
	prefix := ""
	if st, err := f.Stat(); err == nil && st.Size() > 0 {
		if last, err := readLastByte(file); err == nil && last != '\n' {
			prefix = "\n"
		}
	}
	if _, err := f.WriteString(prefix + line + "\n"); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

func readLastByte(file string) (byte, error) {
	f, err := os.Open(file)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return 0, err
	}
	b := make([]byte, 1)
	_, err = f.ReadAt(b, st.Size()-1)
	return b[0], err
}

// hostKeys verifica la llave del servidor con el known_hosts del usuario y
// el del equipo. Devuelve la verificación y los algoritmos de llave a pedir
// al servidor: si ya se conoce una llave suya, se pide de ese tipo, así un
// servidor con varias llaves no parece haber cambiado.
func hostKeys(userFile, address string) (ssh.HostKeyCallback, []string, error) {
	var files []string
	for _, f := range []string{userFile, globalKnownHosts} {
		if _, err := os.Stat(f); err == nil {
			files = append(files, f)
		}
	}
	check := func(string, net.Addr, ssh.PublicKey) error { return &knownhosts.KeyError{} }
	if len(files) > 0 {
		cb, err := knownhosts.New(files...)
		if err != nil {
			return nil, nil, fmt.Errorf("no se pudo leer known_hosts: %w", err)
		}
		check = cb
	}
	callback := func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		err := check(hostname, remote, key)
		if ke, ok := errors.AsType[*knownhosts.KeyError](err); ok {
			return &HostKeyError{Address: hostname, Key: key, File: userFile, Changed: len(ke.Want) > 0}
		}
		return err
	}
	return callback, knownAlgorithms(check, address), nil
}

// knownAlgorithms pregunta a la verificación qué llaves conoce de address
// (se le da una llave al azar: el error trae las conocidas) y devuelve los
// algoritmos que las aceptan, o nil si no conoce ninguna.
func knownAlgorithms(check ssh.HostKeyCallback, address string) []string {
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil
	}
	probe, err := ssh.NewPublicKey(pub)
	if err != nil {
		return nil
	}
	ke, ok := errors.AsType[*knownhosts.KeyError](check(address, fakeAddr(address), probe))
	if !ok {
		return nil
	}
	var algos []string
	for _, k := range ke.Want {
		for _, a := range algorithmsFor(k.Key.Type()) {
			if !slices.Contains(algos, a) {
				algos = append(algos, a)
			}
		}
	}
	return algos
}

// algorithmsFor da los algoritmos de firma con que un servidor puede
// presentar una llave del tipo t.
func algorithmsFor(t string) []string {
	switch t {
	case ssh.KeyAlgoRSA:
		return []string{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256, ssh.KeyAlgoRSA}
	case ssh.CertAlgoRSAv01:
		return []string{ssh.CertAlgoRSASHA512v01, ssh.CertAlgoRSASHA256v01, ssh.CertAlgoRSAv01}
	}
	return []string{t}
}

// fakeAddr es la dirección de red de address, para la verificación (solo
// se usa si address es una IP).
func fakeAddr(address string) net.Addr {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		host = address
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	if ip == nil {
		ip = net.IPv4zero
	}
	return &net.TCPAddr{IP: ip}
}
