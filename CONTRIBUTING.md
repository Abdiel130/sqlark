# Cómo contribuir a sqlark

¡Gracias por querer ayudar! Toda aportación cuenta: reportar errores, proponer
ideas, mejorar la documentación o enviar código.

## Antes de empezar

- Para cambios grandes (un motor nuevo, una pantalla nueva) abre primero un issue
  para acordar el enfoque.
- Para integrar un PR necesitas firmar el [CLA](CLA.md). En tu primer PR el bot
  de CLA Assistant te deja un enlace: entras con tu cuenta de GitHub y aceptas.
  Se firma una sola vez.
- Sigue el [código de conducta](CODE_OF_CONDUCT.md).

## Preparar el entorno

```sh
git clone https://github.com/<tu-usuario>/sqlark.git
cd sqlark
make build && ./bin/sqlark drivers
make test
```

Para probar contra MySQL y MariaDB reales necesitas Docker:

```sh
make db-up
make test-integration
make db-down
```

## Convenciones

- **Idioma**: documentación, comentarios, mensajes al usuario y nombres de
  pruebas en español. Identificadores de Go (tipos, funciones, variables) en
  inglés, como es costumbre en Go.
- **Formato**: `gofmt`; `make lint` debe pasar.
- **Cabecera** en cada archivo `.go` nuevo:

  ```go
  // SPDX-License-Identifier: GPL-3.0-only
  // Copyright (C) 2026 Abdiel Chávez
  ```

- **Arquitectura**: la UI y los módulos nunca conocen un motor concreto ni
  arman SQL a mano; usan las interfaces de `internal/driver`. Ver
  [docs/arquitectura.md](docs/arquitectura.md).
- **Motores nuevos**: ver [docs/agregar-un-driver.md](docs/agregar-un-driver.md).
  Todo motor debe pasar `drivertest`.
- **Pruebas**: todo cambio de comportamiento lleva prueba. Lo que necesite un
  servidor real va con la etiqueta de compilación `integration`.
- **Commits**: estilo [Conventional Commits](https://www.conventionalcommits.org/es/)
  con el motor como alcance: `feat(mysql): …`, `fix(cli): …`, `docs: …`.
- **Versiones**: cada motor (`internal/driver`, `cli`, `config`, `dsn`,
  `drivers/<adaptador>`) tiene su archivo `VERSION`. Si tu cambio toca un motor,
  sube su versión según SemVer. La versión general (primera línea de
  `CHANGELOG.md`) la decide el mantenedor. Ver [docs/versiones.md](docs/versiones.md).
- **Changelog**: si el usuario nota el cambio, agrega una entrada en
  `CHANGELOG.md` bajo `## [Unreleased]` citando la versión de motor que subió.

## Flujo de un PR

1. Haz fork y crea una rama desde `main` (`feat/filtro-rapido`).
2. Haz tus cambios con pruebas.
3. `make fmt lint test`.
4. Abre el PR llenando la plantilla.
5. CI (pruebas, lint, integración) y el CLA deben quedar en verde.

## Licencia de tus aportes

El proyecto se distribuye bajo GPL-3.0-only. Al firmar el CLA conservas el
copyright de tu aporte y otorgas al titular del proyecto una licencia que le
permite distribuirlo también bajo otras licencias.
