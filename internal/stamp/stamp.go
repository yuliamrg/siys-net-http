// Package stamp da el sello de fecha de los nombres de archivo (timestamp() de src/utils.ts).
package stamp

import (
	"strings"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/catalog"
)

// Of es la hora en ISO 8601 UTC con «:» y «.» reemplazados por «-».
func Of(now time.Time) string {
	return strings.NewReplacer(":", "-", ".", "-").Replace(catalog.FormatISO(now))
}
