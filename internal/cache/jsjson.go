package cache

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
)

// Este archivo reproduce JSON.parse / JSON.stringify de JavaScript lo bastante bien para que
// el archivo de lecturas escrito por Go sea idéntico, byte a byte, al de TypeScript: orden de
// claves (las claves índice de arreglo primero y ascendentes, luego orden de inserción),
// formato de números y escapes de cadenas.

type nodeKind int

const (
	kindNull nodeKind = iota
	kindBool
	kindNumber
	kindString
	kindArray
	kindObject
)

type node struct {
	kind nodeKind
	b    bool
	num  float64
	str  string
	arr  []*node
	keys []string
	vals map[string]*node
}

func stringNode(s string) *node { return &node{kind: kindString, str: s} }

// parseJSON interpreta un documento JSON completo.
func parseJSON(data []byte) (*node, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	n, err := decodeNode(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("datos extra después del valor JSON")
	}
	return n, nil
}

func decodeNode(dec *json.Decoder) (*node, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch v := tok.(type) {
	case nil:
		return &node{kind: kindNull}, nil
	case bool:
		return &node{kind: kindBool, b: v}, nil
	case string:
		return stringNode(v), nil
	case json.Number:
		f, err := strconv.ParseFloat(string(v), 64)
		if err != nil && !math.IsInf(f, 0) {
			return nil, err
		}
		return &node{kind: kindNumber, num: f}, nil
	case json.Delim:
		if v == '[' {
			n := &node{kind: kindArray, arr: []*node{}}
			for dec.More() {
				child, err := decodeNode(dec)
				if err != nil {
					return nil, err
				}
				n.arr = append(n.arr, child)
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			return n, nil
		}
		n := &node{kind: kindObject, vals: map[string]*node{}}
		for dec.More() {
			keyTok, err := dec.Token()
			if err != nil {
				return nil, err
			}
			key, _ := keyTok.(string)
			child, err := decodeNode(dec)
			if err != nil {
				return nil, err
			}
			if _, seen := n.vals[key]; !seen {
				n.keys = append(n.keys, key)
			}
			n.vals[key] = child // JSON.parse: la última duplicada gana, en la posición de la primera
		}
		if _, err := dec.Token(); err != nil {
			return nil, err
		}
		n.keys = jsKeyOrder(n.keys)
		return n, nil
	}
	return nil, errors.New("token JSON inesperado")
}

// arrayIndex indica si key es un índice de arreglo canónico (0 a 2^32-2).
func arrayIndex(key string) (uint64, bool) {
	if key == "" || len(key) > 10 || (len(key) > 1 && key[0] == '0') {
		return 0, false
	}
	n, err := strconv.ParseUint(key, 10, 64)
	if err != nil || n > 4294967294 {
		return 0, false
	}
	return n, true
}

// jsKeyOrder ordena como Object.keys: índices ascendentes y luego el resto en inserción.
func jsKeyOrder(keys []string) []string {
	var indexes, rest []string
	for _, k := range keys {
		if _, ok := arrayIndex(k); ok {
			indexes = append(indexes, k)
		} else {
			rest = append(rest, k)
		}
	}
	if len(indexes) == 0 {
		return keys
	}
	sort.Slice(indexes, func(i, j int) bool {
		a, _ := arrayIndex(indexes[i])
		b, _ := arrayIndex(indexes[j])
		return a < b
	})
	return append(indexes, rest...)
}

// compareUTF16 ordena cadenas por unidades de código UTF-16, como Array.prototype.sort.
func compareUTF16(a, b string) int {
	ua, ub := utf16.Encode([]rune(a)), utf16.Encode([]rune(b))
	for i := 0; i < len(ua) && i < len(ub); i++ {
		if ua[i] != ub[i] {
			if ua[i] < ub[i] {
				return -1
			}
			return 1
		}
	}
	return len(ua) - len(ub)
}

// jsNumber formatea como Number.prototype.toString (JSON.stringify usa lo mismo).
func jsNumber(f float64) string {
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

// stringify equivale a JSON.stringify(value) sin sangría.
func stringify(n *node) string {
	var b strings.Builder
	writeNode(&b, n)
	return b.String()
}

func writeNode(b *strings.Builder, n *node) {
	switch n.kind {
	case kindNull:
		b.WriteString("null")
	case kindBool:
		b.WriteString(strconv.FormatBool(n.b))
	case kindNumber:
		if math.IsInf(n.num, 0) || math.IsNaN(n.num) {
			b.WriteString("null")
		} else {
			b.WriteString(jsNumber(n.num))
		}
	case kindString:
		writeJSString(b, n.str)
	case kindArray:
		b.WriteByte('[')
		for i, child := range n.arr {
			if i > 0 {
				b.WriteByte(',')
			}
			writeNode(b, child)
		}
		b.WriteByte(']')
	case kindObject:
		b.WriteByte('{')
		for i, key := range n.keys {
			if i > 0 {
				b.WriteByte(',')
			}
			writeJSString(b, key)
			b.WriteByte(':')
			writeNode(b, n.vals[key])
		}
		b.WriteByte('}')
	}
}

// newObject crea un objeto con las claves en el orden JS que corresponde.
func newObject(keys []string, vals map[string]*node) *node {
	return &node{kind: kindObject, keys: jsKeyOrder(keys), vals: vals}
}
