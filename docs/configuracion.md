# Configuración

## Rutas

sqlark sigue la convención XDG:

| Archivo | Ruta |
|---|---|
| Conexiones | `$XDG_CONFIG_HOME/sqlark/connections.toml` (por defecto `~/.config/sqlark/connections.toml`) |
| Bóveda cifrada | `$XDG_CONFIG_HOME/sqlark/vault.enc` (por defecto `~/.config/sqlark/vault.enc`) |
| Agente de bóveda | `$XDG_RUNTIME_DIR/sqlark/agent.sock` (o `$XDG_STATE_HOME/sqlark/agent.sock`) |
| Último uso y preferencias | `$XDG_STATE_HOME/sqlark/history.toml` y `prefs.toml` |
| Historial de consultas | `$XDG_STATE_HOME/sqlark/queries.jsonl` |
| Ajustes | `$XDG_CONFIG_HOME/sqlark/config.toml` (por defecto `~/.config/sqlark/config.toml`) |
| Atajos | `$XDG_CONFIG_HOME/sqlark/keymap.toml` (por defecto `~/.config/sqlark/keymap.toml`) |

`sqlark conn path` muestra la ruta de las conexiones.

## Formas de indicar una conexión

```sh
sqlark ping local                                   # nombre guardado
sqlark ping mysql://usuario@host:3306/base?tls=true # URL
sqlark ping mariadb://usuario@host/base
sqlark ping mysql://usuario@/base?socket=/run/mysqld/mysqld.sock
sqlark ping ./datos.sqlite                          # archivo (.db, .sqlite, .sqlite3, .db3)
sqlark ping sqlite:/ruta/absoluta.db
sqlark ping sqlite::memory:
```

Parámetros de URL para MySQL/MariaDB: `tls` (`true`, `false`, `skip-verify`,
`preferred`), `socket`, y cualquier otro se pasa al driver como variable de
sesión o parámetro (`charset`, `collation`…).

## Ajustes (config.toml)

Todo se ajusta desde la paleta (`F1`, sección **Ajustes**): `Enter` cambia
un sí/no o pasa a la siguiente opción, y en un número o un tiempo abre el
valor para escribirlo; `Alt+R` vuelve al predeterminado. Cada cambio se
aplica al momento y se guarda en `config.toml`, de forma atómica, con
todas las claves y un comentario en cada una. También se puede editar a
mano; lo que falte toma su valor por omisión:

```toml
[data]
page_rows = 200          # filas que se leen de una tabla cada vez (10 a 10000)
query_timeout = "15s"    # espera al leer o guardar una tabla (1s a 1h)
preview_timeout = "1m"   # espera de la vista previa de una escritura (1s a 1h)
auto_refresh = "1m"      # relectura de la tabla al frente; "0s" la apaga (5s a 1h)
script_rows = 1000       # filas por consulta de un guion (10 a 100000)

[connection]
connect_timeout = "10s"  # al conectar y al listar bases y tablas (1s a 5m)
ssh_keepalive = "15s"    # verificación del túnel SSH; "0s" no verifica (5s a 10m)
vault_ttl = "8h"         # cuánto queda abierta la bóveda (1m a 720h)

[appearance]
theme = "auto"           # auto, oscuro o claro
splash = true            # animación de arranque
animations = true        # transiciones, brillos y deslizamientos
sidebar_width = 0        # ancho del panel de tablas; 0 el predeterminado (16 a 80)

[history]
enabled = true           # guardar las sentencias de la consola
limit = 5000             # sentencias distintas que se conservan (100 a 100000)

[exit]
quit_space = "descartar" # Ctrl+Q con el espacio de trabajo: descartar o guardar
```

- Un número fuera de rango se lleva a su límite y una opción desconocida
  vuelve a la predeterminada; desde la paleta no se aceptan. Si el archivo
  tiene un error de escritura se avisa al abrir y se usan los
  predeterminados.
- Mandan sobre el archivo: `SQLARK_VAULT_TTL` y `sqlark vault unlock --ttl`
  sobre `vault_ttl`, `SQLARK_NO_SPLASH` y `--no-splash` sobre `splash`, y
  `--timeout` sobre `connect_timeout`. Si la variable de entorno está
  puesta, la paleta lo indica.
- `vault_ttl` se aplica la próxima vez que se abre la bóveda y
  `ssh_keepalive` a los túneles que se abran desde ese momento; lo demás,
  al momento.
- `vault_ttl` y el ancho del panel vivían antes en `prefs.toml`: la primera
  vez que se abre esta versión se pasan solos a `config.toml`.

## Atajos y paleta de comandos (keymap.toml)

`F1` abre la paleta en cualquier pantalla. Tiene tres secciones (`Tab`
cambia): **Comandos** (lo que se puede hacer donde estás, con su tecla;
`Enter` lo hace), **Ajustes** y **Atajos**. Se escribe para buscar.

En **Atajos**, `Enter` espera la tecla nueva y la pone en lugar de la
actual, `Alt+A` agrega otra tecla a la misma acción, `Alt+D` la deja sin
tecla y `Alt+R` vuelve a la predeterminada. Si la tecla ya la usa otra
acción en la misma pantalla, se avisa con cuál choca y no se cambia. Las
teclas para moverse, escribir, confirmar o cerrar (`Enter`, `Esc`,
flechas, `Ctrl+C`…) son fijas; en la consola y en los atajos globales una
tecla nueva lleva `Ctrl`, `Alt` o es una tecla F, para no chocar con la
escritura. La ayuda (`?`) y la
paleta muestran siempre las teclas en uso.

`keymap.toml` guarda solo lo que cambió, por pantalla y acción (el nombre
aparece en la paleta, debajo de cada atajo); una lista vacía deja la
acción sin tecla:

```toml
[datos]
filter_value = ["z"]

[global]
quit = ["ctrl+q", "ctrl+w"]

[conexiones]
lock_vault = []
```

Pantallas: `global`, `conexiones`, `base`, `tablas`, `datos`,
`estructura`, `consola` y `resultados`.

Lo que está en `keymap.toml` manda: si una tecla tuya es la predeterminada
de otra acción que no has cambiado (por ejemplo, una que llegó en una
versión nueva), esa acción la cede y conserva sus demás teclas, si tiene.
Se avisa al abrir y se ignora un atajo que no existe, una tecla fija, la
misma tecla en dos acciones tuyas de una pantalla o una tecla que ya usa un
atajo global.

## Historial de consultas

Cada sentencia que se ejecuta en la consola se guarda en `queries.jsonl` con
su conexión, base, fecha, duración, filas y si falló. Una que se repite se
junta con la anterior (sube su cuenta y su fecha) y un guion de varias
sentencias es una sola entrada. Se conservan las 5000 más recientes
(`history.limit`). Nunca se guarda una sentencia que lleve una contraseña
(`IDENTIFIED BY`, `PASSWORD`…).

- `F2` abre el historial filtrado a la base actual; `Tab` muestra todas las
  bases, se escribe para buscar, `Enter` lleva la consulta al editor y
  `Supr` la borra del historial.
- En el editor, `Alt+↑` y `Alt+↓` recorren el historial de la base;
  al pasar la más reciente vuelve lo que estabas escribiendo.
- `history.enabled = false` deja de guardar (lo guardado se conserva).

## connections.toml

```toml
[[connection]]
name = "local"
url = "mariadb://root@127.0.0.1:3306/app"   # forma corta
password_env = "LOCAL_DB_PASSWORD"

[[connection]]
name = "produccion"
driver = "mysql"            # o mariadb, sqlite
host = "db.ejemplo.com"
port = 3306                 # opcional; por defecto el del motor
user = "lectura"
database = "ventas"
read_only = true
params = { tls = "true" }
password_cmd = "pass show bd/produccion"

[[connection]]
name = "inventario"
path = "~/datos/inventario.sqlite"
```

Campos: `name` (obligatorio), `url`, `driver`, `host`, `port`, `user`,
`database`, `path`, `params`, `read_only`, `production`, `password_env`,
`password_cmd`, `group` y la tabla `ssh` (ver [Túnel SSH](#túnel-ssh)). Si se usan `url` y campos sueltos a la vez, los
campos sueltos ganan. Una clave desconocida es error (para detectar erratas).

Cada conexión trabaja en uno de tres modos (en el formulario, «Modo»):

- **Lectura y escritura** (por omisión): `ctrl+s` guarda los cambios sin
  preguntar.
- **Producción** (`production = true`): se edita igual, pero `ctrl+s` muestra
  los cambios y pide confirmarlos antes de guardar. Una conexión por túnel
  SSH es de producción salvo que diga `production = false`.
- **Solo lectura** (`read_only = true`): no se escribe en la base. Manda sobre
  `production` si las dos están puestas.

El modo también decide cómo se confirman los cambios de estructura (crear,
editar y eliminar bases y tablas):

| Acción | Lectura y escritura | Producción | Solo lectura |
|---|---|---|---|
| Crear o editar | se aplica directo (`ctrl+p` muestra antes el SQL) | muestra el SQL y pide `s`/`n` | no disponible |
| Eliminar | pregunta «¿Estás seguro?» (`s`/`n`) | pide escribir el nombre exacto | no disponible |

En la pantalla de conexiones, sobre una conexión abierta, una base o una
tabla: `c` crea (una base sobre la conexión; una tabla sobre una base o
tabla), `C` crea una base, `e` edita y `d` elimina la base o tabla
elegida. En la vista de base, en la lista de tablas: `n`, `e` y `d`.

### Lo que guarda la interfaz

La interfaz lee y escribe este mismo archivo: cada cambio (agregar, mover a un
grupo, quitar) se guarda al momento, de forma atómica y con permisos `600`.
Antes de guardar vuelve a leerlo, así no se pierde lo que edites a mano con
sqlark abierto. La primera vez que reescribe un archivo escrito a mano deja
una copia en `connections.toml.bak` (al reescribir se pierden los comentarios).
Si el archivo tiene un error, la interfaz lo muestra y no guarda nada hasta
que se corrija.

```toml
[[folder]]                        # carpeta de proyectos
path = "~/proyectos"
omitted = ["landing-page"]        # subcarpetas sin conexiones
ignored = ["viejo"]               # proyectos quitados: no se vuelven a agregar
scanned_at = 2026-12-04T09:41:00Z

[[group]]
name = "Producción"

[[connection]]                    # detectada en un .env
name = "plazas"
folder = "~/proyectos"
project = "hotel-plazas"
env_file = "~/proyectos/hotel-plazas/.env"
driver = "mysql"                  # respaldo si el .env deja de decir el motor
[connection.env]                  # qué variable da cada dato
driver = "DB_CONNECTION"
host = "DB_HOST"
port = "DB_PORT"
database = "DB_DATABASE"
user = "DB_USERNAME"
password = "DB_PASSWORD"
```

Una conexión de `.env` guarda **los nombres de las variables**, no sus
valores: al conectar se lee el `.env` en ese momento, así la conexión sigue
al archivo si cambia. La contraseña se lee de ahí y nunca se copia.

### Conexión manual desde la interfaz

Con `n` se abre un formulario por campos, sin armar URLs: se elige el motor
(con ←→) y se llenan servidor y puerto (vacíos: `127.0.0.1` y el puerto del
motor), usuario y base (opcional); en los motores de archivo, solo la ruta.
La contraseña se elige entre *pedir al conectar*, *variable de entorno* (su
nombre) o *comando*. `ctrl+t` prueba la conexión antes de guardar y
`ctrl+s` la guarda con campos sueltos (`driver`, `host`, `port`…).

Con `e` se edita una conexión en el mismo formulario; si tenía una URL, se
reparte en sus campos. En las conexiones de un `.env` solo cambian el nombre,
el modo y el grupo: los datos se editan en el archivo.

Si la contraseña es *pedir al conectar*, la interfaz la pide antes de
intentar (vacía si el usuario no tiene) y la recuerda hasta cerrar sqlark.

## Conexiones detectadas en `.env`

Al agregar una carpeta de proyectos se revisa cada subcarpeta (un nivel, sin
las ocultas) y se leen las variables de su `.env`:

- `DB_CONNECTION` (o `DB_DRIVER`), `DB_HOST`, `DB_PORT`, `DB_DATABASE` (o
  `DB_NAME`), `DB_USERNAME` (o `DB_USER`), `DB_PASSWORD` (o `DB_PASS`),
  `DB_SOCKET`, y `DATABASE_URL` o `DB_URL`.
- Con prefijo forman otra conexión: `REPORTS_DB_HOST`, `REPORTS_DB_DATABASE`…
  Si no dicen su motor, se usa el de la conexión principal.
- Solo se toman MySQL/MariaDB y SQLite: un `.env` de otro motor (`pgsql`,
  `sqlsrv` u otro tipo de base) se omite.
- En SQLite, una ruta relativa se toma desde la carpeta del proyecto; sin ruta
  se usa `database/database.sqlite`.
- Del `.env` se entienden comentarios, `export`, comillas simples y dobles
  (también de varias líneas) y referencias `${OTRA}`; un `$` suelto no se
  toca, así una contraseña como `pa$$word` llega tal cual. Si `OTRA` no está
  en el `.env`, se busca en las variables de entorno de la terminal.

Revisar de nuevo una carpeta **solo agrega** lo nuevo: nunca quita ni cambia
lo que ya está. Si una conexión nueva se llama igual que otra, se le antepone
el proyecto (`hotel-plazas`) y, si aún choca, un número.

## Contraseñas

Nunca en texto plano. sqlark rechaza `connections.toml` si encuentra una clave
`password` o una URL con contraseña. Orígenes, en orden:

1. `password_env`: nombre de una variable de entorno.
2. `password_cmd`: comando de shell cuya salida es la contraseña (por ejemplo
   `pass show …`, `secret-tool lookup …`, `op read …`). Se quita el salto de línea final.
3. La variable del `.env` del proyecto (conexiones detectadas).
4. `-p` en la línea de comandos: la pide al conectar.
5. Bóveda local cifrada (`vault.enc`, Argon2id + XChaCha20-Poly1305): cuando la bóveda está desbloqueada, las contraseñas escritas al conectar (BD o túnel SSH) se guardan cifradas automáticamente por nombre de conexión y no vuelven a pedirse salvo que fallen. Se abre con una contraseña maestra y permanece desbloqueada en el agente local durante `8h` por omisión (`vault_ttl` en la sección `[connection]` de `config.toml`, `SQLARK_VAULT_TTL` o `sqlark vault unlock --ttl`).
6. Si el servidor rechaza la conexión sin contraseña y hay terminal, se pide y se reintenta. Si la bóveda no está activa, se recuerda solo en memoria mientras sqlark está abierto.

Pasar la contraseña en la URL funciona, pero sqlark avisa porque queda en el
historial del shell.

*Roadmap*: lectura de `~/.my.cnf` e importación de conexiones desde otros clientes.

## Túnel SSH

Para bases que no están expuestas a la red y solo se alcanzan desde un
servidor (lo normal en producción). sqlark conecta al servidor SSH, abre un
puerto local solo en `127.0.0.1` y el adaptador conecta a él; al cerrar la
conexión se cierra el túnel. Funciona con cualquier motor de servidor.

```toml
[[connection]]
name = "ventas-prod"
driver = "mysql"
host = "127.0.0.1"          # visto desde el servidor SSH: la base está ahí mismo
port = 3306
user = "app"
database = "ventas"
password_env = "VENTAS_DB_PASSWORD"

[connection.ssh]
host = "bastion.ejemplo.com"  # o un alias de ~/.ssh/config
port = 22                     # opcional
user = "deploy"               # opcional: el del archivo SSH o el del sistema
key = "~/.ssh/ventas_prod"    # opcional: si no, el agente y ~/.ssh/id_*
password_env = "PROD_SSH_PW"  # opcional: contraseña SSH o frase de la llave
# password_cmd = "pass show ssh/prod"
# known_hosts = "~/.ssh/known_hosts_trabajo"
```

- **Servidor y puerto de la base** son los que ve el servidor SSH:
  `127.0.0.1` si la base corre en él, o el nombre interno de otro equipo de
  su red. También sirve un socket unix (`socket=/run/mysqld/mysqld.sock`).
- **Modo producción por omisión**: a esos servidores normalmente solo se
  llega así. Con `production = false` (o eligiendo otro modo en el
  formulario) se cambia; `read_only = true` manda sobre todo.
- **Cómo entra**: primero la llave indicada, las de `~/.ssh/config` del
  alias, las del agente (`SSH_AUTH_SOCK`) y las de siempre (`id_ed25519`,
  `id_ecdsa`, `id_rsa`); luego la contraseña. Una llave cifrada usa como
  frase la misma contraseña SSH. Si el servidor pide contraseña y no hay
  ninguna, la interfaz la pide (y la recuerda solo mientras sqlark está
  abierto); nunca se escribe en disco.
- **`~/.ssh/config`**: si `host` es un alias, se toman su `HostName`, `Port`,
  `User` e `IdentityFile` (con comodines en `Host`). `ProxyJump`, `Include` y
  los bloques `Match` no se leen.
- **Servidores conocidos**: la llave del servidor siempre se verifica con
  `~/.ssh/known_hosts` (y la lista del equipo). Un servidor nuevo muestra su
  huella y solo se agrega si lo confirmas; si la llave **cambió**, no se
  conecta (puede ser alguien haciéndose pasar por él): verifícalo y quita la
  línea vieja del archivo. El archivo que escribe sqlark lo entiende
  cualquier cliente SSH.
- **Cortes de red**: el túnel pregunta cada 15 s si el servidor sigue ahí.
  Si se corta, el puerto local se mantiene y la siguiente consulta vuelve a
  conectar (verificando otra vez la llave), así una base abierta se recupera
  sola.
- **TLS**: por el túnel la conexión ya va cifrada y el certificado de la base
  no coincide con `127.0.0.1`; con `tls=true` usa mejor `preferred` o
  `skip-verify`.
- El servidor SSH debe permitir reenviar puertos (`AllowTcpForwarding`).
  Un archivo (SQLite) no va por túnel.

En el formulario (`n` / `e`), «Túnel SSH ‹ Sí ›» muestra sus campos y pone
la conexión en producción; `ctrl+t` prueba todo el camino y, si el servidor
SSH es nuevo, muestra la huella: `ctrl+y` confía en él y vuelve a probar.

Desde la línea de comandos, para una URL:

```sh
sqlark ping mysql://app@127.0.0.1/ventas --ssh deploy@bastion.ejemplo.com:22 --ssh-key ~/.ssh/ventas_prod -p
sqlark ls ventas-prod --ssh-password     # pide la contraseña SSH o la frase de la llave
```

Si hay terminal, un servidor nuevo muestra su huella y pregunta antes de
confiar.

## SQLite

- Abrir un archivo que no existe es error, para no crear bases vacías por una
  errata. Usa `--create` para crearlo.
- `--read-only` abre el archivo en solo lectura.
- Un archivo que no es una base SQLite se rechaza al abrir, con un error claro.

## Solo lectura en MySQL / MariaDB

Con `read_only = true` (o `--read-only`) cada conexión del pool se abre con
`SET SESSION TRANSACTION READ ONLY`: el servidor rechaza cualquier escritura,
no solo la interfaz.
- Se activan `foreign_keys` y `busy_timeout` (5 s) en cada conexión.

## Variables de entorno

| Variable | Qué hace |
|---|---|
| `XDG_CONFIG_HOME`, `XDG_STATE_HOME`, `XDG_RUNTIME_DIR` | Dónde van los archivos (ver «Rutas»). |
| `SQLARK_VAULT_TTL` | Cuánto queda abierta la bóveda; manda sobre `connection.vault_ttl`. |
| `SQLARK_NO_SPLASH` | Sin animación de arranque; manda sobre `appearance.splash`. |
| `SSH_AUTH_SOCK` | Agente SSH para los túneles. |
| `USER`, `LOGNAME`, `USERNAME` | Usuario SSH cuando la conexión no lo dice. |
| La que indique `password_env` | Contraseña de la base o del túnel SSH. |

## Línea de comandos

`sqlark --help` y `sqlark <comando> --help` describen cada opción.

| Comando | Qué hace |
|---|---|
| `sqlark` | Abre la interfaz (`--no-splash`, `--demo` con conexiones de ejemplo). |
| `sqlark ping <conexión>` | Prueba la conexión. |
| `sqlark ls <conexión>` | Lista bases o tablas. |
| `sqlark conn list`, `sqlark conn path` | Conexiones guardadas y la ruta del archivo. |
| `sqlark drivers` | Motores incluidos. |
| `sqlark import`, `sqlark export` | Correr guiones `.sql`, cargar CSV, respaldar y exportar. |
| `sqlark vault status\|unlock\|lock\|passwd\|reset` | Bóveda de contraseñas. |
| `sqlark version` | Versión de sqlark y de cada motor. |

Opciones para todos los comandos: `--timeout` (10 s por omisión) y `--debug`.
Las de conexión (`ping`, `ls`, `import`, `export`): `-p/--password`,
`--create`, `--read-only`, `--ssh`, `--ssh-key` y `--ssh-password`.

## Compatibilidad

Desde la 1.0 estos formatos están congelados: una versión 1.x lee lo que
escribió cualquier 1.x anterior, y los guiones que usan la línea de comandos
siguen funcionando.

- **Archivos** (`connections.toml`, `config.toml`, `keymap.toml`,
  `prefs.toml` con el espacio de trabajo, `queries.jsonl` y `vault.enc`):
  se pueden agregar claves nuevas, siempre opcionales; las que existen no se
  renombran, no se quitan ni cambian de tipo.
- **Atajos**: los nombres de pantalla y de acción de `keymap.toml` no
  cambian; una acción nueva se agrega.
- **Línea de comandos y variables de entorno**: se pueden agregar comandos,
  opciones y variables; las que existen no se renombran, no se quitan ni
  cambian su valor por omisión.
- **Bóveda**: `vault.enc` lleva su versión de formato. Si alguna vez cambia,
  sqlark sigue leyendo la anterior y la convierte al guardar.
- Un cambio incompatible solo puede llegar en una 2.0, y con migración.

Volver a una versión anterior no está garantizado: una 1.0 rechaza en
`connections.toml` una clave que agregó una 1.x posterior, y en los demás
archivos la ignora y la pierde al guardar.

Si sqlark encuentra dañado `config.toml`, `keymap.toml` o `prefs.toml`, avisa,
usa los valores por omisión y antes de reescribirlo guarda una copia del
archivo original en `<archivo>.bak`.
