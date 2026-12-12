package catalog

import (
	"strings"
	"unicode"
)

// SplitList parte por espacios o comas, como /[\s,]+/, y descarta los vacíos.
func SplitList(value string) []string {
	return strings.FieldsFunc(value, func(r rune) bool {
		return r == ',' || r == 0xFEFF || (r != 0x85 && unicode.IsSpace(r)) || unicode.Is(unicode.Zs, r)
	})
}
