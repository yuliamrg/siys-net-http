package quote

import (
	"strconv"

	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
	"github.com/yuliamrg/siys-net-http/internal/security"
)

// costCategories son las categorías de costo de un artículo, en el orden del snapshot.
var costCategories = [...]string{"equipos", "materiales", "contratista", "mano_de_obra", "transporte", "viaticos"}

// BreakdownItem es una fila de desglose de un costo.
type BreakdownItem struct {
	Item  *string
	Value *float64
	Raw   *jsvalue.Value // fila saneada
}

// Component es el valor de una categoría de costo y su desglose.
type Component struct {
	Value     *float64
	Breakdown []BreakdownItem
}

// Item es un artículo de la cotización: un grupo o una línea cobrable.
type Item struct {
	Index           int
	Kind            string // "group" o "line"
	Type            *float64
	Description     *string
	Unit            *string
	Quantity        *float64
	FactorVenta     *float64
	Costs           [len(costCategories)]Component
	BaseCostPerUnit *float64
	BaseCostTotal   *float64
	UnitPrice       *float64
	LineTotal       *float64
}

// sanitized es sanitizedRecord: el valor pasa por redact().
func sanitized(value *jsvalue.Value) *jsvalue.Value { return security.RedactValue(value) }

func buildBreakdown(value *jsvalue.Value) []BreakdownItem {
	if value == nil || value.Kind != jsvalue.Array {
		return nil
	}
	var out []BreakdownItem
	for _, entry := range value.Arr {
		if entry.Kind != jsvalue.Object || len(entry.Keys) == 0 {
			continue
		}
		out = append(out, BreakdownItem{
			Item:  asString(entry.Get("item")),
			Value: asNumber(coalesce(entry.Get("valor"), entry.Get("value"))),
			Raw:   sanitized(entry),
		})
	}
	return out
}

func buildCosts(article *jsvalue.Value) [len(costCategories)]Component {
	var costs [len(costCategories)]Component
	for i, category := range costCategories {
		source := asObject(article.Get(category))
		costs[i] = Component{Value: asNumber(source.Get("valor")), Breakdown: buildBreakdown(source.Get("desglose"))}
	}
	return costs
}

func buildItems(rawArticles *jsvalue.Value) ([]Item, error) {
	if rawArticles == nil || rawArticles.Kind != jsvalue.Array {
		return nil, nil
	}
	items := make([]Item, len(rawArticles.Arr))
	for index, value := range rawArticles.Arr {
		article, err := asRecord(value, "articulo "+strconv.Itoa(index+1))
		if err != nil {
			return nil, err
		}
		items[index] = buildItem(index, article)
	}
	return items, nil
}

func buildItem(index int, article *jsvalue.Value) Item {
	costs := buildCosts(article)
	sum, count := 0.0, 0
	for _, cost := range costs {
		if cost.Value != nil {
			sum += *cost.Value
			count++
		}
	}
	var baseCostPerUnit *float64
	if count > 0 {
		baseCostPerUnit = ptr(roundMoney(sum))
	}
	quantity := asNumber(article.Get("cantidad"))
	factorVenta := asNumber(article.Get("factorVenta"))
	itemType := asNumber(article.Get("tipo"))
	unit := asString(article.Get("unidad"))
	isLine := (itemType != nil && *itemType == 1) || (quantity != nil && unit != nil)

	var unitPrice *float64
	if isLine && baseCostPerUnit != nil && factorVenta != nil && *factorVenta > 0 {
		unitPrice = ptr(roundMoney(*baseCostPerUnit / (*factorVenta / 100)))
	}
	item := Item{
		Index: index, Kind: "group", Type: itemType, Description: asString(article.Get("descripcion")),
		Unit: unit, Quantity: quantity, FactorVenta: factorVenta, Costs: costs,
		BaseCostPerUnit: baseCostPerUnit, UnitPrice: unitPrice,
	}
	if isLine {
		item.Kind = "line"
	}
	if baseCostPerUnit != nil && quantity != nil {
		item.BaseCostTotal = ptr(roundMoney(*baseCostPerUnit * *quantity))
	}
	if unitPrice != nil && quantity != nil {
		item.LineTotal = ptr(roundMoney(*unitPrice * *quantity))
	}
	return item
}
