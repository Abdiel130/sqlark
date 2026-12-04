# TUI de Bases de Datos propia — Ideas y visión

> Documento de ideas (borrador). Después lo convertimos en plan con fases y tareas.
> Fecha: 2026-12-02

---

## 1. Por qué hacer la nuestra

- Los clientes gráficos de escritorio son muy completos, pero tardan en abrir, cargar el proyecto y moverse.
- Los clientes de terminal existentes suelen ser buenos para **consultar** o para **editar**, pero pocos cubren las dos cosas bien.
- Editar suele requerir **demasiados pasos** (entrar a un modo de edición, confirmar por separado, etc.).
- Queremos: **velocidad de terminal + flujo completo de un cliente de escritorio + atajos directos**.

## 2. Principios (lo que nunca se negocia)

1. **Rápida**: abrir en < 100 ms, binario único, sin runtime (Go).
2. **Intuitiva**: Enter sobre un valor = lo editas. Sin "modos" escondidos.
3. **Ágil con teclado**: `Ctrl+S` guarda, `Ctrl+Z` deshace, todo tiene atajo.
4. **Segura**: nada se escribe a la BD sin confirmación explícita (`Ctrl+S`). Todo dentro de transacción.
5. **Extensible por diseño**: cada motor de BD (MySQL, MariaDB, SQLite, y a futuro Postgres, SQL Server, Oracle…) es un **driver/plugin** que implementa una interfaz. Agregar un motor nuevo = implementar esa interfaz, sin tocar la UI.
6. **Cada funcionalidad desacoplada**: export, import, edición, queries… viven en módulos que solo hablan con interfaces, nunca con un motor concreto.

## 3. Motores objetivo

| Prioridad | Motor | Driver Go |
|---|---|---|
| MVP | MySQL | `github.com/go-sql-driver/mysql` |
| MVP | MariaDB | mismo driver (con detección de diferencias por versión) |
| MVP | SQLite | `modernc.org/sqlite` (puro Go, sin CGO → binario fácil) |
| Futuro | PostgreSQL | `github.com/jackc/pgx` |
| Futuro | SQL Server | `github.com/microsoft/go-mssqldb` |
| Futuro | Otros | cualquier cosa con `database/sql` o adaptador propio |

## 4. Arquitectura propuesta (pensada para "enchufar" motores)

```
┌───────────────────────────── UI (Bubble Tea) ─────────────────────────────┐
│ Conexiones │ Árbol schema │ Grid de datos │ Editor SQL │ Barra de estado  │
└──────────────┬────────────────────────────────────────────────────────────┘
               │ solo usa interfaces
┌──────────────▼──────────────┐   ┌──────────────────────────────┐
│ core                        │   │ features (módulos)           │
│ - ChangeSet (cambios pend.) │   │ - export (csv, json, sql,    │
│ - Undo/Redo                 │   │   xlsx, markdown)            │
│ - Historial de queries      │   │ - import (csv, json, sql)    │
│ - Config / keymap           │   │ - bulk update                │
└──────────────┬──────────────┘   └──────────────┬───────────────┘
               │                                  │
┌──────────────▼──────────────────────────────────▼───────────────┐
│ Interfaz Driver / Dialect                                        │
└───────┬─────────────────┬─────────────────┬──────────────────────┘
   mysql/mariadb        sqlite         (postgres, mssql… futuro)
```

### 4.1 Interfaz de driver (borrador)

```go
type Driver interface {
    Name() string                               // "mysql", "sqlite"...
    Connect(ctx, ConnConfig) (Conn, error)
}

type Conn interface {
    // Introspección
    Databases(ctx) ([]string, error)
    Tables(ctx, db string) ([]TableInfo, error)
    Columns(ctx, db, table string) ([]ColumnInfo, error)   // tipo, null, default, PK
    PrimaryKey(ctx, db, table string) ([]string, error)
    Indexes(ctx, db, table string) ([]IndexInfo, error)
    ForeignKeys(ctx, db, table string) ([]FKInfo, error)
    DDL(ctx, db, table string) (string, error)              // SHOW CREATE TABLE

    // Datos
    Query(ctx, sql string, args ...any) (Rows, error)       // streaming, no cargar todo
    Exec(ctx, sql string, args ...any) (Result, error)
    Begin(ctx) (Tx, error)

    Dialect() Dialect
    Close() error
}

type Dialect interface {
    QuoteIdent(name string) string        // `col` vs "col"
    Placeholder(n int) string             // ? vs $1
    Paginate(sql string, limit, offset int) string
    BuildUpdate(table string, pk map[string]any, set map[string]any) (string, []any)
    BuildInsert(...) (string, []any)
    BuildDelete(...) (string, []any)
    Keywords() []string                   // para autocompletado / resaltado
}
```

Regla: **la UI y los features nunca escriben SQL a mano**; piden al `Dialect` que lo construya. Así un motor nuevo solo implementa `Driver` + `Dialect`.

## 5. Flujo de UX (lo más importante)

### 5.1 Navegación
- Panel izquierdo: conexiones → bases → tablas (con búsqueda difusa `/`).
- Enter sobre tabla → abre grid con los datos (paginado / scroll infinito).
- Pestañas (`Ctrl+T` nueva, `Ctrl+W` cerrar, `Alt+1..9` cambiar) — varias tablas y queries abiertas.

### 5.2 Edición directa (estilo hoja de cálculo)
- **Enter sobre una celda → editas el valor ahí mismo.** Enter confirma la celda, Esc cancela.
- Escribir directamente sobre una celda seleccionada = empezar a editarla (como Excel).
- Celdas modificadas quedan **resaltadas** (color) hasta guardar.
- Filas nuevas (`o` / `Ctrl+N`) en verde, filas marcadas para borrar (`Supr` / `dd`) en rojo.
- `Ctrl+S` → muestra resumen ("3 updates, 1 insert, 2 deletes") + SQL generado opcional → confirmar → **todo en una transacción**.
- `Ctrl+Z` / `Ctrl+Y` deshacer/rehacer cambios pendientes.
- `Ctrl+R` / `F5` refrescar (avisa si hay cambios pendientes).
- Valores especiales: `Ctrl+Shift+N` = NULL, `Ctrl+D` = DEFAULT.
- Campos largos (TEXT/JSON) → `Shift+Enter` abre editor grande (con formato JSON).
- Si la tabla **no tiene PK** → avisar y editar en modo solo lectura (o usar todas las columnas como WHERE, con confirmación).

### 5.3 Update de varios elementos
- Selección múltiple: `Shift+flechas`, `v` (modo visual), `Ctrl+A`.
- Editar una celda con varias seleccionadas → aplica el valor a todas.
- "Rellenar hacia abajo" (`Ctrl+Shift+D`) como en Excel.
- Pegar desde portapapeles un bloque (TSV/CSV) sobre la selección.
- Panel "Bulk update": `SET col = expr WHERE …` con preview de filas afectadas.

### 5.4 Filtros y orden (sin escribir SQL)
- `f` sobre columna → filtro rápido (`= valor`, `LIKE`, `IS NULL`, rango).
- Barra de filtro WHERE libre arriba del grid.
- `s` ordena por columna (asc/desc/ninguno).
- Ocultar/mostrar columnas, fijar columnas.

### 5.5 Editor SQL
- `Ctrl+E` abre editor; `Ctrl+Enter` ejecuta la sentencia bajo el cursor, `Ctrl+Shift+Enter` todo el script.
- Autocompletado de tablas/columnas/keywords (usa introspección + `Dialect.Keywords()`).
- Resaltado de sintaxis, formateo (`Ctrl+Shift+F`).
- Historial de queries persistente y buscable (`Ctrl+H`), queries guardadas/favoritas.
- Resultados de un `SELECT` de una sola tabla también **editables** (si hay PK).
- Confirmación extra para `UPDATE`/`DELETE` sin `WHERE`, `DROP`, `TRUNCATE`.

### 5.6 Exportar
- Desde grid, selección o resultado de query.
- Formatos: CSV, TSV, JSON, SQL INSERTs, Markdown, XLSX (más adelante).
- Opciones: delimitador, encabezados, encoding, NULL como vacío/texto.
- Export de tabla completa en streaming (no cargar millones de filas en memoria).
- Dump de esquema (DDL) y de datos.

### 5.7 Importar
- CSV/TSV/JSON → tabla existente o nueva.
- Pantalla de mapeo columna archivo ↔ columna tabla, preview de las primeras filas.
- Modo: insert / upsert / reemplazar. Inserciones por lotes dentro de transacción.
- Ejecutar archivo `.sql`.

### 5.8 Estructura (fase 2)
- Ver columnas, índices, FKs, DDL.
- Crear/alterar tabla con formulario (generando SQL vía `Dialect`).
- Navegar por FK: Enter en valor FK con `Ctrl` → salta a la fila referenciada.

## 6. Atajos (borrador — todo configurable en `keymap.toml`)

| Acción | Tecla |
|---|---|
| Editar celda | `Enter` (o empezar a escribir) |
| Guardar cambios | `Ctrl+S` |
| Deshacer / Rehacer | `Ctrl+Z` / `Ctrl+Y` |
| Nueva fila | `Ctrl+N` / `o` |
| Borrar fila | `Supr` / `dd` |
| NULL | `Ctrl+Shift+N` |
| Refrescar | `F5` / `Ctrl+R` |
| Editor SQL | `Ctrl+E` |
| Ejecutar | `Ctrl+Enter` |
| Buscar tabla | `Ctrl+P` (fuzzy) |
| Paleta de comandos | `Ctrl+K` (todas las acciones buscables) |
| Exportar | `Ctrl+Shift+E` |
| Importar | `Ctrl+Shift+I` |
| Filtro rápido | `f` |
| Copiar celda / fila | `c` / `C` |
| Pestañas | `Ctrl+T`, `Ctrl+W`, `Alt+1..9` |

Soporte opcional de modo vim (`hjkl`) sin que estorbe al flujo "normal".

> Ojo en WSL/Windows Terminal: algunos `Ctrl+Shift+…` los captura la terminal. Validar cada atajo y dar alternativa.

## 7. Configuración

- `~/.config/<nombre>/config.toml` — preferencias, tema, límite de filas por página.
- `connections.toml` — conexiones. **Contraseñas nunca en texto plano**: keyring del sistema, variable de entorno, o `~/.my.cnf`. Soporte de túnel SSH.
- `keymap.toml` — atajos.
- Importar conexiones desde otros clientes de bases de datos.
- Abrir directo: `nombre mysql://user@host/db` o `nombre archivo.sqlite`.

## 8. Stack técnico

- **Go** (arranque instantáneo, un binario, ya está instalado en WSL).
- UI: **Bubble Tea** + **Lip Gloss** + **Bubbles** (Charm). Alternativa: `tview` — Bubble Tea da más control del grid.
- Grid propio (virtualizado: solo renderiza filas visibles) — clave para velocidad.
- `database/sql` como base común + drivers listados arriba.
- Portapapeles: `golang.design/x/clipboard` / OSC52 (funciona en WSL y por SSH).
- Tests: SQLite en memoria + contenedores MySQL/MariaDB para integración.

## 9. Rendimiento

- Arranque sin conectar nada hasta que lo pidas (lazy).
- Introspección cacheada y en segundo plano.
- Queries con streaming + paginación; cancelar query larga con `Ctrl+C`.
- Grid virtualizado; nunca cargar la tabla completa.
- Meta: abrir < 100 ms, abrir tabla de 1M filas sin trabarse.

## 10. Roadmap tentativo

| Fase | Contenido |
|---|---|
| 0 | Esqueleto: interfaz Driver/Dialect, drivers MySQL/MariaDB + SQLite, config de conexiones |
| 1 (MVP) | Árbol de tablas, grid navegable, edición directa + `Ctrl+S` transaccional, undo, editor SQL, export CSV/JSON |
| 2 | Multi-selección y bulk update, filtros/orden, import CSV, historial, paleta de comandos |
| 3 | Estructura (índices, FKs, DDL, alter), navegación por FK, export SQL/XLSX |
| 4 | Postgres u otros motores (probar que la arquitectura de plugins funciona), túnel SSH, temas |

## 11. Preguntas abiertas (para la planificación)

- Nombre del proyecto.
- ¿Modo vim por defecto o atajos "normales" por defecto?
- ¿Se versiona en un repo personal o del trabajo?
- ¿Necesitamos túnel SSH desde el día 1 (servidores del trabajo)?
- ¿Importar conexiones desde otros clientes es prioridad?
- ¿XLSX en export es imprescindible para el trabajo?
- ¿Diff/comparación de datos o de esquemas entre BDs?
