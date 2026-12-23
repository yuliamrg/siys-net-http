package jsvalue

import (
	"math"
	"slices"
	"strconv"
	"strings"
)

// FormatNumber formatea como Number.prototype.toString (JSON.stringify usa lo mismo).
func FormatNumber(f float64) string {
	switch {
	case math.IsNaN(f):
		return "NaN"
	case math.IsInf(f, 1):
		return "Infinity"
	case math.IsInf(f, -1):
		return "-Infinity"
	case f == 0:
		return "0"
	}
	sign := ""
	if f < 0 {
		sign, f = "-", -f
	}
	exp := strconv.FormatFloat(f, 'e', -1, 64) // d.ddde±XX
	mantissa, expText, _ := strings.Cut(exp, "e")
	digits := strings.Replace(mantissa, ".", "", 1)
	e, _ := strconv.Atoi(expText)
	k, n := len(digits), e+1
	switch {
	case k <= n && n <= 21:
		return sign + digits + strings.Repeat("0", n-k)
	case 0 < n && n <= 21:
		return sign + digits[:n] + "." + digits[n:]
	case -6 < n && n <= 0:
		return sign + "0." + strings.Repeat("0", -n) + digits
	}
	expSign := "+"
	if n-1 < 0 {
		expSign = "-"
	}
	abs := n - 1
	if abs < 0 {
		abs = -abs
	}
	if k == 1 {
		return sign + digits + "e" + expSign + strconv.Itoa(abs)
	}
	return sign + digits[:1] + "." + digits[1:] + "e" + expSign + strconv.Itoa(abs)
}

const hexDigits = "0123456789abcdef"

func writeJSString(b *strings.Builder, s string) {
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"':
			b.WriteString(`\"`)
		case r == '\\':
			b.WriteString(`\\`)
		case r == '\b':
			b.WriteString(`\b`)
		case r == '\f':
			b.WriteString(`\f`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r < 0x20:
			b.WriteString(`\u00`)
			b.WriteByte(hexDigits[r>>4])
			b.WriteByte(hexDigits[r&0xf])
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
}

// Stringify equivale a JSON.stringify(value).
func Stringify(v *Value) string {
	var b strings.Builder
	writeValue(&b, v, "", "")
	return b.String()
}

// StringifyIndent equivale a JSON.stringify(value, null, indent) con sangría de texto.
func StringifyIndent(v *Value, indent string) string {
	var b strings.Builder
	writeValue(&b, v, indent, "")
	return b.String()
}

func writeValue(b *strings.Builder, n *Value, indent, current string) {
	switch n.Kind {
	case Null:
		b.WriteString("null")
	case Bool:
		b.WriteString(strconv.FormatBool(n.B))
	case Number:
		if math.IsInf(n.Num, 0) || math.IsNaN(n.Num) {
			b.WriteString("null")
		} else {
			b.WriteString(FormatNumber(n.Num))
		}
	case String:
		writeJSString(b, n.Str)
	case Array:
		if len(n.Arr) == 0 {
			b.WriteString("[]")
			return
		}
		b.WriteByte('[')
		inner := current + indent
		for i, child := range n.Arr {
			if i > 0 {
				b.WriteByte(',')
			}
			newline(b, indent, inner)
			writeValue(b, child, indent, inner)
		}
		newline(b, indent, current)
		b.WriteByte(']')
	case Object:
		if len(n.Keys) == 0 {
			b.WriteString("{}")
			return
		}
		b.WriteByte('{')
		inner := current + indent
		for i, key := range n.Keys {
			if i > 0 {
				b.WriteByte(',')
			}
			newline(b, indent, inner)
			writeJSString(b, key)
			b.WriteByte(':')
			if indent != "" {
				b.WriteByte(' ')
			}
			writeValue(b, n.Vals[key], indent, inner)
		}
		newline(b, indent, current)
		b.WriteByte('}')
	}
}

func newline(b *strings.Builder, indent, prefix string) {
	if indent == "" {
		return
	}
	b.WriteByte('\n')
	b.WriteString(prefix)
}

// Canonical serializa sin espacios y con las claves ordenadas, para comparar y persistir
// registros sin depender del orden en que llegaron.
func Canonical(v *Value) string {
	var b strings.Builder
	writeCanonical(&b, v)
	return b.String()
}

func writeCanonical(b *strings.Builder, v *Value) {
	switch {
	case v == nil:
		b.WriteString("null")
	case v.Kind == Array:
		b.WriteByte('[')
		for i, item := range v.Arr {
			if i > 0 {
				b.WriteByte(',')
			}
			writeCanonical(b, item)
		}
		b.WriteByte(']')
	case v.Kind == Object:
		keys := slices.Clone(v.Keys)
		slices.SortFunc(keys, CompareUTF16)
		b.WriteByte('{')
		for i, key := range keys {
			if i > 0 {
				b.WriteByte(',')
			}
			writeJSString(b, key)
			b.WriteByte(':')
			writeCanonical(b, v.Vals[key])
		}
		b.WriteByte('}')
	default:
		b.WriteString(Stringify(v))
	}
}
