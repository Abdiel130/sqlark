// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package vault

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCicloCompletoYNoTextoPlano(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vault.enc")
	cache := NewMemoryCache()
	v := New(path, cache, time.Hour)

	if v.Exists() {
		t.Fatal("la bóveda no debería existir aún")
	}
	if err := v.Create("corta"); !errors.Is(err, ErrPasswordTooShort) {
		t.Fatalf("esperaba ErrPasswordTooShort, fue %v", err)
	}
	if err := v.Create("maestra-123456"); err != nil {
		t.Fatal(err)
	}
	if !v.Exists() {
		t.Fatal("la bóveda debe existir tras Create")
	}
	if err := v.Create("maestra-123456"); !errors.Is(err, ErrAlreadyExists) {
		t.Fatalf("esperaba ErrAlreadyExists, fue %v", err)
	}

	if err := v.SetDB("prod", "s3cr3t-db"); err != nil {
		t.Fatal(err)
	}
	if err := v.SetSSH("prod", "s3cr3t-ssh"); err != nil {
		t.Fatal(err)
	}
	if err := v.SetDB("sin-clave", ""); err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "s3cr3t") || strings.Contains(string(raw), "sin-clave") {
		t.Fatal("los secretos no deben quedar en texto plano en disco")
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o600 {
		t.Fatalf("permisos %v, esperaba 0600", st.Mode().Perm())
	}

	// Nueva instancia abriendo desde la llave del agente.
	v2 := New(path, cache, time.Hour)
	if !v2.UnlockFromCache() {
		t.Fatal("debió desbloquear con el caché del agente")
	}
	if pw, ok := v2.GetDB("prod"); !ok || pw != "s3cr3t-db" {
		t.Fatalf("GetDB(prod) = %q %v", pw, ok)
	}
	if pw, ok := v2.GetSSH("prod"); !ok || pw != "s3cr3t-ssh" {
		t.Fatalf("GetSSH(prod) = %q %v", pw, ok)
	}
	// Contraseña vacía guardada vs no guardada.
	if pw, ok := v2.GetDB("sin-clave"); !ok || pw != "" {
		t.Fatalf("contraseña vacía guardada debe devolver ok=true: %q %v", pw, ok)
	}
	if _, ok := v2.GetDB("desconocida"); ok {
		t.Fatal("conexión no guardada no debe devolver ok=true")
	}
	hasDB, hasSSH := v2.Has("prod")
	if !hasDB || !hasSSH {
		t.Fatalf("Has(prod) = %v, %v", hasDB, hasSSH)
	}
	if v2.Count() != 2 {
		t.Fatalf("Count = %d, esperaba 2", v2.Count())
	}

	// Otra instancia sin caché: queda bloqueada y falla con contraseña errónea.
	_ = cache.Clear()
	v3 := New(path, cache, time.Hour)
	if v3.UnlockFromCache() {
		t.Fatal("sin caché no debe desbloquear")
	}
	if err := v3.SetDB("x", "y"); !errors.Is(err, ErrLocked) {
		t.Fatalf("esperaba ErrLocked, fue %v", err)
	}
	if err := v3.UnlockWithMaster("otra-clave"); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("esperaba ErrWrongPassword, fue %v", err)
	}
	if err := v3.UnlockWithMaster("maestra-123456"); err != nil {
		t.Fatalf("desbloqueo correcto falló: %v", err)
	}

	// VerifyMaster no depende del agente.
	if err := v3.VerifyMaster("mal"); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("VerifyMaster mal: %v", err)
	}
	if err := v3.VerifyMaster("maestra-123456"); err != nil {
		t.Fatalf("VerifyMaster bien: %v", err)
	}

	// Cambio de maestra: la vieja deja de funcionar.
	if err := v3.ChangeMaster("nueva-maestra-99"); err != nil {
		t.Fatal(err)
	}
	_ = cache.Clear()
	v4 := New(path, cache, time.Hour)
	if err := v4.UnlockWithMaster("maestra-123456"); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("la contraseña vieja sigue sirviendo: %v", err)
	}
	if err := v4.UnlockWithMaster("nueva-maestra-99"); err != nil {
		t.Fatalf("la contraseña nueva falló: %v", err)
	}
}

func TestRenombrarBorrarYReiniciar(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vault.enc")
	cache := NewMemoryCache()
	v := New(path, cache, time.Hour)
	if err := v.Create("maestra-123456"); err != nil {
		t.Fatal(err)
	}
	_ = v.SetDB("a", "uno")
	_ = v.SetSSH("a", "dos")
	if err := v.Rename("a", "b"); err != nil {
		t.Fatal(err)
	}
	if _, ok := v.GetDB("a"); ok {
		t.Fatal("a sigue existiendo")
	}
	if pw, ok := v.GetDB("b"); !ok || pw != "uno" {
		t.Fatalf("b db = %q %v", pw, ok)
	}
	if pw, ok := v.GetSSH("b"); !ok || pw != "dos" {
		t.Fatalf("b ssh = %q %v", pw, ok)
	}
	if err := v.DeleteDB("b"); err != nil {
		t.Fatal(err)
	}
	if _, ok := v.GetDB("b"); ok {
		t.Fatal("b db debió borrarse")
	}
	if pw, ok := v.GetSSH("b"); !ok || pw != "dos" {
		t.Fatal("b ssh debía seguir")
	}
	if err := v.Delete("b"); err != nil {
		t.Fatal(err)
	}
	if v.Count() != 0 {
		t.Fatalf("esperaba 0 entradas, hay %d", v.Count())
	}

	// Lock limpia memoria y caché; Reset elimina el archivo.
	if err := v.Lock(); err != nil {
		t.Fatal(err)
	}
	if v.IsUnlocked() {
		t.Fatal("seguía desbloqueada tras Lock")
	}
	if err := v.Reset(); err != nil {
		t.Fatal(err)
	}
	if v.Exists() {
		t.Fatal("el archivo seguía tras Reset")
	}
}

func TestSincronizaDesdeDiscoEntreInstancias(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vault.enc")
	cache := NewMemoryCache()
	v1 := New(path, cache, time.Hour)
	if err := v1.Create("maestra-123456"); err != nil {
		t.Fatal(err)
	}
	if err := v1.SetDB("uno", "111"); err != nil {
		t.Fatal(err)
	}

	v2 := New(path, cache, time.Hour)
	if !v2.UnlockFromCache() {
		t.Fatal("v2 debía abrir")
	}
	if err := v2.SetDB("dos", "222"); err != nil {
		t.Fatal(err)
	}

	// v1 recarga antes de escribir para no pisar a "dos".
	if err := v1.SetDB("tres", "333"); err != nil {
		t.Fatal(err)
	}
	v3 := New(path, cache, time.Hour)
	if !v3.UnlockFromCache() {
		t.Fatal("v3 debía abrir")
	}
	for _, k := range []string{"uno", "dos", "tres"} {
		if _, ok := v3.GetDB(k); !ok {
			t.Errorf("se perdió %s al escribir desde otra instancia", k)
		}
	}
}
