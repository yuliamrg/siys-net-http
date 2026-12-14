# SIYS HTTP Downloader

Desde la versión 1.0.0 la CLI es un único ejecutable Go (`bin\siys.exe`); el código TypeScript de `src/` queda solo como respaldo durante la convivencia y se retirará (fase 6 de `PLAN.md`).

CLI para descargar informacion de SIYS por HTTP directo en formatos de analisis: JSON, CSV y XLSX.

El flujo operativo no usa navegador. La UI de SIYS queda solo como respaldo para diagnostico o descubrimiento de endpoints.

## Uso Rapido

```powershell
git clone https://github.com/yuliamrg/siys-net-http.git
cd siys-net-http
pwsh -File scripts\build.ps1
siys --version
siys download --module all --format xlsx --out-dir exports
siys cache search users --text "Yuliam Rivera"
```

La skill global `$siys-cli` documenta el uso operativo de este comando desde cualquier carpeta, incluidos filtros, inspección de órdenes y la integración con `$mejorar-ordenes-siys-net`.

Las ordenes, snapshots, evidencias, revisiones y auditorias se guardan fuera del repositorio, exclusivamente en `%OneDriveCommercial%\ordenes-siys`.

Las exportaciones son salidas generadas y temporales. Para mantener limpio el proyecto, usa preferiblemente una carpeta temporal fuera del repositorio:

```powershell
siys download --module all --format xlsx --out-dir "$env:TEMP\siys-net-http-exports"
```

Si se usa `exports/` dentro del proyecto, esa carpeta debe permanecer ignorada y nunca versionarse.

## Documentacion

| Documento | Para que sirve |
| --- | --- |
| [Instalacion y configuracion](docs/installation.md) | Preparar el proyecto, variables `.env`, build y enlace del comando `siys`. |
| [Changelog](CHANGELOG.md) | Cambios visibles, seguridad y compatibilidad de cada versión. |
| [Manual de la CLI](docs/cli-manual.md) | Comandos, opciones, ejemplos y filtros para descargar datos. |
| [Catálogo local SQLite](docs/catalog-cache.md) | Frescura, actualización y búsqueda local de registros descargados y respuestas JSON GET archivadas. |
| [Integracion con otras aplicaciones](docs/integration.md) | Como ejecutar la CLI desde otros procesos y consumir la salida `--json`. |
| [Seguridad y datos locales](docs/security-and-storage.md) | Manejo de credenciales, token, archivos temporales y carpetas no versionadas. |
| [Informe tecnico](docs/technical-findings.md) | Arquitectura observada, endpoints, autenticacion y hallazgos de exploracion. |
| [Investigación para crear órdenes](docs/order-creation-research.md) | Contrato HTTP observado, validaciones, riesgos y diseño propuesto para `order create`. |
| [Creación manual segura de órdenes](docs/order-create.md) | Esquema, simulación, contrato, confirmación, auditoría y verificación de `order create`. |
| [Inspeccion interna de cotizaciones](docs/quote-inspection.md) | Articulos, desgloses, calculos, historial y saneamiento de cotizaciones. |
| [Estructura del informe de orden](docs/order-report-structure.md) | Relacion entre la orden, mantenimientos, actividades, fotografias y el PDF de servicio. |
| [Aplicación segura de revisiones](docs/order-review-write-contract.md) | Simulación, confirmación, contratos HTTP y auditoría para mejorar textos de órdenes. |
| [Plan del proyecto](PLAN.md) | Migración a Go, módulo completo de equipos, fases y contrato a preservar. |
| [Decisiones](DECISIONS.md) | Registro fechado de decisiones de rumbo. |
| [Investigación de equipos](docs/equipment-research.md) | Lo conocido y lo pendiente de observar del módulo de equipos. |

## Comandos Principales

```powershell
siys login
siys download
siys download --module orders,quotes --format json,csv --out-dir data
siys download --module clients --format xlsx --output clientes.xlsx
siys quote inspect C20260734 --output C20260734-detail.json --json
```

## Desarrollo

```powershell
npm run typecheck
npm test
npm run build
npm run lint
npm run check
```
