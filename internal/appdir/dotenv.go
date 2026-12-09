package appdir

import (
	"errors"
	"io/fs"
	"os"
	"strings"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
)

// LoadDotEnv lee un `.env` simple. Un archivo inexistente produce un mapa vacío.
// Nunca devuelve ni registra los valores en los errores.
func LoadDotEnv(path string) (map[string]string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return map[string]string{}, nil
		}
		return nil, clierr.New(clierr.IO, "config.env.unreadable", "No fue posible leer el archivo .env de la carpeta de configuración.")
	}
	return ParseDotEnv(string(raw)), nil
}

// ParseDotEnv interpreta KEY=VALUE, comentarios #, prefijo `export` y comillas opcionales.
// Las comillas dobles expanden \n; las simples y las dobles conservan # internos.
func ParseDotEnv(text string) map[string]string {
	text = strings.TrimPrefix(text, "\ufeff")
	out := map[string]string{}
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		key, value, found := strings.Cut(line, "=")
		key = strings.TrimSpace(key)
		if !found || key == "" {
			continue
		}
		out[key] = parseValue(strings.TrimSpace(value))
	}
	return out
}

func parseValue(value string) string {
	if value == "" {
		return ""
	}
	if quote := value[0]; quote == '"' || quote == '\'' || quote == '`' {
		if end := strings.IndexByte(value[1:], quote); end >= 0 {
			inner := value[1 : 1+end]
			if quote == '"' {
				inner = strings.ReplaceAll(strings.ReplaceAll(inner, `\n`, "\n"), `\r`, "\r")
			}
			return inner
		}
	}
	if i := strings.Index(value, " #"); i >= 0 {
		value = value[:i]
	}
	if strings.HasPrefix(value, "#") {
		return ""
	}
	return strings.TrimSpace(value)
}
