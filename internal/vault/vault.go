// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

// Package vault guarda las contraseñas de las conexiones cifradas en disco.
//
// Formato: JSON con parámetros de Argon2id + un bloque XChaCha20-Poly1305.
// La llave derivada nunca se escribe en disco; mientras la bóveda está
// desbloqueada vive en memoria del agente local durante el TTL configurado.
package vault

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"sync"
	"time"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/chacha20poly1305"

	"github.com/Abdiel130/sqlark/internal/config"
)

// Errores del motor de bóveda.
var (
	ErrNotInitialized   = errors.New("la bóveda no existe todavía")
	ErrWrongPassword    = errors.New("contraseña maestra incorrecta")
	ErrLocked           = errors.New("bóveda bloqueada")
	ErrAlreadyExists    = errors.New("la bóveda ya existe")
	ErrPasswordTooShort = errors.New("la contraseña maestra es demasiado corta")
	ErrAgentUnavailable = errors.New("agente de bóveda no disponible")
)

const (
	formatVersion = 1
	additional    = "sqlark-vault-v1"
	keyLen        = 32

	// DefaultTTL es el tiempo por omisión que la llave permanece en el agente.
	DefaultTTL = 8 * time.Hour
	// MinPasswordLen es el largo mínimo en runas de la contraseña maestra.
	MinPasswordLen = 8
)

type kdfParams struct {
	Alg     string `json:"alg"`
	Salt    []byte `json:"salt"`
	Time    uint32 `json:"t"`
	Memory  uint32 `json:"m"`
	Threads uint8  `json:"p"`
}

type fileFormat struct {
	Version int       `json:"v"`
	KDF     kdfParams `json:"kdf"`
	Nonce   []byte    `json:"nonce"`
	Data    []byte    `json:"data"`
}

// Secret guarda las contraseñas de una conexión. Se usan punteros para
// distinguir «no guardada» (nil) de «contraseña vacía» ("").
type Secret struct {
	DB  *string `json:"db,omitempty"`
	SSH *string `json:"ssh,omitempty"`
}

// KeyCache conserva la llave derivada entre ejecuciones (en memoria del agente).
type KeyCache interface {
	Get() ([]byte, error)
	Put(key []byte, ttl time.Duration) error
	Clear() error
	Status() (time.Time, error)
}

// noopCache es un caché sin agente (sólo memoria del proceso).
type noopCache struct{}

func (noopCache) Get() ([]byte, error)            { return nil, ErrAgentUnavailable }
func (noopCache) Put([]byte, time.Duration) error { return ErrAgentUnavailable }
func (noopCache) Clear() error                    { return nil }
func (noopCache) Status() (time.Time, error)      { return time.Time{}, ErrAgentUnavailable }

// MemoryCache guarda la llave derivada en memoria con expiración (para pruebas).
type MemoryCache struct {
	mu      sync.Mutex
	key     []byte
	expires time.Time
}

// NewMemoryCache crea un caché en memoria para pruebas.
func NewMemoryCache() *MemoryCache { return &MemoryCache{} }

// Get devuelve una copia de la llave si no ha expirado.
func (m *MemoryCache) Get() ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.key == nil || (!m.expires.IsZero() && time.Now().After(m.expires)) {
		wipe(m.key)
		m.key = nil
		return nil, ErrLocked
	}
	return append([]byte(nil), m.key...), nil
}

// Put guarda una copia de la llave con su tiempo de vida.
func (m *MemoryCache) Put(key []byte, ttl time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	wipe(m.key)
	m.key = append([]byte(nil), key...)
	if ttl > 0 {
		m.expires = time.Now().Add(ttl)
	} else {
		m.expires = time.Time{}
	}
	return nil
}

// Clear borra la llave de memoria.
func (m *MemoryCache) Clear() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	wipe(m.key)
	m.key = nil
	m.expires = time.Time{}
	return nil
}

// Status indica cuándo expira la llave guardada.
func (m *MemoryCache) Status() (time.Time, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.key == nil || (!m.expires.IsZero() && time.Now().After(m.expires)) {
		return time.Time{}, ErrLocked
	}
	return m.expires, nil
}

// Vault administra la bóveda local cifrada en disco y su estado en memoria.
type Vault struct {
	path  string
	cache KeyCache
	ttl   time.Duration

	mu      sync.Mutex
	file    *fileFormat
	key     []byte
	secrets map[string]Secret
}

// New crea una bóveda apuntando a path con el caché de llave y TTL dados.
func New(path string, cache KeyCache, ttl time.Duration) *Vault {
	if cache == nil {
		cache = noopCache{}
	}
	if ttl <= 0 {
		ttl = DefaultTTL
	}
	return &Vault{path: path, cache: cache, ttl: ttl}
}

// OpenDefault abre la bóveda con la ruta XDG por defecto y el agente local.
func OpenDefault(ttl time.Duration) (*Vault, error) {
	p, err := config.VaultPath()
	if err != nil {
		return nil, err
	}
	sock, err := config.AgentSockPath()
	if err != nil {
		return nil, err
	}
	exe, _ := os.Executable()
	return New(p, &AgentClient{Sock: sock, Exe: exe}, ttl), nil
}

// Path es la ruta del archivo cifrado de la bóveda.
func (v *Vault) Path() string { return v.path }

// TTL es el tiempo que permanece abierta la bóveda en el agente.
func (v *Vault) TTL() time.Duration {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.ttl
}

// SetTTL cambia el TTL usado al desbloquear o crear la bóveda.
func (v *Vault) SetTTL(d time.Duration) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if d > 0 {
		v.ttl = d
	}
}

// Exists indica si ya existe el archivo de bóveda en disco.
func (v *Vault) Exists() bool {
	_, err := os.Stat(v.path)
	return err == nil
}

// Create inicializa una bóveda vacía cifrada con la contraseña maestra indicada.
func (v *Vault) Create(master string) error {
	if len([]rune(master)) < MinPasswordLen {
		return fmt.Errorf("%w: mínimo %d caracteres", ErrPasswordTooShort, MinPasswordLen)
	}
	if v.Exists() {
		return fmt.Errorf("%w en %s", ErrAlreadyExists, v.path)
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	kdf, err := newKDF()
	if err != nil {
		return err
	}
	key := derive(master, kdf)
	v.file = &fileFormat{Version: formatVersion, KDF: kdf}
	v.key = key
	v.secrets = map[string]Secret{}
	if err := v.saveLocked(); err != nil {
		wipe(v.key)
		v.key, v.secrets, v.file = nil, nil, nil
		return err
	}
	if err := v.cache.Put(v.key, v.ttl); err != nil && !errors.Is(err, ErrAgentUnavailable) {
		return err
	}
	return nil
}

// UnlockFromCache intenta abrir la bóveda usando la llave guardada en el agente.
// Si ya está desbloqueada en memoria, devuelve true.
func (v *Vault) UnlockFromCache() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.secrets != nil {
		return true
	}
	if err := v.readFileLocked(); err != nil {
		return false
	}
	key, err := v.cache.Get()
	if err != nil {
		return false
	}
	if err := v.tryKeyLocked(key); err != nil {
		wipe(key)
		_ = v.cache.Clear()
		return false
	}
	return true
}

// UnlockWithMaster abre la bóveda derivando la llave desde master y la guarda
// en el agente.
func (v *Vault) UnlockWithMaster(master string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.file = nil
	if err := v.readFileLocked(); err != nil {
		return err
	}
	key := derive(master, v.file.KDF)
	if err := v.tryKeyLocked(key); err != nil {
		wipe(key)
		return err
	}
	if err := v.cache.Put(v.key, v.ttl); err != nil && !errors.Is(err, ErrAgentUnavailable) {
		return err
	}
	return nil
}

// IsUnlocked indica si la bóveda está desbloqueada en este momento (en memoria
// o en el agente).
func (v *Vault) IsUnlocked() bool {
	return v.UnlockFromCache()
}

// ExpiresAt devuelve cuándo expira la sesión del agente, si está activa.
func (v *Vault) ExpiresAt() (time.Time, bool) {
	t, err := v.cache.Status()
	if err != nil || t.IsZero() {
		return time.Time{}, false
	}
	return t, true
}

// VerifyMaster comprueba master contra el archivo en disco sin usar ni modificar
// la llave en el agente.
func (v *Vault) VerifyMaster(master string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.file = nil
	if err := v.readFileLocked(); err != nil {
		return err
	}
	key := derive(master, v.file.KDF)
	defer wipe(key)
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return err
	}
	plain, err := aead.Open(nil, v.file.Nonce, v.file.Data, []byte(additional))
	if err != nil {
		return ErrWrongPassword
	}
	wipe(plain)
	return nil
}

// ChangeMaster vuelve a cifrar la bóveda con una nueva contraseña maestra y sal
// nueva, actualizando la llave del agente. La bóveda debe estar desbloqueada.
func (v *Vault) ChangeMaster(newMaster string) error {
	if len([]rune(newMaster)) < MinPasswordLen {
		return fmt.Errorf("%w: mínimo %d caracteres", ErrPasswordTooShort, MinPasswordLen)
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if err := v.ensureUnlockedLocked(); err != nil {
		return err
	}
	if err := v.reloadLocked(); err != nil {
		return err
	}
	kdf, err := newKDF()
	if err != nil {
		return err
	}
	oldKey := v.key
	v.file.KDF = kdf
	v.key = derive(newMaster, kdf)
	if err := v.saveLocked(); err != nil {
		wipe(v.key)
		v.key = oldKey
		return err
	}
	wipe(oldKey)
	if err := v.cache.Put(v.key, v.ttl); err != nil && !errors.Is(err, ErrAgentUnavailable) {
		return err
	}
	return nil
}

// Lock limpia la llave en memoria y borra la sesión del agente.
func (v *Vault) Lock() error {
	v.mu.Lock()
	defer v.mu.Unlock()
	wipe(v.key)
	v.key, v.secrets, v.file = nil, nil, nil
	return v.cache.Clear()
}

// Reset bloquea la bóveda y elimina el archivo cifrado en disco.
func (v *Vault) Reset() error {
	if err := v.Lock(); err != nil && !errors.Is(err, ErrAgentUnavailable) {
		return err
	}
	err := os.Remove(v.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// Get devuelve los secretos guardados para conn.
func (v *Vault) Get(conn string) (Secret, bool, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if err := v.ensureUnlockedLocked(); err != nil {
		return Secret{}, false, err
	}
	s, ok := v.secrets[conn]
	return cloneSecret(s), ok, nil
}

// Has indica si conn tiene contraseña de base o SSH guardada en la bóveda.
// Si la bóveda no está desbloqueada devuelve (false, false).
func (v *Vault) Has(conn string) (hasDB, hasSSH bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.secrets == nil {
		return false, false
	}
	s, ok := v.secrets[conn]
	if !ok {
		return false, false
	}
	return s.DB != nil, s.SSH != nil
}

// Count devuelve cuántas conexiones tienen algún secreto guardado. Devuelve 0
// si está bloqueada.
func (v *Vault) Count() int {
	v.mu.Lock()
	defer v.mu.Unlock()
	return len(v.secrets)
}

// GetDB devuelve la contraseña de base guardada para conn.
func (v *Vault) GetDB(conn string) (string, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.secrets == nil {
		return "", false
	}
	s, ok := v.secrets[conn]
	if !ok || s.DB == nil {
		return "", false
	}
	return *s.DB, true
}

// SetDB guarda la contraseña de base de conn en la bóveda cifrada.
func (v *Vault) SetDB(conn, pw string) error {
	return v.mutate(func(m map[string]Secret) bool {
		s := m[conn]
		if s.DB != nil && *s.DB == pw {
			return false
		}
		v := pw
		s.DB = &v
		m[conn] = s
		return true
	})
}

// DeleteDB elimina la contraseña de base de conn de la bóveda.
func (v *Vault) DeleteDB(conn string) error {
	return v.mutate(func(m map[string]Secret) bool {
		s, ok := m[conn]
		if !ok || s.DB == nil {
			return false
		}
		s.DB = nil
		if s.SSH == nil {
			delete(m, conn)
		} else {
			m[conn] = s
		}
		return true
	})
}

// GetSSH devuelve la contraseña SSH (o frase de la llave) guardada para conn.
func (v *Vault) GetSSH(conn string) (string, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.secrets == nil {
		return "", false
	}
	s, ok := v.secrets[conn]
	if !ok || s.SSH == nil {
		return "", false
	}
	return *s.SSH, true
}

// SetSSH guarda la contraseña SSH de conn en la bóveda cifrada.
func (v *Vault) SetSSH(conn, pw string) error {
	return v.mutate(func(m map[string]Secret) bool {
		s := m[conn]
		if s.SSH != nil && *s.SSH == pw {
			return false
		}
		v := pw
		s.SSH = &v
		m[conn] = s
		return true
	})
}

// DeleteSSH elimina la contraseña SSH de conn de la bóveda.
func (v *Vault) DeleteSSH(conn string) error {
	return v.mutate(func(m map[string]Secret) bool {
		s, ok := m[conn]
		if !ok || s.SSH == nil {
			return false
		}
		s.SSH = nil
		if s.DB == nil {
			delete(m, conn)
		} else {
			m[conn] = s
		}
		return true
	})
}

// Delete elimina todos los secretos asociados a conn.
func (v *Vault) Delete(conn string) error {
	return v.mutate(func(m map[string]Secret) bool {
		if _, ok := m[conn]; !ok {
			return false
		}
		delete(m, conn)
		return true
	})
}

// Rename mueve los secretos de oldName a newName.
func (v *Vault) Rename(oldName, newName string) error {
	if oldName == newName {
		return nil
	}
	return v.mutate(func(m map[string]Secret) bool {
		s, ok := m[oldName]
		if !ok {
			return false
		}
		delete(m, oldName)
		m[newName] = s
		return true
	})
}

func (v *Vault) mutate(fn func(map[string]Secret) bool) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if err := v.ensureUnlockedLocked(); err != nil {
		return err
	}
	if err := v.reloadLocked(); err != nil {
		return err
	}
	if !fn(v.secrets) {
		return nil
	}
	return v.saveLocked()
}

func (v *Vault) ensureUnlockedLocked() error {
	if v.secrets != nil {
		return nil
	}
	if err := v.readFileLocked(); err != nil {
		return err
	}
	if key, err := v.cache.Get(); err == nil {
		if err := v.tryKeyLocked(key); err == nil {
			return nil
		}
		wipe(key)
		_ = v.cache.Clear()
	}
	return ErrLocked
}

func (v *Vault) reloadLocked() error {
	if !v.Exists() {
		return nil
	}
	v.file = nil
	if err := v.readFileLocked(); err != nil {
		return err
	}
	return v.tryKeyLocked(v.key)
}

func (v *Vault) readFileLocked() error {
	if v.file != nil {
		return nil
	}
	raw, err := os.ReadFile(v.path)
	if errors.Is(err, os.ErrNotExist) {
		return ErrNotInitialized
	}
	if err != nil {
		return err
	}
	var f fileFormat
	if err := json.Unmarshal(raw, &f); err != nil {
		return fmt.Errorf("bóveda dañada: %w", err)
	}
	if f.Version != formatVersion {
		return fmt.Errorf("versión de bóveda no soportada: %d", f.Version)
	}
	v.file = &f
	return nil
}

func (v *Vault) tryKeyLocked(key []byte) error {
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return err
	}
	plain, err := aead.Open(nil, v.file.Nonce, v.file.Data, []byte(additional))
	if err != nil {
		return ErrWrongPassword
	}
	defer wipe(plain)
	secrets := map[string]Secret{}
	if err := json.Unmarshal(plain, &secrets); err != nil {
		return fmt.Errorf("bóveda dañada: %w", err)
	}
	v.key = key
	v.secrets = secrets
	return nil
}

func (v *Vault) saveLocked() error {
	plain, err := json.Marshal(v.secrets)
	if err != nil {
		return err
	}
	defer wipe(plain)
	aead, err := chacha20poly1305.NewX(v.key)
	if err != nil {
		return err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	v.file.Nonce = nonce
	v.file.Data = aead.Seal(nil, nonce, plain, []byte(additional))
	out, err := json.MarshalIndent(v.file, "", " ")
	if err != nil {
		return err
	}
	return config.WriteFileAtomic(v.path, out, 0o600)
}

func cloneSecret(s Secret) Secret {
	var out Secret
	if s.DB != nil {
		v := *s.DB
		out.DB = &v
	}
	if s.SSH != nil {
		v := *s.SSH
		out.SSH = &v
	}
	return out
}

// CloneSecrets devuelve una copia del mapa (útil en pruebas).
func (v *Vault) CloneSecrets() map[string]Secret {
	v.mu.Lock()
	defer v.mu.Unlock()
	out := make(map[string]Secret, len(v.secrets))
	maps.Copy(out, v.secrets)
	return out
}

func newKDF() (kdfParams, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return kdfParams{}, err
	}
	return kdfParams{Alg: "argon2id", Salt: salt, Time: 3, Memory: 64 * 1024, Threads: 4}, nil
}

func derive(password string, p kdfParams) []byte {
	return argon2.IDKey([]byte(password), p.Salt, p.Time, p.Memory, p.Threads, keyLen)
}

func wipe(b []byte) {
	for i := range b {
		b[i] = 0
	}
}
