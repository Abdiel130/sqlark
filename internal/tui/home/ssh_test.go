// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package home

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Abdiel130/sqlark/internal/config"
	"github.com/Abdiel130/sqlark/internal/session"
	"github.com/Abdiel130/sqlark/internal/tunnel/tunneltest"
)

// sshDemo arma la demostración y un servidor SSH de prueba (desconocido:
// su llave no está en known_hosts).
func sshDemo(t *testing.T, opts ...func(*tunneltest.Server)) (*Model, *tunneltest.Server) {
	t.Helper()
	m := newDemo(t, 140, 50)
	t.Setenv("SSH_AUTH_SOCK", "")
	t.Setenv("USER", "probador")
	s := tunneltest.Start(t, opts...)
	return m, s
}

// addSSHConn guarda una conexión MySQL que va por el túnel s.
func addSSHConn(t *testing.T, m *Model, name string, s *tunneltest.Server, tun config.SSHTunnel) {
	t.Helper()
	tun.Host, tun.Port = "127.0.0.1", s.Port()
	// Un puerto cerrado detrás del SSH: el túnel abre pero la base no.
	c := config.Connection{Name: name, Driver: "mysql", Host: "127.0.0.1", Port: 1, User: "app", PasswordEnv: "APP_DB_PW", SSH: &tun}
	t.Setenv("APP_DB_PW", "x")
	if !m.save(func(f *config.File) error { return f.AddConnection(c) }) {
		t.Fatal("no se guardó")
	}
	m.rebuild(connID(name))
}

func TestSSH_FormularioActivaProduccion(t *testing.T) {
	m, _ := sshDemo(t)
	home, _ := os.UserHomeDir()
	key := filepath.Join(home, ".ssh", "prod")
	tunneltest.UserKey(t, key, "")

	press(m, "n", "ventas-prod")
	engineTo(t, m, "mysql")
	f := m.modal.(*connForm)
	if slices.Contains(f.fields(), fSSHHost) || !slices.Contains(f.fields(), fSSH) {
		t.Fatalf("el túnel empieza apagado: %v", f.fields())
	}
	if f.mode != modeWrite {
		t.Fatal("sin túnel empieza en lectura y escritura")
	}
	formTo(t, m, fSSH)
	press(m, "right")
	if !f.ssh || f.mode != modeProduction {
		t.Fatalf("al activar el túnel pasa a producción: ssh=%v modo=%d", f.ssh, f.mode)
	}
	if !strings.Contains(screen(m), "Servidor SSH") || !strings.Contains(screen(m), "Producción") {
		t.Errorf("muestra los campos del túnel y el modo:\n%s", screen(m))
	}
	// Quitarlo devuelve el modo; volver a ponerlo, otra vez producción.
	press(m, "right")
	if f.ssh || f.mode != modeWrite {
		t.Fatalf("al quitarlo vuelve: ssh=%v modo=%d", f.ssh, f.mode)
	}
	press(m, "space")
	if !f.ssh || f.mode != modeProduction {
		t.Fatal("espacio también lo activa")
	}

	// Sin servidor SSH no se guarda.
	ctrl(m, 's')
	if f.err == "" || f.cur() != fSSHHost {
		t.Fatalf("falta el servidor SSH: %q en %d", f.err, f.cur())
	}
	press(m, "bastion.ejemplo.com")
	formTo(t, m, fSSHPort)
	press(m, "22x22") // la letra se ignora
	formTo(t, m, fSSHUser)
	press(m, "deploy")
	formTo(t, m, fSSHKey)
	press(m, "~/.ssh/no-existe")
	ctrl(m, 's')
	if !strings.Contains(f.err, "se encontró la llave") || f.cur() != fSSHKey {
		t.Fatalf("llave inexistente: %q", f.err)
	}
	for range len("~/.ssh/no-existe") {
		press(m, "backspace")
	}
	press(m, "~/.ssh/prod")
	formTo(t, m, fSSHPwMode)
	press(m, "right") // variable
	formTo(t, m, fSSHPwValue)
	press(m, "mi clave ssh")
	ctrl(m, 's')
	if !strings.Contains(f.err, "nombre de la variable") {
		t.Fatalf("una contraseña escrita en lugar de la variable se rechaza: %q", f.err)
	}
	for range len("mi clave ssh") {
		press(m, "backspace")
	}
	press(m, "PROD_SSH_PW")
	ctrl(m, 's')
	if m.modal != nil {
		t.Fatalf("debió guardarse: %q", f.err)
	}
	saved, _ := m.store.Load()
	c, _ := saved.Connection("ventas-prod")
	if c.SSH == nil || c.SSH.Host != "bastion.ejemplo.com" || c.SSH.Port != 2222 || c.SSH.User != "deploy" ||
		c.SSH.Key != "~/.ssh/prod" || c.SSH.PasswordEnv != "PROD_SSH_PW" {
		t.Fatalf("túnel guardado: %+v", c.SSH)
	}
	if !c.IsProduction() {
		t.Fatal("la conexión por túnel quedó en producción")
	}
	n := m.Selected()
	if n == nil || !n.Conn.Production || n.Conn.SSH != "deploy@bastion.ejemplo.com:2222" {
		t.Fatalf("el árbol la marca: %+v", n.Conn)
	}
	scr := screen(m)
	for _, want := range []string{"producción", "Túnel SSH", "deploy@bastion.ejemplo.com:2222", "variable PROD_SSH_PW", "Llave SSH", "~/.ssh/prod"} {
		if !strings.Contains(scr, want) {
			t.Errorf("falta %q en pantalla:\n%s", want, scr)
		}
	}

	// Al editarla se precargan los datos del túnel.
	press(m, "e")
	f = m.modal.(*connForm)
	if !f.ssh || f.sshHost.value != "bastion.ejemplo.com" || f.sshPort.value != "2222" || f.sshUser.value != "deploy" ||
		f.sshKey.value != "~/.ssh/prod" || f.sshPwMode != pwEnv || f.sshPwValue.value != "PROD_SSH_PW" || f.mode != modeProduction {
		t.Fatalf("edición precargada: %+v", f)
	}
	// Elegir lectura y escritura a mano se respeta aunque haya túnel.
	formTo(t, m, fMode)
	press(m, "left")
	if f.mode != modeWrite {
		t.Fatalf("modo = %d", f.mode)
	}
	ctrl(m, 's')
	saved, _ = m.store.Load()
	c, _ = saved.Connection("ventas-prod")
	if c.IsProduction() || c.Production == nil || *c.Production {
		t.Fatalf("production = false explícito: %+v", c.Production)
	}
}

func TestSSH_ModoElegidoNoLoCambiaElTunel(t *testing.T) {
	m, _ := sshDemo(t)
	press(m, "n", "x")
	engineTo(t, m, "mysql")
	f := m.modal.(*connForm)
	formTo(t, m, fMode)
	press(m, "left") // solo lectura
	formTo(t, m, fSSH)
	press(m, "right")
	if f.mode != modeReadOnly {
		t.Fatal("solo lectura no se cambia al activar el túnel")
	}
	press(m, "right")
	if f.mode != modeReadOnly {
		t.Fatal("ni al quitarlo")
	}
}

func TestSSH_ArchivosNoTienenTunel(t *testing.T) {
	m, _ := sshDemo(t)
	press(m, "n", "x")
	engineTo(t, m, "sqlite")
	if slices.Contains(m.modal.(*connForm).fields(), fSSH) {
		t.Fatal("una base de archivo no ofrece túnel")
	}
}

func TestSSH_ConexionDeEnvPuedeIrPorTunel(t *testing.T) {
	m, s := sshDemo(t)
	selectName(t, m, "hotel-plazas")
	press(m, "right")
	var name string
	for range 10 {
		if n := m.Selected(); n != nil && n.Kind == KindConn {
			name = n.Name
			break
		}
		press(m, "down")
	}
	press(m, "e")
	f := m.modal.(*connForm)
	if !f.fromEnv || !slices.Contains(f.fields(), fSSH) || slices.Contains(f.fields(), fHost) {
		t.Fatalf("de .env se puede agregar el túnel, no los datos: %v", f.fields())
	}
	formTo(t, m, fSSH)
	press(m, "right")
	formTo(t, m, fSSHHost)
	press(m, s.Addr())
	ctrl(m, 's')
	saved, _ := m.store.Load()
	c, _ := saved.Connection(name)
	if c.SSH == nil || !c.FromEnv() || !c.IsProduction() {
		t.Fatalf("conexión de .env con túnel: %+v", c)
	}
}

func TestSSH_ServidorNuevoPideConfirmarLaHuella(t *testing.T) {
	m, s := sshDemo(t, func(s *tunneltest.Server) { s.Password = "ssh-secreta" })
	t.Setenv("PROD_SSH_PW", "ssh-secreta")
	addSSHConn(t, m, "prod", s, config.SSHTunnel{User: "deploy", PasswordEnv: "PROD_SSH_PW"})
	selectName(t, m, "prod")
	press(m, "right")
	tm, ok := m.modal.(*trustModal)
	if !ok {
		t.Fatalf("debe preguntar por el servidor nuevo: %#v\n%s", m.modal, screen(m))
	}
	scr := screen(m)
	if !strings.Contains(scr, "Servidor SSH nuevo") || !strings.Contains(scr, tm.hk.Fingerprint()) {
		t.Fatalf("muestra la huella:\n%s", scr)
	}
	if s.AuthCount() != 0 {
		t.Fatal("no se autentica antes de confiar")
	}
	// Cualquier otra tecla no confía; esc cancela sin conectar.
	press(m, "enter")
	if _, still := m.modal.(*trustModal); !still {
		t.Fatal("Enter no confía: hay que decirlo con «s»")
	}
	press(m, "esc")
	home, _ := os.UserHomeDir()
	if _, err := os.Stat(filepath.Join(home, ".ssh", "known_hosts")); err == nil {
		t.Fatal("cancelar no guarda el servidor")
	}
	if st := m.state("prod"); st.status == statusConnected {
		t.Fatal("cancelar no conecta")
	}

	// Ahora sí: se guarda y se vuelve a intentar (el túnel abre; la base de
	// prueba no existe y falla, pero ya no por el servidor SSH).
	press(m, "right")
	press(m, "s")
	waitStatus(t, m, "prod", statusFailed)
	data, err := os.ReadFile(filepath.Join(home, ".ssh", "known_hosts"))
	if err != nil || !strings.Contains(string(data), "127.0.0.1") {
		t.Fatalf("known_hosts: %q %v", data, err)
	}
	st := m.state("prod")
	if _, isHK := session.HostKey(st.err); isHK || s.AuthCount() == 0 {
		t.Fatalf("tras confiar se autentica en el SSH: %v (auths %d)", st.err, s.AuthCount())
	}
	if !session.IsTunnelError(st.err) || !strings.Contains(screen(m), "desde el servidor SSH") {
		t.Errorf("explica que la base no se alcanza desde el SSH: %v\n%s", st.err, screen(m))
	}
}

func TestSSH_PideLaContrasenaSSH(t *testing.T) {
	m, s := sshDemo(t, func(s *tunneltest.Server) { s.Password = "ssh-secreta" })
	home, _ := os.UserHomeDir()
	s.Trust(t, home)
	addSSHConn(t, m, "prod", s, config.SSHTunnel{User: "deploy"})
	selectName(t, m, "prod")
	press(m, "right")
	pm, ok := m.modal.(*passwordModal)
	if !ok || !pm.ssh {
		t.Fatalf("debe pedir la contraseña SSH: %#v\n%s", m.modal, screen(m))
	}
	if !strings.Contains(screen(m), "Contraseña SSH de deploy@127.0.0.1") {
		t.Fatalf("dice de qué servidor:\n%s", screen(m))
	}
	press(m, "mala", "enter")
	pm, ok = m.modal.(*passwordModal)
	if !ok || !pm.ssh || !pm.wrong || !strings.Contains(screen(m), "rechazó") {
		t.Fatalf("contraseña mala: vuelve a pedirla: %#v", m.modal)
	}
	press(m, "ssh-secreta", "enter")
	waitStatus(t, m, "prod", statusFailed) // la base de prueba no existe
	if m.modal != nil {
		t.Fatalf("con la contraseña buena ya no pregunta: %#v", m.modal)
	}
	if st := m.state("prod"); session.NeedsSSHPassword(st.err) || !session.IsTunnelError(st.err) {
		t.Fatalf("el túnel entró; falló la base: %v", st.err)
	}
}

func TestSSH_ProduccionLlegaALaVistaDeBase(t *testing.T) {
	m, s := sshDemo(t)
	addSSHConn(t, m, "prod", s, config.SSHTunnel{User: "deploy"})
	m.requestOpen("prod", "ventas", "")
	req, ok := m.TakeOpen()
	if !ok || !req.Production || req.ReadOnly {
		t.Fatalf("una conexión por túnel abre la base en modo producción: %+v", req)
	}
}

// waitStatus corre el reloj del modelo hasta que la conexión llegue a want.
func waitStatus(t *testing.T, m *Model, name string, want connStatus) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if st := m.state(name); st.status == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("%s no llegó al estado %d: %d %v", name, want, m.state(name).status, m.state(name).err)
}

func TestSSH_ProbarEnElFormularioConfiaEnElServidor(t *testing.T) {
	m, s := sshDemo(t, func(s *tunneltest.Server) { s.Password = "ssh-secreta" })
	t.Setenv("PROD_SSH_PW", "ssh-secreta")
	press(m, "n", "prueba-ssh")
	engineTo(t, m, "mysql")
	formTo(t, m, fPort)
	press(m, "1") // no hay base detrás: basta con llegar al SSH
	formTo(t, m, fSSH)
	press(m, "right")
	formTo(t, m, fSSHHost)
	press(m, "127.0.0.1")
	formTo(t, m, fSSHPort)
	press(m, strconv.Itoa(s.Port()))
	formTo(t, m, fSSHUser)
	press(m, "deploy")
	formTo(t, m, fSSHPwMode)
	press(m, "right")
	formTo(t, m, fSSHPwValue)
	press(m, "PROD_SSH_PW")
	ctrl(m, 't')
	f := m.modal.(*connForm)
	if f.hostKey == nil || !strings.Contains(screen(m), "Servidor SSH nuevo") || !strings.Contains(screen(m), f.hostKey.Fingerprint()) {
		t.Fatalf("la prueba muestra la huella del servidor nuevo:\n%s", screen(m))
	}
	if !strings.Contains(f.hints(m), "confiar") {
		t.Error("las teclas dicen cómo confiar")
	}
	ctrl(m, 'y')
	if f.hostKey != nil || s.AuthCount() != 1 {
		t.Fatalf("ctrl+y confía y vuelve a probar: %v (auths %d)", f.hostKey, s.AuthCount())
	}
	if f.testOK || !strings.Contains(f.testText, "desde el servidor SSH") {
		t.Fatalf("ahora falla la base, no el SSH: %q", f.testText)
	}
	home, _ := os.UserHomeDir()
	if _, err := os.Stat(filepath.Join(home, ".ssh", "known_hosts")); err != nil {
		t.Fatal("se guardó en known_hosts")
	}
}
