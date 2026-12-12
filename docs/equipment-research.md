# Investigación del módulo de equipos

> Bitácora de la fase 1 de [`PLAN.md`](../PLAN.md). Registra lo conocido, su fuente y lo que
> falta observar. Se actualiza en cada sesión de investigación. No incluye datos personales,
> tokens ni respuestas completas de SIYS.

Estado al 2026-12-09: **inventario completo deducido del código del frontend** (sección
«Hallazgos del frontend»). Falta confirmar respuestas y reglas del servidor con un HAR. Ninguna
escritura se ha ejecutado todavía.

## Lo que ya se sabe

### Endpoints

| Método y ruta | Uso | Fuente |
|---|---|---|
| `GET /api/equipment?customer=<id>` | Equipos de un cliente; `download` consulta clientes de a cinco | `docs/technical-findings.md`, `src/endpoints.ts` |
| `GET /api/equipment?subsidiary=<id>&active=1` | Equipos activos de una sede (formulario de crear orden) | `src/order-create.ts`, `docs/order-creation-research.md` |
| `GET /api/crud/findOne` | Auxiliar observado sin parámetros ni contexto | `docs/technical-findings.md` |

Volumen: 4.908 equipos el 2026-06-12; 5.757 en el corte de Base Operativa del 2026-11-05.

### Campos observados del equipo

`_id`, `name`, `type`, `sub_type`, `state`, `valid`, `subsidiary`, `customer`, `bands`,
`capacitors`, `filters`, `materials`, `files`, `photos`, `countFiles`, `dateLastMaintenance`,
`obsum`, `created_by`, `created_at`, `update_at`.

Base Operativa además proyecta `serial`, `brand`, `model`, `capacity`, `location` y
`model_condenser` (planeado), lo que indica que existen en la respuesta aunque no estén en
`technical-findings.md`. Las actas de Homecenter leen `asset.code`, `asset.type` y
`asset.typeEquipment` del snapshot de la orden.

Catálogos: 12 tipos y 57 subtipos al 2026-11-05 (tablas `siys_dm_tipos_equipo` y
`siys_dm_subtipos_equipo` de Base Operativa). No se sabe de qué endpoint salen.

### Relaciones

- Equipo → cliente y sede (`customer`, `subsidiary`).
- Orden → `equipments[]` (IDs) y `maintenances[]` (`{status, _id, maintenance, equipment}`).
- Mantenimiento → `equipment{_id, name, supply_zone}` y `equipmentState`.
- `equipmentState` (1 Operando, 2 Con novedad, 3 Fuera de funcionamiento) es del mantenimiento,
  no del equipo.
- `ensureEquipmentMaintenance` agrega un equipo a una orden y crea su mantenimiento; no toca el
  equipo en sí.

### Fuente de verdad (D-09)

**SIYS es la única fuente de verdad de los equipos.** Base Operativa (`siys_fact_equipos`) es una
réplica de lectura para consulta rápida: se alimenta con `siys download --refresh` en JSON, enlaza
por `siys_id` (el `_id` de SIYS) y registra frescura y TTL en `sync_fuentes`. No hay otras fuentes
válidas: planillas y esquemas antiguos (por ejemplo, en `repuestos-hvac-siys`) se consideran
documentación histórica y no se usan.

Consecuencias para el diseño:

- Toda escritura de equipos va a SIYS y se verifica releyendo SIYS, nunca Base Operativa.
- Después de escribir, la réplica queda desactualizada hasta su siguiente refresco; la CLI debe
  informarlo, no corregir Base Operativa por su cuenta.
- Los campos que Base Operativa proyecta (`serial`, `brand`, `model`, `capacity`, `location`)
  sirven como pista de lo que trae SIYS, pero el contrato se define con lo observado en SIYS.

## Hallazgos del frontend (2026-12-09)

Fuente: el JavaScript público de `app.siys.net` (bundle principal y 57 chunks), leído como datos,
sin ejecutarlo y sin sesión. Los archivos descargados se borraron al terminar. Muestra lo que la UI
**llama**, no lo que el servidor **acepta**: todo lo marcado «por confirmar» se valida con HAR.

### Endpoints de equipos

Rutas relativas a `https://api.siys.net/api`.

| Operación | Método y ruta | Cuerpo o query | Permiso en la UI |
|---|---|---|---|
| Listar por sede (incluye dados de baja) | `GET equipment?subsidiary={id}` | — | `equipment:view` |
| Listar activos de una sede | `GET equipment?subsidiary={id}&active=1` | — | — |
| Listar por cliente | `GET equipment` | `customer`, opcional `subsidiaries` (arreglo) | — |
| «Mis equipos» (portal del cliente) | `GET equipment/me` | `state`, `subsidiary` | — |
| Detalle (hoja de vida) | `GET equipment/{id}/detail` | — | — |
| Estadísticas por estado | `GET equipment/customer/{id}/statistic` | devuelve `[{_id: state, count}]` | — |
| Crear | `POST equipment` | campos del formulario + `subsidiary` + `customer` | `equipment:create` |
| Editar | `PUT equipment` | **objeto completo con `_id` en el cuerpo** | `equipment:edit` |
| Mover de locación o padre | `PUT equipment/set-location` | `{location, equipment, father}` | — |
| Dar de baja (`state` → 4) | `DELETE equipment/{id}/down` | — | `equipment:delete` |
| Reactivar | `POST equipment/{id}/up` | — | `equipment:delete` |
| Borrar | `DELETE equipment/{id}` | — | `equipment:delete` |
| Importación masiva | `POST equipment/import` | `{data: [ {customer, subsidiary, location, name, supply_zone, type, sub_type, model, model_condenser, brand, serial, refrigerant, control, plate_voltage, plate_phases, plate_amperage, capacity, observations} ]}` | `equipment:create` |
| Exportar a Excel | `POST equipment/export` | arreglo de equipos; responde un `.xlsx` | — |
| Listar archivos | `GET equipment/{id}/files` | — | — |
| Subir archivo | `POST equipment/{id}/file` | `{content: base64 sin prefijo, fileName}` | oculto a rol cliente |
| Borrar archivo | `DELETE equipment/{id}/file/{fileId}` | — | oculto a rol cliente |
| Subir foto | `POST equipment/{id}/photo` | `{file: base64, name}` (otros nombres que en archivos) | `equipment:edit` |
| Borrar foto | `DELETE equipment/{id}/photo/{photoId}` | — | `equipment:edit` |
| Historial de mantenimientos | `GET maintenance/by-filter?equipment={id}&start=&end=` | — | — |
| Resolver fotos a archivos | `POST file/by-id` | `{ids: [...]}` | — |
| Ficha o lista en PDF | `POST html-to-pdf` | `{tpl: "equipmentDetail" \| "equipmentList", data}` | `equipment:download` (lista) |

Catálogos que usa el formulario: `GET location?subsidiary={id}` (locaciones), `GET refrigerante`
(`{data: [{_id, nombre}]}`) y `GET equipment-type` (tipos con subtipos incrustados).

**Catálogo de refrigerantes** (pantalla Configuración → Refrigerantes, permisos
`refrigerante:view`, `refrigerante:edit` y `refrigerante:delete`): `GET refrigerante` (lista en
`data`), `POST refrigerante` con `{nombre}`, `PUT refrigerante/{id}` con `{nombre}` y
`DELETE refrigerante/{id}`. La CLI expone solo agregar (`siys equipment refrigerant add`), que no
duplica equivalentes: `R-410A` y `R410A` cuentan como el mismo. El catálogo usa nombres sin guion
(`R410A`, `R407C`); `R134A` aparece dos veces con IDs distintos. El 2026-12-11 se agregó `R1234ze`.

`GET crud/findOne?c={colección}&f={filtro JSON}&p={proyección JSON}` es un lector genérico de
MongoDB que la UI usa solo para mostrar nombres (`customers`, `subsidiaries`, `users`,
`warehouses`). No se usa para equipos.

### Ficha técnica (formulario de crear y editar)

| Campo | Etiqueta | Tipo | Obligatorio | Valores |
|---|---|---|---|---|
| `name` | Nombre | texto | **sí** | — |
| `type` | Tipo | `_id` | **sí** | `GET equipment-type` |
| `sub_type` | Sub tipo | `_id` | no | subtipos del tipo elegido |
| `instalacion` | Año de instalación | entero | no | — |
| `state` | Estado | 1, 2, 3 | no | ver «Estados» |
| `qr` | QR code | texto libre | no | la UI solo lo dibuja |
| `location` | Locación | `_id` | no | `GET location?subsidiary=` |
| `supply_zone` | Zona de suministro | texto | no | — |
| `valid` | Válido | booleano | no | «los no válidos los valida el administrador» |
| `model` | Modelo evaporador | texto | no | — |
| `model_condenser` | Modelo condensador | texto | no | — |
| `brand` | Marca | texto | no | — |
| `serial` | Serial | texto | no | — |
| `refrigerant` | Refrigerante | `_id` | no | `GET refrigerante` (en la importación va como texto) |
| `control` | Control | texto de lista fija | no | Termostato programable, Termostato no programable, Termostato análogo, Centralizado, Tablero, PLC, Control remoto |
| `plate_voltage` | Placa voltaje | texto | no | — |
| `plate_phases` | Placa fases | entero ≥ 1 | no | — |
| `plate_amperage` | Placa amperaje | texto | no | — |
| `capacity` | Capacidad | texto | no | — |
| `observations` | Observaciones | texto | no | — |

Listas de la ficha (cada fila con todos sus campos obligatorios):

- `filters`: `width`, `height`, `thinkness` (sic), `quantity`, `type`; medidas en pulgadas.
- `bands` (correas): `ref`, `qty`.
- `capacitors`: `uf`, `voltage` (número).
- `materials` (repuestos): `name`, `ref`, `qty`, `obs`.

Campos que calcula el servidor (solo lectura): `father`, `dateLastMaintenance`, `obsum`, `um`,
`usuario_um`, `photos`, `files`, `countFiles`, `created_by`, `created_at`, `update_at`.

### Estados

| `state` | Etiqueta |
|---|---|
| 1 | Funcionando correctamente |
| 2 | Con novedad |
| 3 | Fuera de funcionamiento |
| 4 | Dado de baja (solo por `down`/`up`, no desde el formulario) |

`equipmentState` (1 Operando, 2 Con novedad, 3 Fuera de funcionamiento) es del **mantenimiento**.
La UI no muestra que el servidor lo copie a `equipment.state` (por confirmar).

`active=1` es solo un filtro de consulta; no existe un campo `active` en el equipo.

### Tipos y subtipos

- `GET equipment-type`, `POST equipment-type`, `PUT equipment-type/{id}`, `DELETE equipment-type/{id}`.
- Cuerpo `{name, subtypes: [{_id?, name}]}`: los subtipos van **dentro** del tipo, sin endpoint propio.
- Ícono en dos pasos: `POST file` con `{content, folder: "equipment-type", fileName, miniatura: "1"}`
  y luego `POST equipment-type/icono` con `{type, file}`. Lectura: `GET equipment-type/{id}/icono`.

### Operaciones especiales y riesgos

- **Editar es un PUT del objeto completo.** Mandar un objeto parcial podría borrar campos. La CLI
  debe partir de la lectura viva, cambiar solo lo aprobado y enviar el resto intacto (mismo
  patrón que `orderFormPutBody` en órdenes).
- **No hay traslado entre sedes ni entre clientes** en la UI. Solo se mueve de locación o de
  equipo padre dentro de la sede. Si el servidor acepta cambiar `subsidiary` por `PUT` está por
  confirmar, y no se habilita sin validarlo.
- **«Hacer hijo de otro equipo» está roto en la UI** (llama a una función inexistente). El
  endpoint real, si existe, solo se verá en un HAR.
- **Clonar** copia también `photos` y `files` (mismo `POST equipment`). La CLI no debe clonar
  adjuntos sin decidirlo explícitamente.
- **Borrar** no advierte nada aunque el equipo tenga mantenimientos. **Dar de baja** (`down`) es
  reversible con `up`; borrar probablemente no. La CLI preferirá dar de baja y exigirá una
  confirmación reforzada para borrar.
- **Importación masiva:** la UI arma el JSON en el cliente desde un CSV de 16 columnas, resuelve
  `location`, `type` y `sub_type` por nombre y luego hace un solo `POST equipment/import`. No
  maneja comillas ni comas dentro de campos.

## Lectura en vivo (2026-12-09, solo GET)

En lugar de un HAR, se leyó directamente la API con la sesión de la CLI, solo con `GET` y
guardando únicamente la forma de cada respuesta (claves y tipos), sin datos personales. Las
respuestas quedaron archivadas en la caché local como exige `AGENTS.md`.

Coopidrogas tiene dos sedes en Barranquilla: **Regional Barranquilla** (115 equipos) y
**Metroparque** (0 equipos).

Confirmado:

- `GET equipment?subsidiary=` devuelve un arreglo plano (sin paginación) con `type` y `sub_type`
  ya poblados como `{_id, name}`, `location: null` cuando no hay locación y los campos de la
  ficha. `active=1` devolvió los mismos 115 (todos en `state` 1).
- `GET equipment/{id}/detail` puebla `subsidiary` completo (con su cliente y datos de contacto),
  `type` completo (con ícono y `subtypes`), y deja `sub_type` como `_id` en texto.
- `GET equipment/{id}/files` y `GET maintenance/by-filter?equipment=` responden arreglos.
- `GET equipment-type`: 12 tipos (Chiller, Paquete, Sistema VRF, Expansión Directa,
  Evaporadoras Hidrónicas, Ventilación Mecánica, Control, Ducteria, Torre de enfriamiento,
  Bomba de agua fria, Plata de tratamiento, Caja de volumen variable).
- `GET refrigerante`: `{success, data: [{_id, nombre}]}` con 8 entradas: R410A, R22, R407C,
  R134A (dos veces), N/A, R32, R507.
- `GET location?subsidiary=` respondió vacío; `statistic` devuelve `[{_id: state, count}]`.

Calidad de datos en Regional Barranquilla (lo que la actualización masiva debe corregir):

- `refrigerant` mezcla texto libre (`R-410A`, `R-1234ze`), un `_id` del catálogo y vacíos (93 de
  115 vacíos o ausentes). El catálogo no tiene `R-1234ze` y escribe `R410A` sin guion.
- Sin serial: 43; sin capacidad: 30; sin modelo: 19; sin marca: 15; sin zona: 11; un equipo sin
  tipo. `valid` es `false` en 114 de 115.
- `capacity` es texto libre con unidad (`20100 Btu/h`).

## Validación en producción (2026-12-11, Metroparque)

Con autorización del usuario (D-15) se crearon en Metroparque los 9 equipos reales de la
cotización C20261119 y se probaron todas las escrituras sobre dos equipos de prueba, que se
borraron al final. Auditorías en `%LOCALAPPDATA%\SIYS\audit\`.

| Operación | Resultado | Hallazgo del servidor |
|---|---|---|
| `create` (9 equipos) | completado; repetirlo no duplica | — |
| `import` | completado | Guarda el refrigerante **tal como llega**: si llega texto, queda texto |
| `update` | completado tras dos correcciones | El modelo define `refrigerant` como **ObjectId**: un PUT con texto falla con `CastError` (HTTP 500). Agrega `_id` a cada elemento de las listas y guarda medidas numéricas como texto |
| `retire` / `restore` | completados; idempotentes | `state` pasa a 4 y vuelve |
| `photo add/remove`, `file add/remove` | completados | Las fotos quedan en `equipment.photos` como objetos con `path`, `name`, `originalName`, `size` |
| `delete` | completado | El detalle de un equipo borrado responde **HTTP 500** («Cannot read properties of null»), no 404 |
| `move --father` | **rechazado por SIYS** | `CastError` en `father`; la web tampoco lo permite. Se retiró la opción |
| `move --location` | sin validar | Ninguna sede de prueba tiene locaciones |

Consecuencias en la CLI:

- `create`, `import` y `update` envían siempre el `_id` del refrigerante.
- `update` repara el refrigerante guardado como texto (lo deja así la importación de la web)
  cuando existe en el catálogo; si no existe (por ejemplo `R-1234ze`), exige indicarlo.
- Los catálogos se comparan ignorando espacios y guiones internos (`R-410A` = `R410A`).

**Implicación para Regional Barranquilla:** sus equipos con refrigerante en texto no se pueden
editar desde la web ni desde la CLI hasta normalizar ese campo. `R-1234ze` no existe en el
catálogo de SIYS: hay que crearlo en SIYS o decidir otro valor.

## Lo que falta confirmar

- [x] Forma de la lista y del detalle (lectura en vivo). Falta ver `father`, `photos` y `files`
      con contenido: ningún equipo de la sede tiene adjuntos.
- [ ] Cuerpo exacto que acepta `PUT equipment`: si rechaza o ignora campos calculados, y si exige
      el objeto completo.
- [x] `POST equipment`, `POST equipment/import`, `POST .../file` y `POST .../photo` funcionan
      (validado por relectura).
- [x] `DELETE equipment/{id}` borra (el equipo desaparece de la lista); `down`/`up` es
      reversible. Falta ver qué pasa al borrar uno con mantenimientos: la CLI lo bloquea salvo
      `--force-with-history`.
- [ ] Si cambiar `subsidiary` o `customer` por `PUT` funciona (traslado entre sedes).
- [ ] Qué incluye y excluye `active=1`, y si el servidor propaga `equipmentState` a `state`.
- [ ] Quién puede poner `valid = true`.
- [ ] Permisos reales del servidor y mensajes de error.

## Cómo grabar un HAR (ya no es necesario)

La lectura en vivo reemplazó al HAR. Se conserva el procedimiento por si alguna pantalla hiciera
algo que el código y la API no expliquen.

1. Abre SIYS.net en Chrome o Edge con tu sesión y entra al módulo de equipos de
   **Coopidrogas Barranquilla** (D-05).
2. Abre las herramientas de desarrollo (F12) → pestaña **Red** → marca **Conservar registro**
   y filtra por **Fetch/XHR**.
3. Recorre, **sin guardar nada**: la lista de equipos de la sede; la hoja de vida de dos
   equipos (uno con fotos o archivos y otro sin ellos), incluida la pestaña «Mantenimientos»; el
   formulario de **editar** de uno (ábrelo y ciérralo sin guardar); el formulario de **crear**
   (ábrelo y ciérralo); y la vista de árbol de locaciones.
4. Clic derecho en la lista de peticiones → **Guardar todo como HAR con contenido**, en una
   carpeta temporal fuera del repositorio y de OneDrive (por ejemplo `%TEMP%\siys-har\`).
5. Entrega la ruta. El HAR contiene el token y datos personales: se analiza con un script local,
   se conserva solo el inventario saneado (métodos, rutas, campos y tipos) y el original se borra.

Las escrituras (crear, editar, mover, dar de baja, reactivar, borrar, fotos y archivos) se
validan después, una por una, con aprobación explícita y sobre un equipo de prueba creado para
eso en Coopidrogas Barranquilla. Esa validación ya la puede hacer la CLI directamente, sin HAR.

## Propuesta de interfaz (borrador para aprobar al cerrar la fase 1)

```text
siys equipment list   --customer|--subsidiary [--active] [--json]
siys equipment show   <id> [--json]                 hoja de vida (detalle, fotos, archivos)
siys equipment history <id> [--start --end]         mantenimientos del equipo
siys equipment types  [--json]                      tipos, subtipos, refrigerantes, controles
siys equipment create <archivo.json> [--confirm]
siys equipment update <archivo.json> [--confirm]    diff contra la lectura viva; PUT completo
siys equipment move   <id> --location|--father [--confirm]
siys equipment retire|restore <id> [--confirm]      dar de baja / reactivar
siys equipment delete <id> --confirm --i-understand-delete
siys equipment photo|file add|remove ... [--confirm]
siys equipment import <archivo.json|csv> [--confirm] actualización masiva con vista previa
```

Sin `--confirm`, todo comando de escritura solo simula y muestra el diff. Cada escritura pasa
por el motor común (relectura previa, escritura sin reintento, relectura posterior, auditoría).

## Preguntas abiertas

- Formato de entrada de la actualización masiva: como no hay planillas fuente, el archivo lo
  prepararía un agente o una persona a partir de evidencia (fotos de placa, informes). Propuesta:
  JSON con `_id` y solo los campos a cambiar, para `update` masivo; CSV de 16 columnas compatible
  con la UI solo para `import` de equipos nuevos.
- ¿La importación masiva de la UI (`equipment/import`) crea siempre equipos nuevos o también
  actualiza existentes? Si solo crea, la actualización masiva será una serie de `PUT` controlados.
