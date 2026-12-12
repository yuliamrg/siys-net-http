package application

import (
	"context"
	"path/filepath"
	"strings"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/cache"
	"github.com/yuliamrg/siys-net-http/internal/catalog"
	"github.com/yuliamrg/siys-net-http/internal/export"
	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
	"github.com/yuliamrg/siys-net-http/internal/security"
)

// Source indica de dónde salieron las filas de una descarga.
type Source string

// Orígenes de los datos.
const (
	FromCache Source = "cache"
	FromSIYS  Source = "siys"
)

// DownloadResult es un archivo exportado (DownloadResult de src/download.ts).
type DownloadResult struct {
	Module         catalog.Module
	Format         catalog.Format
	Records        int
	Output         string
	PagesFetched   int
	TotalAvailable *float64
	Truncated      bool
	Source         Source
	FetchedAt      string
}

// moduleData son las filas de un módulo y su procedencia.
type moduleData struct {
	Fetched
	Source    Source
	FetchedAt string
}

// timestamp es timestamp() de src/utils.ts: ISO con «:» y «.» reemplazados por «-».
func timestamp(now time.Time) string {
	return strings.NewReplacer(":", "-", ".", "-").Replace(catalog.FormatISO(now))
}

// Download replica downloadData: por cada módulo usa primero el snapshot completo y vigente
// del mismo alcance (salvo --refresh) y exporta los formatos pedidos.
func (c *Catalog) Download(ctx context.Context, options DownloadOptions) ([]DownloadResult, error) {
	var results []DownloadResult
	stamp := timestamp(c.now())
	for _, module := range options.Modules {
		params := catalog.DefaultParams(module, c.now()).Merge(options.Params)
		data, err := c.loadModule(ctx, module, params, options.MaxPages, options.AllowPartial, options.Refresh)
		if err != nil {
			return nil, err
		}
		for _, format := range options.Formats {
			output := options.Output
			if output == "" {
				output = filepath.Join(options.OutDir, string(module)+"-"+stamp+"."+string(format))
			}
			if err := export.Rows(data.Rows, format, output); err != nil {
				return nil, err
			}
			results = append(results, DownloadResult{
				Module: module, Format: format, Records: len(data.Rows), Output: output,
				PagesFetched: data.PagesFetched, TotalAvailable: data.TotalAvailable,
				Truncated: data.Truncated, Source: data.Source, FetchedAt: data.FetchedAt,
			})
		}
	}
	return results, nil
}

// RefreshResult es un módulo actualizado en la caché (CacheRefreshResult).
type RefreshResult struct {
	Module         catalog.Module
	Records        int
	PagesFetched   int
	TotalAvailable *float64
	Truncated      bool
	FetchedAt      string
}

// Refresh replica refreshCacheData: descarga cada módulo con sus filtros por defecto, sin
// importar la vigencia, y lo guarda en la caché sin crear exportaciones.
func (c *Catalog) Refresh(ctx context.Context, modules []catalog.Module, maxPages int, allowPartial bool) ([]RefreshResult, error) {
	var results []RefreshResult
	for _, module := range modules {
		params := catalog.DefaultParams(module, c.now())
		data, err := c.loadModule(ctx, module, params, maxPages, allowPartial, true)
		if err != nil {
			return nil, err
		}
		results = append(results, RefreshResult{
			Module: module, Records: len(data.Rows), PagesFetched: data.PagesFetched,
			TotalAvailable: data.TotalAvailable, Truncated: data.Truncated, FetchedAt: data.FetchedAt,
		})
	}
	return results, nil
}

// loadModule replica loadModuleData: cache-first con un snapshot completo y vigente; si no,
// SIYS, y el resultado se guarda (como parcial si está truncado).
func (c *Catalog) loadModule(ctx context.Context, module catalog.Module, params catalog.Params, maxPages int, allowPartial, forceRefresh bool) (moduleData, error) {
	scope := c.scope(module, params)
	if !forceRefresh {
		cached, err := c.Store.ReadFreshSnapshot(scope, c.now())
		if err != nil {
			return moduleData{}, cacheFailure(err)
		}
		if cached != nil {
			return moduleData{
				Fetched: Fetched{Rows: cached.Rows, PagesFetched: cached.PagesFetched, TotalAvailable: cached.TotalAvailable},
				Source:  FromCache, FetchedAt: cached.FetchedAt,
			}, nil
		}
	}
	fetched, err := c.fetchModule(ctx, module, params, maxPages, allowPartial)
	if err != nil {
		return moduleData{}, err
	}
	fetched.Rows = redactRows(fetched.Rows)
	fetchedAt := c.now()
	if err := c.Store.SaveSnapshot(scope, fetched.Rows, cache.Meta{
		PagesFetched: fetched.PagesFetched, TotalAvailable: fetched.TotalAvailable,
		Truncated: fetched.Truncated, FetchedAt: fetchedAt,
	}); err != nil {
		return moduleData{}, cacheFailure(err)
	}
	return moduleData{Fetched: fetched, Source: FromSIYS, FetchedAt: cache.FormatTimestamp(fetchedAt)}, nil
}

func redactRows(rows []*jsvalue.Value) []*jsvalue.Value {
	out := make([]*jsvalue.Value, len(rows))
	for i, row := range rows {
		out[i] = security.RedactValue(row)
	}
	return out
}
