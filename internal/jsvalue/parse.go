package jsvalue

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"sort"
	"strconv"
	"unicode/utf16"
)

// Parse interpreta un documento JSON completo (JSON.parse).
func Parse(data []byte) (*Value, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	n, err := decodeValue(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("datos extra después del valor JSON")
	}
	return n, nil
}

func decodeValue(dec *json.Decoder) (*Value, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch v := tok.(type) {
	case nil:
		return NewNull(), nil
	case bool:
		return NewBool(v), nil
	case string:
		return NewString(v), nil
	case json.Number:
		f, err := strconv.ParseFloat(string(v), 64)
		if err != nil && !math.IsInf(f, 0) {
			return nil, err
		}
		return NewNumber(f), nil
	case json.Delim:
		if v == '[' {
			n := NewArray()
			for dec.More() {
				child, err := decodeValue(dec)
				if err != nil {
					return nil, err
				}
				n.Arr = append(n.Arr, child)
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			return n, nil
		}
		n := EmptyObject()
		for dec.More() {
			keyTok, err := dec.Token()
			if err != nil {
				return nil, err
			}
			key, _ := keyTok.(string)
			child, err := decodeValue(dec)
			if err != nil {
				return nil, err
			}
			if _, seen := n.Vals[key]; !seen {
				n.Keys = append(n.Keys, key)
			}
			n.Vals[key] = child // JSON.parse: la última duplicada gana, en la posición de la primera
		}
		if _, err := dec.Token(); err != nil {
			return nil, err
		}
		n.Keys = KeyOrder(n.Keys)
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

// KeyOrder ordena como Object.keys: índices ascendentes y luego el resto en inserción.
func KeyOrder(keys []string) []string {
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

// CompareUTF16 ordena cadenas por unidades de código UTF-16, como Array.prototype.sort.
func CompareUTF16(a, b string) int {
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
