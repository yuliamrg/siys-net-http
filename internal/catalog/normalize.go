package catalog

import (
	"strings"
	"unicode"
)

// decompositions mapea letras latinas acentuadas a su letra base (la parte que sobrevive a
// la normalización NFD seguida de quitar las marcas U+0300 a U+036F. No se usa golang.org/x/text para no
// añadir dependencias; la tabla cubre Latin-1, Latin Extendido-A y las vocales con cuerno.
var decompositions = func() map[rune]rune {
	table := map[string]string{
		"a": "àáâãäåāăąǎǟǡǻȁȃȧ",
		"c": "çćĉċč",
		"d": "ď",
		"e": "èéêëēĕėęěȅȇȩ",
		"g": "ĝğġģǧǵ",
		"h": "ĥȟ",
		"i": "ìíîïĩīĭįǐȉȋ",
		"j": "ĵǰ",
		"k": "ķǩ",
		"l": "ĺļľ",
		"n": "ñńņňǹ",
		"o": "òóôõöōŏőơǒǫȍȏȯ",
		"r": "ŕŗřȑȓ",
		"s": "śŝşšș",
		"t": "ţťț",
		"u": "ùúûüũūŭůűųưǔǖǘǚǜȕȗ",
		"w": "ŵ",
		"y": "ýÿŷȳ",
		"z": "źżž",
	}
	out := map[rune]rune{}
	for base, variants := range table {
		b := []rune(base)[0]
		for _, v := range variants {
			out[v] = b
			out[unicode.ToUpper(v)] = b
		}
	}
	out['İ'] = 'i'
	out['Ÿ'] = 'y'
	return out
}()

// JSTrim equivale a String.prototype.trim (espacios Unicode, terminadores de línea y BOM).
func JSTrim(s string) string {
	return strings.TrimFunc(s, func(r rune) bool {
		if r == 0x85 { // NEL no cuenta como espacio en JS
			return false
		}
		return unicode.IsSpace(r) || r == 0xFEFF || r == 0x2028 || r == 0x2029 || unicode.Is(unicode.Zs, r)
	})
}

// NormalizeText replica NormalizeText de src/cache.ts.
func NormalizeText(value string) string {
	var b strings.Builder
	for _, r := range value {
		if r >= 0x300 && r <= 0x36f {
			continue
		}
		if base, ok := decompositions[r]; ok {
			r = base
		}
		b.WriteRune(r)
	}
	return JSTrim(strings.ToLower(b.String()))
}
