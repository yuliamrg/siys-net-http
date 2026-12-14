package ordercreate

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"regexp"
	"strings"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

var mojibake = regexp.MustCompile("(?:Ã[\u0080-¿]|Â[\u0080-¿]|â€|ðŸ)")

// readJSONFile lee un archivo JSON con las mismas protecciones de codificación que
// parseJsonBytes (sin BOM, sin caracteres de reemplazo, sin mojibake) y devuelve el árbol
// con el orden de claves original y el SHA-256 de los bytes.
func readJSONFile(path, label string) (*jsvalue.Value, string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, "", clierr.Newf(clierr.IO, "local_io", "No existe el archivo %s.", path)
		}
		return nil, "", clierr.Newf(clierr.IO, "local_io", "No fue posible leer %s.", path)
	}
	text := string(data)
	if strings.HasPrefix(text, "\uFEFF") {
		return nil, "", usagef("%s no debe contener BOM; guárdalo como UTF-8 sin BOM.", label)
	}
	if strings.ContainsRune(text, '�') {
		return nil, "", usagef("%s contiene caracteres de reemplazo; revisa su codificación UTF-8.", label)
	}
	if mojibake.MatchString(text) {
		return nil, "", usagef("%s parece contener texto mal decodificado (mojibake); corrige el archivo antes de continuar.", label)
	}
	tree, err := jsvalue.Parse(data)
	if err != nil {
		return nil, "", usagef("%s no es JSON válido: %v", label, err)
	}
	sum := sha256.Sum256(data)
	return tree, hex.EncodeToString(sum[:]), nil
}

// record replica record(): el valor debe ser un objeto JSON.
func record(value *jsvalue.Value, label string) (*jsvalue.Value, error) {
	if value == nil || value.Kind != jsvalue.Object {
		return nil, usagef("%s debe ser un objeto JSON.", label)
	}
	return value, nil
}

// exactKeys replica exactKeys(): rechaza campos fuera de allowed, en el orden del archivo.
func exactKeys(value *jsvalue.Value, allowed map[string]bool, label string) error {
	var unsupported []string
	for _, key := range value.Keys {
		if !allowed[key] {
			unsupported = append(unsupported, key)
		}
	}
	if len(unsupported) > 0 {
		return usagef("%s contiene campos no admitidos: %s.", label, strings.Join(unsupported, ", "))
	}
	return nil
}

// requiredString replica requiredString(): texto no vacío, recortado.
func requiredString(value *jsvalue.Value, label string) (string, error) {
	if value == nil || value.Kind != jsvalue.String || jsTrim(value.Str) == "" {
		return "", usagef("%s debe ser texto no vacio.", label)
	}
	return jsTrim(value.Str), nil
}
