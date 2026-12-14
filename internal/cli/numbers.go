package cli

import (
	"strconv"
	"strings"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
)

// positiveInteger replica positiveInteger de src/cli.ts: Number.parseInt(value, 10) acepta un
// prefijo numérico («5abc» es 5) y el resultado debe ser al menos 1.
func positiveInteger(value string) (int, error) { return integerAtLeast(value, 1) }

// nonNegativeInteger replica parseNonNegativeInteger de src/cli.ts: igual, pero acepta 0.
func nonNegativeInteger(value string) (int, error) { return integerAtLeast(value, 0) }

func integerAtLeast(value string, min int) (int, error) {
	trimmed := strings.TrimLeft(value, " \t\r\n\f\v")
	end := 0
	if end < len(trimmed) && (trimmed[end] == '+' || trimmed[end] == '-') {
		end++
	}
	digits := end
	for end < len(trimmed) && trimmed[end] >= '0' && trimmed[end] <= '9' {
		end++
	}
	parsed, err := strconv.Atoi(trimmed[:end])
	if end == digits || err != nil || parsed < min {
		return 0, clierr.New(clierr.Usage, "invalid_input", "Numero invalido: "+value)
	}
	return parsed, nil
}
