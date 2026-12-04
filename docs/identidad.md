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
| `≡` `≈` | tabla / vista |
| `▌` | cursor (fila seleccionada) |
| `│` | guía de profundidad del árbol |
| `■` `□` | marcado / sin marcar |
| `›` | ubicación, «se mueve a» |
| `⏎` | Enter |
| `·` | separador de datos |

## Movimiento

| Momento | Qué pasa | Duración |
|---|---|---|
| Arranque | El horizonte se traza desde el centro; las letras nacen de él como chispas y suben a su lugar con un pequeño rebote; un destello las cruza; la alondra vuela encima y se escribe el lema. | ~1.7 s |
| Salida del arranque | Las letras se hunden en el horizonte y la línea sube hasta el encabezado, descubriendo la pantalla principal debajo. El horizonte del arranque *es* el del encabezado. | 0.65 s |
| Algo nuevo | Lo recién agregado brilla en ámbar y se apaga poco a poco. | 1.4 s |
| Revisar carpeta | El brillo del horizonte barre la barra mientras aparecen las subcarpetas una por una. | 0.14 s por subcarpeta |
| Avisos | Aparecen y se van con un fundido desde el fondo. Los de error duran más. | 2.6 s (errores 6 s) |
| Conectando | El sol gira en el lugar de la conexión mientras conecta o lee. | 0.12 s por cuadro |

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
| `Enter` | conectar (conexión) o abrir/cerrar; en una base, ver sus tablas |
| `/` | buscar (letras en orden); `Esc` limpia |
| `a` | menú agregar |
| `p` / `n` / `g` | carpeta de proyectos / conexión manual / grupo |
| `e` | editar la conexión (en las de `.env`: nombre, modo y grupo) |
| `m` | mover la conexión a un grupo |
| `r` | revisar de nuevo la carpeta (solo agrega) o recargar bases y tablas |
| `x` | desconectar |
| `d` | quitar de sqlark (pide confirmación; nunca borra bases ni archivos) |
| `?` | ayuda |
| `q` / `Ctrl+C` | salir |

El árbol sale de `connections.toml` y cada cambio (agregar, mover, quitar) se
guarda al momento. Al conectar, la conexión se despliega con sus bases y la
base con la que se abre muestra sus tablas. `sqlark --demo` abre con
conexiones de ejemplo en una carpeta temporal, sin tocar la configuración.
