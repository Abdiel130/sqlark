# Guía de uso

Lo esencial para trabajar con sqlark desde la terminal. La configuración
de archivos, conexiones y opciones está en
[configuracion.md](configuracion.md).

## Abrir

```sh
sqlark                 # tus conexiones, bases y tablas
sqlark --demo          # conexiones de ejemplo, sin tocar tu configuración
sqlark --no-splash     # sin la animación de arranque
```

Si usas la bóveda de contraseñas, al abrir se pide la contraseña maestra
una vez; queda abierta el tiempo configurado (8 horas por omisión).

En cualquier pantalla:

- `F1` abre la **paleta de comandos**: todo lo que se puede hacer ahí con su
  tecla, los ajustes y los atajos. Se escribe para buscar y `Enter` lo hace.
- `?` muestra la ayuda de la pantalla con las teclas que estás usando.
- `Ctrl+Q` sale de sqlark sin preguntar; solo pregunta si hay cambios sin
  guardar en la rejilla.

## Conexiones

La pantalla principal agrupa tus conexiones con sus bases y tablas. Con las
flechas o `j`/`k` te mueves, `Enter` o `→` abre, `/` busca una conexión,
base o tabla en todo el árbol.

- `a` agrega una conexión o un grupo, o busca proyectos en una carpeta: los
  archivos `.env` de cada proyecto se convierten en conexiones.
- `e` edita, `m` mueve a otro grupo, `d` elimina.
- `f` marca una base como favorita: queda arriba en la lista de su conexión,
  con `◆`. Otra vez `f` la quita.
- `c` crea una base o una tabla donde estás.
- `i` importa y `Shift+E` exporta.

## Vista de base

Al abrir una base se ve a la izquierda el panel de tablas y a la derecha la
tabla abierta, con sus datos y su estructura: `1` a `6` cambian entre Datos,
Columnas, Índices, Relaciones, DDL e Info. Las tablas abiertas se recorren
con `[` y `]`, y `Ctrl+T` abre una pestaña de trabajo nueva. `Tab` cambia de
panel, `Ctrl+E` abre la consola SQL y `q` vuelve a las conexiones.

### Datos

- Te mueves por la rejilla con las flechas o `h`/`j`/`k`/`l`; `g` y
  `Shift+G` van al principio y al final.
- `Enter` sobre una celda la edita. Los cambios se acumulan sin tocar la
  base hasta que `Ctrl+S` los guarda todos en una transacción.
- La barra de filtros acepta el `WHERE` y el `ORDER BY` como los escribes
  en SQL, con autocompletado de columnas.
- La vista previa de una escritura muestra lo que cambia y, si la pides, las
  filas afectadas completas o la tabla entera con el antes y el después.

### Consola SQL

- Se escribe la consulta con autocompletado de tablas, columnas y palabras
  clave, y se ejecuta; cada resultado queda en su pestaña (`[` y `]`).
- `F2` abre el historial de consultas filtrado a la base actual; `Tab`
  muestra todas las bases, `Enter` lleva la consulta al editor.
- `Alt+↑` y `Alt+↓` recorren el historial dentro del editor.
- `Shift+E` exporta el resultado.

## Importar y exportar

```sh
sqlark export local --db app -o app.sql.gz          # respaldo SQL de la base (estructura y datos)
sqlark export local --db app -t clientes -o c.csv   # una tabla a CSV (o .json, .xlsx, .csv.gz)
sqlark export local --db app -t clientes --columns id,nombre --where "saldo > 0" --order nombre -o c.xlsx
sqlark export local --db app -q "SELECT …" -o r.json  # el resultado de una consulta
sqlark export local --db app --no-data              # solo la estructura, a la salida estándar
sqlark export local --db app --create-db -o app.sql # con CREATE DATABASE y USE
sqlark import local respaldo.sql --db app_copia     # carga el guion en una base
sqlark import local completo.sql                    # en la raíz del servidor (el guion elige sus bases)
sqlark import local respaldo.sql --db app --continue  # sigue aunque una sentencia falle
sqlark import local datos.csv --db app --table clientes  # carga un CSV en una tabla
sqlark import local datos.csv --db app --table clientes --upsert --map id=1 --map nombre=Cliente
```

El guion (`.sql` o `.sql.gz`) se lee de la máquina donde corre sqlark y se
ejecuta sentencia por sentencia en una sola sesión, con avance y `Ctrl+C`
para cancelar; respeta `DELIMITER`, así que carga rutinas y disparadores.
Antes de cargar pide confirmación: en una conexión de producción hay que
escribir el nombre de la base (o de la conexión, si se carga en la raíz);
sin terminal se pasa con `--confirm <nombre>` o, en modo normal, con `-y`.
Una conexión de solo lectura no permite importar.

Un CSV se carga en una tabla que ya existe: el separador, el encabezado y la
codificación (UTF-8 o Windows-1252) se detectan, y cada campo va a la
columna del mismo nombre (o en orden, sin encabezado) salvo que `--map`
diga otra cosa. Todo va en una transacción: si una fila falla se dice su
línea y no queda ninguna. Con `--upsert`, la fila cuya llave primaria ya
existe se actualiza. En XLSX los números y las fechas quedan como tales y
NULL es una celda vacía.

En la interfaz: `i` importa y `E` exporta desde el árbol de conexiones
(sobre la conexión, una base o una tabla; `i` sobre una tabla carga un CSV
con vista previa y emparejamiento de columnas). En la vista de base, `E`
exporta la tabla o lo que se ve en la rejilla (columnas elegidas, filtro y
orden), y sobre los resultados de la consola, el resultado; `i` en la lista
de tablas (o `I` en los datos) importa un CSV a la tabla.

## Cambiar atajos y ajustes

En la paleta (`F1`) cada acción muestra su tecla: se cambia, se le agrega
otra o se quita, y si la tecla ya la usa otra acción se avisa cuál y no se
cambia. Los cambios van a `keymap.toml`. Los ajustes (filas por página,
esperas, apariencia, historial, salida) también se cambian ahí y van a
`config.toml`.

## Atajos

Las teclas predeterminadas de cada pantalla. Una letra mayúscula se pulsa
con `Shift`. Las acciones de «En todas partes» valen en cada pantalla, y las
de «Vista de base» en sus paneles salvo la consola.

<!-- atajos:inicio (lo genera TestGuiaDeAtajosAlDia) -->

### En todas partes

| Tecla | Acción |
|---|---|
| `F1` | Paleta de comandos |
| `Ctrl+Q` | Salir sin preguntar |

### Conexiones

| Tecla | Acción |
|---|---|
| `q` | Salir de sqlark |
| `/` | Buscar conexión, base o tabla |
| `a` | Agregar (conexión, grupo, buscar en carpeta) |
| `n` | Conexión nueva |
| `g` | Grupo nuevo |
| `p` | Buscar conexiones en una carpeta |
| `e` | Editar lo seleccionado |
| `m` | Mover la conexión a otro grupo |
| `c` | Crear aquí (base o tabla) |
| `Shift+C` | Crear base de datos |
| `d` `Supr` | Eliminar lo seleccionado |
| `r` | Volver a leer bases y tablas |
| `f` `*` | Marcar o quitar la base como favorita |
| `x` | Desconectar |
| `i` | Importar |
| `Shift+E` | Exportar |
| `Shift+L` | Cerrar la bóveda |
| `?` | Ayuda de teclas |

Teclas fijas (no se cambian): `↑` `↓` `←` `→` `k` `j` `h` `l` `Inicio` `Fin` `RePág` `AvPág` `Espacio` `Enter` `Esc` `Tab` `Shift+Tab`.

### Vista de base

| Tecla | Acción |
|---|---|
| `?` | Ayuda de teclas |
| `Ctrl+E` | Abrir o cerrar la consola SQL |
| `F2` | Historial de consultas |
| `Ctrl+S` | Guardar los cambios de la tabla |
| `F5` | Actualizar todo |
| `q` | Volver a las conexiones |
| `1` | Pestaña Datos |
| `2` | Pestaña Columnas |
| `3` | Pestaña Índices |
| `4` | Pestaña Relaciones |
| `5` | Pestaña DDL |
| `6` | Pestaña Info |
| `[` | Pestaña de la tabla anterior |
| `]` | Pestaña de la tabla siguiente |
| `Ctrl+T` | Pestaña de trabajo nueva |
| `Ctrl+W` | Cerrar la pestaña de trabajo |
| `Alt+→` `Ctrl+AvPág` | Pestaña de trabajo siguiente |
| `Alt+←` `Ctrl+RePág` | Pestaña de trabajo anterior |

### Panel de tablas

| Tecla | Acción |
|---|---|
| `/` | Buscar tabla |
| `Ctrl+Enter` `Alt+Enter` | Abrir la tabla en otra pestaña |
| `o` | Cambiar el orden de las tablas |
| `Shift+O` | Orden de las tablas anterior |
| `p` `*` | Fijar la tabla arriba |
| `Shift+K` | Subir la tabla (orden propio) |
| `Shift+J` | Bajar la tabla (orden propio) |
| `r` | Volver a leer la lista de tablas |
| `Espacio` | Ficha del registro al lado |
| `n` | Crear tabla |
| `e` | Editar la estructura de la tabla |
| `d` `Supr` | Eliminar la tabla |
| `Shift+E` | Exportar la tabla |
| `i` | Importar un CSV a la tabla |

Teclas fijas (no se cambian): `↑` `↓` `k` `j` `Inicio` `Fin` `g` `Shift+G` `Ctrl+↑` `Ctrl+↓` `RePág` `AvPág` `Enter` `→` `l` `Esc` `Tab` `Shift+Tab` `Alt+1` `Alt+2` `Alt+3` `Alt+4` `Alt+5` `Alt+6` `Alt+7` `Alt+8` `Alt+9`.

### Datos

| Tecla | Acción |
|---|---|
| `Enter` `e` `i` | Editar la celda |
| `n` `a` | Fila nueva |
| `Shift+N` | Fila nueva copia de esta |
| `d` `Supr` | Marcar la fila para borrar |
| `u` `Ctrl+Z` | Deshacer |
| `/` | Filtrar (where, orden, límite) |
| `f` | Filtrar por este valor |
| `Shift+F` | Excluir este valor |
| `x` | Quitar el filtro |
| `s` | Ordenar por la columna |
| `v` | Un registro a la vez |
| `Espacio` | Ficha del registro al lado |
| `c` | Copiar la celda (o las columnas elegidas) |
| `Shift+C` | Copiar la fila |
| `m` | Elegir la columna |
| `>` `Ctrl+Enter` `Alt+Enter` | Abrir la relación en otra pestaña |
| `<` `Retroceso` | Volver a la pestaña de origen |
| `r` `Ctrl+R` | Volver a leer la tabla |
| `+` | Columna más ancha |
| `-` | Columna más angosta |
| `=` | Ancho automático de la columna |
| `Shift+E` | Exportar lo que se ve |
| `Shift+I` | Importar un CSV a la tabla |

Teclas fijas (no se cambian): `↑` `↓` `←` `→` `k` `j` `h` `l` `Inicio` `Fin` `g` `Shift+G` `0` `$` `Ctrl+↑` `Ctrl+↓` `Ctrl+←` `Ctrl+→` `RePág` `AvPág` `Ctrl+U` `Ctrl+D` `Shift+H` `Shift+L` `Shift+←` `Shift+→` `Shift+↑` `Shift+↓` `Esc` `Tab` `Shift+Tab` `Alt+1` `Alt+2` `Alt+3` `Alt+4` `Alt+5` `Alt+6` `Alt+7` `Alt+8` `Alt+9`.

### Estructura

| Tecla | Acción |
|---|---|
| `c` | Copiar el elemento |
| `<` `Retroceso` | Volver a la pestaña de origen |

Teclas fijas (no se cambian): `↑` `↓` `←` `→` `k` `j` `h` `l` `Inicio` `Fin` `g` `Shift+G` `Ctrl+↑` `Ctrl+↓` `RePág` `AvPág` `Ctrl+U` `Ctrl+D` `Enter` `Esc` `Tab` `Shift+Tab` `Alt+1` `Alt+2` `Alt+3` `Alt+4` `Alt+5` `Alt+6` `Alt+7` `Alt+8` `Alt+9`.

### Consola SQL

| Tecla | Acción |
|---|---|
| `Ctrl+R` `Ctrl+Enter` `Alt+Enter` | Ejecutar la sentencia del cursor |
| `F5` `Alt+R` | Ejecutar todo (en una transacción) |
| `Ctrl+P` | Vista previa de la escritura |
| `Alt+↑` | Sentencia anterior del historial |
| `Alt+↓` | Sentencia siguiente del historial |

Teclas fijas (no se cambian): `↑` `↓` `←` `→` `Inicio` `Fin` `RePág` `AvPág` `Ctrl+A` `Ctrl+Inicio` `Ctrl+Fin` `Alt+←` `Alt+→` `Ctrl+←` `Ctrl+→` `Enter` `Tab` `Shift+Tab` `Retroceso` `Ctrl+H` `Supr` `Ctrl+D` `Ctrl+W` `Alt+Retroceso` `Ctrl+Retroceso` `Ctrl+U` `Ctrl+K` `Espacio` `Esc` `Ctrl+Espacio` `Ctrl+@` `Ctrl+V` `Ctrl+C`.

### Resultados de la consola

| Tecla | Acción |
|---|---|
| `Tab` `i` `e` | Volver al editor |
| `[` | Resultado anterior |
| `]` | Resultado siguiente |
| `Shift+E` | Exportar el resultado |

Teclas fijas (no se cambian): `↑` `↓` `←` `→` `k` `j` `h` `l` `Inicio` `Fin` `g` `Shift+G` `0` `$` `RePág` `AvPág` `Ctrl+U` `Ctrl+D` `+` `-` `=` `c` `Shift+C` `Esc` `Shift+Tab`.

<!-- atajos:fin -->
