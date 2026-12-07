# Roadmap

La visión completa está en [ideas.md](ideas.md). Fases tentativas:

| Fase | Contenido | Estado |
|---|---|---|
| 0 | Arquitectura de motores (Driver/Dialect, capacidades, `drivertest`), conexión a MySQL/MariaDB y SQLite, conexiones guardadas, instalador, CI | **en curso** |
| 1 (MVP) | TUI: árbol de tablas, grid navegable y virtualizado, edición directa + `Ctrl+S` transaccional, deshacer, editor SQL, export CSV/JSON | pendiente |
| 2 | Multiselección y bulk update, filtros y orden, import CSV, historial, paleta de comandos | pendiente |
| 3 | Estructura (índices, FKs, DDL, alter), navegación por FK, export SQL/XLSX | pendiente |
| 4 | PostgreSQL y otros motores, temas | pendiente |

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

## Preguntas abiertas

- ¿Modo vim por defecto o atajos "normales"?
- ¿Importar conexiones desde otros clientes es prioridad?
- ¿XLSX en export es imprescindible?
- ¿Comparación de datos o esquemas entre bases?
