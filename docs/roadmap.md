# Roadmap

La visión completa está en [ideas.md](ideas.md). Fases tentativas:

| Fase | Contenido | Estado |
|---|---|---|
| 0 | Arquitectura de motores (Driver/Dialect, capacidades, `drivertest`), conexión a MySQL/MariaDB y SQLite, conexiones guardadas, instalador, CI | ✔ |
| 1 (MVP) | TUI: árbol de tablas, grid navegable y virtualizado, edición directa + `Ctrl+S` transaccional, deshacer, editor SQL, export CSV/JSON | parcial: falta export |
| 2 | Multiselección y bulk update, filtros y orden, import CSV, historial, paleta de comandos | parcial: hay filtros y orden |
| 3 | Estructura (índices, FKs, DDL, alter), navegación por FK, export SQL/XLSX | parcial: se ve la estructura y se navega por FK; falta crear, alterar y eliminar bases y tablas, y el export |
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
| `export`, `import`, `ddl` (alterar estructura) | 2–3 |

Adelantado: **túnel SSH** (bases que solo se alcanzan desde un servidor,
en modo producción por omisión) — ver [configuracion.md](configuracion.md#túnel-ssh).

## Pendiente antes de 1.0

Sin versión asignada todavía; el orden no implica prioridad.

### Estructura: bases de datos y tablas

Los datos (filas) ya se consultan, crean, editan y borran. Falta trabajar
la estructura:

- **Bases de datos**: crear, editar y eliminar.
- **Tablas**: crear, editar su definición (columnas, tipos, índices,
  relaciones, opciones) y eliminar.

Confirmación según el modo de la conexión (igual para bases y tablas):

| Acción | Modo normal | Modo producción |
|---|---|---|
| Crear | se aplica directo | pregunta de confirmación (s/n) |
| Editar | se aplica directo | pregunta de confirmación (s/n) |
| Eliminar | pregunta "¿estás seguro?" (s/n) | escribir el nombre exacto de la base o tabla |

En solo lectura ninguna de estas acciones está disponible. El SQL de
estructura lo arma cada motor (capacidad `ddl`); la UI nunca lo escribe.

### Funciones

- Exportar (CSV/JSON) de la tabla, la selección o un resultado.
- Importar CSV y ejecutar un archivo `.sql`.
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
