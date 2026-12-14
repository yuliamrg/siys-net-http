// Package order contiene los casos de uso de lectura de órdenes: `order inspect` y el nombre
// de su archivo de salida (src/order-inspect.ts).
package order

import (
	"context"
	"regexp"
	"strings"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
	"github.com/yuliamrg/siys-net-http/internal/siysapi"
)

var digitsOnly = regexp.MustCompile(`^\d+$`)

// normalizeCode es orderCode de TypeScript: solo dígitos, sin ceros a la izquierda.
func normalizeCode(value string) (string, error) {
	normalized := jsvalue.TrimSpace(value)
	if !digitsOnly.MatchString(normalized) {
		return "", clierr.FromMessage("Codigo de orden invalido: " + value + ". Usa solo numeros.")
	}
	trimmed := strings.TrimLeft(normalized, "0")
	if trimmed == "" {
		trimmed = "0"
	}
	return trimmed, nil
}

// formatCode rellena el código a seis dígitos.
func formatCode(code string) string {
	if len(code) >= 6 {
		return code
	}
	return strings.Repeat("0", 6-len(code)) + code
}

func fail(message string) error { return clierr.FromMessage(message) }

// asRecord exige un objeto (no arreglo) en la respuesta.
func asRecord(value *jsvalue.Value, label string) (*jsvalue.Value, error) {
	if value == nil || value.Kind != jsvalue.Object {
		return nil, fail("Respuesta invalida de " + label + ".")
	}
	return value, nil
}

// asString devuelve el texto original de una cadena no vacía tras recortar.
func asString(value *jsvalue.Value) (string, bool) {
	if value != nil && value.Kind == jsvalue.String && jsvalue.TrimSpace(value.Str) != "" {
		return value.Str, true
	}
	return "", false
}

// identifier es el ID de una referencia: la propia cadena o el `_id` de un objeto.
func identifier(value *jsvalue.Value) (string, bool) {
	if id, ok := asString(value); ok {
		return id, true
	}
	if value != nil && value.Kind == jsvalue.Object {
		return asString(value.Get("_id"))
	}
	return "", false
}

// property lee value[key] como JavaScript: null no tiene propiedades y falla con un error
// interno; cualquier otro valor sin la propiedad da nil (undefined).
func property(value *jsvalue.Value, key string) (*jsvalue.Value, error) {
	if value != nil && value.Kind == jsvalue.Null {
		return nil, clierr.New(clierr.Internal, "internal_error", "Cannot read properties of null (reading '"+key+"')")
	}
	return value.Get(key), nil
}

// readJSON hace el GET y decodifica la respuesta conservando el orden de claves.
func readJSON(ctx context.Context, api siysapi.Reader, path string) (*jsvalue.Value, error) {
	raw, err := api.GetRaw(ctx, path)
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
