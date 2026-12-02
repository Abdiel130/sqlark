# Seguridad

sqlark maneja credenciales y escribe en bases de datos, así que tomamos en serio
cualquier falla de seguridad.

## Reportar una vulnerabilidad

**No abras un issue público.** Usa una de estas vías:

- [Reporte privado de GitHub](https://github.com/Abdiel130/sqlark/security/advisories/new) (preferido).
- Correo a **achavezdruaillet@gmail.com** con el asunto `[sqlark] seguridad`.

Incluye la versión (`sqlark version`), el motor de base de datos, los pasos para
reproducirlo y el impacto que ves. Recibirás respuesta en un plazo de 7 días.

## Versiones soportadas

Mientras el proyecto esté en `0.x`, solo la última versión recibe correcciones.

## Qué nos interesa especialmente

- Contraseñas que terminen en texto plano (archivos, logs, historial, mensajes de error).
- Escrituras a la base de datos sin confirmación del usuario o fuera de transacción.
- Inyección de SQL a partir de nombres de tablas, columnas o valores.
- Ejecución de comandos no deseada (por ejemplo, vía `password_cmd` o archivos de configuración).
