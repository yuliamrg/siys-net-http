# Plan: migración a Go y módulo completo de equipos

> Documento vivo. Es la guía de referencia cuando haya dudas sobre el rumbo del proyecto.
> Se actualiza a medida que avanza la investigación o cambian las decisiones. Cada cambio de
> rumbo se registra primero en [`DECISIONS.md`](DECISIONS.md) y luego se refleja aquí.

Última actualización: 2026-12-09.

## Objetivos

1. **Atender las novedades encontradas** en la revisión del 2026-12-09 (fase 0).
2. **Reestructurar el código**: módulos pequeños con una sola responsabilidad, sin redundancias
   ni piezas que no aporten. Esta reestructuración **se hace en Go**, no en TypeScript (D-01).
3. **Equipos completo**: que la CLI pueda leer, crear, actualizar, mover, eliminar y mantener la
   información técnica de los equipos de SIYS, incluida la actualización masiva desde un archivo,
   con el mismo rigor de investigación que se usó con Elevare.
4. **Migrar a Go**: un solo ejecutable, sin Node ni `node_modules`, fácil de instalar y portable.

## Principios

- **TypeScript congelado.** Desde 0.7.0 solo recibe correcciones de riesgo. No se le agregan
  funciones nuevas: lo nuevo (equipos incluido) se escribe directamente en Go.
- **Reemplazo por partes, no de una vez.** El binario Go convive con el TypeScript en el mismo
  repositorio y reemplaza los comandos por grupos, de menor a mayor riesgo. TypeScript sirve de
  respaldo hasta el corte final de cada grupo.
- **Paridad verificable.** Cada grupo portado debe producir lo mismo que TypeScript: nombres de
  comandos, flags, salida `--json`, códigos de salida y esquema SQLite. Los consumidores
  conocidos están en la sección «Contrato a preservar».
- **Motor de escritura único.** Toda mutación (órdenes o equipos) pasa por el mismo ciclo:
  plan → contrato → relectura previa → escritura sin reintento → reconciliación por relectura →
  verificación → auditoría. Cada acción es un archivo pequeño que declara qué lee, qué escribe y
  qué verifica.
- **Cada escritura real nueva se valida una vez en producción con aprobación explícita**, sobre
  el entorno de pruebas acordado (D-05), antes de quedar habilitada.
- **Cada fase cierra con su propia aprobación.** Cerrar una fase no inicia la siguiente.
- **Rutas desde variables de entorno (D-10).** Ninguna ruta se escribe con el nombre del usuario
  ni con la carpeta física. OneDrive se resuelve desde `%OneDriveCommercial%`, la caché desde
  `%LOCALAPPDATA%` y los artefactos privados desde la instalación, no desde el directorio actual.
- **Las pruebas no dejan residuos (D-11).** Todo lo que crea una prueba vive en un temporal que la
  propia prueba borra; el runner escribe fuera del repositorio.
- **Delegación económica (D-06, D-08).** Barridos e inventarios con Haiku; exploración más
  profunda con Sonnet; implementación acotada con DeepSeek V4.1 Flash por OpenCode a través del
  harness. El agente principal diseña, decide los riesgos y revisa cada diff delegado.

## Arquitectura objetivo en Go

Sigue el patrón ya probado en `elevare-cli` y `outlookctl` (Go + Cobra, capas separadas).

```text
cmd/siys/                 punto de entrada
internal/
  cli/                    comandos Cobra: solo parseo de flags y presentación
  presentation/           salida humana y --json, errores y códigos de salida
  application/            casos de uso (download, cache, order..., equipment...)
  domain/                 tipos y reglas puras: orden, mantenimiento, equipo, estados
  ports/                  interfaces (API SIYS, caché, reloj, sistema de archivos)
  mutation/               motor de escritura genérico (plan, contrato, reconciliación, auditoría)
    actions/order/        una acción por archivo: start, finalize, close, cancel, reopen...
    actions/equipment/    una acción por archivo: create, update, move, delete...
  infrastructure/
    httpclient/           cliente HTTP con timeouts, errores tipados y redacción
    siysapi/              endpoints de SIYS (web y móvil)
    cache/                SQLite compatible con el esquema actual (modernc.org/sqlite, sin CGO)
    export/               JSON, CSV y XLSX (excelize)
    auth/                 login y sesión local
  security/               redact (y saneo de HAR)
  config/                 variables de entorno y rutas (OneDrive desde %OneDriveCommercial%)
  version/
```

Decisiones técnicas previstas, pendientes de confirmar al hacer el scaffold:

- SQLite en Go puro (`modernc.org/sqlite`) para evitar compilación nativa.
- XLSX con `excelize`.
- Errores tipados con categoría, código y estado HTTP; nunca se decide por el texto del mensaje.
- Pruebas con `httptest`, `t.TempDir()` y tablas de escenarios portadas de los tests de Playwright.

## Fases

| Fase | Contenido | Riesgo | Estado |
|---|---|---|---|
| 0 | Novedades de la revisión en TypeScript y este plan | Bajo | Cerrada (#16) |
| 1 | Investigación de equipos, solo lectura | Bajo | Cerrada (sin HAR, D-13) |
| 2 | Base Go: config, login, HTTP, redact, caché compatible, `download`, `cache` | Bajo | Cerrada (este PR) |
| 3 | Equipos en Go: lectura, luego cada escritura con validación en producción | Medio | Cerrada (#17); falta validar mover por locación |
| 4 | `order inspect`, `quote inspect`, `order create`, `order analyze-images`, comando móvil | Medio | Cerrada (este PR); escrituras sin probar en producción |
| 5 | Motor de escritura genérico y `order apply-review` (contratos 1.0 a 1.3) | Alto | Cerrada (este PR) |
| 6 | Corte: `siys` pasa a ser el binario Go, se actualizan skills y lanzador, se retira TypeScript | Medio | Corte aplicado; falta convivencia y retiro de TypeScript |

Las fases 1 y 2 pueden avanzar en paralelo.

### Fase 0: novedades de la revisión

- [x] Restaurar `artifacts/endpoint-inventory.json` (una corrida de `inventory` lo había vaciado).
- [x] Detectar errores por código y estado HTTP tipados en `order-review.ts`, no por el texto.
- [x] Retirar Parquet (D-02) y publicar 0.7.0.
- [x] Escribir `PLAN.md`, `DECISIONS.md` y `docs/equipment-research.md`.
- [x] Retirar `capture`, `explore` e `inventory` y publicar 0.8.0 (D-03). Primera tarea
      delegada a DeepSeek por OpenCode (D-08): hizo bien el núcleo; el agente principal
      completó restos de código muerto que el worker no detectó.
- [x] Borrar los 12 snapshots de `exports/` (duplicados viejos de la biblioteca de OneDrive).
- [x] Borrar la rama local `salvage/pre-orders-dirty-20260924` (su contenido entró en el PR #8).
- [x] Quitar del remoto la referencia a `change/siys-orders-workflow-v2`, que hacía fallar
      `git fetch`.
- [x] Rutas de OneDrive en la documentación construidas desde `%OneDriveCommercial%` (D-10).
- [x] El runner de pruebas escribe en el temporal del sistema; el repositorio queda limpio (D-11).
- [x] **Actualizar la skill `siys-cli` del harness** para 0.8.0: quitar `--format parquet`,
      `capture`, `explore` e `inventory` de su documentación y de `test_skill_contracts.py`
      (hoy esa prueba falla contra 0.8.0). Se hace en el repositorio del harness, con su flujo
      de lifecycle de skills, después del merge de este PR.
      Hecho en siys-ai-harness#125 y proyectado a Claude, Codex y OpenCode (2026-12-11).

### Fase 1: investigación de equipos (solo lectura)

Objetivo: conocer cada operación del módulo de equipos de SIYS con el nivel de detalle que se
logró con Elevare. Se registra en [`docs/equipment-research.md`](docs/equipment-research.md).

1. Revisar el manual o la ayuda de SIYS.net sobre equipos, si existe.
2. Recorrer el módulo de equipos en la web con la sesión autorizada y exportar un HAR desde las
   herramientas de desarrollo del navegador. El HAR se analiza con un script local fuera del
   repositorio, se sanea (sin tokens, cookies ni datos personales) y el original se borra.
3. Para cada operación, documentar método, ruta, cuerpo, respuesta, validaciones y efectos
   secundarios. Prioridad: catálogos de tipo y subtipo, ficha técnica completa, edición, fotos y
   archivos, mover entre sede o cliente, activar o desactivar, eliminar.
4. Resolver los huecos listados en la investigación (qué es `/crud/findOne`, significado de
   `state`, `valid`, `bands`, `capacitors`, `filters`, `materials`, `obsum`).
5. SIYS es la única fuente de verdad (D-09). Base Operativa es réplica de lectura: tras una
   escritura queda desactualizada hasta su refresco, y la CLI debe avisarlo, no corregirla.
6. Proponer el contrato de escritura de equipos y la interfaz de comandos
   (`siys equipment list|show|create|update|move|delete|import ...`).

Criterio de cierre: cada operación tiene un contrato observado y documentado, y la interfaz
propuesta está aprobada.

Avance:

- [x] Inventario completo de endpoints, ficha técnica, estados, tipos, fotos, archivos,
      importación y riesgos, deducido del frontend público (2026-12-09).
- [x] Lectura en vivo en lugar de HAR (D-13).
- [x] Interfaz `siys equipment ...` aprobada («adelante con los comandos»).
- [x] Comandos de lectura y escritura en Go, validados en producción en Metroparque (D-15):
      9 equipos reales creados; todas las escrituras probadas y revertidas en equipos de prueba.
- [ ] Mover por locación: sin validar (no hay locaciones en las sedes de prueba).
- [x] Subtipos de Metroparque completados: paquetes condensados por agua, motobombas sencillas.
- [x] `R1234ze` agregado al catálogo de refrigerantes de SIYS (`siys equipment refrigerant add`).
- [x] Refrigerante normalizado en Regional Barranquilla (2026-12-12, autorizado): 21 equipos
      pasaron de texto a ID del catálogo (15 R410A, 6 R1234ze); ya no queda ninguno en texto.

### Fase 2: base Go

Avance (rama `change/fase-2-go-base`, apilada sobre la fase 0):

- [x] Scaffold: `go.mod`, `cmd/siys`, `internal/cli` (raíz Cobra, `--version`, errores JSON con
      los mismos códigos de salida), `internal/clierr`, `internal/version`, job `quality-go`.
- [x] `internal/config`, `internal/security`, `internal/httpclient` (delegado a Sonnet: el
      Harness bloqueó DeepSeek por evidencia de disponibilidad de la ruta vencida). Paridad con
      TypeScript: validación de URLs, timeout, ruta de caché (mismo hash), OneDrive desde
      `%OneDriveCommercial%`, redact y clasificación de errores HTTP.
- [ ] Ubicación de configuración y sesión del binario Go (pendiente, ver D-12 propuesta).
- [x] Login, caché SQLite compatible, `download` y `cache` (2026-12-12). Paridad comprobada en
      vivo: clientes y sedes en JSON y CSV salen idénticos byte a byte a TypeScript, y ambas
      versiones leen y escriben la misma caché.
- Diferencias de paridad conscientes: Go lee `endpoints.json` de `%APPDATA%\SIYS\` (D-12; se
      copió el de `private/`); rotula bien la vigencia (TypeScript mostraba 24 h como «1 h»); y
      conserva por ahora el código de salida 1 que TypeScript da a algunos errores de uso
      (truncamiento, `--start` > `--end`, `--invoiced` inválido): decidir en el corte si pasan a 2.
- Observación: en la prueba en vivo, TypeScript falló dos veces por transporte al paginar 93
      páginas de sedes; Go las descargó sin error.

Nota: `go test ./...` entra a `node_modules` (trae un paquete Go de terceros); mientras exista
TypeScript, los comandos se limitan a `./cmd/... ./internal/...`.

- Scaffold Go/Cobra en el mismo repositorio (`go.mod`, `cmd/siys`, `internal/`).
- Config, login HTTP, cliente HTTP con errores tipados, redact.
- Caché SQLite que lee y escribe el esquema actual en `%LOCALAPPDATA%\SIYS\cache`.
- `download` (JSON, CSV, XLSX) y `cache refresh|status|search|resolve|read`.
- Pruebas de paridad: misma entrada, misma salida que TypeScript.
- Integración continua para Go (Windows, `go test`, `go vet`, build).
- Nombre temporal del binario durante la convivencia, por definir (por ejemplo, `siys-go`).

### Fase 3: equipos en Go

- Lectura: `list`, `show`, catálogos de tipo y subtipo, filtros por cliente y sede.
- Escrituras una por una, cada una con su validación en producción sobre Coopidrogas
  Barranquilla (D-05).
- Actualización masiva: archivo JSON o Excel → diferencias contra la lectura viva → aprobación →
  aplicación → relectura → auditoría.

### Fase 4: órdenes y cotizaciones de lectura, creación de órdenes

- `order inspect` con el mismo snapshot (lo consumen `siys-order-improver` y
  `generar-actas-homecenter-hvac`).
- `quote inspect`, `order create`, `order analyze-images`, `build-vision-review`, `review-images`.
- Reemplazo de `scripts/mobile-complete-activity.ps1` por un comando Go, con HTTPS si la API
  móvil lo admite.

Resultado (2026-12-14):

- [x] `order inspect`, `quote inspect`, `analyze-images`, `build-vision-review` y `review-images`
      en Go. En vivo, la orden 007644 y la cotización C20261119 salen idénticas a TypeScript salvo
      la fecha de extracción; `analyze-images` descarga las mismas 16 fotos con el mismo SHA-256.
- [x] `order create` en Go: simulación, auditoría y resumen idénticos byte a byte a TypeScript
      en pruebas con servidor simulado (simulación, verificada, verificación fallida, 400 y 500).
      Sin probar en producción: crearía una orden real.
- [x] `siys mobile complete-activity` reemplaza al script PowerShell (D-16). Sin probar en
      producción: marcaría una actividad real.
- Diferencias conscientes: los errores de validación de `order create` salen siempre con código 2;
      el recibo anti-repetición de Go vive en `%APPDATA%\SIYS\order-create-receipts\`, separado del
      de TypeScript; el snapshot de `order inspect` no se redacta, igual que en TypeScript, porque
      las actas usan campos como `signature`.

### Fase 5: `order apply-review`

- Motor de escritura genérico y una acción por archivo.
- Compatibilidad con contratos y borradores 1.0, 1.1, 1.2 y 1.3, y con `--resume-audit`.
- Portar todos los escenarios de `tests/order-review.spec.ts`.

Resultado (2026-12-14):

- [x] `order apply-review` en Go: núcleo en `internal/orderreview` con una acción por archivo (15
      acciones; el archivo más grande tiene 453 líneas frente a las 1.793 de `order-review.ts`).
- [x] Los 104 escenarios de `tests/order-review.spec.ts` portados, más 161 fixtures generados con
      el TypeScript real que comparan byte a byte auditoría, salida, stderr, código de salida y la
      secuencia exacta de peticiones.
- [x] Simulación en vivo (solo lectura) de las 34 revisiones aprobadas de las 8 órdenes más
      recientes: 79 de 79 salidas, errores y auditorías idénticos a TypeScript, incluidos los
      conflictos con el estado actual de la orden.
- Diferencias conscientes: `--no-auto-login` ahora se respeta (TypeScript lo ignoraba por un
      error de nombre); un 401 sin credenciales sale como error de autenticación (código 3).
- Riesgo heredado, sin cambiar para conservar la paridad: la visibilidad no se vuelve a comprobar
      entre el plan y la escritura.

### Fase 6: corte

Estrategia (D-17): el corte ocurre en el lanzador del harness, con vuelta atrás por
`SIYS_ENGINE=ts`; TypeScript se retira después, en un PR aparte.

Pasos:

- [x] Versión 1.0.0 fija en el binario y `scripts/build.ps1` (commit y fecha por `-ldflags`).
- [x] Documentación de instalación, README, AGENTS.md y CHANGELOG para 1.0.0.
- [x] Lanzador `invoke_siys.ps1` con `SIYS_ENGINE` (go por defecto, ts de respaldo), documentación
      y pruebas de `siys-cli` y `mejorar-ordenes-siys-net` (siys-ai-harness#128), proyectadas a Claude,
      Codex y OpenCode. **Corte aplicado el 2026-12-14.**
- [x] Registros anti-repetición de `order create` (79) y contratos copiados de `private/` a
      `%APPDATA%\SIYS\` (D-18).
- [x] Comprobación posterior al corte: `siys --version` → 1.0.0 por el lanzador real, caché, equipos,
      `order inspect`, vuelta atrás con `SIYS_ENGINE=ts` → 0.8.0, `siys-order-improver doctor` → ok y
      25/25 pruebas de la skill `siys-cli` contra el `siys` instalado.
- [ ] Periodo de convivencia en el trabajo diario.
- [ ] PR de retiro de TypeScript.

Detalle original:

- El binario Go pasa a llamarse `siys`.
- Actualizar `invoke_siys.ps1` para que ejecute el binario Go en lugar de `node dist/cli.js`.
- Actualizar todas las skills consumidoras (`siys-cli`, `mejorar-ordenes-siys-net`,
  `descargar-ordenes-siys`, `generar-actas-homecenter-hvac`, `coordinar-servicios-hvac-siys`,
  `gestionar-cotizaciones-hvac-siys`, `revisar-horas-personal-siys`) y `siys-order-improver`:
  instalación, versión mínima y cualquier flag que cambie.
- Cada fase que agregue comandos nuevos (equipos en la fase 3) actualiza también la skill
  `siys-cli` para documentarlos.
- Retirar `src/`, `tests/` de Playwright, `node_modules` y `package.json`.

## Qué se elimina en la migración

| Pieza | Motivo | Decisión |
|---|---|---|
| Parquet | Nadie lo consume | Retirado en 0.7.0 (D-02) |
| Alias `export` | Duplica `download` | Se elimina en Go, salvo que aparezca un consumidor |
| `capture`, `explore`, `inventory` | Traen Playwright y Chromium | Se retiran en 0.8.0; en Go se importará HAR (D-03) |
| `artifacts/endpoint-inventory.json` | Lo genera `inventory` y nadie lo consume | Se retira junto con `inventory` |
| Script móvil en PowerShell | Vía de escritura sin las garantías de la CLI | Se reemplaza por un comando Go |

## Contrato a preservar

Inventario de consumidores del 2026-12-09. Lo que se cambie aquí rompe a otros.

| Comando | Flags | Consumidores |
|---|---|---|
| `siys --version` | — | `siys-order-improver` (exige ≥0.4.0 para 1.2 y ≥0.5.0 para 1.3) |
| `siys download` | `--module`, `--format`, `--out-dir`, `--output`, `--json`, `--refresh`, `--param`, `--allow-partial` y filtros de órdenes | skills `siys-cli`, `descargar-ordenes-siys`, `revisar-horas-personal-siys` |
| `siys cache search|resolve|refresh` | `--text`, `--id`, `--module`, `--json` | skill `siys-cli` |
| `siys order inspect` | `--order-id`, `--output`, `--json` | `siys-order-improver`, `generar-actas-homecenter-hvac` |
| `siys order analyze-images` | `--output` | `siys-order-improver`, `generar-actas-homecenter-hvac` |
| `siys order apply-review` | `--contract`, `--audit-output`, `--confirm`, `--max-changes`, `--resume-audit`, `--json` | `siys-order-improver`, skill `mejorar-ordenes-siys-net` |
| `siys order create` | `--contract`, `--output`, `--audit-output`, `--confirm`, `--json` | skills `siys-cli`, `coordinar-servicios-hvac-siys` |
| `siys quote inspect` | `--quote-id` | skills `gestionar-cotizaciones-hvac-siys`, `coordinar-servicios-hvac-siys` |
| `siys base sync` | `--database`, `--contract`, `--start`, `--end`, `--dry-run`, `--json` | Base Operativa: `operacion sincronizar siys` (reemplaza la importación de `siys download` desde el 2026-12-23) |
| ~~`explore --help`, `inventory --help`~~ | se retiran (D-03) | la prueba de la skill `siys-cli` debe actualizarse |
| `scripts/mobile-complete-activity.ps1` | `-Reply`, `-AllowHttp`, `-Confirm` | skills `mejorar-ordenes-siys-net`, `siys-cli` |

Campos de salida de los que dependen los consumidores:

- **Snapshot de `order inspect`:** `schemaVersion`, `order.id`, `order.code`, `order.source`,
  `order.subsidiary.name`, `order.dates.start`, `maintenances[]` (`_id`, `detail.tasks`,
  `equipment._id/name`, `activitys[].name/reply`, `file`), `status`, `updatedAt`.
- **`apply-review`:** `plannedWrites`, `audit`, `status`, `dryRun`, `orderId`, `operationId`,
  `applied`, `alreadyApplied`, `kind`, `planned`, `verified`, `checks`, `valid`,
  `changes[].entity/status`, `order.id`, `order.code`, `schemaVersion`.
- **`analyze-images`:** `orderCode`, `evidence[]`, `sha256`.
- **Lanzador:** `siys-ai-harness/skills/siys-cli/scripts/invoke_siys.ps1` ejecuta
  `node <proyecto>\dist\cli.js`. Es el punto de corte de la fase 6.

## Riesgos abiertos

- ~~`npm audit` marca `unzipper` como alto~~: resuelto en 0.8.0 con `overrides` a `^0.12.5`.
  Queda un aviso moderado de `glob` (vía `archiver`, también de `exceljs`) que no bloquea la
  integración continua y desaparece con la migración.
- La API móvil se documentó solo por HTTP; hay que confirmar si existe HTTPS antes de portarla.
- La paridad del esquema SQLite entre TypeScript y Go debe probarse antes de que ambos escriban
  en la misma caché.
