package export

import (
	"strings"

	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

// csvText es String(value) para un valor escalar; null y ausente quedan vacíos.
func csvText(value *jsvalue.Value) string {
	if value == nil {
		return ""
	}
	switch value.Kind {
	case jsvalue.String:
		return value.Str
	case jsvalue.Number:
		return jsvalue.FormatNumber(value.Num)
	case jsvalue.Bool:
		if value.B {
			return "true"
		}
		return "false"
	}
	return ""
}

func csvCell(text string) string {
	if strings.ContainsAny(text, "\",\r\n") {
		return `"` + strings.ReplaceAll(text, `"`, `""`) + `"`
	}
	return text
}

// encodeCSV produce BOM, líneas separadas por CRLF y CRLF final.
func encodeCSV(rows []*jsvalue.Value) []byte {
	flatRows, columns := flattenRows(rows)
	header := make([]string, len(columns))
	for i, column := range columns {
		header[i] = csvCell(column)
	}
	lines := []string{strings.Join(header, ",")}
	for _, row := range flatRows {
		cells := make([]string, len(columns))
		for i, column := range columns {
			cells[i] = csvCell(csvText(row[column]))
		}
		lines = append(lines, strings.Join(cells, ","))
	}
	bom := []byte{0xEF, 0xBB, 0xBF}
	return append(bom, []byte(strings.Join(lines, "\r\n")+"\r\n")...)
}
