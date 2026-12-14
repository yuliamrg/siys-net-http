# Instalacion y Configuracion

Esta guia deja la CLI `siys` lista para usarse desde la terminal o desde otras aplicaciones.

## Requisitos

- Go 1.27 o posterior (solo para compilar; el binario resultante no necesita nada instalado).
- Acceso autorizado a SIYS y credenciales válidas o un token autorizado.
- Durante la convivencia (fase 6 de `PLAN.md`), Node.js 20.19 o posterior solo si se quiere volver
  a la versión TypeScript con `SIYS_ENGINE=ts`.

## Instalación

Desde la versión 1.0.0 la CLI es un único ejecutable Go, `bin\siys.exe`.

```powershell
git clone https://github.com/yuliamrg/siys-net-http.git
cd siys-net-http
pwsh -File scripts\build.ps1
bin\siys.exe --version
```

El comando `siys` de la terminal y de las skills lo resuelve el lanzador del harness
(`%LOCALAPPDATA%\Codex\bin\siys.cmd` → skill `siys-cli` → `invoke_siys.ps1`), que ejecuta
`bin\siys.exe` de este repositorio. No hace falta `npm link` ni tocar el `PATH`.

La configuración vive en `%APPDATA%\SIYS\` (D-12): `.env` con `SIYS_EMAIL` y `SIYS_PASSWORD`,
`session.json`, `endpoints.json` y `contracts\`. La caché sigue en `%LOCALAPPDATA%\SIYS\cache` y las
auditorías de equipos en `%LOCALAPPDATA%\SIYS\audit`.

## Actualización

Con el árbol de trabajo limpio:

```powershell
git switch main
git pull --ff-only origin main
pwsh -File scripts\build.ps1
siys --version
```

## Volver a la versión TypeScript (solo durante la convivencia)

Si algo falla con el binario Go, se puede volver a la versión TypeScript sin reinstalar nada:

```powershell
$env:SIYS_ENGINE = 'ts'      # solo esta sesión
[Environment]::SetEnvironmentVariable('SIYS_ENGINE', 'ts', 'User')   # permanente
```

Requiere `npm ci` y `npm run build` en este repositorio. Para volver a Go, quitar la variable.
Esta opción desaparece cuando se retire TypeScript.

## Uso Sin `npm link`

Durante desarrollo tambien puedes ejecutar la CLI con scripts npm:

```powershell
npm run download -- --module clients --format xlsx
npm run login
```

## Variables de Entorno

Copia `.env.example` a `.env`:

```powershell
Copy-Item .env.example .env
```

Completa los valores necesarios:

```env
SIYS_BASE_URL=https://app.siys.net
SIYS_API_URL=https://api.siys.net/api
SIYS_LOGIN_URL=https://api.siys.net/login
SIYS_EMAIL=
SIYS_PASSWORD=
SIYS_TOKEN=
```

## Autenticacion

La CLI busca sesión o credenciales en este orden:

1. `SIYS_TOKEN`, si esta definido.
2. Token guardado en `private/storage-state.json`.
3. Login HTTP directo con `SIYS_EMAIL` y `SIYS_PASSWORD`.

Puedes iniciar sesion manualmente sin navegador:

```powershell
siys login
```

La sesión guardada se reutiliza en cada ejecución; no se inicia sesión de nuevo mientras SIYS la acepte. Si SIYS rechaza el token y existen `SIYS_EMAIL` y `SIYS_PASSWORD`, la CLI intenta un único login directo y repite la lectura.

## Verificacion

```powershell
npm run typecheck
npm test
npm run build
npm run lint
npm run check
```
