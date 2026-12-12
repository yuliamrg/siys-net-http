package catalog

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

// quoteBucket agrupa el fin de las cotizaciones para permitir aciertos entre ejecuciones
// cercanas (QUOTE_CACHE_BUCKET_MS de src/cache.ts).
const quoteBucket = 15 * time.Minute

// CanonicalEndpointRevision es la revisión de los endpoints cuando no hay un endpoints.json.
const CanonicalEndpointRevision = "canonical"

// Scope identifica un snapshot: módulo, filtros y revisión de los endpoints. El perfil y la
// URL de API ya están en el nombre del archivo SQLite.
type Scope struct {
	Module           Module
	Params           Params
	EndpointRevision string
}

// Canonical devuelve la clave de consulta (sha256 de módulo, revisión y parámetros) y el
// JSON canónico de los parámetros: claves ordenadas y el fin de cotizaciones agrupado en
// intervalos de 15 minutos.
func (s Scope) Canonical() (key, paramsJSON string) {
	items := append([]Param{}, s.Params.items...)
	sort.Slice(items, func(i, j int) bool { return jsvalue.CompareUTF16(items[i].Key, items[j].Key) < 0 })
	keys := make([]string, len(items))
	vals := make(map[string]*jsvalue.Value, len(items))
	for i, item := range items {
		keys[i] = item.Key
		vals[item.Key] = s.canonicalValue(item)
	}
	paramsJSON = jsvalue.Stringify(jsvalue.NewObject(keys, vals))
	revision := s.EndpointRevision
	if revision == "" {
		revision = CanonicalEndpointRevision
	}
	sum := sha256.Sum256([]byte(string(s.Module) + "\n" + revision + "\n" + paramsJSON))
	return hex.EncodeToString(sum[:]), paramsJSON
}

func (s Scope) canonicalValue(item Param) *jsvalue.Value {
	if item.List {
		list := make([]*jsvalue.Value, len(item.Values))
		for i, value := range item.Values {
			list[i] = jsvalue.NewString(value)
		}
		return jsvalue.NewArray(list...)
	}
	value := item.Values[0]
	if s.Module == Quotes && item.Key == "fin" {
		if t, ok := ParseDate(value); ok {
			ms := t.UnixMilli()
			bucket := quoteBucket.Milliseconds()
			floored := ms - ((ms%bucket)+bucket)%bucket
			return jsvalue.NewString(FormatISO(time.UnixMilli(floored)))
		}
	}
	return jsvalue.NewString(value)
}

// EndpointRevision calcula la revisión a partir del contenido de endpoints.json (nil si no
// existe): sha256 hexadecimal del archivo, o «canonical».
func EndpointRevision(content []byte) string {
	if content == nil {
		return CanonicalEndpointRevision
	}
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}
