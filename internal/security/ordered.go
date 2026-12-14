package security

import (
	"bytes"
	"encoding/json"

	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

// RedactedJSON serializa value como JSON.stringify(redact(value), null, 2) más un salto de
// línea: conserva el orden de campos de las estructuras (a diferencia de pasar por mapas
// genéricos), redacta secretos y no escapa <, > ni &.
func RedactedJSON(value any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(value); err != nil {
		return nil, err
	}
	tree, err := jsvalue.Parse(buf.Bytes())
	if err != nil {
		return nil, err
	}
	return []byte(jsvalue.StringifyIndent(RedactValue(tree), "  ") + "\n"), nil
}
