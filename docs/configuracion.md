# Configuración

## Rutas

sqlark sigue la convención XDG:

| Archivo | Ruta |
|---|---|
| Conexiones | `$XDG_CONFIG_HOME/sqlark/connections.toml` (por defecto `~/.config/sqlark/connections.toml`) |
| Bóveda cifrada | `$XDG_CONFIG_HOME/sqlark/vault.enc` (por defecto `~/.config/sqlark/vault.enc`) |
| Agente de bóveda | `$XDG_RUNTIME_DIR/sqlark/agent.sock` (o `$XDG_STATE_HOME/sqlark/agent.sock`) |
| Último uso y preferencias | `$XDG_STATE_HOME/sqlark/history.toml` y `prefs.toml` |
| Preferencias *(fase 1)* | `~/.config/sqlark/config.toml` |
| Atajos *(fase 1)* | `~/.config/sqlark/keymap.toml` |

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
- Nombres de motor de los frameworks: `pgsql` es PostgreSQL y `sqlsrv` es SQL
  Server. Un motor desconocido (de otro tipo de base) se omite.
- En SQLite, una ruta relativa se toma desde la carpeta del proyecto; sin ruta
  se usa `database/database.sqlite`.
- Del `.env` se entienden comentarios, `export`, comillas simples y dobles
  (también de varias líneas) y referencias `${OTRA}`; un `$` suelto no se
  toca, así una contraseña como `pa$$word` llega tal cual.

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
5. Bóveda local cifrada (`vault.enc`, Argon2id + XChaCha20-Poly1305): cuando la bóveda está desbloqueada, las contraseñas escritas al conectar (BD o túnel SSH) se guardan cifradas automáticamente por nombre de conexión y no vuelven a pedirse salvo que fallen. Se abre con una contraseña maestra y permanece desbloqueada en el agente local durante `8h` por omisión (`vault_ttl` en `prefs.toml`, `SQLARK_VAULT_TTL` o `sqlark vault unlock --ttl`).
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
