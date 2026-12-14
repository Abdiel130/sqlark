# Roadmap

La visión completa está en [ideas.md](ideas.md). Fases tentativas:

| Fase | Contenido | Estado |
|---|---|---|
| 0 | Arquitectura de motores (Driver/Dialect, capacidades, `drivertest`), conexión a MySQL/MariaDB y SQLite, conexiones guardadas, instalador, CI | ✔ |
| 1 (MVP) | TUI: árbol de tablas, grid navegable y virtualizado, edición directa + `Ctrl+S` transaccional, deshacer, editor SQL, export CSV/JSON | parcial: se exporta una tabla o un resultado a CSV/JSON; falta exportar la selección |
| 2 | Multiselección y bulk update, filtros y orden, import CSV, historial, paleta de comandos | parcial: hay filtros y orden y se cargan guiones `.sql`; falta import CSV |
| 3 | Estructura (índices, FKs, DDL, alter), navegación por FK, export SQL/XLSX | parcial: se ve y se edita la estructura (bases y tablas) y se navega por FK; hay respaldo SQL de bases y tablas; falta XLSX |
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
| `export`, `import` (respaldo SQL, CSV/JSON y carga de guiones `.sql` por sentencias en una sesión fija) | 2–3 ✔ |

Adelantado: **túnel SSH** (bases que solo se alcanzan desde un servidor,
en modo producción por omisión) — ver [configuracion.md](configuracion.md#túnel-ssh).

## Pendiente antes de 1.0

Sin versión asignada todavía; el orden no implica prioridad.

### Funciones

- Exportar la selección de la rejilla (la tabla y un resultado ya se
  exportan).
- Importar CSV a una tabla.
- Explorador de archivos para elegir el guion o el destino, y subir un
  archivo desde la máquina del usuario cuando sqlark corre en otro
  servidor (hoy se escribe la ruta en la máquina donde corre sqlark).
- Historial de consultas de la consola, guardado y buscable.
- Autocompletado de tablas, columnas y palabras clave en la consola.
- Atajos configurables y paleta de comandos (o, al menos, atajos fijos y
  documentados). Por omisión, atajos normales (flechas, `Enter`,
  `Ctrl+F`), no estilo vim.
- Quitar de la interfaz los motores planeados (PostgreSQL, SQL Server):
  la 1.0 sale solo con MySQL/MariaDB y SQLite.
- Bóveda de contraseñas local: las contraseñas de las bases se guardan
  solas al conectar y no se vuelven a pedir salvo que falle la conexión.
  Cifrada, solo en la máquina, y se abre únicamente con una contraseña
  maestra que se pide una vez en el arranque y la deja abierta un tiempo
  configurable (8 horas por omisión).
- Configuración desde la paleta de comandos: todo lo que hoy está fijo
  en el código y se pueda configurar se ajusta desde esa misma pantalla.
- Exportar a XLSX una tabla, una selección o el resultado de una
  consulta, para sacar reportes a Excel (se planifica a fondo después).
- Túnel SSH con saltos entre varios servidores.
- Importar conexiones desde otros clientes.
- Vista previa de escrituras en modo producción con opción de ver la
  tabla completa: además de las filas que cambian, una consulta aparte
  trae la tabla con todas sus columnas y muestra el antes y el después,
  para revisar con más contexto que el cambio es correcto antes de
  confirmarlo.

### Estabilidad

- Congelar el formato de conexiones, espacio de trabajo, opciones de la
  línea de comandos y variables de entorno.
- Uso real continuo con bases de trabajo.
- Instalación en limpio desde los binarios publicados y revisión de
  atajos en distintas terminales.
- Medir las metas de rendimiento (arranque y tablas grandes).
- Guía de uso con todos los atajos.

## Después de 1.0

- Motores PostgreSQL y SQL Server.
- Comparar esquemas o datos entre dos bases, solo informativo (qué
  tablas, columnas, índices o filas difieren); no genera SQL para
  igualarlas, porque los sistemas se manejan con migraciones.

## Preguntas abiertas

Ninguna por ahora.
