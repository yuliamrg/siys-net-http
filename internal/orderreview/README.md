# internal/orderreview

Núcleo y acciones de `siys order apply-review`. Porta `src/order-review.ts`: mismas validaciones,
mismo plan, mismas escrituras HTTP (método, ruta y cuerpo), misma reconciliación y misma
auditoría JSON. Cualquier diferencia con TypeScript es un error, salvo las que lista
`PLAN.md`.

## Piezas

| Archivo | Responsabilidad |
|---|---|
| `engine.go` | `Apply`: lee borrador y contrato, valida, planifica, aplica y arma la auditoría |
| `draft.go`, `batch.go` | Validación del borrador 1.0 a 1.3 y reglas de lote (por nombre de acción) |
| `contract.go`, `catalog.go` | Contrato validado y ficha cerrada de las 15 acciones (método, ruta exacta, versión mínima) |
| `env.go` | Lecturas vivas, `Send` (una escritura, sin reintento), `SendVerified`, `Progress` |
| `registry.go`, `items.go` | Interfaz `Action`, registro por nombre y los dos tipos de ítem (`Change`, `ReviewAction`) |
| `result.go` | `Result`, pasos de auditoría y su forma JSON (orden de claves de TypeScript) |
| `orders.go` | Código, estado, equipos, mantenimientos asociados y cuerpo del PUT de la orden (lo comparten varias acciones) |
| `support.go`, `transitions.go` | Ficha común (`actionInfo`), registro de pasos fallidos o ambiguos y la lógica de `startOrder`, `finalizeOrder` y `closeOrder` |
| `action_*.go` | Una acción por archivo: las 15 del catálogo |

## Agregar una acción

1. La ficha de la acción ya está en `catalog.go` (`actionSpecs`, con la ruta exacta y la versión
   mínima de esquema). Si la acción es nueva, agrégala ahí primero.
2. Crea `action_<nombre>.go` con un tipo que implemente `Action` y regístralo:
   `func init() { Register(miAccion{}) }`. `Register` falla si la ficha no existe o está duplicada.
3. `Parse` valida solo la forma específica de la operación (`ParseInput` ya trae `operationId`,
   IDs, referencias hacia atrás y el mantenimiento heredado) y devuelve un `*ReviewAction`.
   `ReviewAction.Encode` ya fija el orden de claves de la auditoría; no hay que tocarlo.
4. `Plan` lee el estado vivo (`env.LiveDetail`, `env.LiveOrder`), fija `item.SetWrites(n)` y
   clasifica con `plan.Pend`, `plan.MarkDone` o `plan.DoneWithStep`. Una acción que produce IDs
   los deja en `env.Produced[operationId]` y declara `Produces()`.
5. `Apply` relee (`env.LoadDetail`, `env.LoadOrder`), escribe con `env.Send` o
   `env.SendVerified` (nunca reintenta), registra pasos con `env.Progress` y termina con
   `env.MarkApplied` o `env.MarkAlreadyApplied`. Ante una escritura ambigua
   (`isAmbiguousWrite`: código tipado, nunca texto) relee y decide; si no se confirma, deja
   `env.Result.Audit.Status = AuditAmbiguous` y devuelve el error.
6. Los errores que TypeScript lanza como `Error` simple se crean con `plainf`/`plain`: conservan
   el código de salida que TypeScript les da por su texto. Los errores HTTP son los tipados de
   `clierr` y no se tocan.
7. Pruebas: porta el escenario de `tests/order-review.spec.ts` y agrega un escenario de paridad
   en `internal/cli/testdata/apply-review/` (ver abajo).

Las reglas de lote (`finalizeOrder` última, `closeOrder` única, un solo `startOrder`...) ya están
en `batch.go` por nombre de acción; no dependen de que la acción esté registrada.

## Acciones del catálogo

Las 15 acciones del catálogo están registradas (`TestEveryCatalogActionHasItsOwnRegisteredImplementation`).
Una acción que se agregue al catálogo sin implementación falla cerrado antes de cualquier HTTP con
el error de una acción desconocida (`Operación <id> inválida.`), después de comprobar la versión
de esquema; registrarla la habilita.

## Fixtures de paridad

`internal/cli/testdata/apply-review/<escenario>/` guarda `draft.json`, `contract.json` y
`scenario.json`. Cada fixture se generó ejecutando el CLI TypeScript real con `fetch` simulado y
fecha fija `2026-12-14T12:00:00.000Z`: por ejecución registra argumentos, código de salida,
stdout, stderr, archivos de auditoría y la secuencia exacta de peticiones (método, ruta, cuerpo y
respuesta). `TestOrderApplyReviewMatchesTypeScriptFixtures` repite cada una contra el comando Go
y compara todo byte a byte. El generador no vive en el repositorio; las carpetas temporales se
sustituyen por `{{DIR}}` y `{{DIRJSON}}`. Los fixtures usan rutas de Windows (se omiten en otros
sistemas). Un borrador con una imagen (`source.path`) guarda `{{DIRJSON}}\\evidence.jpg` y la
imagen junto al fixture; como su ruta cambia el SHA-256 del borrador, la prueba lo normaliza como
`{{REVIEWSHA}}`.

Cada prueba portada de `tests/order-review.spec.ts` lleva su título en una línea `// spec:`: los
104 escenarios del spec tienen una prueba Go.
