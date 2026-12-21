// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// SettingKind es la forma de un ajuste: cómo se muestra y cómo se cambia.
type SettingKind int

// Formas de ajuste.
const (
	KindBool     SettingKind = iota // sí o no: se alterna
	KindChoice                      // una de varias opciones
	KindInt                         // un número entero con rango
	KindDuration                    // una duración con rango («15s», «2m»)
)

// SettingDef describe un ajuste: su clave en config.toml («sección.clave»),
// cómo se llama para la persona, su forma, su rango y cómo se lee y escribe.
// La paleta de comandos y el archivo salen de esta misma lista.
type SettingDef struct {
	Key   string
	Group string
	Title string
	Help  string
	Kind  SettingKind
	// Choices son las opciones de un KindChoice.
	Choices []string
	// Min y Max son el rango de un KindInt (o, en segundos, de un
	// KindDuration). ZeroOK: el cero también vale (apagado).
	Min, Max int
	ZeroOK   bool
	// Env es la variable de entorno que, si está puesta, manda sobre el
	// ajuste.
	Env string
	// Restart: el cambio se nota al volver a abrir sqlark (o al volver a
	// conectar).
	Restart string

	get       func(*Settings) any
	set       func(*Settings, any)
	normalize func(*Settings)
}

// Grupos de ajustes, en el orden en que se muestran.
const (
	GroupData       = "Datos y consola"
	GroupConnection = "Conexión y bóveda"
	GroupAppearance = "Apariencia"
	GroupHistory    = "Historial"
	GroupExit       = "Salir"
)

func intDef(key, group, title, help string, minV, maxV int, zeroOK bool, ptr func(*Settings) *int) SettingDef {
	d := SettingDef{Key: key, Group: group, Title: title, Help: help, Kind: KindInt, Min: minV, Max: maxV, ZeroOK: zeroOK}
	d.get = func(s *Settings) any { return *ptr(s) }
	d.set = func(s *Settings, v any) { *ptr(s) = v.(int) }
	def := *ptr(DefaultSettings())
	d.normalize = func(s *Settings) { *ptr(s) = clampInt(*ptr(s), minV, maxV, zeroOK, def) }
	return d
}

func durDef(key, group, title, help string, minV, maxV time.Duration, zeroOK bool, ptr func(*Settings) *Duration) SettingDef {
	d := SettingDef{Key: key, Group: group, Title: title, Help: help, Kind: KindDuration,
		Min: int(minV / time.Second), Max: int(maxV / time.Second), ZeroOK: zeroOK}
	d.get = func(s *Settings) any { return *ptr(s) }
	d.set = func(s *Settings, v any) { *ptr(s) = v.(Duration) }
	def := *ptr(DefaultSettings())
	d.normalize = func(s *Settings) {
		v := ptr(s)
		switch {
		case *v == 0 && zeroOK:
		case *v <= 0:
			*v = def
		case v.D() < minV:
			*v = Duration(minV)
		case v.D() > maxV:
			*v = Duration(maxV)
		}
	}
	return d
}

func boolDef(key, group, title, help string, ptr func(*Settings) *bool) SettingDef {
	d := SettingDef{Key: key, Group: group, Title: title, Help: help, Kind: KindBool}
	d.get = func(s *Settings) any { return *ptr(s) }
	d.set = func(s *Settings, v any) { *ptr(s) = v.(bool) }
	return d
}

func choiceDef(key, group, title, help string, choices []string, ptr func(*Settings) *string) SettingDef {
	d := SettingDef{Key: key, Group: group, Title: title, Help: help, Kind: KindChoice, Choices: choices}
	d.get = func(s *Settings) any { return *ptr(s) }
	d.set = func(s *Settings, v any) { *ptr(s) = v.(string) }
	d.normalize = func(s *Settings) {
		v := ptr(s)
		*v = strings.ToLower(strings.TrimSpace(*v))
		for _, c := range choices {
			if *v == c {
				return
			}
		}
		*v = choices[0]
	}
	return d
}

func clampInt(v, minV, maxV int, zeroOK bool, def int) int {
	switch {
	case v == 0 && zeroOK:
		return 0
	case v <= 0:
		return def
	case v < minV:
		return minV
	case v > maxV:
		return maxV
	}
	return v
}

// SettingDefs son todos los ajustes, en orden: el de la paleta y el del
// archivo.
var SettingDefs = []SettingDef{
	intDef("data.page_rows", GroupData, "Filas por página",
		"Filas que se leen de una tabla cada vez (10 a 10000).", 10, 10_000, false,
		func(s *Settings) *int { return &s.Data.PageRows }),
	durDef("data.query_timeout", GroupData, "Espera de las consultas",
		"Lo más que se espera al leer o guardar una tabla (1s a 1h).", time.Second, time.Hour, false,
		func(s *Settings) *Duration { return &s.Data.QueryTimeout }),
	durDef("data.preview_timeout", GroupData, "Espera de la vista previa",
		"Lo más que espera la vista previa de una escritura (1s a 1h).", time.Second, time.Hour, false,
		func(s *Settings) *Duration { return &s.Data.PreviewTimeout }),
	durDef("data.auto_refresh", GroupData, "Lectura automática",
		"Cada cuánto se vuelve a leer sola la tabla al frente; 0 la apaga (5s a 1h).", 5*time.Second, time.Hour, true,
		func(s *Settings) *Duration { return &s.Data.AutoRefresh }),
	intDef("data.script_rows", GroupData, "Filas por consulta de un guion",
		"Filas que se guardan de cada consulta al ejecutar varias sentencias (10 a 100000).", 10, 100_000, false,
		func(s *Settings) *int { return &s.Data.ScriptRows }),

	durDef("connection.connect_timeout", GroupConnection, "Espera al conectar",
		"Lo más que se espera al conectar y al listar bases y tablas (1s a 5m).", time.Second, 5*time.Minute, false,
		func(s *Settings) *Duration { return &s.Connection.ConnectTimeout }),
	durDef("connection.ssh_keepalive", GroupConnection, "Verificación del túnel SSH",
		"Cada cuánto se comprueba que el servidor SSH sigue ahí; 0 no lo comprueba (5s a 10m).", 5*time.Second, 10*time.Minute, true,
		func(s *Settings) *Duration { return &s.Connection.SSHKeepalive }),
	durDef("connection.vault_ttl", GroupConnection, "Bóveda abierta",
		"Cuánto queda abierta la bóveda tras escribir la contraseña maestra (1m a 30 días).", time.Minute, 720*time.Hour, false,
		func(s *Settings) *Duration { return &s.Connection.VaultTTL }),

	choiceDef("appearance.theme", GroupAppearance, "Tema",
		"auto sigue el fondo de la terminal; oscuro o claro lo fijan.", []string{ThemeAuto, ThemeDark, ThemeLight},
		func(s *Settings) *string { return &s.Appearance.Theme }),
	boolDef("appearance.splash", GroupAppearance, "Pantalla de arranque",
		"Muestra la animación al abrir sqlark.",
		func(s *Settings) *bool { return &s.Appearance.Splash }),
	boolDef("appearance.animations", GroupAppearance, "Animaciones",
		"Transiciones entre pantallas, brillos y deslizamientos; apagadas, todo cambia de golpe.",
		func(s *Settings) *bool { return &s.Appearance.Animations }),
	intDef("appearance.sidebar_width", GroupAppearance, "Ancho del panel de tablas",
		"Columnas del panel de tablas; 0 usa el predeterminado (16 a 80). También se cambia arrastrando su borde.", 16, 80, true,
		func(s *Settings) *int { return &s.Appearance.SidebarWidth }),

	boolDef("history.enabled", GroupHistory, "Guardar el historial",
		"Guarda las sentencias que ejecutas en la consola, por conexión y base.",
		func(s *Settings) *bool { return &s.History.Enabled }),
	intDef("history.limit", GroupHistory, "Tamaño del historial",
		"Sentencias distintas que se conservan; las más viejas se borran (100 a 100000).", 100, 100_000, false,
		func(s *Settings) *int { return &s.History.Limit }),

	choiceDef("exit.quit_space", GroupExit, "Salir sin preguntar",
		"Lo que hace la tecla de salir sin preguntar con el espacio de trabajo: descartar o guardar.",
		[]string{QuitDiscardSpace, QuitSaveSpace},
		func(s *Settings) *string { return &s.Exit.QuitSpace }),
}

func init() {
	for i := range SettingDefs {
		d := &SettingDefs[i]
		switch d.Key {
		case "connection.vault_ttl":
			d.Env = "SQLARK_VAULT_TTL"
			d.Restart = "se aplica la próxima vez que abras la bóveda"
		case "appearance.splash":
			d.Env = "SQLARK_NO_SPLASH"
		case "connection.ssh_keepalive":
			d.Restart = "se aplica a los túneles que se abran desde ahora"
		}
	}
}

// SettingDefByKey busca un ajuste por su clave.
func SettingDefByKey(key string) (SettingDef, bool) {
	for _, d := range SettingDefs {
		if d.Key == key {
			return d, true
		}
	}
	return SettingDef{}, false
}

// Value es el valor del ajuste escrito para la persona: «200», «15s»,
// «sí», «oscuro»; un cero que apaga es «apagado».
func (d SettingDef) Value(s *Settings) string {
	switch v := d.get(s).(type) {
	case bool:
		if v {
			return "sí"
		}
		return "no"
	case int:
		if v == 0 && d.ZeroOK {
			return "predeterminado"
		}
		return strconv.Itoa(v)
	case Duration:
		if v == 0 && d.ZeroOK {
			return "apagado"
		}
		return v.String()
	case string:
		return v
	}
	return ""
}

// Raw es el valor como se escribe al editarlo.
func (d SettingDef) Raw(s *Settings) string {
	switch v := d.get(s).(type) {
	case int:
		return strconv.Itoa(v)
	case Duration:
		return v.String()
	}
	return d.Value(s)
}

func (d SettingDef) tomlValue(s *Settings) string {
	switch v := d.get(s).(type) {
	case bool:
		return strconv.FormatBool(v)
	case int:
		return strconv.Itoa(v)
	case Duration:
		return strconv.Quote(v.String())
	case string:
		return strconv.Quote(v)
	}
	return `""`
}

// Toggle alterna un sí/no o pasa a la siguiente opción.
func (d SettingDef) Toggle(s *Settings) {
	switch d.Kind {
	case KindBool:
		d.set(s, !d.get(s).(bool))
	case KindChoice:
		cur := d.get(s).(string)
		next := d.Choices[0]
		for i, c := range d.Choices {
			if c == cur {
				next = d.Choices[(i+1)%len(d.Choices)]
			}
		}
		d.set(s, next)
	}
}

// Set cambia el ajuste a partir de lo que escribió la persona. Rechaza lo
// que está fuera de rango (en lugar de ajustarlo en silencio, como al leer
// el archivo), para que se sepa qué valores caben.
func (d SettingDef) Set(s *Settings, text string) error {
	text = strings.TrimSpace(text)
	switch d.Kind {
	case KindBool:
		switch strings.ToLower(text) {
		case "sí", "si", "s", "true", "1", "yes", "y":
			d.set(s, true)
		case "no", "n", "false", "0":
			d.set(s, false)
		default:
			return errors.New("escribe sí o no")
		}
	case KindChoice:
		t := strings.ToLower(text)
		for _, c := range d.Choices {
			if c == t {
				d.set(s, c)
				return nil
			}
		}
		return fmt.Errorf("las opciones son %s", strings.Join(d.Choices, ", "))
	case KindInt:
		n, err := strconv.Atoi(strings.ReplaceAll(strings.ReplaceAll(text, "_", ""), " ", ""))
		if err != nil {
			return errors.New("escribe un número entero")
		}
		if err := d.inRange(n, strconv.Itoa(d.Min), strconv.Itoa(d.Max)); err != nil {
			return err
		}
		d.set(s, n)
	case KindDuration:
		v, err := ParseDuration(text)
		if err != nil {
			return err
		}
		if v%time.Second != 0 {
			return errors.New("usa segundos enteros, por ejemplo 15s o 1m30s")
		}
		minS, maxS := Duration(time.Duration(d.Min)*time.Second), Duration(time.Duration(d.Max)*time.Second)
		if err := d.inRange(int(v/time.Second), minS.String(), maxS.String()); err != nil {
			return err
		}
		d.set(s, Duration(v))
	}
	return nil
}

func (d SettingDef) inRange(n int, minS, maxS string) error {
	if n == 0 && d.ZeroOK {
		return nil
	}
	if n < d.Min || n > d.Max {
		if d.ZeroOK {
			return fmt.Errorf("debe estar entre %s y %s, o 0", minS, maxS)
		}
		return fmt.Errorf("debe estar entre %s y %s", minS, maxS)
	}
	return nil
}

// Overridden dice si una variable de entorno manda sobre el ajuste en esta
// sesión (y cuál).
func (d SettingDef) Overridden() (string, bool) {
	if d.Env == "" || os.Getenv(d.Env) == "" {
		return "", false
	}
	return d.Env, true
}
