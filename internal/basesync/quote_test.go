package basesync

import (
	"testing"

	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

func price(t *testing.T, raw string) (map[string]any, []Source, []string) {
	t.Helper()
	quote, err := jsvalue.Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	header, items, warnings := PriceQuote(quote)
	return header.Derived, items, warnings
}

// Los importes reproducen los de cotizaciones emitidas por SIYS, que las muestra sin decimales.
func TestPriceQuoteMatchesIssuedQuotes(t *testing.T) {
	// 390 lb a 38500/0,6: multiplicar el unitario ya redondeado daría 25025001,30.
	derived, items, warnings := price(t, `{"anio":2026,"fecha":"2026-05-22T00:00:00Z","iva":19,"descuento":0,"articulos":[
		{"tipo":null,"descripcion":"Chiller"},
		{"tipo":1,"cantidad":390,"unidad":"Lb","factorVenta":60,"materiales":{"valor":38500},"equipos":{"valor":0}}]}`)
	if len(warnings) != 0 || len(items) != 2 {
		t.Fatalf("avisos %v, items %d", warnings, len(items))
	}
	line := items[1].Derived
	if items[0].Derived["item_total_linea"] != nil || line["item_posicion"] != int64(1) ||
		line["item_costo_unitario_base"] != 38500.0 || line["item_precio_unitario"] != 64166.67 || line["item_total_linea"] != 25025000.0 {
		t.Errorf("items inesperados: %v / %v", items[0].Derived, line)
	}
	if derived["quote_subtotal"] != 25025000.0 || derived["quote_valor_total"] != 29779750.0 || derived["quote_anio"] != int64(2026) {
		t.Errorf("cabecera inesperada: %v", derived)
	}

	// Tres líneas: el PDF muestra 968.333 y 1.152.316.
	derived, _, _ = price(t, `{"anio":2026,"iva":19,"descuento":0,"articulos":[
		{"tipo":1,"cantidad":1,"unidad":"UND","factorVenta":60,"materiales":{"valor":126000}},
		{"tipo":1,"cantidad":1,"unidad":"UND","factorVenta":60,"materiales":{"valor":340000}},
		{"tipo":1,"cantidad":1,"unidad":"UND","factorVenta":60,"materiales":{"valor":115000}}]}`)
	if derived["quote_subtotal"] != 968333.33 || derived["quote_valor_total"] != 1152316.67 {
		t.Errorf("importes inesperados: %v", derived)
	}
}

func TestPriceQuoteAppliesDiscountBeforeVAT(t *testing.T) {
	const line = `"anio":2026,"articulos":[{"tipo":1,"cantidad":1,"unidad":"GLB","factorVenta":50,"contratista":{"valor":500}}]`
	derived, _, _ := price(t, `{"iva":19,"descuento":10,`+line+`}`)
	if derived["quote_subtotal"] != 1000.0 || derived["quote_valor_total"] != 1071.0 {
		t.Errorf("descuento mal aplicado: %v", derived)
	}
	derived, _, warnings := price(t, `{"iva":19,"descuento":null,`+line+`}`)
	if derived["quote_valor_total"] != 1190.0 || len(warnings) != 1 {
		t.Errorf("sin descuento debe calcular con 0 y avisar: %v %v", derived, warnings)
	}
	derived, _, warnings = price(t, `{"descuento":0,`+line+`}`)
	if derived["quote_subtotal"] != 1000.0 || derived["quote_valor_total"] != nil || len(warnings) != 1 {
		t.Errorf("sin IVA no hay total: %v %v", derived, warnings)
	}
}

func TestPriceQuoteNeverInventsAMissingAmount(t *testing.T) {
	derived, items, warnings := price(t, `{"anio":2025,"fecha":"2026-01-01T02:00:00Z","iva":19,"descuento":0,"articulos":[
		{"tipo":1,"cantidad":1,"unidad":"UND","factorVenta":60,"materiales":{"valor":600}},
		null,
		{"tipo":1,"cantidad":2,"unidad":"UND","factorVenta":0,"materiales":{"valor":600}}]}`)
	if derived["quote_subtotal"] != nil || derived["quote_valor_total"] != nil || derived["quote_anio"] != int64(2025) || len(warnings) != 2 {
		t.Errorf("cabecera inesperada: %v %v", derived, warnings)
	}
	if len(items) != 2 || items[0].Derived["item_total_linea"] != 1000.0 || items[1].Derived["item_total_linea"] != nil || items[1].Derived["item_posicion"] != int64(2) {
		t.Errorf("items inesperados: %v", items)
	}
	if derived, _, warnings := price(t, `{"anio":2026,"iva":19,"descuento":0,"articulos":[]}`); derived["quote_subtotal"] != nil || len(warnings) != 1 {
		t.Errorf("sin articulos no hay valor: %v %v", derived, warnings)
	}
}
