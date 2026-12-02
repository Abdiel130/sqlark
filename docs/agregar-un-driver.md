# Agregar un motor de base de datos

Ejemplo: PostgreSQL, que hoy existe como motor *planeado* en
`internal/drivers/postgres`.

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
    // construir la conexión con cfg.Host, cfg.Port, cfg.User, cfg.Password,
    // cfg.Database, cfg.Params, cfg.Timeout; hacer ping.
    // Envolver errores: driver.Wrap(driver.ErrAuth, err) / driver.Wrap(driver.ErrUnreachable, err)
}
```

La conexión implementa `driver.Conn` y, por cada capacidad declarada, su
interfaz (`DatabaseLister`, `TableLister`, …). Deja comprobaciones en tiempo de
compilación:

```go
var (
    _ driver.Conn           = (*Conn)(nil)
    _ driver.DatabaseLister = (*Conn)(nil)
)
```

Reglas:

- `Close` puede llamarse más de una vez sin error (usa `sync.Once`).
- `QuoteIdent` debe escapar las comillas internas.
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
