# Changelog

Todos los cambios relevantes de este proyecto se documentan aquí. Mientras la CLI permanezca en `0.x`, una versión minor puede ajustar contratos visibles; cada ajuste se documentará antes del release.

## [Sin publicar]

### Añadido

- `siys base sync`: lee SIYS para las sedes maestras de Base Operativa y escribe directo en la SQLite indicada con `--database`. Publica los seis módulos; las cotizaciones incluyen subtotal, valor total y el valor de cada artículo. Quita los espacios sobrantes de los textos y conserva el original en `detalle_json`. Admite `--dry-run`. Código de salida nuevo: `7`, cobertura incompleta sin escribir.

## [1.0.0] - 2026-12-14

### Cambiado

- La CLI pasa a ser un único ejecutable Go (`bin\siys.exe`, compilado con `scripts\build.ps1`) con todos los comandos: `login`, `download`/`export`, `cache`, `equipment`, `order` (`inspect`, `create`, `analyze-images`, `build-vision-review`, `review-images`, `apply-review`), `quote inspect` y `mobile complete-activity`. Ya no requiere Node ni `node_modules`.
- El lanzador del harness ejecuta el binario Go por defecto; `SIYS_ENGINE=ts` vuelve a la versión TypeScript durante la convivencia.
- Configuración en `%APPDATA%\SIYS\` (D-12). La caché SQLite es la misma que usaba TypeScript.

### Añadido

- Módulo completo de equipos: `siys equipment list|show|history|types|create|update|move|retire|restore|delete|photo|file|import|refrigerant`.
- `siys mobile complete-activity` reemplaza `scripts/mobile-complete-activity.ps1`.

### Compatibilidad

- Salidas `--json`, snapshots, auditorías, archivos exportados y códigos de salida idénticos a 0.8.0, comprobados en vivo (descargas, `order inspect`, `quote inspect`, `analyze-images` y 34 simulaciones reales de `apply-review`). Diferencias conscientes en `PLAN.md` (fases 2 a 5).

## [0.8.0] - 2026-12-09

### Eliminado

- Se retiraron los comandos de diagnóstico con navegador `capture`, `explore` e `inventory`, junto con `docs/diagnostics.md`, `artifacts/endpoint-inventory.json` y el código que solo ellos usaban (`isAllowedRequest`, `parseBody`, `redactUrl`, `moduleLabels` y las rutas `private/captures` y `private/responses`). El descubrimiento de endpoints se hará importando grabaciones HAR en la versión Go (D-03).
- Los scripts npm `capture`, `explore` e `inventory`. `@playwright/test` se conserva como runner de pruebas.

### Cambiado

- El runner de pruebas escribe sus artefactos en el temporal del sistema; las pruebas ya no dejan `test-results/` en el repositorio.
- La documentación construye las rutas de OneDrive desde la variable de entorno `%OneDriveCommercial%` en lugar de una ruta fija con el nombre del usuario.

### Seguridad

- `unzipper`, dependencia de `exceljs`, se fuerza a `^0.12.5` mediante `overrides` para corregir GHSA-2756-j7rr-9464 (Zip Slip). La CLI solo escribe XLSX, no los lee.

## [0.7.0] - 2026-12-09

### Eliminado

- Se retiró el formato `parquet` de `download` y la dependencia `parquetjs-lite`. `--format parquet` ahora falla con un error de uso. Los formatos disponibles son `json`, `csv` y `xlsx`.

### Corregido

- `order apply-review` decide la reconciliación de escrituras (autenticación, 404 y respuestas ambiguas por timeout, transporte o 5xx) por el código y el estado HTTP tipados de `CliError`, no por el texto del mensaje. `CliError` expone ahora `httpStatus`.
- Se restauró `artifacts/endpoint-inventory.json`, que una corrida de `inventory` había dejado vacío.

### Proyecto

- Se agregan `PLAN.md` (migración a Go y módulo completo de equipos), `DECISIONS.md` y `docs/equipment-research.md`. Desde esta versión el código TypeScript solo recibe correcciones de riesgo.

## [0.6.0] - 2026-12-02

### Añadido

- `updateOrder` (`PUT /order/{orderId}`): actualiza `equipments`, `users`, `dates`, `material` y `observations` desde la lectura viva. No agrega equipos; para eso se usa `ensureEquipmentMaintenance`. No permite quitar un equipo con mantenimiento asociado.
- `cancelOrder` (`DELETE /order/{orderId}`): anula una orden abierta o en ejecución; una orden cerrada (`state=6`) se bloquea y `state=0` se reporta como ya aplicada.
- `reopenOrder` (`PUT /order/{orderId}` con `{"state":2}`): reabre solo una orden finalizada (`state=3`); `state=1`/`2` ya está aplicado y `state=6` se bloquea.
- `deleteMaintenance` (`DELETE /maintenance/{maintenanceId}?orderId={orderId}`) y `deleteActivity` (`DELETE /maintenance/{maintenanceId}/task/{taskId}/activity/{activityId}`), con verificación por relectura y sin reintento.
- `removeFile` (`PATCH /maintenance/remove-file`) para retirar una foto asociada.
- Campos de mantenimiento `user` y `start` con `PATCH /maintenance/{maintenanceId}`.
- El cierre `status=2` exige `equipmentState` (`1`, `2` o `3`); si no hay novedad se usa `1`.

## [0.5.2] - 2026-12-02

### Añadido

- `order apply-review` admite `maintenance.end` y `maintenance.status` como campos estructurales del mantenimiento. El contrato puede declararlos con `method: PATCH` y `path: /maintenance/{maintenanceId}`; cada campo se aplica y verifica por separado. `status=2` cierra el mantenimiento y `end` fija la fecha de fin real. No crea un mantenimiento nuevo ni modifica `equipmentState` por inferencia.
- El cierre de mantenimiento se validó en producción sobre la orden `001391`: `status 0 → 2` y `end` ausente → `2026-11-23T19:46:24.516Z`, con relectura posterior.
- Un cierre con `status=2` exige `equipmentState` (`1`, `2` o `3`). Si no hay novedad se usa `1`; la CLI rechaza el lote antes de escribir si falta. Validado en `001391`, `000477` y `000480`.
- `siys-order-improver` acepta revisiones estructurales de mantenimiento (`end`, `status`, `equipmentState`) sin exigir texto técnico ni dossier preventivo, y comprueba la cobertura del contrato.

## [0.5.1] - 2026-10-20

### Cambiado

- `order apply-review` 1.3 exige que `closeOrder` sea la única operación del lote: el cierre administrativo no comparte lote ni aprobación con ediciones de texto, actividades, imágenes u otras acciones. Se conservan las reglas existentes de lote separado frente a `finalizeOrder` y de máximo un `startOrder`.
- Un contrato `1.2`/`1.3` que edite textos debe declarar el bloque `operations`; `"operations": {}` solo autoriza acciones estructurales y cualquier edición de texto se rechaza antes de escribir.

## [0.5.0] - 2026-10-19

### Añadido

- `order apply-review` 1.2 añade la acción `startOrder` (`PUT /order/{orderId}` con `{"state":2}`): relee la orden antes y después, aplica solo desde `state 1`, respeta `state 2` (ya iniciada), `state 3`, `state 6` y `close = true` sin degradarlos ni volver a escribir, bloquea cualquier otra transición con `unsupported_order_state_transition`, reconcilia timeout/5xx por relectura y no reintenta la mutación. Un lote admite como máximo un `startOrder` y `finalizeOrder` sigue siendo la última mutación efectiva.
- `order apply-review` con revisión y contrato `1.3`: nueva acción `closeOrder` para el cierre administrativo de una orden ya finalizada, mediante un único `PUT /order/{orderId}` con `{"state":6}`. **Cerrada es `state=6`**; `close=true` por sí solo no acredita cierre. Solo se permite desde `state=3`; `state=6` se reporta `alreadyApplied` sin escribir; `state=1` o `state=2` se rechazan con `unsupported_order_state_transition`; relee antes y después, exige `state=6` y no reintenta mutaciones ambiguas.
- `closeOrder` y `finalizeOrder` no comparten lote: la finalización y el cierre exigen lotes y aprobaciones separadas. `closeOrder` debe ser la última mutación efectiva del lote. La CLI no valida readiness (actividades, fotos o aceptación); esa precondición queda en el orquestador y la skill.

### Cambiado

- La CLI reporta `0.5.0`. `startOrder` requiere contrato y borrador `schemaVersion` `1.2`; `1.0` y `1.1` no se reinterpretan. Las revisiones con `schemaVersion` `1.3` (incluida `closeOrder`) requieren `0.5.0` o posterior; `1.0`, `1.1` y `1.2` conservan su comportamiento. Un runtime anterior falla cerrado ante la acción desconocida.

## [0.4.0] - 2026-09-26

### Añadido

- Caché local SQLite para los seis módulos de lectura, con retención de registros por ID, scopes de consulta y metadatos de paginación.
- Política cache-first en `download`: 24 horas para catálogos de referencia y 15 minutos para órdenes y cotizaciones; `--refresh` fuerza la consulta remota.
- Comandos `cache refresh`, `cache status`, `cache search` y `cache resolve`, más `--created-by-name` para resolver el generador desde un catálogo de usuarios vigente.
- Archivo SQLite de todas las respuestas JSON GET, con `cache search reads` y `cache read` para localizar consultas de detalle y otras lecturas directas.
- `order apply-review` con revisión y contrato `1.2`: acciones `ensureEquipmentMaintenance` y `addTaskGeneral`, snapshot aprobado `order.approved`, referencias `operationId` hacia atrás y reconciliación por relectura ante respuestas ambiguas. Una cadena `ensureEquipmentMaintenance → addTaskGeneral → addActivity → addImage` se aprueba y ejecuta en una sola revisión.
- `order apply-review` 1.2 admite asociar un `fileId` SIYS existente en `addImage` sin volver a subir el binario.
- `order apply-review` 1.2 añade la acción `finalizeOrder` (`PUT /order/{orderId}` con `{"state":3}`): relee la orden antes y después, respeta `state 3`/`state 6`/`close = true` sin degradarlos, bloquea transiciones sin contrato con `unsupported_order_state_transition`, reconcilia timeout/5xx por relectura, no reintenta la mutación y puede cerrar un lote `ensureEquipmentMaintenance → addTaskGeneral → addActivity → addImage → finalizeOrder` con una sola aprobación.

### Cambiado

- La CLI reporta `0.4.0`. La revisión de órdenes con `schemaVersion` `1.2` (incluida `finalizeOrder`) requiere `0.4.0` o posterior; `0.3.0` no la soporta.

### Corregido

- `order create` admite franjas puntuales con `startLocal == endLocal` y consulta su disponibilidad por GET; sigue rechazando rangos invertidos.
- `order apply-review` 1.1 relee la lista de actividades justo antes del PATCH de `addActivity` y falla por conflicto si cambió desde la baseline aprobada, en lugar de continuar en silencio.
- `order apply-review` normaliza `dates[].user` (objeto o ID) y `dates[].users` al preparar el PUT del formulario, conservando `start`, `end` y los demás campos de la programación viva.

### Seguridad

- Los registros descargados se sanean antes de exportarlos o guardarlos en SQLite; la caché mantiene datos personales y comerciales, pero redacta contraseñas y credenciales.

## [0.2.0] - 2026-08-02

### Añadido

- `siys --version` y requisito de Node.js 20.19 o posterior.
- Timeouts explícitos para SIYS, descarga de imágenes y análisis visual.
- Errores tipados, códigos de salida estables, JSON limpio en `stderr`, `--debug` y cancelación controlada.
- Metadatos `pagesFetched`, `totalAvailable` y `truncated` en resúmenes de descarga.
- `--allow-partial` para aceptar explícitamente una exportación limitada por `--max-pages`.
- Validación estricta de URLs, endpoints locales, fechas de calendario y codificación JSON.
- ESLint, comando `npm run check` y CI Windows en Node.js 20 y 24.

### Cambiado

- Una descarga potencialmente truncada ahora falla antes de escribir archivos, salvo que se use `--allow-partial`.
- `order create --confirm` devuelve código 6 cuando SIYS recibe la solicitud pero la verificación posterior falla; la auditoría y el recibo se conservan y no debe repetirse automáticamente.
- Los errores normales ya no muestran stack trace; `--debug` lo habilita de forma explícita.

### Seguridad

- `brace-expansion` se resolvió a 1.1.18 y 2.1.4; `npm audit --omit=dev` no reporta vulnerabilidades.
- Se mantiene TLS obligatorio y no se añadieron reintentos para escrituras.

[0.5.1]: https://github.com/yuliamrg/siys-net-http/releases/tag/v0.5.1
[0.5.0]: https://github.com/yuliamrg/siys-net-http/releases/tag/v0.5.0
[0.4.0]: https://github.com/yuliamrg/siys-net-http/releases/tag/v0.4.0
[0.2.0]: https://github.com/yuliamrg/siys-net-http/releases/tag/v0.2.0
