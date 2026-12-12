package application

import (
	"errors"
	"fmt"
	"strings"

	"github.com/yuliamrg/siys-net-http/internal/cache"
	"github.com/yuliamrg/siys-net-http/internal/catalog"
	"github.com/yuliamrg/siys-net-http/internal/clierr"
)

// cacheFailure convierte un error de SQLite en un error de E/S de la caché.
func cacheFailure(err error) error {
	if err == nil {
		return nil
	}
	var typed *clierr.Error
	if errors.As(err, &typed) {
		return err
	}
	return clierr.New(clierr.IO, "cache.query", "No fue posible consultar la caché local: "+err.Error())
}

// boundLimit es Math.max(1, Math.min(100, Math.floor(limit))).
func boundLimit(limit int) int { return max(1, min(100, limit)) }

// Status replica readCacheStatus.
func (c *Catalog) Status() (cache.Status, error) {
	status, err := c.Store.Status(c.now())
	return status, cacheFailure(err)
}

// Search replica searchCacheRecords: candidatos entre los registros ya observados del módulo,
// marcando los vencidos. Exactamente uno de text o id.
func (c *Catalog) Search(module catalog.Module, text, id string, limit int) ([]cache.Match, error) {
	normalized := ""
	if text != "" {
		normalized = catalog.NormalizeText(text)
	}
	tokens := strings.Fields(normalized)
	id = catalog.JSTrim(id)
	if normalized == "" && id == "" {
		return nil, clierr.New(clierr.Usage, "cache.search.query_required", "Indica --text o --id para buscar en la caché.")
	}
	if normalized != "" && id != "" {
		return nil, clierr.New(clierr.Usage, "cache.search.query_conflict", "Usa --text o --id, no ambos.")
	}
	matches, err := c.Store.SearchRecords(module, tokens, id, boundLimit(limit), c.now())
	return matches, cacheFailure(err)
}

// SearchReads replica searchCachedApiReads: respuestas GET archivadas que contienen el texto.
func (c *Catalog) SearchReads(text string, limit int) ([]cache.ReadMatch, error) {
	tokens := strings.Fields(catalog.NormalizeText(text))
	if len(tokens) == 0 {
		return nil, clierr.New(clierr.Usage, "cache.reads.query_required", "Escribe el texto que quieres buscar en las lecturas archivadas.")
	}
	matches, err := c.Store.SearchReads(tokens, boundLimit(limit))
	return matches, cacheFailure(err)
}

// ReadArchived replica readCachedApiResponse; el error ya describe la ausencia.
func (c *Catalog) ReadArchived(snapshotID int64, raw string) (*cache.ArchivedRead, error) {
	read, err := c.Store.ReadArchived(snapshotID)
	if err != nil {
		return nil, cacheFailure(err)
	}
	if read == nil {
		return nil, usageError("No existe una respuesta GET archivada con ID " + raw + ".")
	}
	return read, nil
}

// Resolve replica resolveCachedName: un único ID a partir de un nombre, solo con un catálogo
// completo y vigente del módulo (la consulta sin filtros que guarda `cache refresh`).
func (c *Catalog) Resolve(module catalog.Module, name string) (cache.Match, error) {
	normalized := catalog.NormalizeText(name)
	tokens := strings.Fields(normalized)
	if normalized == "" {
		return cache.Match{}, clierr.New(clierr.Usage, "cache.resolve.name_required", "Escribe el nombre que quieres resolver.")
	}
	snapshot, err := c.Store.ReadFreshSnapshot(c.scope(module, catalog.Params{}), c.now())
	if err != nil {
		return cache.Match{}, cacheFailure(err)
	}
	if snapshot == nil {
		return cache.Match{}, clierr.Newf(clierr.Usage, "cache.resolve.stale", "No hay un catálogo completo y vigente de %s. Ejecuta \"siys cache refresh --module %s\" y vuelve a intentar.", module, module)
	}
	var distinct []cache.Match
	seen := map[string]bool{}
	matching := 0
	for _, row := range snapshot.Rows {
		if !containsAll(catalog.SearchText(row), tokens) {
			continue
		}
		matching++
		identity := catalog.IdentityOf(module, row)
		if seen[identity.ID] {
			continue
		}
		seen[identity.ID] = true
		distinct = append(distinct, cache.Match{
			ID: identity.ID, Label: identity.Label, CustomerID: identity.CustomerID,
			State: identity.State, FetchedAt: snapshot.FetchedAt,
		})
	}
	if matching == 0 {
		return cache.Match{}, clierr.Newf(clierr.Usage, "cache.resolve.not_found", "No se encontró \"%s\" en el catálogo vigente de %s.", name, module)
	}
	if len(distinct) != 1 {
		var candidates []string
		for _, match := range distinct[:min(10, len(distinct))] {
			candidates = append(candidates, fmt.Sprintf("%s (%s)", match.Label, match.ID))
		}
		return cache.Match{}, clierr.Newf(clierr.Safety, "cache.resolve.ambiguous", "El nombre \"%s\" es ambiguo y coincide con %d registros de %s. Usa \"siys cache search %s --text <texto>\" para elegir el ID exacto. Candidatos: %s", name, len(distinct), module, module, strings.Join(candidates, "; "))
	}
	return distinct[0], nil
}

func containsAll(text string, tokens []string) bool {
	for _, token := range tokens {
		if !strings.Contains(text, token) {
			return false
		}
	}
	return true
}
