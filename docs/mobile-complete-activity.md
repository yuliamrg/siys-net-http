# Completar una actividad desde la API móvil

La app móvil de técnicos no usa el campo `complete` de la API web. El técnico
responde cada actividad con un booleano (`true` = Ok, `false` = No ejecutado) y
la app envía el mantenimiento completo a:

```text
POST /maintenance/subir-progreso
```

El reporte web muestra el resultado cuando la actividad tiene `control=3`:
`reply: true` o `"true"` se muestra como **Ok**; cualquier otro valor se muestra
como **No ejecutado**. El campo `complete` no cambia por esta vía.

## Uso

```powershell
$env:SIYS_MOBILE_API_URL = 'http://143.198.236.253:3200/api'
$env:SIYS_MOBILE_EMAIL = '<email>'
$env:SIYS_MOBILE_PASSWORD = '<password>'

./scripts/mobile-complete-activity.ps1 `
  -MaintenanceId '<maintenanceId>' `
  -ActivityId '<activityId>' `
  -Reply:$true `
  -AllowHttp `
  -Confirm
```

Sin `-Confirm` solo muestra la simulación. La URL móvil histórica es HTTP; el
script exige `-AllowHttp` de forma explícita. No se debe usar con credenciales
que no estén autorizadas para ese entorno.

## Qué hace

1. Inicia sesión en la API móvil y resuelve el usuario desde el token.
2. Lee `GET /maintenance/{id}/detail`.
3. Conserva todas las tareas y actividades y agrega la nueva respuesta al
   arreglo `replies` de la actividad indicada.
4. Envía `POST /maintenance/subir-progreso` con el mantenimiento completo.
5. Relee el detalle y verifica que la última respuesta coincide con `-Reply`.
6. Devuelve un JSON con `status`, `lastReply`, `replies` y `verified`.

## Evidencia de validación

Se probó en la orden de prueba **001451** (`Cliente Pruebas / Sucursal Prueba 1`):

- Respuesta `false`: `status: applied`, `lastReply: "false"`, `verified: true`.
- Respuesta `true`: la API respondió `success` y el detalle conservó el historial
  de respuestas.
- La orden de prueba se anuló al terminar (`state=0`).

## Límites

- El endpoint es una API móvil heredada, separada de `api.siys.net`.
- El servidor recrea las tareas en cada `subir-progreso` (cambia el ID de la
  tarea); la actividad conserva su ID y su historial de respuestas.
- No se debe enviar un subconjunto de tareas: el script envía el mantenimiento
  completo para no perder actividades.
- No se implementó como acción del contrato `order apply-review` porque usa otro
  host, otro login y otra semántica. Se conserva como script operativo separado.
