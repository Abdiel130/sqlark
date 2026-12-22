# Identidad visual

sqlark viene de *lark*: la alondra, el pájaro que canta al amanecer. Toda la
identidad sale de esa imagen, **el alba**: noche tinta, primera luz ámbar y un
horizonte que separa las dos.

El motor `theme` (`internal/theme`) es la única fuente de colores, estilos y
glifos. La interfaz nunca escribe un color a mano: pide el papel ("texto
apagado", "acento", "color del motor mysql") y el tema decide el tono.

## Principios

1. **Un solo acento.** El ámbar marca lo que tiene foco o lo que se puede
   pulsar (cursor, teclas, campo activo). Si todo brilla, nada destaca.
2. **Poco marco.** Sin cajas alrededor de cada panel: espacio, una guía fina
   y jerarquía de texto. Las ventanas flotantes son tarjetas con fondo
   elevado y el horizonte como borde superior.
3. **La pantalla enseña a usarse.** El pie muestra solo las teclas que sirven
   para lo seleccionado; el panel de detalle explica qué es cada cosa; el
   primer arranque, sin conexiones, ofrece las tres formas de empezar.
4. **Movimiento con propósito.** Las animaciones dicen algo (qué se agregó,
   qué se está revisando, de dónde viene la pantalla) y duran poco. En reposo
   no se dibuja nada: cero consumo.
5. **Funciona en cualquier terminal.** Solo caracteres de ancho 1 presentes en
   las fuentes monoespaciadas comunes; sin íconos de fuentes parchadas ni emojis.

## Paleta «Alba»

Los nombres describen el papel, no el tono. Hay dos variantes y se elige sola
según el fondo de la terminal; sqlark pinta el fondo con su tinta (o su papel)
y la terminal recupera el suyo al salir.

| Papel | Oscuro (`alba`) | Claro (`alba-clara`) | Uso |
|---|---|---|---|
| `Ink` | `#0f1117` | `#f7f3ec` | fondo |
| `Surface` | `#181b25` | `#ede6d9` | fila seleccionada, tarjetas |
| `Raised` | `#222634` | `#e3d9c7` | teclas, campo con foco |
| `Line` | `#2c3142` | `#d3c8b4` | guías, separadores, fondo atenuado |
| `Faint` | `#545a70` | `#a39a8a` | pistas, datos secundarios |
| `Muted` | `#8a8fa3` | `#756d60` | etiquetas, descripciones |
| `Text` | `#e6e0d4` | `#2b2721` | texto |
| `Bright` | `#fff5e6` | `#15120e` | títulos, selección |
| `Night` → `Plum` → `Coral` → `Amber` | `#4b4e9a` `#9b7bd4` `#ee6c4d` `#f4a259` | `#3d3f86` `#6c4fae` `#c4472b` `#c2661a` | degradado de marca; ámbar = acento |
| `Sky` | `#79b8c9` | `#2c7a8f` | información, variables |
| `Sage` | `#93c58a` | `#4b8941` | éxito |
| `Gold` | `#e9c46a` | `#9c7410` | solo lectura, advertencia |
| `Red` | `#e5534b` | `#c0392b` | error, acción destructiva |

Cada motor de base de datos tiene su color, distinto de los de marca, para
reconocerlo de un vistazo en el árbol (`Palette.Engine`).

`TestContrasteDeLasPaletas` revisa el contraste (WCAG) de texto, acentos y
colores de motor sobre el fondo y la fila seleccionada en las dos variantes.

## Marca

- **Símbolo**: `◓`, el sol a medio salir sobre el horizonte.
- **Logotipo**: `sqlark` en minúsculas, letra por letra con el degradado del
  alba. En el arranque se dibuja con una tipografía de píxeles propia.
- **Horizonte**: una línea que brilla en ámbar alrededor de un punto y se
  apaga hacia los lados (`fx.Horizon`). Es el borde de todo: bajo el
  encabezado y sobre cada tarjeta.

## Glifos

| Glifo | Significado |
|---|---|
| `▸` `▾` | nodo cerrado / abierto |
| `○` `●` | conexión sin conectar / conectada (en el color de su motor) |
| `◐◓◑◒` | conectando o leyendo (el sol gira) |
| `×` | error |
| `▲` | aviso que pide decidir (servidor SSH nuevo) |
| `⇄` | la conexión pasa por un túnel SSH |
| `≡` `≈` | tabla / vista |
| `▌` | cursor (fila seleccionada) |
| `│` | guía de profundidad del árbol |
| `■` `□` | marcado / sin marcar |
| `›` | ubicación, «se mueve a» |
| `⏎` | Enter |
| `·` | separador de datos |
| `◆` | tabla fijada / base favorita |
| `↑` `↓` | orden ascendente / descendente |
| `+` `−` `•` | fila nueva, por borrar, con cambios (sin guardar) |
| `→` `←` | relación: apunta a otra tabla / otra tabla apunta a esta |
| `━` | esqueleto mientras cargan los datos |
| `+` `×` | abrir una pestaña nueva / cerrar la pestaña |

## Movimiento

| Momento | Qué pasa | Duración |
|---|---|---|
| Bóveda (desbloqueo) | Campo de contraseña centrado sobre el horizonte. Al acertar, los puntos se disuelven en chispas hacia el centro del horizonte y de ahí nace `sqlark`. Al fallar, el campo se tiñe de rojo y alrededor corre una de seis animaciones al azar sin tapar la escritura; al tercer fallo la pantalla se apaga como un televisor CRT y cierra. | 0.42 s (éxito) / ~1.6 s (error) / 0.9 s (CRT) |
| Arranque | El horizonte se traza desde el centro; las letras nacen de él como chispas y suben a su lugar con un pequeño rebote; un destello las cruza; la alondra vuela encima y se escribe el lema. | ~1.7 s |
| Salida del arranque | Las letras se hunden en el horizonte y la línea sube hasta el encabezado, descubriendo la pantalla principal debajo. El horizonte del arranque *es* el del encabezado. | 0.65 s |
| Algo nuevo | Lo recién agregado brilla en ámbar y se apaga poco a poco. | 1.4 s |
| Revisar carpeta | El brillo del horizonte barre la barra mientras aparecen las subcarpetas una por una. | 0.14 s por subcarpeta |
| Avisos | Aparecen y se van con un fundido desde el fondo. Los de error duran más. | 2.6 s (errores 6 s) |
| Conectando | El sol gira en el lugar de la conexión mientras conecta o lee. | 0.12 s por cuadro |
| Entrar a una base | La pantalla se abre como telón desde la fila elegida: lo de arriba sube, lo de abajo baja (ya apagados) y en medio aparece la vista de base, enmarcada por dos horizontes que crecen desde el nombre y se apagan al llegar a las orillas. Las teclas ya van a la vista nueva desde el primer cuadro. | 0.34 s |
| Volver a conexiones | El mismo telón se cierra sobre la fila de la base. | 0.24 s |
| Cambiar de pestaña | El subrayado ámbar se desliza a la pestaña nueva. | 0.16 s |
| Abrir una pestaña de trabajo | Su nombre aparece en ámbar en la franja y se apaga poco a poco. | 1.4 s |
| Cambiar de registro | En la vista de registro, los valores aparecen con un fundido breve; nada cambia de lugar. | 0.15 s |
| Reordenar tablas | Al cambiar de orden, la lista aparece en cascada; la tabla movida o fijada brilla un momento. | 14 ms por fila |
| Cargando datos | Si la respuesta tarda, barras apagadas con un brillo que las recorre ocupan el lugar de las filas. | aparece a los 70 ms |

- Cualquier tecla adelanta la salida del arranque; `--no-splash` o
  `SQLARK_NO_SPLASH=1` lo omiten. En terminales muy pequeñas no se muestra.
- Cada cuadro se calcula a partir del tiempo transcurrido (sin estado entre
  cuadros), así un cuadro perdido no frena la animación y todo se puede probar.

## Composición de la pantalla principal

```
 ◓ sqlark  ›  conexiones                              11 conexiones  ·  v0.0.3
━━━━━━━━━━━━━━──────────────────────────────────────────────────────────────────

 / buscar                                │  plazas  MySQL
                                         │  mysql://root@127.0.0.1:3306/plazas
  CARPETAS DE PROYECTOS               2  │
  ▾ ~/proyectos            3 proyectos   │  Servidor    127.0.0.1:3306
  │ ▾ hotel-plazas                .env   │  Contraseña  variable DB_PASSWORD del .env
 ▌│ │ ● plazas                   mysql   │  …
                                         │  ORIGEN
  GRUPOS                              2  │  Proyecto    hotel-plazas
  ▾ Producción                       2   │  Variables   DB_HOST   DB_PORT   …
  │ ● ventas         lectura · mariadb   │
                                         │  ⏎ conectar   m mover a grupo
  SIN GRUPO                           1  │
  ● inventario-casa             sqlite   │

 ⏎ conectar   m mover a grupo   a agregar   / buscar          ? ayuda   q salir
```

- **Izquierda, el árbol** en tres secciones fijas: *carpetas de proyectos*
  (detectadas), *grupos* (manuales) y *sin grupo*.
- **Derecha, el detalle** de lo seleccionado: qué es, de dónde salió y qué se
  puede hacer. En terminales angostas se oculta y el árbol ocupa todo.
- **Abajo, las teclas** que sirven ahora mismo, y los avisos a la derecha.

### Carpetas de proyectos, proyectos y grupos

- Una **carpeta de proyectos** es una carpeta con varios proyectos. sqlark
  revisa cada subcarpeta (un nivel): si tiene `.env`, se agrega como
  **proyecto** con las conexiones que se detectan en sus variables; si no, se
  omite y se agrega a mano.
- Revisar **solo agrega**: nunca quita ni cambia lo que ya está, y lo que ya
  existe no se duplica.
- Los **grupos** son manuales: cualquier conexión se mueve a un grupo con `m`.
  Al salir de su proyecto conserva su origen (`.env` y variables).
- La contraseña nunca se copia: el detalle muestra de dónde se lee.

## Teclas de la pantalla principal

| Tecla | Acción |
|---|---|
| `↑↓` / `jk` | moverse (salta títulos y espacios) |
| `→` / `l` | abrir, o entrar al primer hijo |
| `←` / `h` | cerrar, o ir al padre |
| `Enter` | conectar y abrir su base; en una base o tabla, abrir la vista de base; en carpetas y grupos, abrir/cerrar |
| `/` | buscar (letras en orden); `Esc` limpia |
| `a` | menú agregar |
| `p` / `n` / `g` | carpeta de proyectos / conexión manual / grupo |
| `e` | editar la conexión (en las de `.env`: nombre, modo y grupo) |
| `m` | mover la conexión a un grupo |
| `r` | revisar de nuevo la carpeta (solo agrega) o recargar bases y tablas |
| `x` | desconectar |
| `d` | quitar de sqlark (pide confirmación; nunca borra bases ni archivos) |
| `L` | bloquear o volver a desbloquear la bóveda local |
| `?` | ayuda |
| `q` / `Ctrl+C` | salir |

El árbol sale de `connections.toml` y cada cambio (agregar, mover, quitar) se
guarda al momento. Al conectar, la conexión se despliega con sus bases y la
base con la que se abre muestra sus tablas. `sqlark --demo` abre con
conexiones de ejemplo en una carpeta temporal, sin tocar la configuración.

## Vista de base

Es la pantalla donde más tiempo se pasa: se entra con `Enter` en una base,
en una tabla o en una conexión (si se sabe con qué base abre) y se vuelve con
`q` o `esc` desde la lista de tablas. Al salir pregunta si guardar el
espacio de trabajo (ver abajo).

```
 ◓ sqlark  ›  plazas  ›  plazas                  ● mysql 8.0.36  ·  datos de ejemplo
━━━━━━━━━━━━━━━━──────────────────────────────────────────────────────────────────────
                                1 ≡ reservaciones ×   2 ≡ huespedes · id = 771 •  +
  TABLAS 17     inteligente ▾ │ ≡ reservaciones  Reservaciones   1 248 filas · 15 columnas
  / buscar tabla              │ 1 Datos   2 Columnas 15   3 Índices 4   4 Relaciones 5 …
                              │ ━━━━━━━───────────────────────────────────────────────────
  FIJADAS                  1  │
  ◆ reservaciones       1.2k  │      id  folio      huesped_id     llegada     estado    ›
                              │      pk  varchar    → huespedes    date        enum
  MÁS USADAS               2  │ ▌ 1   1  R-104000          188     2026-07-23  confirmada
 ▌≡ pagos               2.1k  │ • 2   2  R-104007          540     2026-07-22  cerrada
  ≡ huespedes            842  │   3   3  R-104014           17     2026-10-09  cancelada
                              │ • 2 cambios sin guardar   ctrl+s revisar y guardar
  OTRAS                   12  │  where estado = 'cerrada'▏      orden total desc  límite 200

 ⏎ editar   / filtrar   f este valor   n nueva   d borrar   s ordenar     ? ayuda   q volver
```

- **Arriba, las pestañas de trabajo**: cada una es una tabla con su filtro,
  su orden, su posición y la pestaña interna a la vista. Elegir una tabla en
  la lista la muestra en la pestaña del frente; `ctrl+⏎` (o `ctrl`+clic, o
  clic medio) la abre en otra. Seguir una relación (`>`, `ctrl`+clic en una
  llave foránea, `⏎` en *Relaciones*) siempre abre otra pestaña junto a la
  actual, así la fila de la que se partió no se pierde: `<` regresa a ella.
  Si ya hay una pestaña con esa tabla y ese filtro, se pasa a ella. La
  pestaña muestra el filtro y `•` si su tabla tiene cambios sin guardar
  (los cambios son de la tabla: los ven todas sus pestañas y no se pierden
  al cerrar una). Si no caben, se ven las que rodean a la del frente y
  `‹n` `n›` cuentan las escondidas.
- **El espacio de trabajo**: al salir, sqlark pregunta si guardarlo. Si sí,
  al volver a abrir esa base se restauran las pestañas tal cual (tabla,
  filtro, orden, límite, fila y columna, ficha, anchos, columnas elegidas,
  pestaña interna e historial de filtros); si no, se borra y la próxima vez
  empieza vacío. Nunca guarda datos ni cambios sin guardar: esos se guardan
  o se descartan antes de salir.
- **Izquierda, las tablas**, en el orden que elijas con `o` (se recuerda por
  base): *inteligente* (fijadas, luego lo que más usas últimamente, luego el
  resto), *recientes*, *frecuentes*, *a-z* o *personalizado* (lo acomodas con
  `K` y `J` o arrastrando). Las fijadas (`p`) van siempre arriba. El dato de
  la derecha explica el lugar: filas, hace cuánto o cuántas veces. El orden
  se calcula al abrir y al cambiar de modo, nunca bajo el cursor.
- **Derecha, la tabla** en pestañas: *Datos* (rejilla editable), *Columnas*,
  *Índices*, *Relaciones* (salientes y entrantes), *DDL* e *Info*. Recorrer la
  lista muestra cada tabla al instante; `Enter` o `tab` pasan a ella.
- **La rejilla**: la primera columna se queda fija al desplazarse; bajo cada
  nombre va su tipo (o a qué tabla apunta); la celda del cursor lleva el fondo
  elevado. Los cambios no se escriben al momento: se ven en su color (dorado
  editado, verde nuevo, tachado por borrar) y `ctrl+s` los muestra antes de
  guardarlos. Al acercarse al final se carga la página siguiente sola.
- **La ficha** (`space`) muestra la fila del cursor en vertical, con valores
  completos; a lo ancho se acomoda a la derecha de la rejilla.
- **La vista de registro** (`v`) muestra un registro a la vez a todo el
  panel: columna, valor completo (hasta 14 renglones) y tipo. `←→` cambian de
  fila y `↑↓` de columna (con `ctrl`, hasta el primero o el último); se edita, filtra y sigue relaciones igual que en la
  rejilla. Se recuerda por tabla, y una tabla de una sola fila (las de
  configuración) abre así sola hasta que elijas otra cosa.
- **Abajo, la barra de consulta**: *where*, *orden* y *límite* siempre a la
  vista. `/` entra al where; `tab` completa columnas y valores de enum.
- **Angosta** (menos de 84 columnas): un panel a la vez y `tab` cambia.

### Teclas de la vista de base

| Tecla | Acción |
|---|---|
| `tab` | tablas ⇄ datos |
| `1`…`6`, `[` `]` | pestañas internas: datos, columnas, índices, relaciones, DDL, info |
| `ctrl+t` · `ctrl+w` | pestaña de trabajo nueva (vacía) · cerrarla (la última se vacía) |
| `alt+1`…`alt+9`, `alt+←→` / `ctrl+pgup` `ctrl+pgdn` | ir a una pestaña de trabajo; anterior o siguiente |
| `ctrl+⏎` (o `alt+⏎`) | en la lista de tablas: abrir en otra pestaña |
| `↑↓←→` / `hjkl`, `g` `G`, `0` `$` | moverse; primera y última fila, primera y última columna |
| `ctrl`+flecha | hasta el extremo en esa dirección: en la tabla `ctrl+↑↓` primera y última fila y `ctrl+←→` primera y última columna; en el registro, al revés (`ctrl+←→` primer y último registro); en las listas, primero y último |
| `/` | en tablas: buscar tabla; en datos: filtrar |
| `o` · `p` · `K` `J` | orden de la lista · fijar · mover (orden propio) |
| `Enter` / `e` | editar la celda (en una fila nueva, avanza como formulario) |
| `n` · `N` · `d` · `u` | fila nueva · copia de esta · marcar para borrar · deshacer |
| `ctrl+s` | revisar y guardar los cambios |
| `f` / `F` · `x` | filtrar o excluir el valor de la celda · quitar filtro |
| `s` | ordenar por la columna (ascendente, descendente, sin orden) |
| `space` | ficha del registro al lado |
| `v` | vista de registro (un registro a la vez; `←→` filas, `↑↓` columnas) ⇄ tabla |
| `>` / `<` | seguir la relación de la celda (abre la otra tabla filtrada en otra pestaña) y volver a la de origen |
| `c` / `C` | copiar la celda (o las columnas elegidas de la fila, con encabezado y separadas por tabuladores) / la fila completa |
| `shift+←→` · `m` | elegir columnas para copiar (en el registro, `shift+↑↓`) · elegir o soltar la del cursor; `esc` quita la selección |
| `+` `-` `=` | ancho de la columna |
| `esc` | volver un nivel (barra › datos › tablas › conexiones) |
| `?` | ayuda |

Con el ratón: clic elige tabla, celda, pestaña o campo; doble clic abre o
edita; `ctrl`+clic en una llave foránea (en la rejilla, el registro o la
pestaña de columnas) o en una relación abre en otra pestaña la tabla a la que
apunta; `ctrl`+clic o clic medio en la lista de tablas la abre en otra
pestaña; en la franja de pestañas, clic cambia, clic medio o `×` cierra y `+`
(o doble clic en lo vacío) abre una nueva; `shift`+clic (o `alt`+clic, si la
terminal usa `shift`+clic para seleccionar texto) elige o suelta la columna
para copiar; clic en
el nombre de una columna ordena; la rueda desplaza (con
`shift`, de lado); arrastrar el separador cambia el ancho del panel de tablas
y, en orden personalizado, arrastrar una tabla la mueve. Lo que se acomoda
(orden, fijadas, ancho, uso de cada tabla, tabla o registro) y el espacio
de trabajo guardado van en `prefs.toml`, en la carpeta de estado.
