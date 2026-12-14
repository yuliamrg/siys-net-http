package jsvalue

import (
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// Truthy replica la veracidad de JavaScript para un valor JSON (nil es undefined).
func (v *Value) Truthy() bool {
	if v == nil {
		return false
	}
	switch v.Kind {
	case Null:
		return false
	case Bool:
		return v.B
	case Number:
		return v.Num != 0 && !math.IsNaN(v.Num)
	case String:
		return v.Str != ""
	}
	return true
}

// ToString replica String(value) para un valor JSON; nil es undefined.
func (v *Value) ToString() string {
	if v == nil {
		return "undefined"
	}
	switch v.Kind {
	case Null:
		return "null"
	case Bool:
		return strconv.FormatBool(v.B)
	case Number:
		return FormatNumber(v.Num)
	case String:
		return v.Str
	case Array:
		parts := make([]string, len(v.Arr))
		for i, child := range v.Arr {
			if child.Kind != Null {
				parts[i] = child.ToString()
			}
		}
		return strings.Join(parts, ",")
	}
	return "[object Object]"
}

var (
	decimalLiteral = regexp.MustCompile(`^[+-]?(?:\d+\.?\d*|\.\d+)(?:[eE][+-]?\d+)?$`)
	radixLiteral   = regexp.MustCompile(`^0([xXbBoO])([0-9a-fA-F]+)$`)
)

// jsSpace son los caracteres que String.prototype.trim elimina.
func jsSpace(r rune) bool { return unicode.IsSpace(r) || r == 0xFEFF }

// TrimSpace replica String.prototype.trim.
func TrimSpace(s string) string { return strings.TrimFunc(s, jsSpace) }

// ParseNumber replica Number(text) para cadenas: recorta espacios, acepta decimales con
// exponente y los prefijos 0x, 0b y 0o. ok es falso cuando el resultado es NaN. La cadena
// vacía es 0, como en JavaScript.
func ParseNumber(text string) (float64, bool) {
	trimmed := TrimSpace(text)
	if trimmed == "" {
		return 0, true
	}
	if decimalLiteral.MatchString(trimmed) {
		f, err := strconv.ParseFloat(trimmed, 64)
		if err != nil && !math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	}
	if m := radixLiteral.FindStringSubmatch(trimmed); m != nil {
		base := map[string]int{"x": 16, "b": 2, "o": 8}[strings.ToLower(m[1])]
		n, ok := new(big.Int).SetString(m[2], base)
		if !ok {
			return 0, false
		}
		f, _ := new(big.Float).SetInt(n).Float64()
		return f, true
	}
	switch trimmed {
	case "Infinity", "+Infinity":
		return math.Inf(1), true
	case "-Infinity":
		return math.Inf(-1), true
	}
	return 0, false
}
