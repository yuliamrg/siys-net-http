package siysapi

import (
	"context"
	"strings"
)

// Reader es lo que los casos de uso de lectura necesitan de SIYS: el cuerpo JSON de un GET.
// *Client lo implementa y archiva cada lectura en la caché local.
type Reader interface {
	GetRaw(ctx context.Context, path string) ([]byte, error)
}

var _ Reader = (*Client)(nil)

// EncodeURIComponent replica encodeURIComponent de JavaScript: deja sin escapar letras,
// dígitos y -_.!~*'() y escapa el resto en UTF-8.
func EncodeURIComponent(s string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9',
			strings.IndexByte("-_.!~*'()", c) >= 0:
			b.WriteByte(c)
		default:
			b.WriteByte('%')
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&15])
		}
	}
	return b.String()
}
