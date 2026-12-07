// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package tunnel

import (
	"bufio"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

// hostEntry son los datos de un servidor según la configuración del cliente
// SSH del usuario (~/.ssh/config): así un alias como «prod» sirve tal cual.
type hostEntry struct {
	HostName      string
	User          string
	Port          int
	IdentityFiles []string
}

// lookupHost lee el archivo de configuración SSH y devuelve lo que aplica a
// alias. Sigue la regla del cliente SSH: para cada dato gana el primer valor
// encontrado; las llaves (IdentityFile) se acumulan. Entiende Host con
// comodines (*, ?) y negaciones (!); los bloques Match se ignoran. Si el
// archivo no existe o no se puede leer, no hay datos.
func lookupHost(file, alias string) hostEntry {
	var e hostEntry
	f, err := os.Open(file)
	if err != nil {
		return e
	}
	defer f.Close()
	active := true // antes del primer Host todo aplica
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		key, val := splitConfigLine(sc.Text())
		if key == "" {
			continue
		}
		switch key {
		case "host":
			active = hostMatches(strings.Fields(val), alias)
			continue
		case "match":
			active = false
			continue
		}
		if !active {
			continue
		}
		val = unquote(val)
		switch key {
		case "hostname":
			if e.HostName == "" {
				e.HostName = val
			}
		case "user":
			if e.User == "" {
				e.User = val
			}
		case "port":
			if p, err := strconv.Atoi(val); err == nil && e.Port == 0 && p > 0 && p < 65536 {
				e.Port = p
			}
		case "identityfile":
			e.IdentityFiles = append(e.IdentityFiles, val)
		}
	}
	return e
}

// splitConfigLine separa «Clave valor» o «Clave=valor» (clave en minúsculas);
// las líneas vacías y los comentarios dan clave vacía.
func splitConfigLine(line string) (string, string) {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return "", ""
	}
	i := strings.IndexAny(line, " \t=")
	if i < 0 {
		return strings.ToLower(line), ""
	}
	key := strings.ToLower(line[:i])
	val := strings.TrimSpace(line[i:])
	val = strings.TrimSpace(strings.TrimPrefix(val, "="))
	return key, val
}

func unquote(s string) string {
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		return s[1 : len(s)-1]
	}
	return s
}

// hostMatches aplica los patrones de una línea Host: alguno debe coincidir
// y ninguno negado.
func hostMatches(patterns []string, alias string) bool {
	alias = strings.ToLower(alias)
	matched := false
	for _, p := range patterns {
		neg := strings.HasPrefix(p, "!")
		p = strings.ToLower(strings.TrimPrefix(p, "!"))
		ok, err := path.Match(p, alias)
		if err != nil || !ok {
			continue
		}
		if neg {
			return false
		}
		matched = true
	}
	return matched
}

// expandPath resuelve «~» y los comodines de ruta del cliente SSH (%d carpeta
// del usuario, %u usuario local, %h servidor, %r usuario remoto, %% un %).
func expandPath(p, home, host, remoteUser string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		p = filepath.Join(home, strings.TrimPrefix(p, "~"))
	}
	if !strings.Contains(p, "%") {
		return p
	}
	var b strings.Builder
	for i := 0; i < len(p); i++ {
		if p[i] != '%' || i+1 == len(p) {
			b.WriteByte(p[i])
			continue
		}
		i++
		switch p[i] {
		case 'd':
			b.WriteString(home)
		case 'u':
			b.WriteString(localUser())
		case 'h':
			b.WriteString(host)
		case 'r':
			b.WriteString(remoteUser)
		case '%':
			b.WriteByte('%')
		default:
			b.WriteByte('%')
			b.WriteByte(p[i])
		}
	}
	return b.String()
}

// localUser es el usuario del sistema (el usuario SSH cuando no se indica).
func localUser() string {
	for _, k := range []string{"USER", "LOGNAME", "USERNAME"} {
		if v := os.Getenv(k); v != "" {
			return v
		}
	}
	return ""
}
