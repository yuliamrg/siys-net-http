package quote

import (
	"context"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/jsonfile"
	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
	"github.com/yuliamrg/siys-net-http/internal/siysapi"
)

var codePattern = regexp.MustCompile(`^[A-Z]\d+$`)

// normalizeCode es quoteCode: mayúsculas y forma «C20260734».
func normalizeCode(value string) (string, error) {
	normalized := upper(jsvalue.TrimSpace(value))
	if !codePattern.MatchString(normalized) {
		return "", fail("Codigo de cotizacion invalido: " + value + ". Usa, por ejemplo, C20260734.")
	}
	return normalized, nil
}

func detailPath(id string) string { return "/cotizacion/" + siysapi.EncodeURIComponent(id) }

// Inspector lee una cotización. Todas las lecturas pasan por API, que las archiva en la caché.
type Inspector struct {
	API siysapi.Reader
	Now func() time.Time
}

func (i Inspector) now() time.Time {
	if i.Now != nil {
		return i.Now()
	}
	return time.Now()
}

func (i Inspector) read(ctx context.Context, path string) (*jsvalue.Value, error) {
	raw, err := i.API.GetRaw(ctx, path)
	if err != nil {
		return nil, err
	}
	value, err := jsvalue.Parse(raw)
	if err != nil {
		operation := "GET " + strings.SplitN(path, "?", 2)[0]
		return nil, clierr.Newf(clierr.Network, "invalid_response", "El servicio devolvió JSON inválido durante %s.", operation)
	}
	return value, nil
}

// Inspect replica inspectQuote. quoteID, si no es nil, selecciona la cotización exacta sin
// consultar el listado (el código puede repetirse).
func (i Inspector) Inspect(ctx context.Context, codeInput string, quoteID *string) (*Inspection, error) {
	code, err := normalizeCode(codeInput)
	if err != nil {
		return nil, err
	}
	if quoteID != nil {
		explicit := jsvalue.TrimSpace(*quoteID)
		if explicit == "" {
			return nil, fail("El ID de cotizacion no puede estar vacio.")
		}
		path := detailPath(explicit)
		return i.loadDetail(ctx, code, path, Source{DetailPath: path})
	}
	listPath := "/cotizacion?fullCode=" + siysapi.EncodeURIComponent(code)
	response, err := i.read(ctx, listPath)
	if err != nil {
		return nil, err
	}
	if response.Kind != jsvalue.Array {
		return nil, fail("Respuesta invalida del listado de cotizaciones.")
	}
	var matches []*jsvalue.Value
	for _, value := range response.Arr {
		entry, err := asRecord(value, "cotizacion del listado")
		if err != nil {
			return nil, err
		}
		if matchesCode(entry, code) {
			matches = append(matches, entry)
		}
	}
	switch {
	case len(matches) == 0:
		return nil, fail("No se encontro la cotizacion " + code + ".")
	case len(matches) > 1:
		return nil, fail("El filtro de la cotizacion " + code + " devolvio " + strconv.Itoa(len(matches)) + " coincidencias; usa --quote-id <id>.")
	}
	id := asString(coalesce(matches[0].Get("_id"), matches[0].Get("id")))
	if id == nil {
		return nil, fail("La cotizacion " + code + " no contiene _id.")
	}
	path := detailPath(*id)
	return i.loadDetail(ctx, code, path, Source{ListPath: listPath, DetailPath: path, ListMatches: len(matches)})
}

func matchesCode(entry *jsvalue.Value, code string) bool {
	for _, key := range []string{"fullCode", "codigo"} {
		if text := asString(entry.Get(key)); text != nil && upper(*text) == code {
			return true
		}
	}
	return false
}

func (i Inspector) loadDetail(ctx context.Context, code, path string, source Source) (*Inspection, error) {
	response, err := i.read(ctx, path)
	if err != nil {
		return nil, err
	}
	detail, err := asRecord(response, "detalle de cotizacion")
	if err != nil {
		return nil, err
	}
	return normalize(detail, code, source, i.now())
}

// OutputPath es quoteInspectionOutputPath: <carpeta>/quote-<código>-<sello>.json.
func OutputPath(code, outDir, stamp string) (string, error) {
	normalized, err := normalizeCode(code)
	if err != nil {
		return "", err
	}
	return filepath.Join(outDir, "quote-"+normalized+"-"+stamp+".json"), nil
}

// Write guarda el snapshot de forma atómica.
func Write(output string, snapshot *jsvalue.Value) error {
	return jsonfile.WriteAtomic(output, snapshot)
}
