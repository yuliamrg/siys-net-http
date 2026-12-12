package catalog

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

// Pagination describe cómo se pagina un endpoint.
type Pagination struct {
	PageParam     string
	PageSizeParam string
	PageSize      int
	TotalPath     string
}

// Endpoint es la definición de un endpoint GET de lectura (EndpointDefinition).
type Endpoint struct {
	Module        Module
	Path          string
	DataPath      string
	Pagination    *Pagination
	DefaultParams Params
}

// CanonicalEndpoints son los endpoints de los seis módulos.
func CanonicalEndpoints() []Endpoint {
	return []Endpoint{
		{Module: Orders, Path: "/order/v2", DataPath: "docs", Pagination: &Pagination{PageParam: "page", PageSizeParam: "limit", PageSize: 100, TotalPath: "total"}},
		{Module: Quotes, Path: "/cotizacion"},
		{Module: Clients, Path: "/customer"},
		{Module: Users, Path: "/user"},
		{Module: Sites, Path: "/subsidiary"},
		{Module: Equipment, Path: "/equipment"},
	}
}

// MergeEndpoints añade a los definidos los canónicos que falten (por módulo y ruta), como
// loadEndpointDefinitions.
func MergeEndpoints(stored []Endpoint) []Endpoint {
	seen := map[string]bool{}
	for _, e := range stored {
		seen[string(e.Module)+" "+e.Path] = true
	}
	out := append([]Endpoint{}, stored...)
	for _, e := range CanonicalEndpoints() {
		if !seen[string(e.Module)+" "+e.Path] {
			out = append(out, e)
		}
	}
	return out
}

var (
	safePathPattern   = regexp.MustCompile(`^/[A-Za-z0-9._~!$&'()*+,;=:@/-]*$`)
	dottedPattern     = regexp.MustCompile(`^[A-Za-z_$][\w$]*(?:\.[A-Za-z_$][\w$]*)*$`)
	paramNamePattern  = regexp.MustCompile(`^[A-Za-z][\w.\[\]-]*$`)
	endpointKeys      = []string{"module", "method", "path", "dataPath", "pagination", "defaultParams"}
	paginationKeys    = []string{"pageParam", "pageSizeParam", "pageSize", "totalPath"}
	errEndpointsEmpty = errors.New("La configuración de endpoints debe ser una lista no vacía.")
)

// ValidateEndpoints replica validateEndpointDefinitions: solo GET, rutas relativas seguras,
// claves conocidas y sin duplicados. Los errores son mensajes para el usuario.
func ValidateEndpoints(raw *jsvalue.Value) ([]Endpoint, error) {
	if raw == nil || raw.Kind != jsvalue.Array || len(raw.Arr) == 0 {
		return nil, errEndpointsEmpty
	}
	seen := map[string]bool{}
	out := make([]Endpoint, 0, len(raw.Arr))
	for i, item := range raw.Arr {
		label := fmt.Sprintf("Endpoint %d", i+1)
		if !item.IsObject() {
			return nil, fmt.Errorf("%s debe ser un objeto.", label)
		}
		if err := exactKeys(item, endpointKeys, label); err != nil {
			return nil, err
		}
		moduleName := stringOf(item.Get("module"))
		module, ok := ParseModule(moduleName)
		if !ok {
			return nil, fmt.Errorf("%s usa un módulo desconocido.", label)
		}
		if method := item.Get("method"); method == nil || method.Kind != jsvalue.String || method.Str != "GET" {
			return nil, fmt.Errorf("%s solo puede usar el método GET.", label)
		}
		path := item.Get("path")
		if path == nil || path.Kind != jsvalue.String || !safePathPattern.MatchString(path.Str) ||
			strings.Contains(path.Str, "//") || strings.Contains(path.Str, "..") || strings.Contains(path.Str, `\`) {
			return nil, fmt.Errorf("%s.path debe ser una ruta relativa segura que empiece por /.", label)
		}
		duplicate := string(module) + " " + path.Str
		if seen[duplicate] {
			return nil, fmt.Errorf("Endpoint duplicado: %s.", duplicate)
		}
		seen[duplicate] = true
		endpoint := Endpoint{Module: module, Path: path.Str}
		dataPath, err := optionalDotted(item.Get("dataPath"), label+".dataPath")
		if err != nil {
			return nil, err
		}
		endpoint.DataPath = dataPath
		if pagination := item.Get("pagination"); pagination != nil {
			parsed, err := parsePagination(pagination, label+".pagination")
			if err != nil {
				return nil, err
			}
			endpoint.Pagination = parsed
		}
		if defaults := item.Get("defaultParams"); defaults != nil {
			if !defaults.IsObject() {
				return nil, fmt.Errorf("%s.defaultParams debe ser un objeto.", label)
			}
			for _, key := range defaults.Keys {
				value := defaults.Vals[key]
				if value.Kind != jsvalue.String {
					return nil, fmt.Errorf("%s.defaultParams solo admite valores de texto.", label)
				}
				endpoint.DefaultParams.Set(key, value.Str)
			}
		}
		out = append(out, endpoint)
	}
	return out, nil
}

func parsePagination(raw *jsvalue.Value, label string) (*Pagination, error) {
	if !raw.IsObject() {
		return nil, fmt.Errorf("%s debe ser un objeto.", label)
	}
	if err := exactKeys(raw, paginationKeys, label); err != nil {
		return nil, err
	}
	pageParam := raw.Get("pageParam")
	if pageParam == nil || pageParam.Kind != jsvalue.String || !paramNamePattern.MatchString(pageParam.Str) {
		return nil, fmt.Errorf("%s.pageParam es inválido.", label)
	}
	sizeParam := raw.Get("pageSizeParam")
	if sizeParam == nil || sizeParam.Kind != jsvalue.String || !paramNamePattern.MatchString(sizeParam.Str) {
		return nil, fmt.Errorf("%s.pageSizeParam es inválido.", label)
	}
	size := raw.Get("pageSize")
	if size == nil || size.Kind != jsvalue.Number || size.Num != float64(int(size.Num)) || size.Num < 1 {
		return nil, fmt.Errorf("%s.pageSize debe ser un entero positivo.", label)
	}
	total, err := optionalDotted(raw.Get("totalPath"), label+".totalPath")
	if err != nil {
		return nil, err
	}
	return &Pagination{PageParam: pageParam.Str, PageSizeParam: sizeParam.Str, PageSize: int(size.Num), TotalPath: total}, nil
}

func optionalDotted(value *jsvalue.Value, label string) (string, error) {
	if value == nil {
		return "", nil
	}
	if value.Kind != jsvalue.String || !dottedPattern.MatchString(value.Str) {
		return "", fmt.Errorf("%s debe ser una ruta de propiedades separada por puntos.", label)
	}
	return value.Str, nil
}

func exactKeys(value *jsvalue.Value, allowed []string, label string) error {
	var unknown []string
	for _, key := range value.Keys {
		known := false
		for _, a := range allowed {
			known = known || a == key
		}
		if !known {
			unknown = append(unknown, key)
		}
	}
	if len(unknown) > 0 {
		return fmt.Errorf("%s contiene claves desconocidas: %s.", label, strings.Join(unknown, ", "))
	}
	return nil
}

func stringOf(v *jsvalue.Value) string {
	if v != nil && v.Kind == jsvalue.String {
		return v.Str
	}
	return ""
}
