# Versiones y motores versionados

sqlark está dividido en **motores** (engines): partes con una responsabilidad
clara y **su propia versión**. Así, cuando algo falla se sabe de qué motor viene,
y queda registro de qué versión de cada motor funcionó.

Todas las versiones siguen [SemVer](https://semver.org/lang/es/) `MAYOR.MENOR.PARCHE`:

- **PARCHE**: corrección sin cambio de comportamiento esperado.
- **MENOR**: función u opción nueva que no rompe lo que ya funciona.
- **MAYOR**: cambio que rompe compatibilidad (comandos o banderas que cambian o
  desaparecen, formato de `connections.toml`, interfaz del contrato de adaptadores).

## Versión general de sqlark (la pone el mantenedor)

- Vive en la **primera línea de `CHANGELOG.md`**: `# version=X.Y.Z`. Es la única fuente.
- `scripts/version.sh` la lee; `install.sh` y `make build` la compilan en el
  binario (`sqlark version`). Si el código no es exactamente el tag `vX.Y.Z` se
  agrega `+g<commit>` y `.dirty` si hay cambios sin commit.
- El workflow de release se niega a publicar si el tag no coincide con ella.
- Cubre todo sqlark, incluida la infraestructura sin versión propia.

## Versión de cada motor (se sube al cerrar el trabajo)

Cada motor tiene un archivo `VERSION` con una sola línea `X.Y.Z`, embebido en el
binario (`engine_version.go`, `EngineVersion()`). `sqlark version` muestra todos.

| Motor | Carpeta | Qué es |
|---|---|---|
| `driver` | `internal/driver` | Contrato de adaptadores: interfaces, capacidades, categorías de error, registro, `sqlbase` y `drivertest`. MAYOR = cambio que obliga a tocar los adaptadores. |
| `cli` | `internal/cli` | Motor de comandos (`ping`, `ls`, `drivers`, `conn`, `import`, `export`, `version`). |
| `config` | `internal/config` | Conexiones guardadas (`connections.toml`: carpetas, grupos y conexiones), historial de uso, origen de contraseñas y detección en `.env` (incluye `envfile`). MAYOR = formato del archivo. |
| `complete` | `internal/complete` | Autocompletado de SQL: lee la sentencia del cursor y sugiere tablas, columnas, valores, funciones y palabras clave según la posición. |
| `data` | `internal/data` | Motor de datos: páginas, guardado en transacción, SQL libre, vista previa y carga de filas en lotes (incluye `sqltext`). |
| `dsn` | `internal/dsn` | Interpretación de URLs y rutas de archivo. |
| `schema` | `internal/schema` | Estructura: modos y confirmación de crear, editar y eliminar bases y tablas, y paso de los planes al adaptador. |
| `transfer` | `internal/transfer` | Importar y exportar: carga de guiones `.sql`, respaldo SQL, exportación a CSV, JSON o XLSX e importación de CSV a una tabla (incluye `script`). |
| `session` | `internal/session` | Sesiones: abrir, reutilizar y cerrar conexiones; contraseñas y explicación de errores. |
| `tunnel` | `internal/tunnel` | Túneles SSH: verificación de servidores conocidos, llaves, agente y contraseña, alias de `~/.ssh/config`, reenvío del puerto local y reconexión. |
| `vault` | `internal/vault` | Bóveda local cifrada (Argon2id + XChaCha20-Poly1305) y agente de llaves en memoria con expiración configurable. |
| `theme` | `internal/theme` | Identidad visual: paleta, estilos, glifos y color de cada motor. MAYOR = cambio de papeles de la paleta que obliga a tocar la interfaz. |
| `tui` | `internal/tui` | Interfaz interactiva (incluye `fx`, `keys`, `palette`, `suggest`, `vaultgate`, `splash`, `home`, `dbview`, `ddlform` y `transferform`). |
| `drivers/mysql` | `internal/drivers/mysql` | Adaptador MySQL / MariaDB. |
| `drivers/sqlite` | `internal/drivers/sqlite` | Adaptador SQLite. |
| `drivers/postgres` | `internal/drivers/postgres` | Adaptador PostgreSQL (planeado, `0.0.0`; fuera del binario). |
| `drivers/mssql` | `internal/drivers/mssql` | Adaptador SQL Server (planeado, `0.0.0`; fuera del binario). |

**Infraestructura sin versión propia** (sus cambios solo cuentan para la versión
general): `cmd/sqlark`, `internal/buildinfo`, `internal/drivers/all`, `scripts/`,
`install.sh`, CI y documentación.

### Adaptadores

- La versión del adaptador también está en `Info.Version` (se llena con su
  `EngineVersion()`), y aparece en `sqlark drivers`, en la salida de `ping` y
  **en cada error de conexión** (`[adaptador mysql 1.0.0]`), para saber
  exactamente qué versión falló.
- La carpeta se llama igual que el adaptador (`internal/drivers/<Info.Name>`).
- Un adaptador planeado empieza en `0.0.0`; al funcionar por primera vez
  (experimental) pasa a `0.1.0`; al volverse estable, a `1.0.0`.

### Motor nuevo

1. Crear `internal/<motor>/VERSION` con `1.0.0` (o `0.0.0` si es un adaptador planeado).
2. Copiar `engine_version.go` de otro motor cambiando el `package`.
3. Si no es adaptador: agregarlo a `engines` en `internal/cli/engines.go`.
   Si es adaptador: poner `Version: EngineVersion()` en su `Info` e importarlo en `drivers/all`.
4. Agregarlo a la tabla de arriba.

`TestEngineVersions` falla si falta cualquiera de los pasos, y `TestChangelog`
si la primera línea de `CHANGELOG.md` no es `# version=x.y.z`.

## CHANGELOG

```markdown
# version=0.1.0

# Changelog
…
## [Unreleased]

Párrafo que cuenta, en palabras de quien usa sqlark, qué cambia con esta
versión y qué significa en la práctica.

### Added
- **Listado de columnas**: al explorar una tabla ves sus columnas con su tipo
  y si aceptan vacíos (driver 1.1.0, adaptador mysql 1.1.0).
```

- Las entradas van solo en `## [Unreleased]`, en la categoría que toque:
  `Added`, `Changed`, `Deprecated`, `Removed`, `Fixed`, `Security`. Se agregan;
  nunca se borra ni se reescribe lo que ya está.
- Cada versión abre con un párrafo que resume qué cambia para quien usa sqlark.
- Formato: `- **Título corto**: qué cambió para quien usa sqlark`, en frases
  completas que terminan en punto, cortadas a unas 76 columnas.
- **Sin nombres de archivos, comandos, opciones ni funciones**: se describe lo
  que la persona puede hacer, no cómo se escribe.
- Si la entrada sube la versión de un motor, termina con el motor y su versión
  nueva entre paréntesis.
- Solo cambios grandes: los ajustes a algo que ya tiene entrada en
  `[Unreleased]` no llevan entrada nueva.

## Cerrar un trabajo

1. Revisar qué cambió (`git status`, `git diff`, `git log main..HEAD`).
2. Subir la versión de los motores tocados, **una sola vez por rama**: si
   `git diff main...HEAD -- internal/<motor>/VERSION` ya muestra un cambio, no se
   vuelve a subir, salvo que el trabajo nuevo pida un nivel mayor.
3. `go test ./...` (incluye las pruebas de versiones y del CHANGELOG).
4. Agregar las entradas en `## [Unreleased]` citando las versiones de motor.
5. Commit en [Conventional Commits](https://www.conventionalcommits.org/es/) con
   el motor como alcance: `feat(mysql): …`, `fix(cli): …`, `refactor(driver): …`.

## Liberar una versión

1. `./up-version.sh` (o `./up-version.sh X.Y.Z`): sugiere la versión según
   `[Unreleased]`, renombra esa sección a `## [X.Y.Z] - AAAA-MM-DD`, abre un
   `## [Unreleased]` vacío, cambia la primera línea a `# version=X.Y.Z` y
   actualiza la versión del aviso de estado de `README.md`.
   `./up-version.sh --rollback` deshace la última si te equivocaste.
2. `go test ./...`, commit (`chore(release): vX.Y.Z`) y `git tag vX.Y.Z` sobre ese commit.
3. `git push && git push --tags`: el workflow de release verifica, compila y
   publica el Release en GitHub con los binarios, los paquetes `.deb`,
   `checksums.txt` y, como
   descripción, la sección de la versión en `CHANGELOG.md`. Las
   versiones `0.x` solo se verifican: los releases se publican desde la 1.0.
4. `./install.sh`: `sqlark version` muestra `X.Y.Z` sin sufijo.

La versión general sube según lo que traiga `[Unreleased]`: MAYOR si algo rompe
compatibilidad, MENOR si hay `Added`, PARCHE si solo hay correcciones. Mientras
sqlark esté en `0.x`, un cambio que rompe compatibilidad sube el MENOR.
