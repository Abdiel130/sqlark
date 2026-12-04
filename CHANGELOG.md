# version=0.1.1

# Changelog

Todos los cambios notables de este proyecto se documentan aquí.

El formato sigue [Keep a Changelog](https://keepachangelog.com/es-ES/1.1.0/)
y el proyecto usa [Versionado Semántico](https://semver.org/lang/es/).

## [Unreleased]

## [0.1.1] - 2026-12-04

Esta versión no cambia nada de sqlark al usarlo: pone al día las
herramientas que lo prueban, compilan y publican en GitHub, que estaban por
quedar sin soporte. También ordena las actualizaciones automáticas de
dependencias para que lleguen juntas y no como una lista de cambios sueltos.

### Changed
- **Herramientas de verificación al día**: las pruebas, la compilación y la
  publicación en GitHub usan las versiones nuevas de sus herramientas, con
  el entorno de ejecución que GitHub mantiene. La versión de Go y la del
  revisor de código siguen siendo las mismas, así que sqlark se compila y se
  revisa igual que antes.
- **Actualizaciones de dependencias agrupadas**: las actualizaciones
  automáticas llegan en una sola propuesta por tipo, una por semana para las
  librerías de Go y una por mes para las herramientas de GitHub, en lugar de
  una por cada dependencia.

## [0.1.0] - 2026-12-03

sqlark ya tiene interfaz: al abrirlo sin indicar una conexión aparece en la
terminal con una identidad propia, pensada alrededor del amanecer de la
alondra que le da nombre. Esta primera versión es de diseño: la pantalla de
conexiones funciona con datos de ejemplo para probar cómo se ve y cómo se
maneja, pero todavía no conecta ni guarda nada. Además, quien desarrolla
sqlark ya puede probarlo desde el código sin instalarlo.

### Added
- **Interfaz interactiva**: al abrir sqlark sin indicar una conexión aparece
  la interfaz con la identidad visual «Alba»: fondo tinta, texto color papel
  y un solo acento ámbar. Si tu terminal usa fondo claro, cambia sola a la
  variante clara (cli 1.1.0, theme 0.1.0, tui 0.1.0).
- **Arranque animado**: al abrir, las letras del logotipo nacen de un
  horizonte y suben a su lugar; después el horizonte se convierte en la
  línea del encabezado y descubre la pantalla principal. Cualquier tecla lo
  adelanta, y se puede desactivar si prefieres entrar directo
  (cli 1.1.0, tui 0.1.0).
- **Árbol de conexiones**: la pantalla principal ordena tus conexiones en
  carpetas de proyectos, grupos y conexiones sin grupo. Al agregar una
  carpeta, cada proyecto con archivo de variables de entorno entra con sus
  conexiones; los que no lo tienen se omiten, y revisarla de nuevo solo
  agrega lo nuevo. Los grupos los armas tú moviendo conexiones, y puedes
  buscar o ver todos los atajos sin salir de la pantalla (tui 0.1.0).
- **Detalle de cada conexión**: al seleccionar una conexión ves su servidor,
  su base, de qué proyecto salió y de dónde se lee la contraseña, que sqlark
  nunca guarda (tui 0.1.0).
- **Probar sin instalar**: quien desarrolla sqlark puede compilarlo y
  abrirlo desde el código en un solo paso, con las mismas opciones de
  siempre y sin tocar la versión instalada.

## [0.0.3] - 2026-12-02

Reportar una falla de seguridad o un problema de conducta ahora se hace solo
por las vías privadas de GitHub, sin exponer correos personales. Las
versiones 0.x se siguen probando por completo al etiquetarlas, pero ya no se
publican como release: los binarios descargables llegarán con la primera
versión estable. Los releases que ya existen se quedan y el instalador sigue
descargando el más reciente. Además, subir de versión ya es un solo paso.

### Added
- **Subir versión en un paso**: al cerrar una versión, sqlark sugiere el
  siguiente número según los cambios pendientes, lo aplica en el registro de
  cambios y deja lista la sección de la nueva versión. Si te equivocaste,
  puedes deshacer la última sin perder sus notas.

### Changed
- **Reportes de seguridad privados**: las vulnerabilidades se reportan solo
  con el reporte privado de GitHub, que únicamente ve el mantenedor.
- **Reportes de conducta**: los incidentes se reportan con la opción *Report
  content* de GitHub, que llega en privado a su equipo de moderación.
- **Sin releases de versiones 0.x**: etiquetar una versión 0.x corre todas
  las verificaciones y pruebas, pero no publica binarios. A partir de la 1.0
  los releases se publican solos.

## [0.0.2] - 2026-12-02

Ahora se sabe exactamente qué versión de cada parte de sqlark está en uso y,
cuando una conexión falla, qué adaptador y qué versión la causó. Así es más
fácil reportar un problema y saber qué combinación funcionó.

### Added
- **Versión de cada motor**: además de la versión general, sqlark muestra la
  versión de cada una de sus partes: comandos, conexiones, contrato de
  adaptadores y cada adaptador de base de datos. Al listar los motores y al
  probar una conexión ves la versión del adaptador usado, y cada error de
  conexión indica qué adaptador y qué versión falló.

## [0.0.1] - 2026-12-02

Primera versión de sqlark: se conecta a MySQL, MariaDB y SQLite desde la
línea de comandos para probar conexiones y explorar bases y tablas, y guarda
tus conexiones sin poner nunca la contraseña en texto plano. Todavía no
tiene interfaz interactiva.

### Added
- **Probar conexiones**: sqlark se conecta a MySQL, MariaDB y SQLite desde
  la línea de comandos, muestra el servidor y su versión, y distingue MySQL
  de MariaDB.
- **Explorar bases y tablas**: lista las bases de datos de un servidor y las
  tablas de cada base.
- **Motores disponibles**: muestra los motores que conoce y su estado
  (estable, experimental o planeado); PostgreSQL y SQL Server ya se
  reconocen como planeados.
- **Conexiones guardadas**: tus conexiones se guardan en la configuración de
  sqlark, con la contraseña tomada de una variable de entorno o de un gestor
  de contraseñas, o pedida al conectar; nunca en texto plano.
- **Instalador**: en un solo paso compila sqlark desde el código o descarga
  una versión verificada, y lo deja disponible en todo el sistema.
