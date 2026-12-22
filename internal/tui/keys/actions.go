// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Abdiel Chávez

package keys

import (
	"slices"
	"strings"
)

// Acciones globales.
const (
	Palette = "palette" // paleta de comandos
	Quit    = "quit"    // salir sin preguntar
)

// Actions es el registro completo, en el orden de la ayuda y la paleta. Los
// identificadores son estables: keymap.toml los usa.
var Actions = []Action{
	{ID: Palette, Scope: Global, Title: "Paleta de comandos", Keys: []string{"f1"}, NoPalette: true},
	{ID: Quit, Scope: Global, Title: "Salir sin preguntar", Keys: []string{"ctrl+q"}},

	// Pantalla de conexiones.
	{ID: "quit", Scope: Home, Title: "Salir de sqlark", Keys: []string{"q"}},
	{ID: "search", Scope: Home, Title: "Buscar conexión, base o tabla", Keys: []string{"/"}},
	{ID: "add", Scope: Home, Title: "Agregar (conexión, grupo, buscar en carpeta)", Keys: []string{"a"}},
	{ID: "new_connection", Scope: Home, Title: "Conexión nueva", Keys: []string{"n"}},
	{ID: "new_group", Scope: Home, Title: "Grupo nuevo", Keys: []string{"g"}},
	{ID: "scan", Scope: Home, Title: "Buscar conexiones en una carpeta", Keys: []string{"p"}},
	{ID: "edit", Scope: Home, Title: "Editar lo seleccionado", Keys: []string{"e"}},
	{ID: "move", Scope: Home, Title: "Mover la conexión a otro grupo", Keys: []string{"m"}},
	{ID: "create_here", Scope: Home, Title: "Crear aquí (base o tabla)", Keys: []string{"c"}},
	{ID: "create_database", Scope: Home, Title: "Crear base de datos", Keys: []string{"C"}},
	{ID: "delete", Scope: Home, Title: "Eliminar lo seleccionado", Keys: []string{"d", "delete"}},
	{ID: "reload", Scope: Home, Title: "Volver a leer bases y tablas", Keys: []string{"r"}},
	{ID: "favorite", Scope: Home, Title: "Marcar o quitar la base como favorita", Keys: []string{"f", "*"}},
	{ID: "disconnect", Scope: Home, Title: "Desconectar", Keys: []string{"x"}},
	{ID: "import", Scope: Home, Title: "Importar", Keys: []string{"i"}},
	{ID: "export", Scope: Home, Title: "Exportar", Keys: []string{"E"}},
	{ID: "lock_vault", Scope: Home, Title: "Cerrar la bóveda", Keys: []string{"L"}},
	{ID: "help", Scope: Home, Title: "Ayuda de teclas", Keys: []string{"?"}},

	// Vista de base (cualquier panel).
	{ID: "help", Scope: DB, Also: []Scope{Results}, Title: "Ayuda de teclas", Keys: []string{"?"}},
	{ID: "console", Scope: DB, Also: []Scope{Console, Results}, Title: "Abrir o cerrar la consola SQL", Keys: []string{"ctrl+e"}},
	{ID: "history", Scope: DB, Also: []Scope{Console, Results}, Title: "Historial de consultas", Keys: []string{"f2"}},
	{ID: "save", Scope: DB, Title: "Guardar los cambios de la tabla", Keys: []string{"ctrl+s"}},
	{ID: "refresh_all", Scope: DB, Title: "Actualizar todo", Keys: []string{"f5"}},
	{ID: "leave", Scope: DB, Title: "Volver a las conexiones", Keys: []string{"q"}},
	{ID: "tab_data", Scope: DB, Title: "Pestaña Datos", Keys: []string{"1"}},
	{ID: "tab_columns", Scope: DB, Title: "Pestaña Columnas", Keys: []string{"2"}},
	{ID: "tab_indexes", Scope: DB, Title: "Pestaña Índices", Keys: []string{"3"}},
	{ID: "tab_relations", Scope: DB, Title: "Pestaña Relaciones", Keys: []string{"4"}},
	{ID: "tab_ddl", Scope: DB, Title: "Pestaña DDL", Keys: []string{"5"}},
	{ID: "tab_info", Scope: DB, Title: "Pestaña Info", Keys: []string{"6"}},
	{ID: "tab_prev", Scope: DB, Title: "Pestaña de la tabla anterior", Keys: []string{"["}},
	{ID: "tab_next", Scope: DB, Title: "Pestaña de la tabla siguiente", Keys: []string{"]"}},
	{ID: "new_tab", Scope: DB, Title: "Pestaña de trabajo nueva", Keys: []string{"ctrl+t"}},
	{ID: "close_tab", Scope: DB, Title: "Cerrar la pestaña de trabajo", Keys: []string{"ctrl+w"}},
	{ID: "next_tab", Scope: DB, Title: "Pestaña de trabajo siguiente", Keys: []string{"alt+right", "ctrl+pgdown"}},
	{ID: "prev_tab", Scope: DB, Title: "Pestaña de trabajo anterior", Keys: []string{"alt+left", "ctrl+pgup"}},

	// Panel de tablas.
	{ID: "search", Scope: Tables, Title: "Buscar tabla", Keys: []string{"/"}},
	{ID: "open_tab", Scope: Tables, Title: "Abrir la tabla en otra pestaña", Keys: []string{"ctrl+enter", "alt+enter"}},
	{ID: "sort_next", Scope: Tables, Title: "Cambiar el orden de las tablas", Keys: []string{"o"}},
	{ID: "sort_prev", Scope: Tables, Title: "Orden de las tablas anterior", Keys: []string{"O"}},
	{ID: "pin", Scope: Tables, Title: "Fijar la tabla arriba", Keys: []string{"p", "*"}},
	{ID: "move_up", Scope: Tables, Title: "Subir la tabla (orden propio)", Keys: []string{"K"}},
	{ID: "move_down", Scope: Tables, Title: "Bajar la tabla (orden propio)", Keys: []string{"J"}},
	{ID: "reload", Scope: Tables, Title: "Volver a leer la lista de tablas", Keys: []string{"r"}},
	{ID: "record", Scope: Tables, Title: "Ficha del registro al lado", Keys: []string{"space"}},
	{ID: "create", Scope: Tables, Title: "Crear tabla", Keys: []string{"n"}},
	{ID: "edit", Scope: Tables, Title: "Editar la estructura de la tabla", Keys: []string{"e"}},
	{ID: "drop", Scope: Tables, Title: "Eliminar la tabla", Keys: []string{"d", "delete"}},
	{ID: "export", Scope: Tables, Title: "Exportar la tabla", Keys: []string{"E"}},
	{ID: "import", Scope: Tables, Title: "Importar un CSV a la tabla", Keys: []string{"i"}},

	// Datos.
	{ID: "edit", Scope: Data, Title: "Editar la celda", Keys: []string{"enter", "e", "i"}},
	{ID: "new_row", Scope: Data, Title: "Fila nueva", Keys: []string{"n", "a"}},
	{ID: "copy_row_new", Scope: Data, Title: "Fila nueva copia de esta", Keys: []string{"N"}},
	{ID: "delete_row", Scope: Data, Title: "Marcar la fila para borrar", Keys: []string{"d", "delete"}},
	{ID: "undo", Scope: Data, Title: "Deshacer", Keys: []string{"u", "ctrl+z"}},
	{ID: "filter", Scope: Data, Title: "Filtrar (where, orden, límite)", Keys: []string{"/"}},
	{ID: "filter_value", Scope: Data, Title: "Filtrar por este valor", Keys: []string{"f"}},
	{ID: "exclude_value", Scope: Data, Title: "Excluir este valor", Keys: []string{"F"}},
	{ID: "clear_filter", Scope: Data, Title: "Quitar el filtro", Keys: []string{"x"}},
	{ID: "sort", Scope: Data, Title: "Ordenar por la columna", Keys: []string{"s"}},
	{ID: "vertical", Scope: Data, Title: "Un registro a la vez", Keys: []string{"v"}},
	{ID: "record", Scope: Data, Title: "Ficha del registro al lado", Keys: []string{"space"}},
	{ID: "copy", Scope: Data, Title: "Copiar la celda (o las columnas elegidas)", Keys: []string{"c"}},
	{ID: "copy_row", Scope: Data, Title: "Copiar la fila", Keys: []string{"C"}},
	{ID: "select_column", Scope: Data, Title: "Elegir la columna", Keys: []string{"m"}},
	{ID: "follow", Scope: Data, Title: "Abrir la relación en otra pestaña", Keys: []string{">", "ctrl+enter", "alt+enter"}},
	{ID: "back", Scope: Data, Title: "Volver a la pestaña de origen", Keys: []string{"<", "backspace"}},
	{ID: "reread", Scope: Data, Title: "Volver a leer la tabla", Keys: []string{"r", "ctrl+r"}},
	{ID: "wider", Scope: Data, Title: "Columna más ancha", Keys: []string{"+"}},
	{ID: "narrower", Scope: Data, Title: "Columna más angosta", Keys: []string{"-"}},
	{ID: "width_reset", Scope: Data, Title: "Ancho automático de la columna", Keys: []string{"="}},
	{ID: "export", Scope: Data, Title: "Exportar lo que se ve", Keys: []string{"E"}},
	{ID: "import", Scope: Data, Title: "Importar un CSV a la tabla", Keys: []string{"I"}},

	// Estructura.
	{ID: "copy", Scope: Structure, Title: "Copiar el elemento", Keys: []string{"c"}},
	{ID: "back", Scope: Structure, Title: "Volver a la pestaña de origen", Keys: []string{"<", "backspace"}},

	// Consola.
	{ID: "run", Scope: Console, Title: "Ejecutar la sentencia del cursor", Keys: []string{"ctrl+r", "ctrl+enter", "alt+enter"}},
	{ID: "run_all", Scope: Console, Title: "Ejecutar todo (en una transacción)", Keys: []string{"f5", "alt+r"}},
	{ID: "preview", Scope: Console, Title: "Vista previa de la escritura", Keys: []string{"ctrl+p"}},
	{ID: "history_prev", Scope: Console, Title: "Sentencia anterior del historial", Keys: []string{"alt+up"}, NoPalette: true},
	{ID: "history_next", Scope: Console, Title: "Sentencia siguiente del historial", Keys: []string{"alt+down"}, NoPalette: true},

	// Resultados.
	{ID: "editor", Scope: Results, Title: "Volver al editor", Keys: []string{"tab", "i", "e"}},
	{ID: "prev", Scope: Results, Title: "Resultado anterior", Keys: []string{"["}},
	{ID: "next", Scope: Results, Title: "Resultado siguiente", Keys: []string{"]"}},
	{ID: "export", Scope: Results, Title: "Exportar el resultado", Keys: []string{"E"}},
}

// reserved son las teclas fijas de cada panel: moverse, escribir, confirmar
// y cancelar.
var reserved = map[Scope][]string{
	Home: words("up down left right k j h l home end pgup pgdown space enter esc tab shift+tab"),
	Tables: words("up down k j home end g G ctrl+up ctrl+down pgup pgdown enter right l esc tab shift+tab " +
		"alt+1 alt+2 alt+3 alt+4 alt+5 alt+6 alt+7 alt+8 alt+9"),
	Data: words("up down left right k j h l home end g G 0 $ ctrl+up ctrl+down ctrl+left ctrl+right " +
		"pgup pgdown ctrl+u ctrl+d H L shift+left shift+right shift+up shift+down esc tab shift+tab " +
		"alt+1 alt+2 alt+3 alt+4 alt+5 alt+6 alt+7 alt+8 alt+9"),
	Structure: words("up down left right k j h l home end g G ctrl+up ctrl+down pgup pgdown ctrl+u ctrl+d " +
		"enter esc tab shift+tab alt+1 alt+2 alt+3 alt+4 alt+5 alt+6 alt+7 alt+8 alt+9"),
	Console: words("up down left right home end pgup pgdown ctrl+a ctrl+home ctrl+end alt+left alt+right " +
		"ctrl+left ctrl+right enter tab shift+tab backspace ctrl+h delete ctrl+d ctrl+w alt+backspace " +
		"ctrl+backspace ctrl+u ctrl+k space esc ctrl+space ctrl+@ ctrl+v ctrl+c"),
	Results: words("up down left right k j h l home end g G 0 $ pgup pgdown ctrl+u ctrl+d + - = c C esc shift+tab"),
}

func words(s string) []string { return strings.Fields(s) }

// Reserved dice si la tecla es fija en ese panel. ctrl+c (salir) lo es en
// todos.
func Reserved(panel Scope, key string) bool {
	return key == "ctrl+c" || slices.Contains(reserved[panel], key)
}
