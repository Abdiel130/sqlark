# version=1.1.0

# Changelog

Todos los cambios notables de este proyecto se documentan aquí.

El formato sigue [Keep a Changelog](https://keepachangelog.com/es-ES/1.1.0/)
y el proyecto usa [Versionado Semántico](https://semver.org/lang/es/).

## [Unreleased]

## [1.1.0] - 2026-12-22

Tus bases de siempre quedan a la mano: en un servidor con muchas bases
marcas las que más usas y aparecen primero cada vez que abres la conexión.
Además, los atajos que configuraste se respetan aunque una versión nueva
traiga una acción con la misma tecla.

### Added
- **Bases favoritas**: en la pantalla de conexiones marcas una base con una
  tecla y sube al inicio de la lista de su conexión, con su propia marca.
  Se recuerdan al cerrar sqlark y se conservan si desde ahí renombras la
  base o la conexión (config 1.7.0, tui 0.14.0).

### Changed
- **Tus atajos mandan**: si le diste a una acción la tecla que otra trae de
  fábrica, se queda con la tuya y la otra la cede. También puedes
  intercambiar las teclas de dos acciones al editar tus atajos a mano. Las
  teclas de la paleta y de salir sin preguntar no se ceden (tui 0.14.0).

## [1.0.0] - 2026-12-21

Primera versión estable. Además de la paleta de comandos, el historial de
consultas y los atajos a tu gusto, sqlark promete no romper lo que ya
tienes: tus conexiones, ajustes, atajos, espacio de trabajo, historial y
bóveda, y los comandos que usas en tus guiones, siguen funcionando en
cualquier 1.x. Se instala con una línea o con un paquete para Debian y
Ubuntu, y trae una guía con todos los atajos. En Windows se publica pero
es experimental: aún no se ha probado. PostgreSQL, SQL Server y el túnel
SSH con saltos quedan para después.

### Added
- **Historial de consultas**: cada sentencia que ejecutas en la consola se
  guarda con su base, fecha, duración, filas y si falló. Lo abres con una
  tecla ya filtrado a la base en la que estás, cambias a todas tus bases,
  buscas y llevas la consulta al editor. Las repetidas se juntan, un guion
  es una sola entrada y nunca se guarda una sentencia con una contraseña
  (config 1.6.0, tui 0.13.0).
- **Recorrer el historial en el editor**: con Alt y las flechas traes tus
  consultas anteriores de esa base sin abrir ninguna ventana, y al pasar la
  más reciente vuelve lo que estabas escribiendo (tui 0.13.0).
- **Paleta de comandos**: con F1, en cualquier pantalla, ves todo lo que
  puedes hacer ahí con su tecla, lo buscas escribiendo y lo haces con
  Enter (tui 0.13.0).
- **Atajos a tu gusto**: desde la paleta cambias la tecla de cualquier
  acción, le agregas otra o la quitas. Si la tecla ya la usa otra acción se
  te dice cuál y no se cambia, y la ayuda y el pie de cada pantalla
  siempre muestran las teclas que estás usando
  (config 1.6.0, theme 0.6.0, tui 0.13.0).
- **Ajustes desde la paleta**: filas por página, esperas, lectura
  automática, verificación del túnel SSH, tiempo de la bóveda, tema,
  animaciones, arranque, ancho del panel e historial se ajustan en la misma
  paleta y se aplican al momento. Los valores se validan con su rango y
  también puedes editarlos a mano (config 1.6.0, session 1.3.0, tui 0.13.0).
- **Salir sin preguntar**: Ctrl+Q cierra la vista de base y vuelve a tus
  conexiones sin preguntar por el espacio de trabajo; tú eliges si lo
  descarta o lo guarda. Solo pregunta si tienes cambios sin guardar en la
  rejilla, y en la pantalla de conexiones cierra sqlark (tui 0.13.0).
- **Compatibilidad dentro de la 1.x**: los archivos donde sqlark guarda
  tus conexiones, ajustes, atajos, espacio de trabajo, historial y bóveda, y
  los comandos, opciones y variables de entorno, ya no cambian de forma que
  rompa lo que tienes. Solo se agregan cosas nuevas, y las pruebas fallan
  si algo existente cambia.
- **Guía de uso**: explica cómo trabajar en cada pantalla y trae la lista de
  todos los atajos, que se mantiene al día sola con los que trae sqlark.
- **Paquete para Debian y Ubuntu**: cada versión publica un paquete que se
  instala con el gestor del sistema y deja sqlark disponible para todos los
  usuarios.
- **Notas en cada versión publicada**: la página de cada versión lleva lo
  mismo que este registro de cambios.
- **Medir el rendimiento**: una medición repetible del arranque y de una
  tabla de un millón de filas, sobre bases de prueba desechables. Hoy abre
  en unos 3 ms y esa tabla en menos de 5 ms.

### Changed
- **Solo MySQL, MariaDB y SQLite**: PostgreSQL y SQL Server ya no aparecen
  en sqlark ni se detectan en tus proyectos; llegarán después de la 1.0
  (cli 1.8.0, config 1.6.0).
- **Tiempo de la bóveda en los ajustes**: el tiempo que la bóveda queda
  abierta y el ancho del panel de tablas pasan solos a los ajustes la
  primera vez que abres esta versión (config 1.6.0, cli 1.8.0).
- **El túnel SSH con saltos sale del plan de la 1.0**: queda para después,
  junto con los demás motores.
- **Presentación del proyecto**: la página principal dice qué hace sqlark,
  cómo instalarlo de tres formas (con una línea, con el paquete o a mano),
  en qué sistemas funciona y lo que viene después de la 1.0.
- **Windows experimental**: se publica junto con Linux y macOS, pero todavía
  no se ha probado; Linux es el sistema principal.
- **La versión de la página principal sigue a la del registro**: al subir de
  versión también se actualiza la que muestra la página del proyecto, y
  las pruebas avisan si no coinciden.

### Fixed
- **Ajustes, atajos y preferencias dañados ya no se pierden**: si uno de
  esos archivos tiene un error, sqlark avisa, usa los valores por omisión y
  guarda una copia del original antes de reescribirlo. Antes se reemplazaba
  y las preferencias se vaciaban sin avisar (config 1.6.0).

## [0.10.0] - 2026-12-15

Antes de ejecutar una escritura puedes revisarla con más contexto. La
vista previa ya no se queda solo en las columnas que cambian: con una tecla
ves las filas afectadas completas o la tabla entera con esas filas
marcadas, cada una con su valor de antes y de después. La consulta extra
solo corre cuando la pides. La tabla entera necesita una llave primaria
para ubicar cada fila, y los INSERT, TRUNCATE y DROP siguen con la vista de
siempre.

### Added
- **Filas completas en la vista previa**: en un UPDATE cambias a ver las
  filas que se modificarían con todas las columnas de la tabla, y las que
  cambian muestran su valor de antes y de después en su lugar
  (data 1.4.0, tui 0.12.0).
- **Tabla completa en la vista previa**: en un UPDATE o un DELETE ves la
  tabla entera en el orden de su llave, con las filas que cambian o se
  borran marcadas y las demás apagadas. Saltas de una fila marcada a la
  siguiente sin buscarla a mano, y la tabla se lee por partes aunque sea
  grande (data 1.4.0, tui 0.12.0).

## [0.9.0] - 2026-12-14

Ahora puedes cargar un CSV en una tabla que ya existe y sacar tus datos a
Excel. Al importar ves las primeras filas, eliges qué campo va a cada
columna y todo se carga en una transacción: si una fila falla, sabes en
qué línea y no queda nada a medias. Al exportar desde la rejilla sale justo
lo que estás viendo. Importar desde Excel o JSON, y crear la tabla a partir
del archivo, quedan para después de la 1.0.

### Added
- **Importar CSV a una tabla**: desde la tabla en el árbol, en la lista de
  tablas o en sus datos eliges el archivo, ves las primeras filas y
  revisas qué campo va a cada columna. El separador, el encabezado y la
  codificación se detectan solos, y también lees archivos comprimidos
  (transfer 1.1.0, data 1.3.0, tui 0.11.0).
- **Insertar o actualizar por llave**: si eliges ese modo, las filas cuya
  llave primaria ya existe se actualizan en lugar de fallar, y al terminar
  ves cuántas son nuevas y cuántas cambiaron (data 1.3.0).
- **Carga segura y con la línea del error**: las filas se cargan por lotes
  en una sola transacción; si una falla se te dice su línea y no queda
  ninguna. En producción confirmas escribiendo el nombre, y en solo
  lectura no se importa (transfer 1.1.0, data 1.3.0).
- **Importar CSV desde la terminal**: cargas un CSV en una tabla sin abrir
  la interfaz, con el mismo emparejamiento por nombre o diciendo tú qué
  campo va a cada columna (cli 1.7.0).
- **Exportar a Excel**: una tabla, lo que ves en la rejilla o el resultado
  de una consulta salen a XLSX con los números y las fechas como tales,
  NULL como celda vacía y el encabezado fijo con filtro (transfer 1.1.0).
- **Exportar lo que ves**: en los datos de una tabla se exportan solo las
  columnas que elegiste, con tu filtro y tu orden y sin el límite de filas
  de la pantalla; en la consola, las columnas elegidas del resultado. En
  la terminal eliges columnas, filtro y orden al exportar una tabla
  (data 1.3.0, tui 0.11.0, cli 1.7.0).

### Fixed
- **Exportaciones comprimidas**: al exportar una tabla o un resultado a un
  archivo terminado en .gz ahora sí se comprime; antes quedaba como texto
  normal con ese nombre (transfer 1.1.0).

## [0.8.0] - 2026-12-14

Ahora sqlark te sugiere qué escribir mientras escribes SQL: tablas,
columnas, valores y lo que corresponde según dónde está el cursor. Funciona
en la consola, en el filtro y el orden de la barra de consulta y en el
editor de tablas, con teclado o con el ratón. Las sugerencias usan la
estructura real de tu base, que se lee en segundo plano solo cuando hace
falta, así que escribir no se vuelve lento.

### Added
- **Autocompletado de SQL según el contexto**: al escribir aparece una
  lista con lo que sigue: tablas después de FROM o JOIN, columnas de la
  tabla o del alias que escribiste, operadores y AND/OR después de una
  columna, y los valores permitidos de las columnas con opciones fijas o
  de sí y no. Entiende alias, subconsultas y consultas con WITH
  (complete 1.0.0, tui 0.10.0).
- **Uniones sugeridas por relaciones**: después de JOIN se ofrece la unión
  completa con su condición, armada con las llaves foráneas de tus tablas,
  y las tablas relacionadas aparecen primero (complete 1.0.0).
- **Funciones y palabras propias de cada motor**: se sugieren las
  funciones, tipos y sentencias de MySQL, MariaDB y SQLite; al elegir una
  función el cursor queda listo entre los paréntesis (driver 2.5.0,
  adaptador mysql 1.5.0, adaptador sqlite 1.5.0, data 1.2.0).
- **Teclado y ratón para elegir**: tab escribe la sugerencia, las flechas
  y enter eligen otra, esc cierra la lista y ctrl+espacio la abre a mano;
  con el ratón, un clic escribe la sugerencia y la rueda recorre la lista.
  Si lo escrito ya está completo, tab sigue sangrando o pasando de campo
  como siempre (tui 0.10.0, theme 0.5.0).
- **Sugerencias en la barra de consulta y el editor de tablas**: el filtro
  y el orden sugieren columnas, operadores y valores, y en el editor de
  tablas se sugieren tipos, columnas de índices y relaciones y la tabla de
  destino (tui 0.10.0).
- **Ayuda del autocompletado**: la ayuda de atajos tiene un grupo nuevo
  con las teclas del autocompletado y la lista de motores lo incluye
  (tui 0.10.0, cli 1.6.1).

## [0.7.0] - 2026-12-11

Ahora puedes guardar las contraseñas de tus bases y túneles SSH de forma
cifrada en tu propia máquina, sin volver a escribirlas cada vez que
conectas. La bóveda se protege con una contraseña maestra que se pide antes
de entrar y queda abierta por un tiempo configurable.

### Added
- **Bóveda local cifrada**: tus contraseñas de bases de datos y túneles SSH
  se guardan cifradas en tu equipo al conectar por primera vez y dejan de
  pedirse mientras la bóveda esté abierta; si una contraseña deja de
  funcionar, se vuelve a pedir y se actualiza sola (vault 1.0.0,
  config 1.5.0, session 1.2.0).
- **Apertura temporal y bloqueo manual**: al abrir la bóveda con tu
  contraseña maestra permanece desbloqueada durante 8 horas por omisión
  (configurable) sin volver a pedirla entre sesiones, y puedes bloquearla
  al instante desde la interfaz o desde la terminal (vault 1.0.0,
  cli 1.6.0, tui 0.9.0).
- **Pantalla animada de desbloqueo**: antes del arranque aparece el campo
  de contraseña maestra sobre el horizonte. Al acertar se disuelve en
  chispas de las que nace sqlark; si fallas, el campo se marca en rojo y
  alrededor corre una de seis animaciones al azar sin estorbar la escritura,
  y al tercer error consecutivo la interfaz se apaga como un televisor
  antiguo y se cierra (tui 0.9.0).
- **Creación guiada en el primer arranque**: si todavía no tienes bóveda,
  la misma pantalla te permite crear tu contraseña maestra y confirmarla, o
  entrar sin bóveda por esa sesión. Al renombrar o quitar una conexión, su
  contraseña guardada la sigue o se borra con ella (tui 0.9.0).
- **Administración desde la terminal**: puedes consultar el estado de la
  bóveda, desbloquearla por el tiempo que elijas, bloquearla, cambiar la
  contraseña maestra o eliminarla desde la terminal; los comandos de
  conexión aprovechan las contraseñas guardadas mientras esté abierta
  (cli 1.6.0, vault 1.0.0).

## [0.6.0] - 2026-12-10

Ahora puedes respaldar y cargar tus bases sin salir de sqlark, desde la
interfaz o desde la terminal. Un respaldo guarda la estructura y los datos
de toda la base, o de las tablas que elijas, en un guion que se vuelve a
cargar igual, con sus vistas, rutinas y disparadores. Una tabla o el
resultado de una consulta también se pueden exportar a CSV o JSON. El
guion se lee de la máquina donde corre sqlark: todavía no hay un
explorador para elegirlo ni forma de subirlo desde otra computadora, y
tampoco se importan archivos CSV.

### Added
- **Cargar un guion SQL**: eliges una base y cargas encima un archivo SQL,
  también comprimido, o lo cargas en el servidor completo para que el
  guion cree y use sus propias bases. Se ejecuta sentencia por sentencia
  con su avance, puedes cancelarlo y, si algo falla, ves en qué línea
  (driver 2.4.0, data 1.1.0, adaptador mysql 1.4.0, adaptador sqlite 1.4.0).
- **Seguir aunque una sentencia falle**: si lo pides, la carga no se
  detiene en el primer error y al final te muestra cuáles sentencias
  fallaron y por qué (tui 0.8.0, cli 1.5.0).
- **Confirmar antes de cargar**: en una conexión de producción tienes que
  escribir el nombre de la base, o el de la conexión si cargas en el
  servidor completo; en modo normal basta con aceptar, y en solo lectura
  no se puede cargar nada (tui 0.8.0, cli 1.5.0).
- **Respaldar una base o algunas tablas**: el respaldo guarda la
  estructura y los datos, o solo una de las dos, y puede incluir la
  creación de la base. Las vistas salen en el orden en que dependen unas
  de otras, así que el guion se vuelve a cargar sin errores
  (adaptador mysql 1.4.0, adaptador sqlite 1.4.0).
- **Exportar a CSV o JSON**: una tabla o el resultado de una consulta de
  la consola se guarda en CSV o JSON; los números salen como números y
  los binarios en hexadecimal (tui 0.8.0, cli 1.5.0).
- **Importar y exportar desde la interfaz**: en la pantalla de conexiones
  importas o exportas sobre la conexión, una base o una tabla, y en la
  vista de base exportas la tabla abierta o un resultado de la consola. Se
  propone un archivo con la fecha, y si ya existe se te pregunta antes de
  reemplazarlo (tui 0.8.0).
- **Importar y exportar desde la terminal**: dos comandos nuevos hacen lo
  mismo sin abrir la interfaz, para usarlos en tareas programadas o
  scripts; la confirmación también se puede dar por adelantado
  (cli 1.5.0).

## [0.5.1] - 2026-12-09

### Added
- **Actualizar los datos sin reconectar**: con f5 vuelves a leer la lista
  de tablas, la estructura y las filas de la tabla que estás viendo, sin
  perder tu posición. Las demás pestañas se actualizan al volver a ellas
  (tui 0.7.0).
- **Lectura automática de la tabla al frente**: mientras la ventana tiene
  el foco, la tabla que ves se vuelve a leer sola cada minuto, sin
  parpadeos ni mover el cursor. Se pausa si minimizas o cambias de ventana
  y se pone al día en cuanto regresas; nunca interrumpe una edición ni
  cambios sin guardar (tui 0.7.0).

### Changed
- **Las tablas ya no se quedan con datos viejos**: al regresar a una tabla
  o pestaña leída hace rato, se vuelve a leer, y recargar con r conserva
  la fila donde estabas y las páginas que ya habías cargado (tui 0.7.0).

## [0.5.0] - 2026-12-07

Ahora puedes cambiar la estructura de tus bases sin salir de sqlark: crear,
editar y eliminar bases de datos y tablas, con sus columnas, índices y
relaciones. Lo que se pide confirmar depende del modo de la conexión, y en
producción siempre ves el SQL antes de aplicarlo. Las bases solo se
administran en MySQL y MariaDB, porque en SQLite cada base es un archivo, y
las vistas todavía no se editan.

### Added
- **Crear, editar y eliminar bases de datos**: desde la pantalla de
  conexiones creas una base eligiendo su cotejamiento, cambias el
  cotejamiento de una existente o la eliminas. Antes de eliminarla se te
  avisa cuántas tablas se van con ella
  (driver 2.3.0, adaptador mysql 1.3.0, tui 0.6.0).
- **Editor de tablas**: creas una tabla o cambias la de una existente en un
  solo lugar, con sus columnas, su llave primaria, sus índices, sus
  relaciones con otras tablas y sus opciones. Si renombras una columna, el
  cambio llega a la llave, los índices y las relaciones que la usan. Se abre
  desde la pantalla de conexiones y desde la lista de tablas de una base
  (driver 2.3.0, adaptador mysql 1.3.0, adaptador sqlite 1.3.0, tui 0.6.0).
- **Cambios completos en SQLite**: cuando SQLite no permite un cambio
  directo, como cambiar el tipo de una columna, sqlark rehace la tabla y
  conserva sus filas, índices, disparadores y relaciones. Si algo falla, la
  tabla queda como estaba (adaptador sqlite 1.3.0).
- **Confirmación según el modo**: en lectura y escritura, crear y editar se
  aplican directo y eliminar pregunta si estás seguro. En producción, crear
  y editar muestran el SQL y piden confirmación, y para eliminar tienes que
  escribir el nombre exacto. En solo lectura nada de esto está disponible
  (schema 1.0.0, tui 0.6.0).
- **Ver el SQL antes de aplicar**: en cualquier modo puedes ver el SQL que
  se va a ejecutar, con avisos como las filas que se pierden o las tablas
  que apuntan a la que vas a eliminar (driver 2.3.0, tui 0.6.0).
- **Tus pestañas siguen a la tabla**: si renombras una tabla, sus pestañas,
  lo que tenías fijado y su orden en la lista la siguen; si la eliminas, se
  cierran sus pestañas (config 1.4.0, tui 0.6.0).
- **Versión del motor de estructura**: la versión de sqlark muestra también
  la del nuevo motor que decide qué cambios de estructura se permiten
  (cli 1.4.0, schema 1.0.0).

## [0.4.1] - 2026-12-07

### Changed
- **Hoja de ruta al día**: la hoja de ruta muestra qué fases ya están
  hechas y cuáles van a medias, y reúne en un solo lugar lo que falta antes
  de la versión 1.0. Ahí quedó definido cómo se crearán, editarán y
  eliminarán bases de datos y tablas, con confirmaciones más estrictas en
  las conexiones de producción.

## [0.4.0] - 2026-12-07

Ahora puedes trabajar con bases a las que solo se llega desde un servidor,
como las de producción: sqlark entra primero al servidor por SSH y desde ahí
llega a la base, sin que tengas que abrir túneles a mano. Esas conexiones
quedan en modo producción desde el principio, así que cada cambio se revisa
antes de guardarse. Por ahora no se leen los saltos entre varios servidores
del archivo de configuración SSH.

### Added
- **Túnel SSH**: en una conexión puedes indicar el servidor SSH por el que
  pasa, con su usuario y su llave, o usar un alias que ya tengas
  configurado. La base se busca desde ese servidor, y al cerrar la conexión
  se cierra también el túnel. La contraseña SSH o la frase de tu llave sale
  de una variable o de un comando; si no, se pide al conectar y solo se
  recuerda mientras sqlark está abierto
  (tunnel 1.0.0, session 1.1.0, config 1.3.0, tui 0.5.0, theme 0.4.0).
- **Producción por omisión en el túnel**: una conexión por SSH entra en
  modo producción, porque así se suele llegar a esas bases. Si eliges otro
  modo en el formulario, se respeta (config 1.3.0, tui 0.5.0).
- **Servidores de confianza**: la primera vez que conectas a un servidor SSH
  ves su huella y decides si confías en él. Se guarda en tu lista de
  servidores conocidos, la misma que usa tu cliente SSH. Si la llave de un
  servidor cambia, sqlark no conecta y te explica por qué
  (tunnel 1.0.0, tui 0.5.0, cli 1.3.0).
- **Recuperación tras un corte**: si se cae la conexión con el servidor SSH,
  la siguiente consulta vuelve a conectar sola, así la tabla que tenías
  abierta sigue funcionando (tunnel 1.0.0, session 1.1.0, driver 2.2.0).
- **Túnel desde la línea de comandos**: al probar o listar una conexión
  puedes indicar el servidor SSH y la llave, o pedir la contraseña SSH
  (cli 1.3.0).

### Fixed
- **Avisos que ensuciaban la pantalla**: tras un corte de red con MySQL o
  MariaDB ya no aparecen mensajes del controlador encima de la interfaz
  (adaptador mysql 1.2.1).

## [0.3.1] - 2026-12-05

La vista de base ya trabaja con tus datos reales: lo que ves, filtras,
ordenas y guardas sale de tu base y vuelve a ella. Abrir una tabla enorme es
inmediato y no congela la computadora. Llega además una consola para
escribir SQL, con una vista previa que te muestra qué filas cambiaría o
borraría una sentencia antes de ejecutarla. En producción esa revisión es
obligatoria.

### Added
- **Datos reales en la vista de base**: las tablas, sus filas y su
  estructura (columnas, índices, relaciones, definición e información) se
  leen de tu base. Los cambios que guardas van todos juntos en una sola
  operación: si alguno no se puede aplicar, no se guarda ninguno
  (tui 0.4.0, data 1.0.0, driver 2.1.0, adaptador mysql 1.2.0,
  adaptador sqlite 1.2.0).
- **Tablas grandes sin esperas**: la primera página aparece al momento y las
  demás se cargan al bajar. El total de filas se cuenta aparte y, si pasa de
  cien mil, se muestra como «100 000+» en lugar de hacerte esperar
  (data 1.0.0, tui 0.4.0).
- **Consola SQL**: escribes una o varias sentencias con colores y ejecutas
  la del cursor o todas. Las consultas corren sin congelar la pantalla, se
  pueden cancelar a medio camino y los resultados grandes llegan por partes.
  Un guion completo se ejecuta como una sola operación: si una sentencia
  falla, se deshace todo y sqlark te dice cuál fue (tui 0.4.0, data 1.0.0).
- **Vista previa antes de escribir**: antes de ejecutar un cambio ves
  cuántas filas tocaría y cuáles. En una actualización, cada columna
  aparece antes y después; en un borrado, las filas que se irían, aunque
  sean miles. Nada se escribe hasta que confirmas, y al terminar sqlark
  compara lo que pasó con lo previsto (tui 0.4.0, data 1.0.0).
- **Producción con doble seguro**: en una conexión de producción toda
  escritura pasa por la vista previa. Lo que afecta una tabla entera, la
  vacía o la elimina solo se ejecuta si escribes el nombre de la tabla
  (tui 0.4.0, data 1.0.0).
- **Columnas que no se tocan por error**: las columnas que calcula la base
  y las que guardan datos binarios se muestran, pero no se pueden editar
  (tui 0.4.0).

## [0.3.0] - 2026-12-04

Llega la vista de base, la pantalla donde se trabaja con los datos. Al
entrar a una base se abren sus tablas a la izquierda y los datos a la
derecha, con pestañas para tener varias tablas a la mano. Por ahora la
vista muestra siempre datos de ejemplo, aunque entres desde una conexión
real: leer y guardar en tu base llega en la siguiente etapa.

### Added
- **Vista de base**: al entrar a una base, una tabla o una conexión se abre
  una pantalla con la lista de tablas y los datos de la elegida, con su
  estructura aparte: columnas, índices, relaciones, la definición de la
  tabla y su información general (tui 0.3.0, theme 0.3.0).
- **Pestañas de trabajo**: cada pestaña es una tabla con su filtro, su orden
  y tu posición. Al seguir una relación la otra tabla se abre en otra
  pestaña ya filtrada, así no pierdes la fila de la que partiste
  (tui 0.3.0).
- **Espacio de trabajo que se recuerda**: al salir de una base sqlark
  pregunta si guardar tus pestañas; si dices que sí, la próxima vez las
  encuentras tal como las dejaste. Nunca guarda datos ni cambios pendientes
  (tui 0.3.0, config 1.2.0).
- **Lista de tablas a tu manera**: puedes ordenarla por uso, por las más
  recientes, por las más frecuentes, alfabéticamente o acomodarla tú, y
  fijar arriba las que más usas. sqlark recuerda el orden de cada base
  (tui 0.3.0, config 1.2.0).
- **Editar datos con revisión**: editas celdas, agregas, copias o marcas
  filas para borrar, y los cambios se ven en su color hasta que los
  revisas y guardas. Los campos JSON se editan ya formateados
  (tui 0.3.0, theme 0.3.0).
- **Filtrar, ordenar y copiar**: filtras escribiendo la condición o desde el
  valor de una celda, ordenas por cualquier columna y copias una celda, la
  fila o solo las columnas que elijas. La ficha y la vista de registro
  muestran una fila completa a la vez (tui 0.3.0).
- **Modo producción**: además de lectura y escritura o solo lectura, una
  conexión puede marcarse como de producción. Ahí se edita igual, pero
  antes de guardar sqlark te muestra los cambios y te pide confirmarlos
  (config 1.2.0, tui 0.3.0).
- **Base de pruebas de producción**: el entorno de pruebas trae una base
  con datos de ejemplo para practicar el modo producción.

## [0.2.0] - 2026-12-04

sqlark ya conecta de verdad. La pantalla de conexiones deja de ser de
ejemplo: muestra las tuyas, guarda cada cambio al momento y, al conectar,
despliega las bases de datos del servidor y las tablas de cada una. Por
ahora se pueden recorrer pero no abrir: ver los datos de una tabla llega en
la siguiente etapa. MySQL, MariaDB y SQLite conectan; PostgreSQL y SQL
Server siguen planeados.

### Added
- **Conectar desde la interfaz**: al elegir una conexión, sqlark se conecta
  y muestra el servidor, su versión, cuánto tardó en responder y sus bases
  de datos; la base con la que se abre despliega sus tablas sola. Puedes
  recargar las listas, desconectarte o conectar varias a la vez, y si la
  conexión se cae se vuelve a abrir al usarla
  (session 1.0.0, tui 0.2.0, theme 0.2.0).
- **Conexión manual campo por campo**: eliges el motor y llenas servidor,
  puerto, usuario y base sin armar ninguna dirección; en SQLite solo
  indicas el archivo. Antes de guardar puedes probar la conexión y ver si
  responde o qué revisar (tui 0.2.0, config 1.1.0).
- **Editar conexiones**: cualquier conexión se corrige en el mismo
  formulario, ya con sus datos. Las que salieron de un proyecto conservan
  su origen: ahí solo cambias el nombre, el modo y el grupo (tui 0.2.0).
- **Contraseña al conectar**: si una conexión no dice de dónde leer su
  contraseña, sqlark te la pide antes de conectar, la recuerda mientras
  esté abierto y nunca la escribe en disco. Si el servidor la rechaza, te
  la vuelve a pedir (session 1.0.0, tui 0.2.0).
- **Proyectos detectados de verdad**: al agregar una carpeta de proyectos,
  sqlark lee el archivo de variables de cada uno y reconoce sus conexiones,
  también las que llevan prefijo o vienen como dirección completa. La
  conexión sigue al archivo: si cambias el servidor o la contraseña ahí,
  sqlark usa lo nuevo, y la contraseña se lee al conectar sin copiarse
  (config 1.1.0).
- **Todo se guarda solo**: agregar, editar, mover a un grupo o quitar se
  guarda al momento en tu configuración, sin perder lo que hayas cambiado a
  mano con sqlark abierto. La primera vez deja una copia de tu archivo
  original, y si el archivo tiene un error sqlark te lo muestra y no lo
  toca (config 1.1.0, tui 0.2.0).
- **Quitar sin miedo**: puedes quitar conexiones, grupos, carpetas o
  proyectos de sqlark con confirmación; nunca se borra una base ni un
  archivo, y un proyecto quitado no vuelve a aparecer al revisar su carpeta
  (config 1.1.0, tui 0.2.0).
- **Modo de demostración**: puedes abrir sqlark con conexiones y proyectos
  de ejemplo para conocerlo, sin tocar tu configuración (cli 1.2.0).

### Changed
- **Errores que explican qué pasó**: cuando algo falla, sqlark distingue si
  fue la contraseña, un servidor que no existe o no responde, una base que
  no existe, un certificado o un dato mal escrito, y te sugiere qué revisar.
  Esto vale igual en la interfaz y en la línea de comandos
  (driver 2.0.0, adaptador mysql 1.1.0, adaptador sqlite 1.1.0, cli 1.2.0).
- **Solo lectura garantizada en MySQL y MariaDB**: una conexión marcada
  como de solo lectura le pide al servidor rechazar cualquier escritura, no
  solo la evita desde sqlark (adaptador mysql 1.1.0).
- **SQLite más cuidadoso**: un archivo que no es una base de datos o una
  carpeta se rechazan al abrir con un mensaje claro, en lugar de fallar más
  tarde (adaptador sqlite 1.1.0).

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
