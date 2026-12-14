package quote

import "github.com/yuliamrg/siys-net-http/internal/jsvalue"

func (c Component) value() *jsvalue.Value {
	rows := make([]*jsvalue.Value, len(c.Breakdown))
	for i, row := range c.Breakdown {
		rows[i] = jsvalue.Build(
			jsvalue.E("item", jsvalue.Str(row.Item)),
			jsvalue.E("value", jsvalue.Num(row.Value)),
			jsvalue.E("raw", row.Raw),
		)
	}
	return jsvalue.Build(jsvalue.E("value", jsvalue.Num(c.Value)), jsvalue.E("breakdown", jsvalue.NewArray(rows...)))
}

func (i Item) value() *jsvalue.Value {
	costs := jsvalue.EmptyObject()
	for index, category := range costCategories {
		costs.Set(category, i.Costs[index].value())
	}
	return jsvalue.Build(
		jsvalue.E("index", jsvalue.NewNumber(float64(i.Index))),
		jsvalue.E("kind", jsvalue.NewString(i.Kind)),
		jsvalue.E("type", jsvalue.Num(i.Type)),
		jsvalue.E("description", jsvalue.Str(i.Description)),
		jsvalue.E("unit", jsvalue.Str(i.Unit)),
		jsvalue.E("quantity", jsvalue.Num(i.Quantity)),
		jsvalue.E("factorVenta", jsvalue.Num(i.FactorVenta)),
		jsvalue.E("costs", costs),
		jsvalue.E("baseCostPerUnit", jsvalue.Num(i.BaseCostPerUnit)),
		jsvalue.E("baseCostTotal", jsvalue.Num(i.BaseCostTotal)),
		jsvalue.E("unitPrice", jsvalue.Num(i.UnitPrice)),
		jsvalue.E("lineTotal", jsvalue.Num(i.LineTotal)),
	)
}

func (t Totals) value() *jsvalue.Value {
	return jsvalue.Build(
		jsvalue.E("subtotal", jsvalue.Num(t.Subtotal)),
		jsvalue.E("discountRate", jsvalue.Num(t.DiscountRate)),
		jsvalue.E("discountRateUsed", jsvalue.NewNumber(t.DiscountRateUsed)),
		jsvalue.E("discountAmount", jsvalue.Num(t.DiscountAmount)),
		jsvalue.E("subtotalAfterDiscount", jsvalue.Num(t.SubtotalAfterDiscount)),
		jsvalue.E("vatRate", jsvalue.Num(t.VATRate)),
		jsvalue.E("vatAmount", jsvalue.Num(t.VATAmount)),
		jsvalue.E("total", jsvalue.Num(t.Total)),
		jsvalue.E("warnings", jsvalue.Strings(t.Warnings)),
	)
}
