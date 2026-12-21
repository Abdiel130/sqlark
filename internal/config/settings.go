// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package config

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/BurntSushi/toml"
)

// Ajustes de sqlark (config.toml, en la carpeta de configuración): lo que
// antes estaba fijo en el código y ahora se cambia desde la paleta de
// comandos o a mano en el archivo. A diferencia de prefs.toml (ayuda que
// sqlark anota sola), aquí está lo que decide la persona: si el archivo
// falta se usan los valores por omisión y, si tiene un valor fuera de rango,
// ese valor se ajusta al límite más cercano.

// Temas posibles.
const (
	ThemeAuto  = "auto"   // según el fondo de la terminal
	ThemeDark  = "oscuro" // siempre la variante oscura
	ThemeLight = "claro"  // siempre la variante clara
)

// Qué hace la tecla de salir sin preguntar (ctrl+q) con el espacio de
// trabajo de la base.
const (
	QuitDiscardSpace = "descartar"
	QuitSaveSpace    = "guardar"
)

// Duration es una duración que se escribe como texto («15s», «1m», «8h»).
type Duration time.Duration

// D devuelve la duración de Go.
func (d Duration) D() time.Duration { return time.Duration(d) }

// String la escribe corta: 15s, 1m, 1m30s, 8h; cero es «0».
func (d Duration) String() string {
	t := time.Duration(d)
	if t == 0 {
		return "0"
	}
	s := t.String()
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	if strings.HasSuffix(s, "h0m") {
		s = strings.TrimSuffix(s, "0m")
	}
	return s
}

// MarshalText escribe la duración como texto.
func (d Duration) MarshalText() ([]byte, error) { return []byte(d.String()), nil }

// UnmarshalText lee «15s», «1m30s», «8h» o «0».
func (d *Duration) UnmarshalText(b []byte) error {
	v, err := ParseDuration(string(b))
	if err != nil {
		return err
	}
	*d = Duration(v)
	return nil
}

// ParseDuration lee una duración como la escribe la persona: «15s», «2m»,
// «1h30m», «0». También acepta un número solo, que se toma como segundos.
func ParseDuration(s string) (time.Duration, error) {
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "" {
		return 0, errors.New("escribe una duración, por ejemplo 15s, 2m o 1h")
	}
	if n, err := strconv.Atoi(s); err == nil {
		return time.Duration(n) * time.Second, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, fmt.Errorf("%q no es una duración: usa por ejemplo 15s, 2m o 1h", s)
	}
	if d < 0 {
		return 0, errors.New("la duración no puede ser negativa")
	}
	return d, nil
}

// Settings son los ajustes de sqlark.
type Settings struct {
	Data       DataSettings       `toml:"data"`
	Connection ConnectionSettings `toml:"connection"`
	Appearance AppearanceSettings `toml:"appearance"`
	History    HistorySettings    `toml:"history"`
	Exit       ExitSettings       `toml:"exit"`
}

// DataSettings son los ajustes de datos y de la consola SQL.
type DataSettings struct {
	// PageRows son las filas que se leen de una tabla por página.
	PageRows int `toml:"page_rows"`
	// QueryTimeout es lo más que se espera una lectura o un guardado.
	QueryTimeout Duration `toml:"query_timeout"`
	// PreviewTimeout es lo más que espera la vista previa de una escritura.
	PreviewTimeout Duration `toml:"preview_timeout"`
	// AutoRefresh es cada cuánto se vuelve a leer sola la tabla al frente
	// (0: nunca).
	AutoRefresh Duration `toml:"auto_refresh"`
	// ScriptRows son las filas que se guardan de cada consulta de un guion.
	ScriptRows int `toml:"script_rows"`
}

// ConnectionSettings son los ajustes de conexión y de la bóveda.
type ConnectionSettings struct {
	// ConnectTimeout es lo más que se espera al conectar y listar.
	ConnectTimeout Duration `toml:"connect_timeout"`
	// SSHKeepalive es cada cuánto se verifica el servidor de un túnel SSH
	// (0: nunca).
	SSHKeepalive Duration `toml:"ssh_keepalive"`
	// VaultTTL es cuánto queda abierta la bóveda tras la contraseña maestra.
	VaultTTL Duration `toml:"vault_ttl"`
}

// AppearanceSettings son los ajustes de apariencia.
type AppearanceSettings struct {
	// Theme es auto, oscuro o claro.
	Theme string `toml:"theme"`
	// Splash muestra la pantalla de arranque.
	Splash bool `toml:"splash"`
	// Animations enciende las transiciones y brillos de la interfaz.
	Animations bool `toml:"animations"`
	// SidebarWidth es el ancho del panel de tablas (0: el predeterminado).
	SidebarWidth int `toml:"sidebar_width"`
}

// HistorySettings son los ajustes del historial de consultas.
type HistorySettings struct {
	// Enabled guarda las sentencias que se ejecutan en la consola.
	Enabled bool `toml:"enabled"`
	// Limit son las sentencias distintas que se conservan.
	Limit int `toml:"limit"`
}

// ExitSettings son los ajustes de salir.
type ExitSettings struct {
	// QuitSpace es lo que hace la tecla de salir sin preguntar con el
	// espacio de trabajo: descartar o guardar.
	QuitSpace string `toml:"quit_space"`
}

// Valores por omisión.
const (
	DefaultPageRows       = 200
	DefaultQueryTimeout   = 15 * time.Second
	DefaultPreviewTimeout = 60 * time.Second
	DefaultAutoRefresh    = time.Minute
	DefaultScriptRows     = 1000
	DefaultConnectTimeout = 10 * time.Second
	DefaultSSHKeepalive   = 15 * time.Second
	DefaultHistoryLimit   = 5000
)

// DefaultSettings devuelve los ajustes por omisión.
func DefaultSettings() *Settings {
	return &Settings{
		Data: DataSettings{
			PageRows:       DefaultPageRows,
			QueryTimeout:   Duration(DefaultQueryTimeout),
			PreviewTimeout: Duration(DefaultPreviewTimeout),
			AutoRefresh:    Duration(DefaultAutoRefresh),
			ScriptRows:     DefaultScriptRows,
		},
		Connection: ConnectionSettings{
			ConnectTimeout: Duration(DefaultConnectTimeout),
			SSHKeepalive:   Duration(DefaultSSHKeepalive),
			VaultTTL:       Duration(DefaultVaultTTL),
		},
		Appearance: AppearanceSettings{Theme: ThemeAuto, Splash: true, Animations: true},
		History:    HistorySettings{Enabled: true, Limit: DefaultHistoryLimit},
		Exit:       ExitSettings{QuitSpace: QuitDiscardSpace},
	}
}

// Clone devuelve una copia.
func (s *Settings) Clone() *Settings {
	c := *s
	return &c
}

// Normalize deja cada valor dentro de su rango y los textos en un valor
// conocido.
func (s *Settings) Normalize() {
	for _, d := range SettingDefs {
		if d.normalize != nil {
			d.normalize(s)
		}
	}
}

// SettingsStore lee y guarda los ajustes.
type SettingsStore interface {
	LoadSettings() (*Settings, error)
	SaveSettings(*Settings) error
}

// FileSettings guarda los ajustes en config.toml.
type FileSettings struct {
	path string
	mu   sync.Mutex
}

// SettingsPath devuelve la ruta de config.toml.
func SettingsPath() (string, error) {
	d, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "config.toml"), nil
}

// OpenSettings usa $XDG_CONFIG_HOME/sqlark/config.toml.
func OpenSettings() (*FileSettings, error) {
	p, err := SettingsPath()
	if err != nil {
		return nil, err
	}
	return NewFileSettings(p), nil
}

// NewFileSettings usa una ruta concreta.
func NewFileSettings(path string) *FileSettings { return &FileSettings{path: path} }

// Path es la ruta del archivo.
func (s *FileSettings) Path() string { return s.path }

// Exists dice si el archivo ya existe.
func (s *FileSettings) Exists() bool {
	_, err := os.Stat(s.path)
	return err == nil
}

// LoadSettings lee el archivo sobre los valores por omisión: lo que falta
// queda por omisión. Si el archivo está dañado devuelve los valores por
// omisión y el error, para avisar sin impedir abrir sqlark.
func (s *FileSettings) LoadSettings() (*Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := DefaultSettings()
	data, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return st, err
	}
	if _, err := toml.Decode(string(data), st); err != nil {
		return DefaultSettings(), fmt.Errorf("%s: %w%s", AbbrevHome(s.path), err, keepDamaged(s.path, data))
	}
	st.Normalize()
	return st, nil
}

// SaveSettings guarda de forma atómica, con cada ajuste comentado.
func (s *FileSettings) SaveSettings(st *Settings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return WriteFileAtomic(s.path, EncodeSettings(st), 0o600)
}

// EncodeSettings escribe los ajustes como TOML, con un comentario por ajuste.
func EncodeSettings(st *Settings) []byte {
	var b bytes.Buffer
	b.WriteString("# Ajustes de sqlark. Se cambian desde la paleta de comandos (F1) o aquí.\n")
	b.WriteString("# Lo que falte o esté fuera de rango toma su valor por omisión o el límite.\n")
	section := ""
	for _, d := range SettingDefs {
		sec, key, _ := strings.Cut(d.Key, ".")
		if sec != section {
			section = sec
			b.WriteString("\n[" + sec + "]\n")
		}
		b.WriteString("# " + d.Title + ". " + d.Help + "\n")
		b.WriteString(key + " = " + d.tomlValue(st) + "\n")
	}
	return b.Bytes()
}

// MemorySettings guarda los ajustes en memoria (demostración y pruebas).
type MemorySettings struct {
	mu sync.Mutex
	st *Settings
}

// NewMemorySettings crea un almacén en memoria con los valores por omisión.
func NewMemorySettings() *MemorySettings { return &MemorySettings{} }

// LoadSettings devuelve una copia de lo guardado.
func (s *MemorySettings) LoadSettings() (*Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.st == nil {
		return DefaultSettings(), nil
	}
	return s.st.Clone(), nil
}

// SaveSettings guarda una copia.
func (s *MemorySettings) SaveSettings(st *Settings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.st = st.Clone()
	return nil
}

var (
	_ SettingsStore = (*FileSettings)(nil)
	_ SettingsStore = (*MemorySettings)(nil)
)

// MigratePrefs pasa a los ajustes lo que antes vivía en prefs.toml (el
// tiempo de la bóveda y el ancho del panel) y lo quita de ahí. Devuelve true
// si movió algo: entonces hay que guardar los dos archivos.
func MigratePrefs(st *Settings, p *Prefs) bool {
	if p == nil {
		return false
	}
	moved := false
	if p.VaultTTL != "" {
		if d, err := time.ParseDuration(p.VaultTTL); err == nil && d > 0 {
			st.Connection.VaultTTL = Duration(d)
		}
		p.VaultTTL = ""
		moved = true
	}
	if p.SidebarWidth != 0 {
		st.Appearance.SidebarWidth = p.SidebarWidth
		p.SidebarWidth = 0
		moved = true
	}
	if moved {
		st.Normalize()
	}
	return moved
}

// LoadSettingsMigrating lee los ajustes y, si prefs.toml todavía tiene
// alguno de los que se mudaron, los pasa a config.toml. Nunca falla: con
// cualquier error devuelve lo que pudo leer (o los valores por omisión) y el
// error para avisar.
func LoadSettingsMigrating(store SettingsStore, prefs PrefsStore) (*Settings, error) {
	st, err := store.LoadSettings()
	if prefs == nil {
		return st, err
	}
	p, perr := prefs.LoadPrefs()
	if perr != nil || !MigratePrefs(st, p) {
		return st, err
	}
	if serr := store.SaveSettings(st); serr != nil {
		return st, serr
	}
	return st, prefs.SavePrefs(p)
}
