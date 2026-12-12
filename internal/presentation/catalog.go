package presentation

import (
	"encoding/json"
	"fmt"
	"io"
	"math"

	"github.com/yuliamrg/siys-net-http/internal/application"
	"github.com/yuliamrg/siys-net-http/internal/cache"
	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

// OrderedJSON escribe value con sangría de dos espacios, las claves en el orden de los campos
// (como JSON.stringify) y sin escapar <, > ni &. Los datos ya vienen redactados.
func OrderedJSON(w io.Writer, value any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(value)
}

// ValueJSON escribe un árbol jsvalue como JSON.stringify(value, null, 2) más un salto de línea.
func ValueJSON(w io.Writer, value *jsvalue.Value) error {
	_, err := io.WriteString(w, jsvalue.StringifyIndent(value, "  ")+"\n")
	return err
}

// DownloadJSON es la salida --json de download: { results }.
func DownloadJSON(w io.Writer, results []application.DownloadResult) error {
	type item struct {
		Module         string   `json:"module"`
		Format         string   `json:"format"`
		Records        int      `json:"records"`
		Output         string   `json:"output"`
		PagesFetched   int      `json:"pagesFetched"`
		TotalAvailable *float64 `json:"totalAvailable,omitempty"`
		Truncated      bool     `json:"truncated"`
		Source         string   `json:"source"`
		FetchedAt      string   `json:"fetchedAt"`
	}
	items := make([]item, len(results))
	for i, r := range results {
		items[i] = item{string(r.Module), string(r.Format), r.Records, r.Output, r.PagesFetched, r.TotalAvailable, r.Truncated, string(r.Source), r.FetchedAt}
	}
	return OrderedJSON(w, struct {
		Results []item `json:"results"`
	}{items})
}

// DownloadText imprime una línea por archivo exportado.
func DownloadText(w io.Writer, results []application.DownloadResult) {
	for _, r := range results {
		source := "SIYS"
		if r.Source == application.FromCache {
			source = fmt.Sprintf("cache local (%s)", r.FetchedAt)
		}
		fmt.Fprintf(w, "Exportados %d registros de %s desde %s a %s\n", r.Records, r.Module, source, r.Output)
	}
}

// RefreshJSON es la salida --json de cache refresh: { results }.
func RefreshJSON(w io.Writer, results []application.RefreshResult) error {
	type item struct {
		Module         string   `json:"module"`
		Records        int      `json:"records"`
		PagesFetched   int      `json:"pagesFetched"`
		TotalAvailable *float64 `json:"totalAvailable,omitempty"`
		Truncated      bool     `json:"truncated"`
		FetchedAt      string   `json:"fetchedAt"`
	}
	items := make([]item, len(results))
	for i, r := range results {
		items[i] = item{string(r.Module), r.Records, r.PagesFetched, r.TotalAvailable, r.Truncated, r.FetchedAt}
	}
	return OrderedJSON(w, struct {
		Results []item `json:"results"`
	}{items})
}

// RefreshText imprime una línea por módulo actualizado.
func RefreshText(w io.Writer, results []application.RefreshResult) {
	for _, r := range results {
		scope := "completo"
		if r.Truncated {
			scope = "parcial"
		}
		fmt.Fprintf(w, "%s: %d registros; %d paginas; %s; guardado %s.\n", r.Module, r.Records, r.PagesFetched, scope, r.FetchedAt)
	}
}

// ttlLabel replica ttlLabel de src/cache-commands.ts (incluida su división entera por 1440).
func ttlLabel(minutesTotal float64) string {
	minutes := math.Round(minutesTotal)
	// TypeScript divide entre 1440 y rotula «h» (24 h salía como «1 h»); aquí se corrige.
	if minutes >= 60 {
		return fmt.Sprintf("%d h", int(math.Round(minutes/60)))
	}
	return fmt.Sprintf("%d min", int(minutes))
}

// StatusJSON es la salida --json de cache status: { cache }.
func StatusJSON(w io.Writer, profile string, status cache.Status) error {
	type module struct {
		Module                  string `json:"module"`
		Records                 int    `json:"records"`
		CompleteScopes          int    `json:"completeScopes"`
		PartialScopes           int    `json:"partialScopes"`
		FreshCompleteScopes     int    `json:"freshCompleteScopes"`
		LatestFetchedAt         string `json:"latestFetchedAt,omitempty"`
		LatestCompleteFetchedAt string `json:"latestCompleteFetchedAt,omitempty"`
		LatestSnapshotFresh     bool   `json:"latestSnapshotFresh"`
		TTLMs                   int64  `json:"ttlMs"`
	}
	type body struct {
		Path             string   `json:"path"`
		Profile          string   `json:"profile"`
		APIReadSnapshots int      `json:"apiReadSnapshots"`
		Modules          []module `json:"modules"`
	}
	out := body{Path: status.Path, Profile: profile, APIReadSnapshots: status.APIReadSnapshots}
	for _, m := range status.Modules {
		out.Modules = append(out.Modules, module{
			string(m.Module), m.Records, m.CompleteScopes, m.PartialScopes, m.FreshCompleteScopes,
			m.LatestFetchedAt, m.LatestCompleteFetchedAt, m.LatestSnapshotFresh, m.TTL.Milliseconds(),
		})
	}
	return OrderedJSON(w, struct {
		Cache body `json:"cache"`
	}{out})
}

// StatusText imprime la ubicación y una línea por módulo.
func StatusText(w io.Writer, profile string, status cache.Status) {
	fmt.Fprintf(w, "Caché local: %s (perfil %s)\n", status.Path, profile)
	fmt.Fprintf(w, "Respuestas JSON GET archivadas: %d.\n", status.APIReadSnapshots)
	for _, m := range status.Modules {
		age := m.LatestCompleteFetchedAt
		freshness := "vacía"
		if age == "" {
			age = "sin consulta completa"
		} else if m.LatestSnapshotFresh {
			freshness = "vigente"
		} else {
			freshness = "obsoleta"
		}
		fmt.Fprintf(w, "%s: %d registros, %d consultas completas (%d vigentes), %d parciales; última completa %s; TTL %s. Estado: %s.\n",
			m.Module, m.Records, m.CompleteScopes, m.FreshCompleteScopes, m.PartialScopes, age, ttlLabel(m.TTL.Minutes()), freshness)
	}
}

type matchJSON struct {
	ID         string `json:"id"`
	Label      string `json:"label"`
	CustomerID string `json:"customerId,omitempty"`
	State      string `json:"state,omitempty"`
	FetchedAt  string `json:"fetchedAt"`
	Stale      bool   `json:"stale"`
}

func toMatchJSON(m cache.Match) matchJSON {
	return matchJSON{m.ID, m.Label, m.CustomerID, m.State, m.FetchedAt, m.Stale}
}

// SearchJSON es la salida --json de cache search <módulo>.
func SearchJSON(w io.Writer, module string, matches []cache.Match) error {
	items := make([]matchJSON, len(matches))
	for i, m := range matches {
		items[i] = toMatchJSON(m)
	}
	return OrderedJSON(w, struct {
		Module    string      `json:"module"`
		CacheOnly bool        `json:"cacheOnly"`
		Results   []matchJSON `json:"results"`
	}{module, true, items})
}

// SearchText imprime los candidatos locales.
func SearchText(w io.Writer, module string, matches []cache.Match) {
	if len(matches) == 0 {
		fmt.Fprintf(w, "No hay coincidencias locales en %s. La búsqueda no consultó SIYS; primero descarga o actualiza ese módulo.\n", module)
		return
	}
	fmt.Fprintf(w, "Coincidencias locales en %s; la búsqueda no consultó SIYS:\n", module)
	for _, m := range matches {
		freshness := "vigente"
		if m.Stale {
			freshness = "desactualizado"
		}
		parent, state := "", ""
		if m.CustomerID != "" {
			parent = "; cliente " + m.CustomerID
		}
		if m.State != "" {
			state = "; estado " + m.State
		}
		fmt.Fprintf(w, "- %s | ID %s%s%s; %s desde %s\n", m.Label, m.ID, parent, state, freshness, m.FetchedAt)
	}
}

// ReadsJSON es la salida --json de cache search reads.
func ReadsJSON(w io.Writer, matches []cache.ReadMatch) error {
	items := make([]*jsvalue.Value, len(matches))
	for i, m := range matches {
		items[i] = jsvalue.NewObject(
			[]string{"snapshotId", "endpoint", "params", "fetchedAt"},
			map[string]*jsvalue.Value{
				"snapshotId": jsvalue.NewNumber(float64(m.SnapshotID)),
				"endpoint":   jsvalue.NewString(m.Endpoint),
				"params":     m.Params,
				"fetchedAt":  jsvalue.NewString(m.FetchedAt),
			})
	}
	return ValueJSON(w, jsvalue.NewObject(
		[]string{"module", "cacheOnly", "historical", "results"},
		map[string]*jsvalue.Value{
			"module": jsvalue.NewString("reads"), "cacheOnly": jsvalue.NewBool(true),
			"historical": jsvalue.NewBool(true), "results": jsvalue.NewArray(items...),
		}))
}

// ReadsText imprime las lecturas archivadas encontradas.
func ReadsText(w io.Writer, matches []cache.ReadMatch) {
	if len(matches) == 0 {
		fmt.Fprintln(w, "No hay coincidencias en las respuestas JSON GET archivadas. La búsqueda no consultó SIYS.")
		return
	}
	fmt.Fprintln(w, "Coincidencias en respuestas JSON GET archivadas; son copias de referencia y la búsqueda no consultó SIYS:")
	for _, m := range matches {
		params := ""
		if len(m.Params.Keys) > 0 {
			params = "; filtros " + jsvalue.Stringify(m.Params)
		}
		fmt.Fprintf(w, "- snapshot %d | GET %s%s; descargado %s\n", m.SnapshotID, m.Endpoint, params, m.FetchedAt)
	}
}

// ArchivedReadJSON imprime una respuesta archivada: { endpoint, params, fetchedAt, response }.
func ArchivedReadJSON(w io.Writer, read *cache.ArchivedRead) error {
	return ValueJSON(w, jsvalue.NewObject(
		[]string{"endpoint", "params", "fetchedAt", "response"},
		map[string]*jsvalue.Value{
			"endpoint": jsvalue.NewString(read.Endpoint), "params": read.Params,
			"fetchedAt": jsvalue.NewString(read.FetchedAt), "response": read.Response,
		}))
}

// ResolveJSON es la salida --json de cache resolve.
func ResolveJSON(w io.Writer, module, query string, m cache.Match) error {
	return OrderedJSON(w, struct {
		Module string `json:"module"`
		Query  string `json:"query"`
		matchJSON
	}{module, query, toMatchJSON(m)})
}

// ResolveText imprime «etiqueta: id (catálogo actualizado ...)».
func ResolveText(w io.Writer, m cache.Match) {
	fmt.Fprintf(w, "%s: %s (catálogo actualizado %s).\n", m.Label, m.ID, m.FetchedAt)
}
