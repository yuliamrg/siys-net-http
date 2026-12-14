package presentation

import (
	"fmt"
	"io"

	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

// printJSON escribe un resumen como console.log(JSON.stringify(value, null, 2)).
func printJSON(w io.Writer, value *jsvalue.Value) {
	fmt.Fprintln(w, jsvalue.StringifyIndent(value, "  "))
}

// OrderInspection presenta el resultado de `order inspect`.
func OrderInspection(w io.Writer, code string, maintenances int, output string, asJSON bool) {
	if asJSON {
		printJSON(w, jsvalue.Build(
			jsvalue.E("code", jsvalue.NewString(code)),
			jsvalue.E("maintenances", jsvalue.NewNumber(float64(maintenances))),
			jsvalue.E("output", jsvalue.NewString(output)),
		))
		return
	}
	fmt.Fprintf(w, "Inspeccionada la orden %s: %d mantenimientos en %s\n", code, maintenances, output)
}

// QuoteSummary es el resumen de `quote inspect`.
type QuoteSummary struct {
	Code          string
	QuoteID       string
	Items         int
	BillableItems int
	Subtotal      *float64
	Total         *float64
	Warnings      int
	Output        string
}

// QuoteInspection presenta el resultado de `quote inspect`.
func QuoteInspection(w io.Writer, s QuoteSummary, asJSON bool) {
	if asJSON {
		printJSON(w, jsvalue.Build(
			jsvalue.E("code", jsvalue.NewString(s.Code)),
			jsvalue.E("quoteId", jsvalue.NewString(s.QuoteID)),
			jsvalue.E("items", jsvalue.NewNumber(float64(s.Items))),
			jsvalue.E("billableItems", jsvalue.NewNumber(float64(s.BillableItems))),
			jsvalue.E("subtotal", jsvalue.Num(s.Subtotal)),
			jsvalue.E("total", jsvalue.Num(s.Total)),
			jsvalue.E("warnings", jsvalue.NewNumber(float64(s.Warnings))),
			jsvalue.E("output", jsvalue.NewString(s.Output)),
		))
		return
	}
	fmt.Fprintf(w, "Inspeccionada la cotizacion %s: %d lineas cobrables, subtotal %s, total %s. Archivo: %s\n",
		s.Code, s.BillableItems, amount(s.Subtotal), amount(s.Total), s.Output)
}

// amount es `value ?? 'no calculado'` con el formato numérico de JavaScript.
func amount(value *float64) string {
	if value == nil {
		return "no calculado"
	}
	return jsvalue.FormatNumber(*value)
}

// JSONObject imprime un resumen de las órdenes de imágenes (siempre en JSON).
func JSONObject(w io.Writer, entries ...jsvalue.Entry) {
	printJSON(w, jsvalue.Build(entries...))
}
