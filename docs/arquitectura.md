# Arquitectura

sqlark separa tres capas. La regla principal: **las capas de arriba solo
hablan con interfaces**, nunca con un motor concreto.

```
┌──────────────────────── cmd/sqlark ─────────────────────────┐
│ internal/cli                internal/tui (+ internal/theme)  │
└──────────────┬───────────────────────────────────────────────┘
               │ usa interfaces
┌──────────────▼──────────────┐  ┌───────────────────────────┐
│ internal/config  (conexiones)│  │ internal/data (datos):    │
│ internal/dsn     (URL→config)│  │ páginas, guardado, SQL    │
│ internal/session (sesiones)  │  │ libre y vista previa      │
└──────────────┬──────────────┘  └─────────────┬─────────────┘
               │                                │
┌──────────────▼────────────────────────────────▼─────────────┐
│ internal/driver: Driver, Conn, Dialect, capacidades, registro│
└───────┬──────────────┬──────────────┬──────────────┬────────┘
   drivers/mysql   drivers/sqlite  drivers/postgres drivers/mssql
   (estable)       (estable)       (planeado,       (planeado,
                                    fuera del binario)  fuera del binario)
```

## Paquetes

| Paquete | Responsabilidad |
|---|---|
| `cmd/sqlark` | Punto de entrada; maneja señales (`Ctrl+C` cancela). |
| `internal/cli` | Subcomandos (`ping`, `ls`, `drivers`, `conn`, `vault`, `import`, `export`, `version`); sin argumentos abre la TUI. |
| `internal/theme` | Identidad visual: paleta «Alba» (oscura y clara), estilos semánticos, glifos y color de cada motor. Ver [identidad.md](identidad.md). |
| `internal/tui` | Interfaz interactiva: orquesta la pantalla de bóveda, el arranque y la pantalla principal, el reloj de animaciones y el tema según el fondo. |
| `internal/tui/fx` | Piezas comunes de movimiento y composición: lienzo de celdas, curvas de suavizado, horizonte de marca, superposición de ventanas, y el interruptor de animaciones (con ellas apagadas, cada duración es cero). |
| `internal/tui/keys` | Registro de atajos: cada acción de cada pantalla (id, título, teclas predeterminadas), las cadenas de pantallas que se buscan al presionar una tecla, los atajos del usuario (`keymap.toml`) encima de los predeterminados y la validación al cambiar uno (teclas fijas, choques, modificador obligatorio). Las pantallas despachan por id de acción, nunca por tecla; la ayuda y la paleta leen de aquí. |
| `internal/tui/palette` | Paleta de comandos (`F1`): comandos de la pantalla actual, ajustes (`config.toml`) y atajos, buscables; no ejecuta nada, devuelve la acción elegida y lo que hay que guardar para que `internal/tui` lo aplique. |
| `internal/tui/vaultgate` | Pantalla previa de desbloqueo y creación de la bóveda local cifrada, con animaciones al acertar, al fallar y apagado CRT al tercer intento. |
| `internal/tui/splash` | Pantalla de arranque animada («amanecer»). |
| `internal/tui/home` | Pantalla principal: árbol de conexiones (leído y guardado en `connections.toml`), conexiones vivas con sus bases y tablas, detalle y ventanas para agregar, mover y quitar. |
| `internal/tui/dbview` | Vista de base: pestañas de trabajo (cada una, una tabla con su filtro y posición) con espacio de trabajo que se guarda al salir, lista de tablas ordenable (uso, recientes, frecuentes, a-z, propio; fijadas), rejilla de datos editable con cambios pendientes (compartidos por las pestañas de la misma tabla) y columnas elegidas para copiar, estructura (columnas, índices, relaciones, DDL, info) y barra de consulta. Lee y escribe solo a través de su interfaz `Source`: la implementa la base real (`LiveSource`, sobre `internal/data`) y una base de ejemplo en memoria para las pruebas. Incluye la consola SQL (ejecución en segundo plano, cancelable, resultados por partes, historial de consultas) y la vista previa de escrituras. |
| `internal/schema` | Motor de estructura: decide qué se puede hacer según el modo de la conexión (normal, producción, solo lectura) y qué confirmación pide cada acción, y pasa al adaptador los planes de crear, editar y eliminar bases y tablas. No escribe SQL. |
| `internal/transfer` | Motor de importar y exportar, común a todos los motores: carga guiones `.sql` (también `.sql.gz`) sentencia por sentencia en una sesión fija, con avance, cancelación y opción de seguir tras un error; respalda bases o tablas a SQL (lo escribe el adaptador con su `Dumper`), exporta tablas o consultas a CSV, JSON o XLSX (este último lo escribe sqlark, sin dependencias) e importa un CSV a una tabla: detecta el separador, el encabezado y la codificación, empareja campos con columnas y carga con el motor de datos. Decide la confirmación según el modo (en producción se escribe el nombre de la base o de la conexión). |
| `internal/transfer/script` | Lector de guiones por partes: respeta comillas, comentarios, comentarios condicionales y `DELIMITER`, y cuenta líneas y bytes para el avance. |
| `internal/complete` | Motor de autocompletado de SQL, común a todos los motores: lee la sentencia con `internal/data/sqltext`, ubica la cláusula, los alias, las subconsultas y las CTE alrededor del cursor y propone tablas, columnas, valores, funciones, tipos, palabras clave y uniones por llave foránea. Usa el vocabulario del dialecto (`driver.VocabularyOf`) y un catálogo de tablas y columnas que la interfaz llena; avisa qué estructuras le faltan para pedirlas en segundo plano. No consulta la base ni dibuja. |
| `internal/tui/suggest` | Lista flotante de sugerencias, común a la consola, la barra de consulta y el editor de tablas: teclas (tab, flechas, enter, esc), clic y rueda, y dibujo junto al cursor. |
| `internal/tui/transferform` | Ventana de importar y exportar, común a la pantalla de conexiones (`i`, `E`) y a la vista de base (`E` en la tabla o en un resultado): ruta, formato, contenido, confirmación según el modo, avance y resumen. |
| `internal/tui/ddlform` | Ventanas de estructura, comunes a la pantalla de conexiones y a la vista de base: formulario de base, editor de tabla (columnas, índices, relaciones y opciones), vista del SQL y confirmación según el modo. |
| `internal/config` | Rutas XDG; lee y guarda `connections.toml` (carpetas, grupos, conexiones) de forma atómica; historial de uso; preferencias de la interfaz (`prefs.toml`: bases favoritas, orden y uso de tablas, espacio de trabajo de cada base); ajustes (`config.toml`, con la definición, rango y validación de cada uno), atajos del usuario (`keymap.toml`) e historial de consultas (`queries.jsonl`, sin sentencias con contraseñas); origen de contraseñas; detección de conexiones en `.env`. |
| `internal/config/envfile` | Lector de archivos `.env` (comillas, multilínea, `${VAR}`); solo lee. |
| `internal/session` | Motor de sesiones: resuelve lo que se pide abrir (nombre, URL o archivo), obtiene la contraseña (y la guarda/lee de la bóveda si está desbloqueada), abre el túnel SSH si la conexión lo pide, abre con el adaptador, explica los errores y mantiene las conexiones abiertas. CLI y TUI conectan solo por aquí. |
| `internal/vault` | Bóveda local cifrada (`vault.enc` con Argon2id + XChaCha20-Poly1305) y agente en segundo plano (`agent.sock`) que retiene la llave derivada en memoria durante el TTL configurado. |
| `internal/tunnel` | Túneles SSH: verifica la llave del servidor con `known_hosts`, entra con llave, agente o contraseña, lee los alias de `~/.ssh/config` y reenvía un puerto local (solo `127.0.0.1`) hasta la base; se reconecta solo tras un corte. No sabe de motores. |
| `internal/tunnel/tunneltest` | Servidor SSH de prueba en el mismo proceso y arranque del `sshd` del sistema para las pruebas de integración. |
| `internal/dsn` | Convierte URL o ruta de archivo en `driver.ConnConfig`. Solo consulta el registro. |
| `internal/data` | Motor de datos, común a todos los motores: páginas de una tabla (con conteo acotado), guardado de cambios en una transacción, SQL libre (clasificar, ejecutar por partes, guiones en una transacción), vista previa de escrituras, la consulta de lo que se ve en la rejilla (columnas, filtro y orden) para exportarlo y la carga de filas en lotes (insertar, o insertar o actualizar por llave primaria) en una transacción, que dice la línea de la fila que falla. Solo usa el contrato y el `Dialect`. |
| `internal/data/sqltext` | Lector de SQL que respeta comillas, comentarios y bloques: parte guiones en sentencias y da las piezas para analizarlas. |
| `internal/driver` | El contrato: interfaces, `Info`, `Status`, capacidades, errores, registro. |
| `internal/driver/drivertest` | Suite de conformidad que todo motor debe pasar. |
| `internal/driver/sqlbase` | Base común de los adaptadores sobre `database/sql`: pool, ping y validación al abrir, cierre único, sesión inicial (solo lectura), consultas con errores clasificados. |
| `internal/drivers/*` | Un paquete por motor. Se registran en `init()`. |
| `internal/drivers/all` | Importa los motores que van en el binario (MySQL/MariaDB y SQLite); es lo único que la CLI importa de ellos. Los planeados conservan su código y sus pruebas, pero no se registran. |
| `internal/buildinfo` | Versión, commit y fecha inyectados al compilar. |

## Motores versionados

Cada paquete con responsabilidad propia (`driver`, `cli`, `config`, `data`, `dsn` y cada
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
capacidad es una interfaz pequeña que se detecta con `driver.As[T](conn)`
(una *type assertion* que también mira dentro de las conexiones que
envuelven a otra, como la que pasa por un túnel SSH; nunca se hace la
assertion directa sobre una `Conn`):

| Capacidad | Interfaz | Para qué |
|---|---|---|
| `databases` | `DatabaseLister` | Listar bases |
| `tables` | `TableLister` | Listar tablas y vistas (con filas aproximadas y comentario) |
| `schema` | `Describer` | Estructura de una tabla: columnas con su familia de tipo, índices, llaves foráneas (salientes y entrantes), DDL y datos generales |
| `query` | `Querier` | Consultar por partes (`Rows.Fetch`), ejecutar y abrir transacciones |
| `ddl` | `TableEditor` | Estructura de tablas: leer su definición editable (`TableDef`), las opciones del motor (`TableChoices`), planear crear, editar o eliminar (`PlanTable`) y aplicar el plan (`ApplyPlan`) |
| `database-ddl` | `DatabaseEditor` | Lo mismo para bases: definición (nombre y cotejamiento), opciones, plan y aplicación |
| `import` | `SessionOpener` | Abrir una sesión fija (`Session`: una sola conexión, con la base elegida o en la raíz del servidor) donde corre un guion completo, con sus `USE` y variables de sesión |
| `export` | `Dumper` | Respaldo SQL de una base o de algunas tablas (`DumpScript`): estructura, datos por lotes, índices, rutinas, vistas en orden de dependencia, disparadores y eventos, en un guion que el mismo motor puede volver a cargar |

La estructura va siempre en dos pasos: **planear** (el motor compara la
definición vieja con la nueva con `driver.Diff` y arma su SQL, con avisos
como «se eliminan 12 filas» o «se reconstruye la tabla») y **aplicar** el
plan tal cual. Así la interfaz puede mostrar el SQL antes de ejecutarlo sin
escribir una línea de él. Si el motor no puede cambiar algo con `ALTER`
(SQLite), el plan reconstruye la tabla conservando filas, índices y
disparadores.

El `Dialect` puede además implementar interfaces opcionales con reglas del
motor; si no, se usan las del estándar: `SyntaxDialect` (comillas, comentarios
y si el `SET` de un `UPDATE` ve lo ya asignado), `Paginator` (`LIMIT … OFFSET …`),
`EmptyInserter` (insertar una fila solo con valores por omisión) y
`StringQuoter` (escribir un texto literal).

### Motor de datos

`internal/data` hace todo lo que la interfaz necesita de los datos sin saber
qué motor hay detrás:

- **Páginas**: pide las columnas por nombre, trae una fila de más para saber
  si hay otra página y cuenta en paralelo hasta `CountCap` filas (más allá se
  muestra «100 000+»), así abrir una tabla enorme no espera un conteo completo.
- **Filas por partes**: los adaptadores leen en bloques sobre un solo búfer,
  sin una asignación por celda; los bytes se ven en hexadecimal.
- **Guardar**: borrados, ediciones e inserciones van en una transacción; cada
  cambio debe tocar exactamente una fila por su llave primaria o se deshace todo.
- **SQL libre**: clasifica cada sentencia (lectura, escritura, estructura,
  sesión), rechaza las de transacción y cambio de base, y respeta el modo solo
  lectura. Una consulta deja el cursor abierto para leer por partes; un guion
  corre completo en una transacción.
- **Vista previa**: traduce una escritura a lecturas sin ejecutarla. Un
  `UPDATE` se vuelve un `SELECT` de la llave y de cada columna antes y después
  (con el mismo `WHERE`, uniones y límite); un `DELETE`, un `SELECT` de las
  filas que se irían; un `INSERT`, sus valores o su `SELECT`; `TRUNCATE` y
  `DROP`, el conteo de cada tabla. Lo que toca una tabla entera, la vacía o la
  elimina se marca como peligroso. En modo producción la interfaz la muestra
  siempre antes de ejecutar. Aparte, y solo al pedirlas, hay dos vistas
  completas: las filas afectadas con todas las columnas de la tabla (las que
  cambian, antes y después en su lugar), y la tabla entera en el orden de su
  llave primaria, unida por esa llave a las filas afectadas para marcarlas.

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
- **Túnel SSH**: si la conexión trae `ssh`, `session.Open` abre primero el
  túnel (`internal/tunnel`), cambia servidor y puerto por los del puerto
  local y envuelve la conexión del adaptador (`driver.Wrapper`): al cerrarla
  se cierra el túnel, y su `Ping` explica si lo que falla es el servidor SSH.
  Un servidor SSH nuevo, o una contraseña SSH que falta, vuelven como error
  (`session.HostKey`, `session.NeedsSSHPassword`) para que la CLI o la TUI
  pregunten; nunca se confía en un servidor sin que el usuario lo decida.

## Rendimiento

Metas: abrir en menos de 100 ms y abrir una tabla de un millón de filas sin
trabarse. `make bench` las mide sobre bases SQLite desechables, sin tocar
ninguna base real. Medido en la 1.0 (i5-12400, Linux):

| Medición | Resultado |
|---|---|
| Proceso completo (`sqlark drivers`) | 2.4 ms |
| Interfaz armada hasta el primer cuadro | 0.5 ms |
| Abrir la tabla de 1 M filas (primera página y conteo) | 3.7 ms |
| Ir a media tabla (desplazamiento de 500 000) | 10 ms |
| Filtro y orden sin índice sobre 1 M filas | 60 ms |

La rejilla nunca carga la tabla entera: pide una página (200 filas) y cuenta
hasta 100 000 en paralelo; pasado eso muestra «más de 100 000».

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
