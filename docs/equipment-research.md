# Investigación del módulo de equipos

> Bitácora de la fase 1 de [`PLAN.md`](../PLAN.md). Registra lo conocido, su fuente y lo que
> falta observar. Se actualiza en cada sesión de investigación. No incluye datos personales,
> tokens ni respuestas completas de SIYS.

Estado al 2026-12-09: **solo se conoce la lectura.** No hay ninguna escritura de equipos observada.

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

## Lo que falta observar en la UI

- [ ] Crear equipo: método, ruta, cuerpo, campos obligatorios, validaciones.
- [ ] Editar equipo: ¿PUT completo o PATCH parcial? ¿Qué campos acepta?
- [ ] Eliminar o desactivar: ¿qué hacen `valid` y `state`? ¿Qué pasa si el equipo tiene
      mantenimientos u órdenes?
- [ ] Mover entre sedes o clientes.
- [ ] Fotos y archivos del equipo: subida, formato de `files` y `photos`, eliminación.
- [ ] Ficha técnica: tipo de dato de `brand`, `model`, `serial`, `capacity`, `location`,
      refrigerante; existencia de `code`.
- [ ] Significado de `bands`, `capacitors`, `filters`, `materials` y `obsum`.
- [ ] Endpoint de los catálogos de tipo y subtipo; qué hace `/crud/findOne`.
- [ ] Paginación y filtros de `/equipment` (`active`, `type`, otros).
- [ ] Reglas del servidor: unicidad de nombre o serie por sede.
- [ ] Vínculo con planes o frecuencias de mantenimiento.
- [ ] Cómo se actualiza `dateLastMaintenance`.

## Cómo grabar el HAR de la investigación

1. Abre SIYS.net en Chrome o Edge con tu sesión y entra al módulo de equipos de
   **Coopidrogas Barranquilla** (D-05).
2. Abre las herramientas de desarrollo (F12) → pestaña **Red** → marca **Conservar registro**
   y filtra por **Fetch/XHR**.
3. Recorre en orden, sin prisa: listar equipos, abrir la ficha de uno, abrir el formulario de
   edición, ver fotos y archivos, y abrir el formulario de crear equipo. **No guardes** nada en
   esta primera grabación: solo lectura.
4. Clic derecho en la lista de peticiones → **Guardar todo como HAR con contenido**, en una
   carpeta temporal fuera del repositorio y de OneDrive (por ejemplo `%TEMP%\siys-har\`).
5. Entrega la ruta. El HAR contiene el token y datos personales: se analiza con un script local,
   se conserva solo el inventario saneado (métodos, rutas, campos y tipos) y el original se borra.

Las escrituras (crear, editar, mover, borrar) se graban después, una por una, con aprobación
explícita y sobre un equipo de prueba.

## Preguntas abiertas

- Formato de entrada de la actualización masiva: como no hay planillas fuente, el archivo lo
  prepararía un agente o una persona a partir de evidencia (fotos de placa, informes). Definir
  si es JSON, CSV o ambos al cerrar la fase 1.
