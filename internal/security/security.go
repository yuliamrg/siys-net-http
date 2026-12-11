// Package security redacta secretos antes de exportar o persistir datos (src/security.ts).
package security

import (
	"bytes"
	"encoding/json"
	"regexp"
)

const redacted = "[REDACTED]"

// SensitiveKeys replica sensitiveKeys de src/config.ts.
var SensitiveKeys = regexp.MustCompile(`(?i)password|passwd|clave|token|authorization|authentication|cookie|secret|credential|api.?key|private.?key|signature|signed.?url|presigned|sas.?token`)

var signedURLParam = regexp.MustCompile(`(?i)[?&](?:access[_-]?token|refresh[_-]?token|token|sig|signature|x-(?:amz|goog)-(?:signature|credential))=`)

// Redact devuelve una copia con los secretos reemplazados por "[REDACTED]".
func Redact(value any) any {
	switch v := value.(type) {
	case string:
		if signedURLParam.MatchString(v) {
			return redacted
		}
		return v
	case []any:
		out := make([]any, len(v))
		for i, child := range v {
			out[i] = Redact(child)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, child := range v {
			if SensitiveKeys.MatchString(key) {
				out[key] = redacted
			} else {
				out[key] = Redact(child)
			}
		}
		return out
	default:
		return value
	}
}

// RedactJSON pasa value por una ronda JSON (sin escapar <, > ni &) para que Redact vea
// mapas y listas genéricos cualquiera sea el tipo de entrada, y devuelve la copia redactada.
func RedactJSON(value any) (any, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(value); err != nil {
		return nil, err
	}
	dec := json.NewDecoder(&buf)
	dec.UseNumber()
	var generic any
	if err := dec.Decode(&generic); err != nil {
		return nil, err
	}
	return Redact(generic), nil
}
