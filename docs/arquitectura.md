# Arquitectura

sqlark separa tres capas. La regla principal: **las capas de arriba solo
hablan con interfaces**, nunca con un motor concreto.

```
┌──────────────────────── cmd/sqlark ─────────────────────────┐
│ internal/cli                internal/tui (+ internal/theme)  │
└──────────────┬───────────────────────────────────────────────┘
               │ usa interfaces
┌──────────────▼──────────────┐  ┌───────────────────────────┐
│ internal/config  (conexiones)│  │ features (fase 1+):       │
│ internal/dsn     (URL→config)│  │ export, import, edición…  │
└──────────────┬──────────────┘  └─────────────┬─────────────┘
               │                                │
┌──────────────▼────────────────────────────────▼─────────────┐
│ internal/driver: Driver, Conn, Dialect, capacidades, registro│
└───────┬──────────────┬──────────────┬──────────────┬────────┘
   drivers/mysql   drivers/sqlite  drivers/postgres drivers/mssql
   (estable)       (estable)       (planeado)       (planeado)
```

## Paquetes

| Paquete | Responsabilidad |
|---|---|
| `cmd/sqlark` | Punto de entrada; maneja señales (`Ctrl+C` cancela). |
| `internal/cli` | Subcomandos (`ping`, `ls`, `drivers`, `conn`, `version`); sin argumentos abre la TUI. |
| `internal/theme` | Identidad visual: paleta «Alba» (oscura y clara), estilos semánticos, glifos y color de cada motor. Ver [identidad.md](identidad.md). |
| `internal/tui` | Interfaz interactiva: orquesta el arranque y la pantalla principal, el reloj de animaciones y el tema según el fondo. |
| `internal/tui/fx` | Piezas comunes de movimiento y composición: lienzo de celdas, curvas de suavizado, horizonte de marca, superposición de ventanas. |
| `internal/tui/splash` | Pantalla de arranque animada («amanecer»). |
| `internal/tui/home` | Pantalla principal: árbol de conexiones (leído y guardado en `connections.toml`), conexiones vivas con sus bases y tablas, detalle y ventanas para agregar, mover y quitar. |
| `internal/tui/dbview` | Vista de base: pestañas de trabajo (cada una, una tabla con su filtro y posición) con espacio de trabajo que se guarda al salir, lista de tablas ordenable (uso, recientes, frecuentes, a-z, propio; fijadas), rejilla de datos editable con cambios pendientes (compartidos por las pestañas de la misma tabla) y columnas elegidas para copiar, estructura (columnas, índices, relaciones, DDL, info) y barra de consulta. Lee y escribe solo a través de su interfaz `Source`; por ahora la implementa una base de ejemplo en memoria. |
| `internal/config` | Rutas XDG; lee y guarda `connections.toml` (carpetas, grupos, conexiones) de forma atómica; historial de uso; preferencias de la interfaz (`prefs.toml`: orden y uso de tablas, espacio de trabajo de cada base); origen de contraseñas; detección de conexiones en `.env`. |
| `internal/config/envfile` | Lector de archivos `.env` (comillas, multilínea, `${VAR}`); solo lee. |
| `internal/session` | Motor de sesiones: resuelve lo que se pide abrir (nombre, URL o archivo), obtiene la contraseña sin guardarla, abre con el adaptador, explica los errores y mantiene las conexiones abiertas. CLI y TUI conectan solo por aquí. |
| `internal/dsn` | Convierte URL o ruta de archivo en `driver.ConnConfig`. Solo consulta el registro. |
| `internal/driver` | El contrato: interfaces, `Info`, `Status`, capacidades, errores, registro. |
| `internal/driver/drivertest` | Suite de conformidad que todo motor debe pasar. |
| `internal/driver/sqlbase` | Base común de los adaptadores sobre `database/sql`: pool, ping y validación al abrir, cierre único, sesión inicial (solo lectura), consultas con errores clasificados. |
| `internal/drivers/*` | Un paquete por motor. Se registran en `init()`. |
| `internal/drivers/all` | Importa todos los motores; es lo único que la CLI importa de ellos. |
| `internal/buildinfo` | Versión, commit y fecha inyectados al compilar. |

## Motores versionados

Cada paquete con responsabilidad propia (`driver`, `cli`, `config`, `dsn` y cada
adaptador en `drivers/`) es un **motor con versión propia** (`VERSION` embebido).
`sqlark version` los lista; los errores de conexión incluyen la versión del
adaptador. Detalles en [versiones.md](versiones.md).

## El contrato de motores

```go
type Driver interface {
    Info() Info
    Open(ctx, ConnConfig) (Conn, error)
}

type Conn interface {
    Ping(ctx) error
    Server(ctx) (ServerInfo, error)   // sabor real (mysql/mariadb) y versión
    Dialect() Dialect
    Close() error
}

type Dialect interface {
    Name() string
    QuoteIdent(string) string         // `x` vs "x"
    Placeholder(n int) string         // ? vs $1
}
```

### Núcleo mínimo + capacidades opcionales

Un motor implementa el núcleo y, además, las **capacidades** que pueda. Cada
capacidad es una interfaz pequeña que se detecta con *type assertion*:

| Capacidad | Interfaz | Para qué |
|---|---|---|
| `databases` | `DatabaseLister` | Listar bases |
| `tables` | `TableLister` | Listar tablas y vistas |
| *futuro* `columns`, `query`, `tx`, `edit`, `ddl`… | | Grid, edición, estructura |

El motor declara sus capacidades en `Info.Capabilities`. La UI consulta
`Info.Has(cap)` para mostrar u ocultar acciones, y llama a helpers como
`driver.ListTables`, que devuelven `ErrUnsupported` si la capacidad no existe.

Ventajas:

- Un motor nuevo puede publicarse con poco y crecer de a poco.
- La UI nunca se rompe por un motor incompleto: simplemente no muestra lo que no hay.
- `drivertest` verifica que **lo declarado esté implementado y funcione**.

### Estados de un motor

| Estado | Significado | Qué valida `drivertest` |
|---|---|---|
| `planeado` | Se conoce (aparece en `drivers`, reconoce su URL) pero no conecta. | `Open` devuelve `ErrNotImplemented`; no declara capacidades. |
| `experimental` | Funciona en lo que declara; puede cambiar. | Conexión + cada capacidad declarada. |
| `estable` | Soportado y probado en CI contra servidores reales. | Igual, y además corre en el workflow de integración. |

### Registro

Cada motor se registra en su `init()` con `driver.Register`. El registro indexa
por nombre, alias, esquema de URL y extensión de archivo, y **rechaza
conflictos** (dos motores con el mismo esquema, por ejemplo). Un test en
`drivers/all` revisa todos los motores juntos.

MySQL y MariaDB comparten motor (`mysql`, alias `mariadb`): mismo protocolo y
driver de Go. El sabor real se detecta al conectar con `VERSION()`, y queda en
`ServerInfo.Flavor` para que, cuando haga falta, se ajusten diferencias de SQL.

### Errores

Los motores envuelven sus errores con categorías comunes usando `driver.Wrap`
o `driver.Classify`:

| Categoría | Cuándo |
|---|---|
| `ErrAuth` | usuario o contraseña rechazados, sin permiso |
| `ErrUnreachable` | no se llega al servidor o no se abre el archivo |
| `ErrTimeout` | el servidor no respondió a tiempo |
| `ErrCanceled` | se canceló (Ctrl+C) |
| `ErrNotFound` | la base de datos pedida no existe |
| `ErrTLS` | falló el certificado o la negociación cifrada |
| `ErrConfig` | falta un dato o un parámetro no es válido |
| `ErrClosed` | la conexión ya se cerró |
| `ErrNotImplemented`, `ErrUnsupported`, `ErrUnknownDriver` | motor planeado, capacidad no declarada, motor desconocido |

`driver.ClassifyCommon` reconoce lo que no depende del motor (red, DNS, TLS,
contexto); cada adaptador solo traduce sus códigos propios. `driver.Open`
agrega la versión del adaptador a cualquier error, y `drivertest` verifica que
los adaptadores respeten el contrato (`ErrNotFound`, `ErrClosed`,
`ErrCanceled`). La CLI y la TUI deciden qué mostrar (pedir la contraseña,
sugerir qué revisar) según la categoría, sin conocer los códigos de cada motor.

### Sesiones

`internal/session` es el único camino para conectar:

- `session.FromArg` / `FromSaved` convierten un nombre guardado, una URL o un
  archivo en un `Target` (sin contraseña a la vista).
- `session.Open` obtiene la contraseña (variable, comando, `.env` o la que
  escribe el usuario), abre con `driver.Open` y, si el servidor la rechaza sin
  contraseña, la pide una vez.
- `session.Manager` mantiene las conexiones abiertas: dos pedidos a la vez de
  la misma conexión comparten un solo intento, una conexión caída se vuelve a
  abrir y las contraseñas escritas solo viven en memoria mientras sqlark corre.
- `ConnConfig` nunca muestra la contraseña al imprimirse ni en los registros.

## Decisiones

- **Go + binario estático (sin CGO)**: arranque instantáneo y distribución simple.
  Por eso SQLite usa `modernc.org/sqlite` (Go puro).
- **Motores dentro del repo** (no plugins dinámicos): los plugins de Go son
  frágiles entre versiones; compilar todo junto mantiene un solo binario. El
  paquete es `internal/` hasta que la API se estabilice.
- **Sin SQL armado en la UI**: todo SQL específico del motor vive en su paquete
  o en su `Dialect`.
- **Seguridad por defecto**: no se crean archivos SQLite sin `--create`, no se
  aceptan contraseñas en texto plano en la configuración y se avisa si vienen en la URL.
