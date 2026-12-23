package basesync

import (
	"math/big"
	"regexp"
	"strconv"

	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

// costCategories son los componentes de costo de un artículo de cotización.
var costCategories = [...]string{"equipos", "materiales", "contratista", "mano_de_obra", "transporte", "viaticos"}

var (
	hundred  = big.NewRat(100, 1)
	yearText = regexp.MustCompile(`^(\d{4})-\d{2}-\d{2}`)
)

// HasArticles indica si la cotización trae sus artículos completos; si no, hay que leer el
// detalle.
func HasArticles(quote *jsvalue.Value) bool {
	articles := quote.Get("articulos")
	if articles == nil || articles.Kind != jsvalue.Array || len(articles.Arr) == 0 {
		return false
	}
	for _, article := range articles.Arr {
		if article.Kind != jsvalue.Null && !article.IsObject() {
			return false
		}
	}
	return true
}

// PriceQuote calcula los importes de una cotización y de cada artículo como lo hace la
// interfaz de SIYS, que no los envía: sin redondear pasos intermedios. Devuelve la fuente de
// la cabecera, las de los artículos y los avisos sobre datos que faltan.
func PriceQuote(quote *jsvalue.Value) (Source, []Source, []string) {
	var warnings []string
	var items []Source
	subtotal, lines, priced := new(big.Rat), 0, true
	if articles := quote.Get("articulos"); articles != nil && articles.Kind == jsvalue.Array {
		for position, article := range articles.Arr {
			if !article.IsObject() || len(article.Keys) == 0 {
				continue // un artículo vacío no genera fila, pero consume su posición
			}
			derived := map[string]any{
				"item_posicion": int64(position), "item_costo_unitario_base": nil, "item_precio_unitario": nil, "item_total_linea": nil,
			}
			cost := baseCost(article)
			derived["item_costo_unitario_base"] = money(cost)
			if isLine(article) {
				lines++
				unit, total := linePrice(article, cost)
				derived["item_precio_unitario"], derived["item_total_linea"] = money(unit), money(total)
				if total == nil {
					priced = false
				} else {
					subtotal.Add(subtotal, total)
				}
			}
			items = append(items, Source{Record: article, Parent: quote, Derived: derived})
		}
	}

	header := Source{Record: quote, Derived: map[string]any{"quote_subtotal": nil, "quote_valor_total": nil}}
	switch {
	case lines == 0:
		warnings = append(warnings, "sin articulos cobrables: queda sin valor")
	case !priced:
		warnings = append(warnings, "un articulo no trae costo, factor de venta o cantidad: queda sin valor")
	default:
		header.Derived["quote_subtotal"] = money(subtotal)
		vat := decimal(quote.Get("iva"))
		discount := decimal(quote.Get("descuento"))
		if discount == nil {
			discount = new(big.Rat)
			warnings = append(warnings, "SIYS no informa descuento: se calculo con 0 %")
		}
		if vat == nil {
			warnings = append(warnings, "SIYS no informa IVA: queda sin valor total")
			break
		}
		total := new(big.Rat).Mul(subtotal, percent(new(big.Rat).Sub(hundred, discount)))
		header.Derived["quote_valor_total"] = money(total.Mul(total, percent(new(big.Rat).Add(hundred, vat))))
	}
	year, warning := quoteYear(quote)
	header.Derived["quote_anio"] = year
	if warning != "" {
		warnings = append(warnings, warning)
	}
	return header, items, warnings
}

func isLine(article *jsvalue.Value) bool {
	if kind := decimal(article.Get("tipo")); kind != nil && kind.Cmp(big.NewRat(1, 1)) == 0 {
		return true
	}
	present := func(key string) bool { v := article.Get(key); return v != nil && v.Kind != jsvalue.Null }
	return present("cantidad") && present("unidad")
}

// baseCost suma los componentes de costo informados; nil si no hay ninguno.
func baseCost(article *jsvalue.Value) *big.Rat {
	var sum *big.Rat
	for _, category := range costCategories {
		if value := decimal(article.Get(category).Get("valor")); value != nil {
			if sum == nil {
				sum = new(big.Rat)
			}
			sum.Add(sum, value)
		}
	}
	return sum
}

// linePrice devuelve el precio unitario y el total exactos de una línea, o nil si falta un dato.
func linePrice(article *jsvalue.Value, cost *big.Rat) (unit, total *big.Rat) {
	factor, quantity := decimal(article.Get("factorVenta")), decimal(article.Get("cantidad"))
	if cost == nil || factor == nil || factor.Sign() <= 0 {
		return nil, nil
	}
	unit = new(big.Rat).Quo(cost, percent(factor))
	if quantity != nil {
		total = new(big.Rat).Mul(unit, quantity)
	}
	return unit, total
}

func quoteYear(quote *jsvalue.Value) (any, string) {
	native, _, _ := convert("integer_native", quote.Get("anio"))
	var dated any
	if date := quote.Get("fecha"); date != nil && date.Kind == jsvalue.String {
		if match := yearText.FindStringSubmatch(date.Str); match != nil {
			year, _ := strconv.ParseInt(match[1], 10, 64)
			dated = year
		}
	}
	switch {
	case native == nil && dated == nil:
		return nil, "sin anio ni fecha legible"
	case native == nil:
		return dated, ""
	case dated != nil && native != dated:
		return native, "el anio de SIYS no coincide con la fecha: se conserva el de SIYS"
	}
	return native, ""
}

// decimal interpreta un número nativo sin perder precisión decimal; nil si no lo es.
func decimal(v *jsvalue.Value) *big.Rat {
	number, _, err := convert("number_decimal", v)
	if number == nil || err != nil {
		return nil
	}
	value, _ := new(big.Rat).SetString(strconv.FormatFloat(number.(float64), 'f', -1, 64))
	return value
}

func percent(value *big.Rat) *big.Rat { return new(big.Rat).Quo(value, hundred) }

// money redondea a dos decimales, mitad hacia arriba (lejos de cero), solo para guardar.
func money(value *big.Rat) any {
	if value == nil {
		return nil
	}
	rounded, _ := strconv.ParseFloat(value.FloatString(2), 64)
	return rounded
}
