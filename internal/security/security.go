// Package security redacta secretos antes de exportar o persistir datos (src/security.ts).
package security

import "regexp"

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
