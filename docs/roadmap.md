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
  documentados).
- Motores planeados (PostgreSQL, SQL Server): implementarlos u ocultarlos.
- Túnel SSH con saltos entre varios servidores.

### Estabilidad

- Congelar el formato de conexiones, espacio de trabajo, opciones de la
  línea de comandos y variables de entorno.
- Uso real continuo con bases de trabajo.
- Instalación en limpio desde los binarios publicados y revisión de
  atajos en distintas terminales.
- Medir las metas de rendimiento (arranque y tablas grandes).
- Guía de uso con todos los atajos.

## Preguntas abiertas

- ¿Modo vim por defecto o atajos "normales"?
- ¿Importar conexiones desde otros clientes es prioridad?
- ¿XLSX en export es imprescindible?
- ¿Comparación de datos o esquemas entre bases?
