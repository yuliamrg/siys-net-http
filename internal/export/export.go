package export

import (
	"os"
	"path/filepath"

	"github.com/yuliamrg/siys-net-http/internal/catalog"
	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

// Rows replica exportRows: crea la carpeta destino y escribe las filas en el formato pedido.
// Los errores de disco son de categoría io.
func Rows(rows []*jsvalue.Value, format catalog.Format, file string) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return clierr.Newf(clierr.IO, "local_io", "No fue posible crear la carpeta de %s.", file)
	}
	var err error
	switch format {
	case catalog.JSON:
		err = os.WriteFile(file, []byte(jsvalue.StringifyIndent(jsvalue.NewArray(rows...), "  ")+"\n"), 0o644)
	case catalog.CSV:
		err = os.WriteFile(file, encodeCSV(rows), 0o644)
	default:
		err = writeXLSX(rows, file)
	}
	if err != nil {
		return clierr.Newf(clierr.IO, "local_io", "No fue posible escribir %s.", file)
	}
	return nil
}
