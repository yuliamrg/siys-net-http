# Decisiones

Registro de decisiones de rumbo del proyecto. Cada entrada indica fecha, quién decidió, la
decisión y su motivo. Si una decisión cambia, no se borra: se agrega una nueva que la reemplaza y
se marca la anterior como reemplazada. El plan vigente está en [`PLAN.md`](PLAN.md).

## D-01 — 2026-12-09 — La reestructuración se hace en Go, no en TypeScript

- **Decidió:** usuario.
- **Decisión:** no reestructurar el código TypeScript. La separación de responsabilidades, la
  eliminación de redundancias y la nueva estructura se hacen directamente al migrar a Go.
  TypeScript queda congelado: solo correcciones de riesgo.
- **Motivo:** reestructurar TypeScript y luego reescribirlo en Go es hacer el mismo trabajo dos
  veces.

## D-02 — 2026-12-09 — Se elimina Parquet

- **Decidió:** usuario.
- **Decisión:** retirar el formato `parquet` de `download` y la dependencia `parquetjs-lite`.
  Aplicado en 0.7.0.
- **Motivo:** ningún consumidor lo usa (inventario del 2026-12-09); solo lo mencionaba la
  documentación de la skill `siys-cli`.

## D-03 — 2026-12-09 — Se eliminan `capture`, `explore` e `inventory`; se usará HAR

- **Decidió:** usuario.
- **Decisión:** retirar los tres comandos de diagnóstico con navegador (0.8.0) y no portarlos a
  Go. Para descubrir endpoints se importarán grabaciones HAR del navegador. La importación de
  HAR se implementa en Go; mientras tanto, un HAR se analiza con un script local y se sanea antes
  de guardar cualquier cosa.
- **Pendiente fuera de este repositorio:** la prueba `test_skill_contracts.py` de la skill
  `siys-cli` del harness exige que `explore --help` e `inventory --help` anuncien `--json`, y la
  skill documenta esos comandos y `--format parquet`. Hay que actualizarla.

## D-04 — 2026-12-09 — Go en el mismo repositorio, con reemplazo por partes

- **Decidió:** usuario, sobre recomendación de Claude.
- **Decisión:** el binario Go vive en este mismo repositorio, convive con TypeScript y reemplaza
  los comandos por grupos, de menor a mayor riesgo. No se reescribe todo de una vez.
- **Motivo:** el riesgo está en las escrituras reales de `apply-review`. Reemplazar por partes
  conserva un respaldo funcional en cada paso, y el mismo repositorio conserva documentación,
  contratos, historial y fixtures.

## D-05 — 2026-12-09 — Entorno de pruebas para escrituras de equipos

- **Decidió:** usuario.
- **Decisión:** las validaciones en producción de escrituras de equipos se hacen sobre
  **Coopidrogas Barranquilla**.
- **Motivo:** el preventivo ahí todavía no ha empezado, así que el riesgo es bajo por ahora.
- **Vigencia:** revisar antes de cada validación; deja de ser adecuado cuando arranque el
  preventivo en esa sede.

## D-06 — 2026-12-09 — Uso de modelos en subagentes

- **Decidió:** usuario.
- **Decisión:** delegar en subagentes con modelos más baratos (Sonnet, Haiku) las tareas que lo
  ameriten: barridos de archivos, inventarios, borradores mecánicos o traducciones de pruebas.
  El diseño, las decisiones de riesgo y la revisión de escrituras los hace el agente principal.

## D-07 — 2026-12-09 — El plan es un documento vivo

- **Decidió:** usuario.
- **Decisión:** `PLAN.md` es la guía de referencia pero no es rígido. Se actualiza con lo que se
  descubra en la investigación y con cada cambio de decisión, registrado primero aquí.

## D-08 — 2026-12-09 — Subagentes con OpenCode y DeepSeek

- **Decidió:** usuario.
- **Decisión:** además de Sonnet y Haiku, usar OpenCode con DeepSeek V4.1 Flash como
  subagente, también para implementación, para gastar menos suscripción de Claude.
- **Cómo:** por el Router del harness (`siys-harness workflow-route` y luego `delegate` con
  `-RequestedRole implementation_build`). La política del harness ya asigna
  `deepseek-v4.1-flash` como primera opción de ese rol. El agente principal entrega un encargo
  cerrado (alcance, lo que no se toca, verificación obligatoria) y revisa el diff antes de
  aceptarlo.
- **Primera prueba:** retiro de `capture`, `explore` e `inventory` (D-03).

## D-09 — 2026-12-09 — SIYS es la única fuente de verdad de los equipos

- **Decidió:** usuario.
- **Decisión:** SIYS es la fuente de verdad. Base Operativa guarda una réplica de lectura más
  accesible, con reglas de refresco propias. No hay otras fuentes: planillas y esquemas antiguos
  (como los de `repuestos-hvac-siys`) son documentación histórica y no se usan.

## D-10 — 2026-12-09 — Rutas de OneDrive desde variable de entorno

- **Decidió:** usuario.
- **Decisión:** ninguna ruta se escribe con el nombre del usuario ni con la ubicación física de
  OneDrive. La raíz del OneDrive empresarial se toma de la variable de entorno de usuario
  `%OneDriveCommercial%` y de ahí se construyen todas las rutas (por ejemplo,
  `%OneDriveCommercial%\ordenes-siys`).
- **Motivo:** una actualización de Windows movió OneDrive de `C:\Users\CoordServicio\...` a otra
  ubicación; con la variable no hay que corregir rutas cada vez que eso cambie.

## D-11 — 2026-12-09 — Las pruebas no dejan residuos

- **Decidió:** usuario.
- **Decisión:** las pruebas no deben dejar archivos en el repositorio ni en el temporal. El runner
  de Playwright escribe en el temporal del sistema y las pruebas borran lo que crean. En Go se
  usará `t.TempDir()`.
- **Hallazgo:** en `%TEMP%` hay unas 200 carpetas `siys-*` que dejaron pruebas de otros proyectos
  (`siys-skill-project-*` de las pruebas de lifecycle del harness, `siys-flow15/16/17-*` y otras).
  No se borraron porque no pertenecen a este repositorio.

## D-12 — 2026-12-09 — Configuración y sesión del binario Go en `%APPDATA%\SIYS\`

- **Decidió:** usuario delegó la decisión en Claude («va donde consideres»); se adopta la propuesta.
- **Contexto:** TypeScript lee `.env`, `private/storage-state.json` (sesión) y los contratos de
  escritura desde la carpeta del repositorio donde está instalado. Un binario portable no debe
  depender de dónde esté clonado el repositorio.
- **Decisión:** una carpeta de configuración por usuario, `%APPDATA%\SIYS\` (sobrescribible con
  `SIYS_CONFIG_DIR`), con `.env`, `session.json` y `contracts\`. Las variables de entorno
  siguen teniendo prioridad sobre `.env`. Durante la convivencia, el binario Go puede leer también
  `private/` del repositorio para no duplicar contratos.
- **Coexistencia:** el binario Go se compila en `bin/siys.exe` (ignorado por Git) y no se pone en
  el `PATH` hasta el corte de la fase 6; el `siys` instalado sigue siendo TypeScript.

## D-13 — 2026-12-09 — Sin HAR: la investigación se hace leyendo código y API

- **Decidió:** usuario («hazlo tú»), sobre propuesta de Claude.
- **Decisión:** no se le pide al usuario grabar HAR. El inventario sale del JavaScript público de
  la web y las respuestas se confirman con lecturas `GET` directas, guardando solo su forma. Las
  escrituras se validan con la propia CLI sobre un equipo de prueba, una por una y con aprobación.

## D-14 — 2026-12-09 — Delegación libre (reemplaza el «Cómo» de D-08)

- **Decidió:** usuario (ADR-0036 del harness, integrado el 2026-12-09).
- **Decisión:** el trabajo local y reversible se delega libremente con subagentes nativos o
  `opencode run -m <modelo>`, sin pasar por `workflow-route`/`delegate`. El modelo de la política
  del harness es una recomendación. Cada worker que escribe trabaja en su propia rama o worktree
  y su resultado se acepta solo tras revisar el diff y correr las pruebas del proyecto.
- **Se conservan las fronteras duras:** producción (incluidas las escrituras reales en SIYS),
  push, `main`, releases, credenciales, configuración global y trabajo ajeno requieren aprobación
  humana explícita.

## D-15 — 2026-12-11 — Pruebas de escritura de equipos en Metroparque (reemplaza la sede de D-05)

- **Decidió:** usuario.
- **Decisión:** las escrituras de equipos se prueban en la sede **Metroparque** de Coopidrogas
  (Barranquilla), que tenía 0 equipos. Se crean ahí sus 9 equipos reales tomados de la cotización
  **C20261119** «correctivos metroparque»: torre de enfriamiento, mini split 1 a 3, paquetes 4, 5
  y 7 y motobombas 1 y 2. El usuario autorizó probar todas las funciones de escritura.
- **Regla:** los equipos reales quedan creados; las pruebas destructivas (borrar, importar de
  prueba, fotos y archivos) se hacen sobre equipos o adjuntos creados solo para la prueba y se
  revierten al terminar.
- **Datos pendientes:** la cotización no dice el subtipo de los paquetes (condensado por aire o
  por agua) ni de las motobombas (dual o sencilla); quedan vacíos hasta tener el dato.

## D-16 — 2026-12-12 — La API móvil solo funciona por HTTP

- **Contexto:** el comando móvil (completar actividad con `maintenance/subir-progreso`) usa una
  API distinta a la web, en una IP sin dominio y el puerto 3200. El 2026-12-12 se comprobó que no
  acepta TLS (el saludo HTTPS falla) y que por HTTP responde.
- **Decisión:** el comando Go `siys mobile complete-activity` falla con error de seguridad ante una
  URL `http://` salvo `--allow-http`, y con esa bandera avisa en stderr que las credenciales viajan
  sin cifrar. Es el mismo criterio que el script PowerShell que reemplaza.
- **Recomendación:** usar una cuenta móvil propia y de bajo privilegio (`SIYS_MOBILE_EMAIL`), no la
  cuenta principal, y pedir al proveedor de SIYS un dominio con HTTPS para esa API.

## D-17 — 2026-12-14 — Corte a Go en el lanzador, con vuelta atrás y retiro posterior

- **Decidió:** usuario («continuemos» con la fase 6), sobre propuesta de Claude.
- **Decisión:** el corte se hace en un solo punto, el lanzador del harness (`invoke_siys.ps1` de la
  skill `siys-cli`, al que llega `%LOCALAPPDATA%\Codex\bin\siys.cmd`). Con `SIYS_ENGINE` vacío o
  `go` ejecuta `bin\siys.exe` del repositorio; con `SIYS_ENGINE=ts` vuelve a `node dist\cli.js`.
  No se toca el `PATH` ni se usa `npm link`.
- **Versión:** el binario Go es la 1.0.0 (los consumidores exigen un semver ≥ 0.5.0).
- **Retiro de TypeScript:** en un PR aparte, cuando el binario Go haya funcionado en el trabajo
  diario sin necesitar `SIYS_ENGINE=ts`. Ese PR quita `src/`, `tests/`, `package*.json`, los jobs de
  Node en la integración continua y la rama `ts` del lanzador.

## D-18 — 2026-12-14 — Registros anti-repetición de `order create` en la carpeta de Go

- **Contexto:** `order create` guarda, por cada solicitud aprobada que crea una orden, un registro
  con la huella SHA-256 del archivo de solicitud. Si se vuelve a ejecutar la misma solicitud, la CLI
  lo encuentra y no crea la orden otra vez. TypeScript los guardaba en `private/order-create-receipts\`
  y Go los busca en `%APPDATA%\SIYS\order-create-receipts\` (D-12).
- **Decisión:** al hacer el corte se copiaron los 79 registros existentes (todos `verified`) a la
  carpeta de Go, junto con los contratos. Desde el corte, Go es el único motor que crea órdenes.
- **Riesgo residual:** si se vuelve a TypeScript con `SIYS_ENGINE=ts`, TypeScript no ve los registros
  que Go cree después del corte. Mientras dure la convivencia, antes de repetir una creación con
  TypeScript hay que comprobar en SIYS que la orden no exista. Desaparece al retirar TypeScript.

## D-19 — 2026-12-23 — `base sync` escribe en Base Operativa sin pasar por la caché

- **Decidió:** usuario (alcance por sedes maestras, caché conservada para consultas y fecha inicial
  fija), dentro del plan R5.1 de `base-operativa-hvac-siys`.
- **Decisión:** `siys base sync` es el único comando que escribe la réplica SIYS de Base. Base define
  tablas y conversiones en `schema/siys-write-contract.json`; la CLI las interpreta y nunca crea ni
  migra el esquema. No lee la caché local ni archiva en ella: es la excepción a la regla de `AGENTS.md`.
- **Motivo:** un solo recorrido SIYS → Base, sin exportaciones, segundo importador ni copias intermedias.
- **Límite:** una sola sede (`--subsidiary`) o un periodo menor publican filas, pero no cambian la
  frescura del módulo. Una lectura incompleta no escribe nada.
