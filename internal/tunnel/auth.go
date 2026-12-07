// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package tunnel

import (
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

// defaultKeys son las llaves que se prueban si no se indica ninguna, en el
// orden del cliente SSH.
var defaultKeys = []string{"id_ed25519", "id_ecdsa", "id_rsa"}

// errNoSecret: el servidor pidió contraseña (o la llave está cifrada) y la
// conexión no tiene una.
var errNoSecret = errors.New("el servidor SSH pide contraseña")

// auth reúne cómo se autentica la conexión y qué se aprendió al intentarlo.
type auth struct {
	methods []ssh.AuthMethod
	// encrypted son las llaves cifradas que no se pudieron usar por falta
	// de su frase.
	encrypted []string
	// asked: el servidor pidió contraseña y no había.
	asked bool
	agent net.Conn
}

func (a *auth) close() {
	if a.agent != nil {
		_ = a.agent.Close()
	}
}

// buildAuth arma los métodos: primero las llaves (las indicadas, las del
// agente y las de siempre), luego la contraseña. La frase de una llave
// cifrada es el mismo secreto de la conexión.
func buildAuth(cfg Config, files []keyFile) (*auth, error) {
	a := &auth{}
	var signers []ssh.Signer
	for _, f := range files {
		s, err := loadKey(f.path, cfg)
		switch {
		case errors.Is(err, errEncrypted):
			a.encrypted = append(a.encrypted, f.path)
		case errors.Is(err, os.ErrNotExist) && !f.required:
		case err != nil:
			return nil, err
		default:
			signers = append(signers, s)
		}
	}
	if sock := os.Getenv("SSH_AUTH_SOCK"); sock != "" && !cfg.NoAgent {
		if c, err := net.DialTimeout("unix", sock, 2*time.Second); err == nil {
			a.agent = c
			if list, err := agent.NewClient(c).Signers(); err == nil {
				signers = append(signers, list...)
			}
		}
	}
	if len(signers) > 0 {
		a.methods = append(a.methods, ssh.PublicKeys(signers...))
	}
	if cfg.HasSecret {
		secret := cfg.Secret
		a.methods = append(a.methods,
			ssh.Password(secret),
			ssh.KeyboardInteractive(func(_, _ string, questions []string, _ []bool) ([]string, error) {
				ans := make([]string, len(questions))
				for i := range ans {
					ans[i] = secret
				}
				return ans, nil
			}))
	} else {
		a.methods = append(a.methods,
			ssh.PasswordCallback(func() (string, error) { a.asked = true; return "", errNoSecret }),
			ssh.KeyboardInteractive(func(_, _ string, questions []string, _ []bool) ([]string, error) {
				if len(questions) == 0 {
					return nil, nil
				}
				a.asked = true
				return nil, errNoSecret
			}))
	}
	return a, nil
}

var errEncrypted = errors.New("llave cifrada")

// loadKey lee una llave privada; si está cifrada usa el secreto de la
// conexión como frase.
func loadKey(file string, cfg Config) (ssh.Signer, error) {
	pem, err := os.ReadFile(file)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("no existe la llave %s: %w", file, os.ErrNotExist)
		}
		return nil, fmt.Errorf("no se pudo leer la llave %s: %w", file, unwrapPath(err))
	}
	s, err := ssh.ParsePrivateKey(pem)
	if _, ok := errors.AsType[*ssh.PassphraseMissingError](err); ok {
		if !cfg.HasSecret {
			return nil, errEncrypted
		}
		s, err = ssh.ParsePrivateKeyWithPassphrase(pem, []byte(cfg.Secret))
		if errors.Is(err, x509.IncorrectPasswordError) {
			return nil, &wrongPassphraseError{file: file}
		}
	}
	if err != nil {
		return nil, fmt.Errorf("la llave %s no es válida: %w", file, err)
	}
	return s, nil
}

// wrongPassphraseError: la frase de la llave no es correcta.
type wrongPassphraseError struct{ file string }

func (e *wrongPassphraseError) Error() string {
	return "la frase de la llave " + e.file + " no es correcta"
}

// keyFile es una llave a probar; required: la indicó la conexión, así que
// si falta es error (las del archivo SSH y las de siempre se omiten).
type keyFile struct {
	path     string
	required bool
}

// keyFiles decide qué llaves probar: la indicada en la conexión y las del
// archivo de configuración SSH; si no hay ninguna, las de siempre.
func keyFiles(cfg Config, entry hostEntry, home, host, user string) []keyFile {
	var files []keyFile
	add := func(p string, required bool) {
		p = expandPath(p, home, host, user)
		for _, f := range files {
			if f.path == p {
				return
			}
		}
		files = append(files, keyFile{p, required})
	}
	if cfg.KeyFile != "" {
		add(cfg.KeyFile, true)
	}
	for _, f := range entry.IdentityFiles {
		add(f, false)
	}
	if len(files) > 0 {
		return files
	}
	for _, k := range defaultKeys {
		add(filepath.Join(home, ".ssh", k), false)
	}
	return files
}

func unwrapPath(err error) error {
	if pe, ok := errors.AsType[*os.PathError](err); ok {
		return pe.Err
	}
	return err
}
