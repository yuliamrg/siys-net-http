package ordercreate

import (
	"strings"
	"unicode"
)

// baseLetters lleva cada letra acentuada a su letra base, igual que NFD sin las marcas
// U+0300 a U+036F para las lenguas que usa SIYS.
var baseLetters = func() map[rune]rune {
	table := map[rune]string{
		'a': "àáâãäåāăą",
		'c': "çćĉċč",
		'e': "èéêëēĕėęě",
		'i': "ìíîïĩīĭį",
		'n': "ñńņň",
		'o': "òóôõöōŏő",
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

// jsTrim replica String.prototype.trim.
func jsTrim(s string) string {
	return strings.TrimFunc(s, func(r rune) bool { return unicode.IsSpace(r) || r == '\uFEFF' })
}

// collapseSpaces replica replace(/\s+/g, ' '): cada tramo de espacios pasa a uno solo y no
// se recortan los extremos.
func collapseSpaces(s string) string {
	var b strings.Builder
	inSpace := false
	for _, r := range s {
		if unicode.IsSpace(r) || r == '\uFEFF' {
			if !inSpace {
				b.WriteByte(' ')
			}
			inSpace = true
			continue
		}
		inSpace = false
		b.WriteRune(r)
	}
	return b.String()
}

// normalizeName replica normalizeName de TypeScript: sin acentos ni mayúsculas, con los
// separadores simples (-, _ y /) como espacio y los espacios repetidos colapsados.
func normalizeName(value string) string {
	var b strings.Builder
	for _, r := range value {
		if r >= 0x300 && r <= 0x36f {
			continue
		}
		if base, ok := baseLetters[r]; ok {
			if unicode.IsUpper(r) {
				base = unicode.ToUpper(base)
			}
			r = base
		}
		b.WriteRune(r)
	}
	text := jsTrim(strings.ToLower(b.String()))
	var sep strings.Builder
	prevSep := false
	for _, r := range text {
		if r == '-' || r == '_' || r == '/' {
			if !prevSep {
				sep.WriteByte(' ')
			}
			prevSep = true
			continue
		}
		prevSep = false
		sep.WriteRune(r)
	}
	return collapseSpaces(sep.String())
}

// normalizeEquipmentName replica normalizeEquipmentName: además, # equivale a un espacio.
func normalizeEquipmentName(value string) string {
	return jsTrim(collapseSpaces(strings.ReplaceAll(normalizeName(value), "#", " ")))
}
