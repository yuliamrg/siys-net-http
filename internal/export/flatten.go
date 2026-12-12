// Package export escribe filas en JSON, CSV y XLSX con los mismos bytes que la versión
// TypeScript (src/exporters.ts).
package export

import (
	"sort"

	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

// flat es una fila aplanada: claves punteadas y valores escalares.
type flat map[string]*jsvalue.Value

// flatten replica flatten de src/exporters.ts: los objetos se aplanan con claves punteadas,
// los arreglos se guardan como su JSON compacto y null queda null.
func flatten(value *jsvalue.Value, prefix string, out flat) {
	key := prefix
	if key == "" {
		key = "value"
	}
	switch value.Kind {
	case jsvalue.Null:
		out[key] = value
	case jsvalue.Array:
		out[key] = jsvalue.NewString(jsvalue.Stringify(value))
	case jsvalue.Object:
		for _, name := range value.Keys {
			child := name
			if prefix != "" {
				child = prefix + "." + name
			}
			flatten(value.Vals[name], child, out)
		}
	default:
		out[key] = value
	}
}

// flattenRows aplana cada fila y devuelve las columnas: la unión de claves, ordenada como
// Array.prototype.sort (unidades UTF-16), o `_empty` si no hay ninguna.
func flattenRows(rows []*jsvalue.Value) ([]flat, []string) {
	flatRows := make([]flat, len(rows))
	seen := map[string]bool{}
	var columns []string
	for i, row := range rows {
		flatRows[i] = flat{}
		flatten(row, "", flatRows[i])
		for key := range flatRows[i] {
			if !seen[key] {
				seen[key] = true
				columns = append(columns, key)
			}
		}
	}
	if len(columns) == 0 {
		return flatRows, []string{"_empty"}
	}
	sort.Slice(columns, func(i, j int) bool { return jsvalue.CompareUTF16(columns[i], columns[j]) < 0 })
	return flatRows, columns
}
