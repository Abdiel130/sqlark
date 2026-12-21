# Agregar un motor de base de datos

Ejemplo: PostgreSQL, que hoy existe como motor *planeado* en
`internal/drivers/postgres` (fuera del binario: para que la app lo
reconozca se importa en `internal/drivers/all`).

## 1. Anunciarlo (opcional, estado planeado)

Si aún no se implementa pero quieres que la app lo reconozca:

```go
func init() { driver.Register(New()) }

func New() driver.Driver {
    return driver.Planned(driver.Info{
        Name:        "postgres",
        Version:     EngineVersion(), // archivo VERSION: 0.0.0
        DisplayName: "PostgreSQL",
        Aliases:     []string{"postgresql", "pg"},
        Schemes:     []string{"postgres", "postgresql"},
        DefaultPort: 5432,
    })
}
```

Agrega su import en `internal/drivers/all/all.go` y una prueba:

```go
func TestConformance(t *testing.T) { drivertest.Run(t, New(), nil) }
```

## 2. Implementarlo

Primero su versión (ver [versiones.md](versiones.md)): `internal/drivers/postgres/VERSION`
con `0.0.0` mientras esté planeado, y `engine_version.go` copiado de otro adaptador.
Al funcionar por primera vez sube a `0.1.0`; al volverse estable, a `1.0.0`.

Crea el tipo del motor y su conexión:

```go
type Driver struct{}

func (*Driver) Info() driver.Info {
    return driver.Info{
        Name: "postgres", Version: EngineVersion(), DisplayName: "PostgreSQL",
        Aliases: []string{"postgresql", "pg"},
        Schemes: []string{"postgres", "postgresql"},
        DefaultPort: 5432,
        Status: driver.StatusExperimental,
        Capabilities: []driver.Capability{driver.CapDatabases}, // solo lo que ya funciona
    }
}

func (d *Driver) Open(ctx context.Context, cfg driver.ConnConfig) (driver.Conn, error) {
    // Construir el *sql.DB con cfg.Host, cfg.Port, cfg.User, cfg.Password,
    // cfg.Database, cfg.Params y cfg.Timeout. Si cfg.ReadOnly, preparar cada
    // conexión del pool con sqlbase.WithInit(connector, "…solo lectura…").
    db, err := sqlbase.Open(ctx, sqlDB, sqlbase.Options{Classify: classify})
    if err != nil {
        return nil, err // ya trae su categoría
    }
    return &Conn{DB: db}, nil
}

// classify traduce los códigos propios del motor; lo común (red, DNS, TLS,
// tiempo, cancelación) ya lo reconoce driver.ClassifyCommon.
func classify(err error) error {
    // p. ej. código de «contraseña incorrecta» → driver.ErrAuth,
    // «la base no existe» → driver.ErrNotFound, parámetro inválido → driver.ErrConfig.
    return nil
}
```

La conexión incrusta `*sqlbase.DB` (que ya da `Ping`, `Close` una sola vez,
`ErrClosed` tras cerrar y lecturas como `Strings` y `Tables`) e implementa el
resto de `driver.Conn` y, por cada capacidad declarada, su interfaz
(`DatabaseLister`, `TableLister`, `Describer`, `Querier`, `TableEditor`,
`DatabaseEditor`, `SessionOpener`, `Dumper`). `sqlbase.DB` ya da
casi todo `Querier` (consultas por partes, ejecución y transacciones, con un
pool por base); el adaptador aporta la consulta de `Tables`, su `Describe` y,
en `sqlbase.Options`, cómo abrir otra base (`OpenDatabase`) y la familia de
cada tipo (`Family`). Si su SQL difiere del estándar, el `Dialect` implementa
las interfaces opcionales (`SyntaxDialect`, `Paginator`, `EmptyInserter`,
`StringQuoter`). Deja comprobaciones en tiempo de compilación:

```go
var (
    _ driver.Conn           = (*Conn)(nil)
    _ driver.DatabaseLister = (*Conn)(nil)
)
```

Reglas:

- `Close` puede llamarse más de una vez sin error, y después todo responde
  `ErrClosed` (lo da `sqlbase.DB`).
- `Tables` de una base que no existe responde `ErrNotFound`; una lista vacía
  es `[]`, no `nil`.
- Con el contexto cancelado se responde `ErrCanceled`.
- `Describe` de una tabla que no existe responde `ErrNoTable`.
- `RowsAffected` cuenta las filas que cumplen la condición, aunque el valor no
  cambie (el guardado lo usa para saber que la fila existe).
- NULL y texto vacío son distintos (`Value.Null`).
- `QuoteIdent` debe escapar las comillas internas.
- `TableEditor` y `DatabaseEditor` no ejecutan nada al planear: `PlanTable` y
  `PlanDatabase` devuelven el SQL y sus avisos, y solo `ApplyPlan` lo corre.
  Un plan sin cambios es un plan vacío. Usa `driver.Diff` para comparar
  definiciones (respeta `Orig` para saber qué se renombró) y
  `driver.ValidateTable` antes de armar el SQL; lo que el motor no permita
  responde `driver.ErrInvalidDef` con una explicación para el usuario.
- Releer una tabla recién creada con `TableDef` debe dar la misma definición
  (la suite lo verifica al crear, editar y renombrar).
- `SessionOpener` (`import`) da una sola conexión fija: lo que el guion
  cambie de la sesión (`USE`, variables) no pasa al resto del pool, y al
  cerrarla esa conexión se descarta (`sqlbase.DB.Session` ya lo
  resuelve).
- `Dumper` (`export`) escribe un guion que el mismo motor vuelve a cargar
  idéntico: tablas y datos antes que índices, rutinas, vistas (ordenadas
  por dependencia) y disparadores; textos y binarios con `driver.Literal`.
  La suite revisa que el respaldo describa la base; la ida y vuelta
  completa va en las pruebas del adaptador o de `internal/transfer`.
- Nada de SQL del motor fuera de su paquete.
- Mantén el binario sin CGO: elige drivers de Go puro.

## 3. Probarlo

- **Unitarias**: lo que no necesita servidor (armar la configuración, el dialecto).
- **Conformidad** con servidor real, en un archivo con `//go:build integration`:

  ```go
  drivertest.Run(t, New(), func(t *testing.T) driver.ConnConfig {
      raw := os.Getenv("SQLARK_TEST_POSTGRES_DSN")
      if raw == "" { t.Skip("SQLARK_TEST_POSTGRES_DSN no definida") }
      cfg, err := dsn.ParseURL(raw)
      if err != nil { t.Fatal(err) }
      return cfg
  })
  ```

- Agrega el servidor a `deploy/compose.test.yml` (puerto propio) y al workflow
  `.github/workflows/integracion.yml`, y la variable al `Makefile`.

`drivertest` valida automáticamente cada capacidad que declares. Si declaras una
y no la implementas, la suite falla.

## 4. Subirlo de estado

| De → a | Requisito |
|---|---|
| planeado → experimental | Conecta y pasa `drivertest` con sus capacidades declaradas. |
| experimental → estable | Corre en CI de integración, cubre las capacidades que la TUI necesita y está documentado en el README. |

## 5. Agregar una capacidad nueva (afecta a todos los motores)

1. Declara la constante en `internal/driver/info.go` y súmala a `knownCapabilities`.
2. Crea su interfaz en `internal/driver/driver.go` y, si aplica, un helper que
   devuelva `ErrUnsupported`.
3. Agrega su verificación en `capChecks` de `drivertest` (si falta, la suite
   falla para cualquier motor que la declare).
4. Impleméntala en los motores que puedan y declárala en su `Info`.
