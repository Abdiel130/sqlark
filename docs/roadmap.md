# Roadmap

La visión completa está en [ideas.md](ideas.md). Fases tentativas:

| Fase | Contenido | Estado |
|---|---|---|
| 0 | Arquitectura de motores (Driver/Dialect, capacidades, `drivertest`), conexión a MySQL/MariaDB y SQLite, conexiones guardadas, instalador, CI | ✔ |
| 1 (MVP) | TUI: árbol de tablas, grid navegable y virtualizado, edición directa + `Ctrl+S` transaccional, deshacer, editor SQL, export CSV/JSON | ✔ (se exporta la tabla, lo que se ve en la rejilla o un resultado) |
| 2 | Multiselección y bulk update, filtros y orden, import CSV, historial, paleta de comandos | parcial: hay filtros y orden, historial, paleta de comandos, se cargan guiones `.sql` y se importa CSV a una tabla |
| 3 | Estructura (índices, FKs, DDL, alter), navegación por FK, export SQL/XLSX | ✔ (también XLSX de una tabla, una selección o un resultado) |
| 4 | PostgreSQL y otros motores, temas | parcial: variante clara y oscura; faltan motores |

## Capacidades por fase

Cada fase agrega capacidades al contrato de motores (ver
[agregar-un-driver.md](agregar-un-driver.md)):

| Capacidad | Fase |
|---|---|
| `databases`, `tables` | 0 ✔ |
| `schema` (columnas, llave primaria, índices, llaves foráneas, DDL) | 1 ✔ |
| `query` (lectura por partes, ejecución, transacciones) | 1 ✔ |
| Edición transaccional, consola SQL y vista previa de escrituras (motor de datos común, sin SQL en los adaptadores) | 1 ✔ |
| `ddl` y `database-ddl` (crear, editar y eliminar tablas y bases) | 3 ✔ |
| `export`, `import` (respaldo SQL, CSV/JSON/XLSX, carga de guiones `.sql` por sentencias en una sesión fija e importación de CSV a una tabla) | 2–3 ✔ |

Adelantado: **túnel SSH** (bases que solo se alcanzan desde un servidor,
en modo producción por omisión) — ver [configuracion.md](configuracion.md#túnel-ssh).

## Pendiente antes de 1.0

Sin versión asignada todavía; el orden no implica prioridad.

### Hecho

- ✔ Autocompletado de tablas, columnas y palabras clave según el contexto,
  en la consola, la barra de filtros y el editor de tablas.
- ✔ Bóveda de contraseñas local: las contraseñas de las bases se guardan
  solas al conectar y no se vuelven a pedir salvo que falle la conexión.
  Cifrada, solo en la máquina, y se abre únicamente con una contraseña
  maestra que se pide una vez en el arranque y la deja abierta un tiempo
  configurable (8 horas por omisión).
- ✔ Vista previa de escrituras con vistas completas: además de lo que
  cambia, las filas afectadas con todas sus columnas o la tabla entera con
  las afectadas marcadas, con el antes y el después en su lugar.
- ✔ Historial de consultas de la consola: cada sentencia ejecutada se
  guarda con su base, fecha, duración y resultado; se busca con `F2`
  (filtrado a la base actual, `Tab` para todas) y se recorre en el editor
  con `Alt+↑`/`Alt+↓`.
- ✔ Atajos configurables y paleta de comandos (`F1`): todos los comandos
  de la pantalla actual, buscables, y cada atajo se cambia desde la
  paleta o en `keymap.toml`, avisando si choca con otro.
- ✔ Configuración desde la paleta: datos, conexión, apariencia, historial
  y salida se ajustan ahí mismo y se guardan en `config.toml`.
- ✔ La 1.0 sale solo con MySQL/MariaDB y SQLite: los motores planeados
  (PostgreSQL, SQL Server) quedan fuera del binario, con su código
  conservado para después.
- ✔ `Ctrl+Q` sale directo, sin preguntar por el espacio de trabajo
  (descartarlo o guardarlo es configurable); solo pregunta si hay
  cambios sin guardar en la rejilla.

### Estabilidad

- ✔ Formatos congelados: conexiones, ajustes, atajos, espacio de trabajo,
  historial, bóveda, línea de comandos y variables de entorno, con pruebas
  que fallan si cambian de forma incompatible.
- ✔ Uso real continuo con bases de trabajo.
- ✔ Binarios de todas las plataformas generados y probados con el mismo
  proceso del release; el release publica las notas del changelog.
- ✔ Metas de rendimiento medidas (arranque y tabla de un millón de filas).
- ✔ Guía de uso con todos los atajos.

## Después de 1.0

- Explorador de archivos para elegir el guion o el destino, y subir un
  archivo desde la máquina del usuario cuando sqlark corre en otro
  servidor (hoy se escribe la ruta en la máquina donde corre sqlark).
- Importar conexiones desde otros clientes.
- Importar XLSX o JSON, e importar un CSV a una tabla nueva (hoy se
  carga en una tabla que ya existe).
- Exportar a TSV y a tablas de Markdown.
- Motores PostgreSQL y SQL Server.
- Windows soportado y probado (hoy se publica como experimental).
- Túnel SSH con saltos entre varios servidores.
- Comparar esquemas o datos entre dos bases, solo informativo (qué
  tablas, columnas, índices o filas difieren); no genera SQL para
  igualarlas, porque los sistemas se manejan con migraciones.

## Preguntas abiertas

Ninguna por ahora.
