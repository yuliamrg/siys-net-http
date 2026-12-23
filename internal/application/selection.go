package application

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/basemaster"
	"github.com/yuliamrg/siys-net-http/internal/catalog"
	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

// SelectionPeriod es el periodo civil explicito (YYYY-MM-DD, inclusivo) que usan
// ordenes y cotizaciones.
type SelectionPeriod struct {
	Start string
	End   string
}

// SelectionRequest pide leer un modulo para las sedes del maestro local. Database es
// la ruta explicita a la SQLite de Base y Subsidiary solo restringe; nunca agrega sedes.
type SelectionRequest struct {
	Database   string
	Subsidiary []string
	Start      string
	End        string
	MaxPages   int
}

// SiteSelectionSite resume la lectura de una sede.
type SiteSelectionSite struct {
	SiysID       string
	Rows         int
	PagesFetched int
	Truncated    bool
	Complete     bool
}

// SiteSelection es el resultado reutilizable de seleccionar filas por sede maestra.
// No escribe en Base ni construye todavia el comando siys base sync.
type SiteSelection struct {
	Module                   catalog.Module
	Scope                    basemaster.Scope
	Period                   *SelectionPeriod
	Rows                     []*jsvalue.Value
	Sites                    []SiteSelectionSite
	PagesFetched             int
	TotalAvailable           *float64
	Truncated                bool
	RequestComplete          bool
	GlobalComplete           bool
	Duplicates               int
	DiscardedOutsideScope    int
	DiscardedMissingSite     int
	DiscardedMissingIdentity int
	Warnings                 []string
}

// SelectSites lee un modulo de SIYS para el conjunto maestro resuelto en solo lectura.
// Solo admite equipment, orders y quotes: son los modulos del alcance R5.1d. Toda fila
// se valida por el ID nativo de su sede antes de aceptarse y se deduplica por _id.
func (c *Catalog) SelectSites(ctx context.Context, module catalog.Module, request SelectionRequest) (SiteSelection, error) {
	switch module {
	case catalog.Equipment, catalog.Orders, catalog.Quotes:
	default:
		return SiteSelection{}, usageError("La seleccion por sedes maestras solo admite equipment, orders o quotes.")
	}
	maxPages := request.MaxPages
	if maxPages < 0 {
		return SiteSelection{}, usageError("--max-pages debe ser un entero positivo.")
	}
	if maxPages == 0 {
		maxPages = 100
	}

	scope, err := basemaster.ReadScope(ctx, request.Database, request.Subsidiary)
	if err != nil {
		return SiteSelection{}, err
	}
	if len(scope.SiysIDs) == 0 {
		return SiteSelection{}, usageError("El conjunto maestro no contiene sedes con siys_id.")
	}

	period, ordersParams, quoteParams, err := selectionParams(module, request.Start, request.End)
	if err != nil {
		return SiteSelection{}, err
	}

	endpoint, found, err := c.selectionEndpoint(module)
	if err != nil {
		return SiteSelection{}, err
	}
	if !found {
		return SiteSelection{}, usageError("No hay endpoint definido para " + string(module) + ".")
	}

	allowed := make(map[string]bool, len(scope.SiysIDs))
	for _, id := range scope.SiysIDs {
		allowed[id] = true
	}

	result := SiteSelection{
		Module: module,
		Scope:  scope,
		Period: period,
		Rows:   []*jsvalue.Value{},
	}
	byIdentity := map[string]string{}
	totalKnown := true
	var total float64

	for _, siteID := range scope.SiysIDs {
		var params catalog.Params
		switch module {
		case catalog.Equipment:
			params.Set("subsidiary", siteID)
		case catalog.Orders:
			params, err = ordersParams(siteID)
			if err != nil {
				return SiteSelection{}, err
			}
		case catalog.Quotes:
			params = quoteParams(siteID)
		}

		fetched, err := c.fetchEndpoint(ctx, endpoint, params, maxPages)
		if err != nil {
			return SiteSelection{}, err
		}
		site := SiteSelectionSite{
			SiysID:       siteID,
			PagesFetched: fetched.PagesFetched,
			Truncated:    fetched.Truncated,
			Complete:     !fetched.Truncated,
		}
		result.PagesFetched += fetched.PagesFetched
		if fetched.Truncated {
			result.Truncated = true
			result.Warnings = append(result.Warnings, "Paginacion truncada en la sede "+siteID+".")
		}
		if fetched.TotalAvailable == nil {
			totalKnown = false
		} else {
			total += *fetched.TotalAvailable
		}

		for _, row := range fetched.Rows {
			nativeSite := nativeSiteID(row, module)
			if nativeSite == "" {
				result.DiscardedMissingSite++
				site.Complete = false
				result.Warnings = append(result.Warnings, "Fila sin ID nativo de sede descartada en "+siteID+".")
				continue
			}
			if !allowed[nativeSite] {
				result.DiscardedOutsideScope++
				continue
			}
			identity := nativeIdentity(row)
			if identity == "" {
				result.DiscardedMissingIdentity++
				site.Complete = false
				result.Warnings = append(result.Warnings, "Fila sin _id nativo descartada en "+siteID+".")
				continue
			}
			canonical := canonicalJSON(row)
			if previous, ok := byIdentity[identity]; ok {
				if previous != canonical {
					return SiteSelection{}, clierr.Newf(
						clierr.Internal,
						"duplicate_identity",
						"Identidad nativa duplicada con conflicto en %s: %s.",
						module,
						identity,
					)
				}
				result.Duplicates++
				continue
			}
			byIdentity[identity] = canonical
			result.Rows = append(result.Rows, row)
			site.Rows++
		}
		result.Sites = append(result.Sites, site)
	}

	if result.DiscardedOutsideScope > 0 {
		result.Warnings = append(
			result.Warnings,
			fmt.Sprintf("Se descartaron %d filas fuera del alcance de sedes maestras.", result.DiscardedOutsideScope),
		)
	}
	if totalKnown {
		result.TotalAvailable = &total
	}
	result.RequestComplete = true
	for _, site := range result.Sites {
		if !site.Complete {
			result.RequestComplete = false
			break
		}
	}
	if result.DiscardedMissingSite > 0 || result.DiscardedMissingIdentity > 0 {
		result.RequestComplete = false
	}
	result.GlobalComplete = result.RequestComplete && !scope.Subset
	return result, nil
}

func (c *Catalog) selectionEndpoint(module catalog.Module) (catalog.Endpoint, bool, error) {
	definitions, err := c.definitions()
	if err != nil {
		return catalog.Endpoint{}, false, err
	}
	for _, definition := range definitions {
		if definition.Module == module {
			return definition, true, nil
		}
	}
	return catalog.Endpoint{}, false, nil
}

func selectionParams(module catalog.Module, start, end string) (*SelectionPeriod, func(string) (catalog.Params, error), func(string) catalog.Params, error) {
	if module == catalog.Equipment {
		return nil, nil, nil, nil
	}
	startDate, err := selectionDate("--start", start)
	if err != nil {
		return nil, nil, nil, err
	}
	endDate, err := selectionDate("--end", end)
	if err != nil {
		return nil, nil, nil, err
	}
	if startDate.After(endDate) {
		return nil, nil, nil, usageError("--start no puede ser posterior a --end.")
	}
	period := &SelectionPeriod{Start: start, End: end}
	if module == catalog.Orders {
		orders := func(siteID string) (catalog.Params, error) {
			params, err := (catalog.OrderFilter{
				Start:      start,
				End:        end,
				Subsidiary: siteID,
			}).Params()
			if err != nil {
				return catalog.Params{}, clierr.New(clierr.Usage, "invalid_input", err.Error())
			}
			return params, nil
		}
		return period, orders, nil, nil
	}
	inicio := startDate.Format("2006-01-02") + "T05:00:00.000Z"
	fin := endDate.AddDate(0, 0, 1).Format("2006-01-02") + "T04:59:59.999Z"
	quotes := func(siteID string) catalog.Params {
		var params catalog.Params
		params.Set("sucursal", siteID)
		params.Set("fecha_busqueda", "1")
		params.Set("inicio", inicio)
		params.Set("fin", fin)
		return params
	}
	return period, nil, quotes, nil
}

func selectionDate(option, value string) (time.Time, error) {
	parsed, err := time.Parse("2006-01-02", value)
	if err != nil || parsed.Format("2006-01-02") != value {
		return time.Time{}, clierr.Newf(clierr.Usage, "invalid_input", "%s debe tener formato YYYY-MM-DD.", option)
	}
	return parsed, nil
}

func nativeSiteID(row *jsvalue.Value, module catalog.Module) string {
	key := "subsidiary"
	if module == catalog.Quotes {
		key = "sucursal"
	}
	value := row.Get(key)
	if value == nil {
		return ""
	}
	switch value.Kind {
	case jsvalue.String:
		if strings.TrimSpace(value.Str) == "" {
			return ""
		}
		return value.Str
	case jsvalue.Object:
		id := value.Get("_id")
		if id != nil && id.Kind == jsvalue.String && strings.TrimSpace(id.Str) != "" {
			return id.Str
		}
	}
	return ""
}

func nativeIdentity(row *jsvalue.Value) string {
	id := row.Get("_id")
	if id == nil || id.Kind != jsvalue.String || strings.TrimSpace(id.Str) == "" {
		return ""
	}
	return id.Str
}

func canonicalJSON(value *jsvalue.Value) string {
	var builder strings.Builder
	writeCanonicalJSON(&builder, value)
	return builder.String()
}

func writeCanonicalJSON(builder *strings.Builder, value *jsvalue.Value) {
	if value == nil {
		builder.WriteString("null")
		return
	}
	switch value.Kind {
	case jsvalue.Null:
		builder.WriteString("null")
	case jsvalue.Bool:
		if value.B {
			builder.WriteString("true")
		} else {
			builder.WriteString("false")
		}
	case jsvalue.Number:
		builder.WriteString(jsvalue.Stringify(value))
	case jsvalue.String:
		builder.WriteString(jsvalue.Stringify(value))
	case jsvalue.Array:
		builder.WriteByte('[')
		for i, item := range value.Arr {
			if i > 0 {
				builder.WriteByte(',')
			}
			writeCanonicalJSON(builder, item)
		}
		builder.WriteByte(']')
	case jsvalue.Object:
		keys := append([]string{}, value.Keys...)
		sort.Slice(keys, func(i, j int) bool { return jsvalue.CompareUTF16(keys[i], keys[j]) < 0 })
		builder.WriteByte('{')
		for i, key := range keys {
			if i > 0 {
				builder.WriteByte(',')
			}
			builder.WriteString(jsvalue.Stringify(jsvalue.NewString(key)))
			builder.WriteByte(':')
			writeCanonicalJSON(builder, value.Vals[key])
		}
		builder.WriteByte('}')
	}
}
