# Selección y sincronización por sedes maestras (R5.1)

La CLI Go lee las sedes maestras de Base Operativa en una SQLite explícita, selecciona en
SIYS los registros de esas sedes y, con `siys base sync`, los escribe en la misma SQLite.
Nunca escribe en SIYS ni crea o migra el esquema de Base.

## `siys base sync` (`internal/application/basesync.go`, `internal/basesync`)

```powershell
siys base sync --database <base.sqlite3> [--module clients,orders] `
  --start 2026-01-01 --end 2026-12-23 [--dry-run] [--json]
```

- El contrato se toma de `BASE_OPERATIVA_PROJECT_ROOT\schema\siys-write-contract.json` o de
  `--contract`, y su versión debe ser la que soporta el escritor.
- Antes de consultar SIYS comprueba el contrato, el alcance y que el destino tenga la
  migración, columnas, claves y restricciones exigidas.
- Termina todas las lecturas HTTP y luego escribe cada módulo en una transacción, con el mismo
  bloqueo de escritor que usa Base (`<base>.writer.lock`).
- Las relaciones de una orden leída con equipos y técnicos, y los artículos de una cotización
  leída, se sustituyen por los actuales.
- Los textos se guardan sin espacios sobrantes; `detalle_json` conserva el original.
- `--subsidiary` y un periodo que no contiene al del último corte completo publican filas sin
  cambiar `sync_fuentes`.
- Una lectura incompleta no escribe el módulo, registra el intento fallido, conserva el último
  corte y termina con código `7`.

### Valores de las cotizaciones (`internal/basesync/quote.go`)

SIYS no envía importes: su interfaz los calcula. `PriceQuote` repite ese cálculo con aritmética
exacta y redondea a dos decimales solo al guardar. SIYS muestra los importes sin decimales.

- Precio unitario = suma de los seis costos ÷ (`factorVenta` ÷ 100); total = precio × cantidad.
- `valor_total` = subtotal, menos descuento, más IVA. Sin descuento informado usa 0 % y avisa.
- Si falta un dato, el importe queda `NULL` y el aviso nombra la cotización; las demás siguen.
- `siys quote inspect` redondea el precio unitario antes de multiplicar, así que en cantidades
  grandes puede diferir en algunos pesos (C20260510: 1,30 en la línea de 390 lb).

## Alcance maestro (`internal/basemaster`)

- `OpenReadOnly(database)` exige una ruta existente a un archivo regular y abre SQLite
  con URI `mode=ro` y `PRAGMA query_only=ON`.
- `ReadScope(ctx, database, requested)` lee `local_dm_sedes.sede_id`, `nombre` e `siys_id`.
  - Las sedes activas sin `siys_id` se devuelven en `Pending` (pendiente de vinculación).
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
- `base sync` construye su cliente HTTP sin `Archive`, así que sus lecturas no se archivan en la
  caché local; `SelectSites` por sí solo no escribe en Base.

## Evidencia y límites

Las pruebas usan SQLite temporal y respuestas HTTP simuladas: verifican lectura RO sin
mutación, selección exacta, pendientes, rechazo de IDs ajenos, paginación/truncamiento
de órdenes, equipos inactivos, deduplicación, filas fuera de alcance y conservación del
comportamiento general. Los filtros `subsidiary` y `sucursal`, las fechas y la paginación se
comprobaron además con lecturas reales el 2026-12-23.

Ver `docs/README.md` para el índice documental y `PLAN.md`/`DECISIONS.md` para las
decisiones de migración a Go.
