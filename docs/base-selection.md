# Selección por sedes maestras (R5.1d)

Esta capacidad prepara el futuro `siys base sync` sin implementarlo todavía. La CLI Go
lee las sedes maestras de Base Operativa en una SQLite explícita y selecciona equipos,
órdenes y cotizaciones por el ID nativo de sede. No escribe en la SQLite de Base, no
crea una migración y no consulta SIYS en las pruebas.

## Alcance maestro (`internal/basemaster`)

- `OpenReadOnly(database)` exige una ruta existente a un archivo regular y abre SQLite
  con URI `mode=ro` y `PRAGMA query_only=ON`.
- `ReadScope(ctx, database, requested)` lee `local_dm_sedes.sede_id`, `nombre` e `siys_id`.
  - Las sedes sin `siys_id` se devuelven en `Pending` (pendiente de vinculación).
  - Un `siys_id` duplicado o un maestro sin IDs resueltos se rechaza.
  - `requested` nulo significa todas las sedes maestras con `siys_id`; una lista no nula
    restringe el conjunto, rechaza IDs ajenos o vacíos y nunca agrega sedes.
  - `local_dm_sedes.estado` no excluye la sede: una sede inactiva con `siys_id` sigue en
    el conjunto maestro para conservar historia y referencias.

## Selección remota (`internal/application`)

`(*Catalog).SelectSites` acepta `equipment`, `orders` o `quotes` y devuelve filas,
cobertura por sede, pendientes y avisos sin escribir en Base:

| Módulo | Parámetros nativos | Verificación de cada fila |
| --- | --- | --- |
| `equipment` | `GET /equipment?subsidiary=<id>` | `subsidiary._id` o `subsidiary` textual pertenece al conjunto seleccionado; se conservan inactivos |
| `orders` | `GET /order/v2` con `subsidiary`, `start`, `end`, `range[]`, `page` y `limit`; sin `created_by` | `subsidiary._id` pertenece al conjunto; se detecta truncamiento por paginación nativa |
| `quotes` | `GET /cotizacion` con `sucursal`, `fecha_busqueda=1`, `inicio` y `fin` del periodo civil explícito | `sucursal._id` pertenece al conjunto |

- Las fechas `--start`/`--end` son obligatorias para órdenes y cotizaciones; no se usa el
  año en curso como valor por defecto.
- La deduplicación es por `_id` nativo: duplicados idénticos se colapsan y duplicados con
  contenido distinto rechazan la selección.
- Las filas sin sede, sin identidad o fuera del conjunto se descartan y se cuentan; una
  respuesta truncada o con filas sin sede/identidad deja `RequestComplete=false`.
- `GlobalComplete` solo es verdadero en modalidad global sin truncamiento; una consulta
  con subconjunto `--subsidiary` nunca se reporta como cobertura global.
- `siys download` sin filtro de sede conserva el fan-out previo; un `subsidiary`
  explícito en equipos ya no desencadena el recorrido por clientes.
- El escritor futuro deberá construir su cliente HTTP sin `Archive` para no archivar las
  lecturas en la caché local del CLI; `SelectSites` no toca la caché ni Base.

## Evidencia y límites

Las pruebas usan SQLite temporal y respuestas HTTP simuladas: verifican lectura RO sin
mutación, selección exacta, pendientes, rechazo de IDs ajenos, paginación/truncamiento
de órdenes, equipos inactivos, deduplicación, filas fuera de alcance y conservación del
comportamiento general. El comportamiento real del servidor para `subsidiary`,
`sucursal`, fechas y paginación no se comprobó en vivo; su acreditación remota requiere
autorización expresa y sigue pendiente.

Ver `docs/README.md` para el índice documental y `PLAN.md`/`DECISIONS.md` para las
decisiones de migración a Go.
