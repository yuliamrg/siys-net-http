package quote

import "github.com/yuliamrg/siys-net-http/internal/jsvalue"

// Totals son los totales calculados de la cotización (QuoteTotals).
type Totals struct {
	Subtotal              *float64
	DiscountRate          *float64
	DiscountRateUsed      float64
	DiscountAmount        *float64
	SubtotalAfterDiscount *float64
	VATRate               *float64
	VATAmount             *float64
	Total                 *float64
	Warnings              []string
}

func buildTotals(raw *jsvalue.Value, items []Item) Totals {
	var lines []Item
	for _, item := range items {
		if item.Kind == "line" {
			lines = append(lines, item)
		}
	}
	var warnings []string
	allPriced, anyUnpriced := len(lines) > 0, false
	sum := 0.0
	for _, line := range lines {
		if line.LineTotal == nil {
			allPriced, anyUnpriced = false, true
			continue
		}
		sum += *line.LineTotal
	}
	t := Totals{}
	if allPriced {
		t.Subtotal = ptr(roundMoney(sum))
	}
	if anyUnpriced {
		warnings = append(warnings, "Hay lineas cobrables sin factorVenta, costo base o cantidad suficiente para calcular su total.")
	}

	t.DiscountRate = asNumber(raw.Get("descuento"))
	if t.DiscountRate != nil {
		t.DiscountRateUsed = *t.DiscountRate
	} else {
		warnings = append(warnings, "descuento no informado; se uso 0 % para completar el calculo.")
	}
	if t.Subtotal != nil {
		t.DiscountAmount = ptr(roundMoney(*t.Subtotal * (t.DiscountRateUsed / 100)))
		t.SubtotalAfterDiscount = ptr(roundMoney(*t.Subtotal - *t.DiscountAmount))
	}
	t.VATRate = asNumber(raw.Get("iva"))
	if t.VATRate == nil {
		warnings = append(warnings, "IVA no informado; no se calculo el total final.")
	}
	if t.SubtotalAfterDiscount != nil && t.VATRate != nil {
		t.VATAmount = ptr(roundMoney(*t.SubtotalAfterDiscount * (*t.VATRate / 100)))
		t.Total = ptr(roundMoney(*t.SubtotalAfterDiscount + *t.VATAmount))
	}
	t.Warnings = warnings
	return t
}
