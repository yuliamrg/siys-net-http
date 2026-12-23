package application

import (
	"context"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/catalog"
	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

// Fetched es el resultado de leer un endpoint o un módulo (FetchEndpointResult).
type Fetched struct {
	Rows           []*jsvalue.Value
	PagesFetched   int
	TotalAvailable *float64 // nil si SIYS no informó el total
	Truncated      bool
}

// fetchEndpoint replica fetchEndpoint de src/api.ts: pide páginas hasta agotar los datos o
// maxPages. Cada GET se archiva en la caché a través del cliente.
func (c *Catalog) fetchEndpoint(ctx context.Context, endpoint catalog.Endpoint, params catalog.Params, maxPages int) (Fetched, error) {
	pagination := endpoint.Pagination
	if pagination == nil {
		maxPages = 1
	}
	result := Fetched{Rows: []*jsvalue.Value{}}
	lastPageSize := 0
	for page := 1; page <= maxPages; page++ {
		pageParams := params
		if pagination != nil {
			pageParams = params.Merge(catalog.Params{})
			pageParams.Set(pagination.PageParam, itoa(page))
			pageParams.Set(pagination.PageSizeParam, itoa(pagination.PageSize))
		}
		query := endpoint.DefaultParams.Merge(pageParams).Encode()
		path := endpoint.Path
		if query != "" {
			path += "?" + query
		}
		raw, err := c.API.GetRaw(ctx, path)
		if err != nil {
			return Fetched{}, err
		}
		response, err := jsvalue.Parse(raw)
		if err != nil {
			return Fetched{}, clierr.Newf(clierr.Network, "invalid_response", "El servicio devolvió JSON inválido durante GET %s.", endpoint.Path)
		}
		result.PagesFetched++
		rows := pageRows(response.Walk(endpoint.DataPath))
		lastPageSize = len(rows)
		if pagination != nil && pagination.TotalPath != "" {
			if total := response.Walk(pagination.TotalPath); total != nil && total.Kind == jsvalue.Number && !math.IsInf(total.Num, 0) && !math.IsNaN(total.Num) && total.Num >= 0 {
				value := total.Num
				result.TotalAvailable = &value
			}
		}
		for _, row := range rows {
			if row.Kind == jsvalue.Object || row.Kind == jsvalue.Array {
				result.Rows = append(result.Rows, row)
			} else {
				wrapped := jsvalue.EmptyObject()
				wrapped.Set("value", row)
				result.Rows = append(result.Rows, wrapped)
			}
		}
		if pagination == nil || len(rows) < pagination.PageSize {
			break
		}
	}
	if pagination != nil {
		if result.TotalAvailable != nil {
			result.Truncated = float64(len(result.Rows)) < *result.TotalAvailable
		} else {
			result.Truncated = result.PagesFetched == maxPages && lastPageSize == pagination.PageSize
		}
	}
	return result, nil
}

// pageRows son las filas de una respuesta: el arreglo, o el objeto como única fila.
func pageRows(data *jsvalue.Value) []*jsvalue.Value {
	if data == nil {
		return nil
	}
	switch data.Kind {
	case jsvalue.Array:
		return data.Arr
	case jsvalue.Object:
		return []*jsvalue.Value{data}
	}
	return nil
}

func itoa(n int) string { return jsvalue.FormatNumber(float64(n)) }

func rejectTruncation(result Fetched, allowPartial bool, context string) error {
	if result.Truncated && !allowPartial {
		return internalError("La descarga de " + context + " puede estar truncada por --max-pages. Aumenta el límite o usa --allow-partial de forma explícita.")
	}
	return nil
}

// withField devuelve `{ key: value, ...row }`.
func withField(key, value string, row *jsvalue.Value) *jsvalue.Value {
	out := jsvalue.EmptyObject()
	out.Set(key, jsvalue.NewString(value))
	row.Spread(out)
	return out
}

// fetchModule replica fetchRows de src/download.ts: sedes y equipos sin cliente se piden por
// cada cliente; el resto, endpoint por endpoint con `_endpoint` en cada fila.
func (c *Catalog) fetchModule(ctx context.Context, module catalog.Module, params catalog.Params, maxPages int, allowPartial bool) (Fetched, error) {
	definitions, err := c.definitions()
	if err != nil {
		return Fetched{}, err
	}
	var selected []catalog.Endpoint
	for _, definition := range definitions {
		if definition.Module == module {
			selected = append(selected, definition)
		}
	}
	if len(selected) == 0 {
		return Fetched{}, usageError("No hay endpoint definido para " + string(module) + ".")
	}
	if explicitCustomer, hasCustomer := params.Text("customer"); (module == catalog.Equipment || module == catalog.Sites) && !(hasCustomer && strings.TrimSpace(explicitCustomer) != "") {
		if explicitSubsidiary, hasSubsidiary := params.Text("subsidiary"); !(module == catalog.Equipment && hasSubsidiary && strings.TrimSpace(explicitSubsidiary) != "") {
			var clients *catalog.Endpoint
			for i := range definitions {
				if definitions[i].Module == catalog.Clients {
					clients = &definitions[i]
					break
				}
			}
			if clients == nil {
				return Fetched{}, usageError("No existe la definicion del endpoint de clientes.")
			}
			label := "equipos"
			if module == catalog.Sites {
				label = "sedes"
			}
			return c.fetchByCustomer(ctx, selected[0], *clients, maxPages, allowPartial, label)
		}
	}
	out := Fetched{Rows: []*jsvalue.Value{}}
	totalKnown := true
	var total float64
	for _, endpoint := range selected {
		result, err := c.fetchEndpoint(ctx, endpoint, params, maxPages)
		if err != nil {
			return Fetched{}, err
		}
		if err := rejectTruncation(result, allowPartial, string(module)); err != nil {
			return Fetched{}, err
		}
		out.PagesFetched += result.PagesFetched
		out.Truncated = out.Truncated || result.Truncated
		if result.TotalAvailable == nil {
			totalKnown = false
		} else {
			total += *result.TotalAvailable
		}
		for _, row := range result.Rows {
			out.Rows = append(out.Rows, withField("_endpoint", endpoint.Path, row))
		}
	}
	if totalKnown {
		out.TotalAvailable = &total
	}
	return out, nil
}

// batchSize es la cantidad de clientes que se consultan a la vez.
const batchSize = 5

// fetchByCustomer replica fetchAllByCustomer: lista los clientes y pide el endpoint de cada
// uno, en lotes de cinco; cada fila lleva `_customerId`.
func (c *Catalog) fetchByCustomer(ctx context.Context, target, clients catalog.Endpoint, maxPages int, allowPartial bool, label string) (Fetched, error) {
	customers, err := c.fetchEndpoint(ctx, clients, catalog.Params{}, maxPages)
	if err != nil {
		return Fetched{}, err
	}
	if err := rejectTruncation(customers, allowPartial, "clientes necesarios para equipos"); err != nil {
		return Fetched{}, err
	}
	out := Fetched{Rows: []*jsvalue.Value{}, PagesFetched: customers.PagesFetched, Truncated: customers.Truncated}
	totalKnown := true
	var total float64
	for start := 0; start < len(customers.Rows); start += batchSize {
		batch := customers.Rows[start:min(start+batchSize, len(customers.Rows))]
		results := make([]Fetched, len(batch))
		failures := make([]error, len(batch))
		var wait sync.WaitGroup
		for i, customer := range batch {
			wait.Add(1)
			go func() {
				defer wait.Done()
				id := customer.Get("_id")
				if id == nil || id.Kind != jsvalue.String {
					return // sin ID: no aporta filas ni total (hasTotals queda en falso)
				}
				result, err := c.fetchEndpoint(ctx, target, catalogParam("customer", id.Str), maxPages)
				if err == nil {
					err = rejectTruncation(result, allowPartial, label+" del cliente "+id.Str)
				}
				results[i], failures[i] = result, err
			}()
		}
		wait.Wait()
		for _, err := range failures {
			if err != nil {
				return Fetched{}, err
			}
		}
		for i, result := range results {
			customerID := ""
			if id := batch[i].Get("_id"); id != nil && id.Kind == jsvalue.String {
				customerID = id.Str
			}
			for _, row := range result.Rows {
				out.Rows = append(out.Rows, withField("_customerId", customerID, row))
			}
			out.PagesFetched += result.PagesFetched
			out.Truncated = out.Truncated || result.Truncated
			if result.TotalAvailable == nil {
				totalKnown = false
			} else {
				total += *result.TotalAvailable
			}
		}
		if c.Pause > 0 {
			select {
			case <-time.After(c.Pause):
			case <-ctx.Done():
				return Fetched{}, clierr.New(clierr.Cancelled, "cancelled", "Operación cancelada por el usuario.")
			}
		}
	}
	if totalKnown {
		out.TotalAvailable = &total
	}
	return out, nil
}

func catalogParam(key, value string) catalog.Params {
	var p catalog.Params
	p.Set(key, value)
	return p
}
