# Configuración

## Rutas

sqlark sigue la convención XDG:

| Archivo | Ruta |
|---|---|
| Conexiones | `$XDG_CONFIG_HOME/sqlark/connections.toml` (por defecto `~/.config/sqlark/connections.toml`) |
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
`database`, `path`, `params`, `read_only`, `password_env`, `password_cmd`.
Si se usan `url` y campos sueltos a la vez, los campos sueltos ganan.
Una clave desconocida es error (para detectar erratas).

## Contraseñas

Nunca en texto plano. sqlark rechaza `connections.toml` si encuentra una clave
`password` o una URL con contraseña. Orígenes, en orden:

1. `password_env`: nombre de una variable de entorno.
2. `password_cmd`: comando de shell cuya salida es la contraseña (por ejemplo
   `pass show …`, `secret-tool lookup …`, `op read …`). Se quita el salto de línea final.
3. `-p` en la línea de comandos: la pide al conectar.
4. Si el servidor rechaza la conexión sin contraseña y hay terminal, se pide y se reintenta.

Pasar la contraseña en la URL funciona, pero sqlark avisa porque queda en el
historial del shell.

*Roadmap*: llavero del sistema (keyring), lectura de `~/.my.cnf`, túnel SSH e
importación de conexiones desde otros clientes.

## SQLite

- Abrir un archivo que no existe es error, para no crear bases vacías por una
  errata. Usa `--create` para crearlo.
- `--read-only` abre el archivo en solo lectura.
- Se activan `foreign_keys` y `busy_timeout` (5 s) en cada conexión.
