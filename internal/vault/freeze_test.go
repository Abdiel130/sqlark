// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package vault

import (
	"testing"

	"github.com/Abdiel130/sqlark/internal/config/golden"
)

// vault.enc está congelado desde la 1.0: el sobre (versión, derivación de la
// llave, nonce y datos) y lo que va cifrado dentro. Un cambio que no se pueda
// leer con la 1.0 sube formatVersion y migra al abrir.
func TestFormatoVaultEnc(t *testing.T) {
	if formatVersion != 1 {
		t.Fatalf("formatVersion = %d: un formato nuevo necesita leer también el 1", formatVersion)
	}
	golden.Check(t, "vault.enc.txt", golden.Schema("json", fileFormat{}, Secret{}))
}
