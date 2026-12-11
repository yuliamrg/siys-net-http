package equipment

import (
	"strings"
	"unicode"
)

var accents = func() map[rune]rune {
	table := map[rune]string{
		'a': "àáâãäåāăą",
		'c': "çćĉċč",
		'e': "èéêëēĕėęě",
		'i': "ìíîïĩīĭįı",
		'n': "ñńņň",
		'o': "òóôõöøōŏő",
		'u': "ùúûüũūŭůűų",
		'y': "ýÿ",
		's': "śŝşš",
		'z': "źżž",
	}
	out := map[rune]rune{}
	for base, variants := range table {
		for _, v := range variants {
			out[v] = base
			out[unicode.ToUpper(v)] = base
		}
	}
	return out
}()

// Fold normaliza un nombre para compararlo: sin mayúsculas, sin acentos, con los espacios
// internos colapsados y sin espacios, guiones ni guiones bajos en los extremos.
func Fold(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if r >= 0x300 && r <= 0x36f {
			continue
		}
		if base, ok := accents[r]; ok {
			r = base
		}
		b.WriteRune(r)
	}
	return strings.Trim(strings.Join(strings.Fields(b.String()), " "), " -_")
}

// CatalogKey es una comparación más laxa para catálogos (tipos, subtipos, refrigerantes):
// además de Fold, ignora espacios, guiones y guiones bajos internos, para que «R-410A»
// coincida con «R410A» y «Mini Split» con «MiniSplit». Una coincidencia múltiple sigue
// siendo un error de ambigüedad en resolveByName.
func CatalogKey(s string) string {
	return strings.NewReplacer(" ", "", "-", "", "_", "").Replace(Fold(s))
}
