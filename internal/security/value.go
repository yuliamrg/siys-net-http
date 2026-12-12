package security

import (
	"slices"

	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

// RedactValue replica redact() de src/security.ts sobre un árbol que conserva el orden de
// claves: una cadena con una URL firmada, o el valor de una clave sensible, pasa a
// "[REDACTED]". Devuelve una copia; los nodos sin cambios (escalares) se comparten.
func RedactValue(n *jsvalue.Value) *jsvalue.Value {
	switch n.Kind {
	case jsvalue.String:
		if Redact(n.Str) == redacted {
			return jsvalue.NewString(redacted)
		}
		return n
	case jsvalue.Array:
		out := &jsvalue.Value{Kind: jsvalue.Array, Arr: make([]*jsvalue.Value, len(n.Arr))}
		for i, child := range n.Arr {
			out.Arr[i] = RedactValue(child)
		}
		return out
	case jsvalue.Object:
		out := &jsvalue.Value{Kind: jsvalue.Object, Keys: slices.Clone(n.Keys), Vals: make(map[string]*jsvalue.Value, len(n.Vals))}
		for _, key := range n.Keys {
			if SensitiveKeys.MatchString(key) {
				out.Vals[key] = jsvalue.NewString(redacted)
			} else {
				out.Vals[key] = RedactValue(n.Vals[key])
			}
		}
		return out
	}
	return n
}
