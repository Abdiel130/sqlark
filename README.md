# sqlark

**Cliente de bases de datos para la terminal: rápido como una TUI.**

Abre en milisegundos, navega con el teclado, edita una celda con `Enter` y guarda
todo con `Ctrl+S` dentro de una transacción. Sin modos escondidos.

> **Estado: fase 0.** Ya existen la arquitectura de motores, la conexión a
> MySQL, MariaDB y SQLite, y la introspección básica desde la línea de comandos.
> La interfaz interactiva (TUI) llega en la fase 1. Ver el [roadmap](docs/roadmap.md).

## Por qué

- Las TUIs existentes son buenas para *consultar* o para *editar*, pero no para las dos.
- sqlark busca **velocidad de terminal + flujo + atajos directos**.

Principios:

1. **Rápida**: binario único en Go, sin runtime, arranque < 100 ms.
2. **Intuitiva**: `Enter` sobre un valor = lo editas.
3. **Segura**: nada se escribe sin confirmar con `Ctrl+S`, y todo va en una transacción.
4. **Extensible**: cada motor es un adaptador que implementa una interfaz; agregar un
   motor no toca la UI.

## Motores

| Motor | Estado | Cómo abrirlo |
|---|---|---|
| MySQL | estable | `mysql://usuario@host:3306/base` |
| MariaDB | estable | `mariadb://usuario@host:3306/base` |
| SQLite | estable | `archivo.db`, `sqlite:/ruta/archivo.sqlite` |
| PostgreSQL | planeado | `postgres://…` |
| SQL Server | planeado | `sqlserver://…` |

`sqlark drivers` muestra la lista actualizada con sus capacidades.
Los motores *planeados* ya se reconocen, pero responden "aún no implementado".

## Instalación

Requisitos: Linux (principal; incluye WSL) o macOS. Para compilar: Go 1.27+.

Desde el código (lo recomendado mientras no haya releases):

```sh
git clone https://github.com/Abdiel130/sqlark.git
cd sqlark
./install.sh            # compila y deja el binario en ~/.local/bin/sqlark
```

Desde un release publicado:

```sh
curl -fsSL https://raw.githubusercontent.com/Abdiel130/sqlark/main/install.sh | sh
# versión específica:  … | sh -s -- --version v0.1.0
```

Opciones del instalador: `--prefix /usr/local` (usa sudo solo si hace falta),
`--version vX.Y.Z`, `--from-source`, `--uninstall`. El binario es estático
(sin CGO), así que se puede copiar a otra máquina con el mismo sistema y arquitectura.

Con Go: `go install github.com/Abdiel130/sqlark/cmd/sqlark@latest`.

## Uso

```sh
sqlark                                          # interfaz interactiva: tus conexiones, bases y tablas
sqlark --no-splash                              # sin la animación de arranque
sqlark --demo                                   # con conexiones de ejemplo, sin tocar tu configuración
sqlark drivers                                  # motores disponibles
sqlark ping mysql://root@127.0.0.1:3306 -p      # prueba conexión (-p pide contraseña)
sqlark ls mysql://root@127.0.0.1:3306 -p        # lista bases
sqlark ls mysql://root@127.0.0.1:3306/app -p    # lista tablas de "app"
sqlark ping ./datos.sqlite                      # SQLite por ruta
sqlark ping nueva.db --create                   # crea el archivo si no existe
sqlark ping local                               # conexión guardada
sqlark conn list                                # conexiones guardadas
sqlark version
```

Si el servidor rechaza la conexión sin contraseña y estás en una terminal,
sqlark te la pide y reintenta.

### Conexiones guardadas

`~/.config/sqlark/connections.toml` (`sqlark conn path` muestra la ruta):

```toml
[[connection]]
name = "local"
url = "mariadb://root@127.0.0.1:3306/app"
password_env = "LOCAL_DB_PASSWORD"

[[connection]]
name = "produccion"
driver = "mysql"
host = "db.ejemplo.com"
user = "lectura"
database = "ventas"
read_only = true
params = { tls = "true" }
password_cmd = "pass show bd/produccion"

[[connection]]
name = "inventario"
path = "~/datos/inventario.sqlite"
```

Las contraseñas **nunca** se guardan en texto plano: sqlark rechaza el archivo si
encuentra una. Detalles en [docs/configuracion.md](docs/configuracion.md).

### Importar y exportar

```sh
sqlark export local --db app -o app.sql.gz          # respaldo SQL de la base (estructura y datos)
sqlark export local --db app -t clientes -o c.csv   # una tabla a CSV (o .json, .xlsx, .csv.gz)
sqlark export local --db app -t clientes --columns id,nombre --where "saldo > 0" --order nombre -o c.xlsx
sqlark export local --db app -q "SELECT …" -o r.json  # el resultado de una consulta
sqlark export local --db app --no-data              # solo la estructura, a la salida estándar
sqlark export local --db app --create-db -o app.sql # con CREATE DATABASE y USE
sqlark import local respaldo.sql --db app_copia     # carga el guion en una base
sqlark import local completo.sql                    # en la raíz del servidor (el guion elige sus bases)
sqlark import local respaldo.sql --db app --continue  # sigue aunque una sentencia falle
sqlark import local datos.csv --db app --table clientes  # carga un CSV en una tabla
sqlark import local datos.csv --db app --table clientes --upsert --map id=1 --map nombre=Cliente
```

El guion (`.sql` o `.sql.gz`) se lee de la máquina donde corre sqlark y se
ejecuta sentencia por sentencia en una sola sesión, con avance y `Ctrl+C`
para cancelar; respeta `DELIMITER`, así que carga rutinas y disparadores.
Antes de cargar pide confirmación: en una conexión de producción hay que
escribir el nombre de la base (o de la conexión, si se carga en la raíz);
sin terminal se pasa con `--confirm <nombre>` o, en modo normal, con `-y`.
Una conexión de solo lectura no permite importar.

Un CSV se carga en una tabla que ya existe: el separador, el encabezado y la
codificación (UTF-8 o Windows-1252) se detectan, y cada campo va a la
columna del mismo nombre (o en orden, sin encabezado) salvo que `--map`
diga otra cosa. Todo va en una transacción: si una fila falla se dice su
línea y no queda ninguna. Con `--upsert`, la fila cuya llave primaria ya
existe se actualiza. En XLSX los números y las fechas quedan como tales y
NULL es una celda vacía.

En la interfaz: `i` importa y `E` exporta desde el árbol de conexiones
(sobre la conexión, una base o una tabla; `i` sobre una tabla carga un CSV
con vista previa y emparejamiento de columnas). En la vista de base, `E`
exporta la tabla o lo que se ve en la rejilla (columnas elegidas, filtro y
orden), y sobre los resultados de la consola, el resultado; `i` en la lista
de tablas (o `I` en los datos) importa un CSV a la tabla.

## Desarrollo

```sh
./run.sh                # compila y abre sqlark sin instalarlo (acepta los mismos argumentos)
make help               # todos los objetivos
make build              # bin/sqlark
make test               # pruebas unitarias (SQLite)
make db-up              # MySQL 8.4 y MariaDB 11.4 en Docker (puertos 13306/13307)
make test-integration   # pruebas contra servidores reales
make db-down
```

- Arquitectura: [docs/arquitectura.md](docs/arquitectura.md)
- Identidad visual y diseño de la interfaz: [docs/identidad.md](docs/identidad.md)
- Agregar un motor: [docs/agregar-un-driver.md](docs/agregar-un-driver.md)
- Versiones y motores versionados: [docs/versiones.md](docs/versiones.md)
- Ideas y visión completa: [docs/ideas.md](docs/ideas.md)

## Contribuir

Los aportes son bienvenidos: issues, ideas, PRs y forks. Lee
[CONTRIBUTING.md](CONTRIBUTING.md). Para integrar un PR es necesario firmar el
[CLA](CLA.md) (un bot lo pide en tu primer PR; basta con un comentario).

## Licencia

Copyright (C) 2026 Abdiel Chávez.

sqlark es software libre bajo la [GNU General Public License v3.0](LICENSE)
(GPL-3.0-only): puedes usarlo, estudiarlo, modificarlo y redistribuirlo, y
cualquier versión modificada que distribuyas debe seguir siendo GPL con su código
fuente disponible. El autor conserva el copyright del proyecto; las
contribuciones se reciben bajo el [CLA](CLA.md), que permite al autor ofrecer
el proyecto también bajo otras licencias.

El nombre "sqlark" identifica a este proyecto; los forks deben usar un nombre
distinto para no confundirse con la versión oficial.
