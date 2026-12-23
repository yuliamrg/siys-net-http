# Instrucciones del proyecto

## Rumbo del proyecto

- El proyecto migra a Go y amplía el módulo de equipos. Antes de cualquier cambio estructural, lee `PLAN.md` y `DECISIONS.md`; si una decisión cambia, regístrala en `DECISIONS.md` y actualiza `PLAN.md`.
- La CLI es el binario Go (1.0.0). El código TypeScript de `src/` está congelado y solo sirve de respaldo (`SIYS_ENGINE=ts`) hasta su retiro; no se corrige ni se amplía.
- Las validaciones en producción de escrituras de equipos se hacen sobre Coopidrogas Barranquilla mientras D-05 siga vigente.

## Catálogo local de SIYS

- Antes de implementar otra consulta tabular de los módulos `orders`, `quotes`, `clients`, `users`, `sites` o `equipment`, reutiliza la infraestructura en `internal/cache` (Go); evita crear un segundo almacén local.
- Toda respuesta JSON recibida por un GET del cliente `internal/siysapi` debe archivarse (equivalente a `saveApiRead`) en el mismo catálogo SQLite, con endpoint, filtros y fecha. Única excepción: `siys base sync` no archiva ni usa la caché (D-19). La búsqueda de lecturas archivadas es solo referencia y no puede reemplazar lecturas remotas que requieran estado vigente.
- `download` consulta primero un snapshot completo que coincida con el módulo, los filtros, el perfil y la URL de API. Mantén los TTL definidos por módulo en `cacheTtlMs`; `--refresh` fuerza SIYS.
- Guarda los registros personales y comerciales descargados para búsquedas futuras. Pasa los datos por `security.Redact` antes de exportar o persistir; nunca guardes contraseñas, tokens, cookies, credenciales, claves, firmas ni URLs firmadas.
- Conserva metadatos de alcance, antigüedad, filas, páginas, total y truncamiento. Una consulta parcial debe marcarse como parcial y nunca servirse como snapshot completo vigente.
- `cache search` solo encuentra registros ya observados y debe identificar resultados vencidos; no presentes su cobertura como catálogo completo. `cache resolve` requiere una consulta completa y vigente y falla si la coincidencia es inexistente o ambigua.
- `cache search reads` y `cache read` consultan solo copias JSON archivadas. Nunca uses esas copias para una inspección que exija estado actual o como precondición de escritura.
- La caché es un read model no autoritativo en `%LOCALAPPDATA%\SIYS\cache`; no la guardes en Git, `private/`, OneDrive ni una carpeta compartida. No guardes tokens ni credenciales en SQLite.
- La caché no autoriza escrituras. Antes de modificar una orden, conserva la lectura remota, revisión aprobada, relectura previa y verificación posterior establecidas por los contratos de escritura.
- Actualiza `docs/catalog-cache.md`, `docs/security-and-storage.md` y `CHANGELOG.md` si cambia el esquema, la frescura o la interfaz de estos comandos.
