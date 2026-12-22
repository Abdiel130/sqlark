# sqlark

**Cliente de bases de datos para la terminal: rápido, con el teclado y sin
miedo a escribir.**

Abre en milisegundos, navega con el teclado, edita una celda con `Enter` y guarda
todo con `Ctrl+S` dentro de una transacción. Sin modos escondidos.

> **Versión <!-- version -->1.1.0<!-- /version -->, estable.** MySQL, MariaDB y SQLite
> en Linux y macOS; Windows es experimental. Los archivos de configuración y la
> línea de comandos no cambian de forma incompatible dentro de una misma versión
> mayor ([compatibilidad](docs/configuracion.md#compatibilidad)).

## Qué hace

**Navegar y editar**
- Árbol de conexiones, bases y tablas con búsqueda en todo el árbol.
- Rejilla de datos con páginas, filtro (`WHERE`) y orden escritos en SQL,
  columnas a tu medida y selección de filas.
- `Enter` sobre una celda la edita; los cambios se acumulan y `Ctrl+S` los
  guarda todos en una transacción. Antes de escribir puedes ver una vista
  previa con el antes y el después.
- Estructura de cada tabla (columnas, índices, relaciones, DDL e info), y
  crear, editar o eliminar bases y tablas.
- Pestañas de trabajo; el espacio de trabajo de cada base se puede guardar y
  vuelve como lo dejaste.

**Consola SQL**
- Editor con autocompletado de tablas, columnas y palabras clave según el
  contexto, y varios resultados en pestañas.
- Historial de consultas por base, buscable (`F2`) y recorrible en el editor
  (`Alt+↑`/`Alt+↓`).

**Conexiones**
- Por URL, por ruta de archivo o guardadas en `connections.toml`.
- Detecta las conexiones de los proyectos de una carpeta leyendo sus `.env`.
- Túnel SSH para bases que solo se alcanzan desde un servidor.
- Conexiones de solo lectura y de producción: importar en producción pide
  escribir el nombre de la base para confirmar.

**Seguridad**
- Nunca guarda contraseñas en texto plano. Las guarda solo en una bóveda
  local cifrada que se abre con una contraseña maestra, o las toma de una
  variable de entorno o de un comando.
- Toda escritura va en una transacción y se confirma antes.

**Importar y exportar**
- Correr guiones `.sql` (también `.sql.gz`, con `DELIMITER`), cargar un CSV
  a una tabla y respaldar una base.
- Exportar una tabla, una consulta o lo que ves en la rejilla a CSV, JSON,
  XLSX o SQL.

**A tu gusto**
- Paleta de comandos (`F1`) con todo lo que se puede hacer en cada pantalla.
- Atajos configurables y ajustes (filas por página, esperas, tema, animaciones,
  historial) desde la paleta.
- Tema claro u oscuro según el fondo de la terminal, y soporte de ratón.

**Rápida**: abre en unos 3 ms y una tabla de un millón de filas en menos de
5 ms, porque nunca carga la tabla entera
([mediciones](docs/arquitectura.md#rendimiento)).

## Motores

| Motor | Estado | Cómo abrirlo |
|---|---|---|
| MySQL | estable | `mysql://usuario@host:3306/base` |
| MariaDB | estable | `mariadb://usuario@host:3306/base` |
| SQLite | estable | `archivo.db`, `sqlite:/ruta/archivo.sqlite` |

`sqlark drivers` muestra la lista con sus capacidades.

## Instalación

| Sistema | Estado |
|---|---|
| Linux (incluye WSL) | soportado |
| macOS | soportado |
| Windows | experimental: se compila, pero aún no se ha probado |

### Linux y macOS: instalador

Descarga el binario del último release, verifica su checksum y lo deja en
`~/.local/bin/sqlark`:

```sh
curl -fsSL https://raw.githubusercontent.com/Abdiel130/sqlark/main/install.sh | sh
```

Opciones: `--version vX.Y.Z` (una versión específica), `--prefix /usr/local`
(usa sudo solo si hace falta), `--from-source` (compila desde un clon del
repositorio; requiere Go 1.27+) y `--uninstall`. Ejemplo:
`curl -fsSL …/install.sh | sh -s -- --prefix /usr/local`.

Si al terminar avisa que `~/.local/bin` no está en tu `PATH`, agrega a tu
`~/.bashrc` o `~/.zshrc`:

```sh
export PATH="$HOME/.local/bin:$PATH"
```

### Debian, Ubuntu y derivados: paquete .deb

```sh
curl -fLO https://github.com/Abdiel130/sqlark/releases/latest/download/sqlark_linux_amd64.deb
sudo apt install ./sqlark_linux_amd64.deb
```

En ARM, `sqlark_linux_arm64.deb`. Queda en `/usr/bin/sqlark`; para
actualizar se repiten los mismos dos pasos y para quitarlo,
`sudo apt remove sqlark`.

### A mano

Cada [release](https://github.com/Abdiel130/sqlark/releases) trae el binario
de cada sistema en un `.tar.gz` (`.zip` en Windows) y `checksums.txt`. Es un
binario único y estático, sin dependencias:

```sh
curl -fLO https://github.com/Abdiel130/sqlark/releases/latest/download/sqlark_linux_amd64.tar.gz
tar -xzf sqlark_linux_amd64.tar.gz sqlark
install -D -m 0755 sqlark ~/.local/bin/sqlark
sqlark version
```

En macOS el archivo es `sqlark_darwin_arm64.tar.gz` (o `_amd64`); en
Windows, descomprime el `.zip` y deja `sqlark.exe` en una carpeta del `PATH`.
Con Go: `go install github.com/Abdiel130/sqlark/cmd/sqlark@latest`.

## Uso rápido

```sh
sqlark                                          # interfaz: tus conexiones, bases y tablas
sqlark --demo                                   # con conexiones de ejemplo, sin tocar tu configuración
sqlark ping mysql://root@127.0.0.1:3306 -p      # prueba una conexión (-p pide la contraseña)
sqlark ls mysql://root@127.0.0.1:3306/app -p    # lista las tablas de "app"
sqlark conn list                                # conexiones guardadas
sqlark export local --db app -t clientes -o c.xlsx   # una tabla a XLSX
sqlark import local respaldo.sql --db app_copia      # carga un guion
```

En la interfaz: `F1` abre la paleta de comandos, `?` la ayuda de la pantalla,
`F2` el historial de consultas y `Ctrl+Q` sale. Todo lo demás, con todos los
atajos, en la [guía de uso](docs/guia.md); archivos, opciones y variables, en
[configuración](docs/configuracion.md).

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
password_cmd = "pass show bd/produccion"

[[connection]]
name = "inventario"
path = "~/datos/inventario.sqlite"
```

Las contraseñas **nunca** se guardan en texto plano: sqlark rechaza el archivo si
encuentra una.

## Lo que viene

Después de la 1.0 (ver el [roadmap](docs/roadmap.md)):

- Motores PostgreSQL y SQL Server.
- Windows soportado y probado.
- Túnel SSH con saltos entre varios servidores.
- Comparar esquemas o datos entre dos bases (solo informativo).
- Importar XLSX y JSON, importar un CSV a una tabla nueva, y exportar a TSV
  y a tablas de Markdown.
- Explorador de archivos para elegir guiones y destinos, y subir un archivo
  cuando sqlark corre en otro servidor.
- Importar conexiones desde otros clientes.

## Desarrollo

```sh
./run.sh                # compila y abre sqlark sin instalarlo (acepta los mismos argumentos)
make help               # todos los objetivos
make build              # bin/sqlark
make test               # pruebas unitarias (SQLite)
make db-up              # MySQL 8.4 y MariaDB 11.4 en Docker (puertos 13306/13307)
make test-integration   # pruebas contra servidores reales
make db-down
make bench              # metas de rendimiento (SQLite temporal)
```

Las pruebas de `testdata/*.txt` congelan los formatos de los archivos, los
atajos y la línea de comandos; si una falla, ver «Compatibilidad» en
[docs/configuracion.md](docs/configuracion.md#compatibilidad).

- Guía de uso con todos los atajos: [docs/guia.md](docs/guia.md)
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
