package quote

import (
	"strconv"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/catalog"
	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

// Source indica de dónde salió el detalle.
type Source struct {
	ListPath    string // vacío si se pidió por ID exacto
	DetailPath  string
	ListMatches int // solo con ListPath
}

func (s Source) value() *jsvalue.Value {
	entries := []jsvalue.Entry{}
	if s.ListPath != "" {
		entries = append(entries, jsvalue.E("listPath", jsvalue.NewString(s.ListPath)))
	}
	entries = append(entries, jsvalue.E("detailPath", jsvalue.NewString(s.DetailPath)))
	if s.ListPath != "" {
		entries = append(entries, jsvalue.E("listMatches", jsvalue.NewNumber(float64(s.ListMatches))))
	}
	return jsvalue.Build(entries...)
}

// Inspection es el resultado de inspeccionar una cotización (QuoteInspection, esquema 1.0).
type Inspection struct {
	Code     string
	QuoteID  string
	Items    []Item
	Totals   Totals
	Snapshot *jsvalue.Value // documento listo para escribir
}

// BillableItems cuenta las líneas cobrables.
func (i *Inspection) BillableItems() int {
	count := 0
	for _, item := range i.Items {
		if item.Kind == "line" {
			count++
		}
	}
	return count
}

func buildStatusHistory(value *jsvalue.Value) ([]*jsvalue.Value, error) {
	if value == nil || value.Kind != jsvalue.Array {
		return nil, nil
	}
	history := make([]*jsvalue.Value, len(value.Arr))
	for index, entry := range value.Arr {
		record, err := asRecord(entry, "estado historico "+strconv.Itoa(index+1))
		if err != nil {
			return nil, err
		}
		user, status := record.Get("usuario"), record.Get("estado")
		userObject, statusObject := asObject(user), asObject(status)
		history[index] = sanitized(jsvalue.Build(
			jsvalue.E("id", record.Get("_id")),
			jsvalue.E("userId", coalesce(userObject.Get("_id"), user)),
			jsvalue.E("userName", userObject.Get("name")),
			jsvalue.E("statusId", coalesce(statusObject.Get("_id"), status)),
			jsvalue.E("statusName", statusObject.Get("nombre")),
			jsvalue.E("date", record.Get("fecha")),
		))
	}
	return history, nil
}

// stringOrNumber conserva el valor solo si es cadena o número; si no, null.
func stringOrNumber(value *jsvalue.Value) *jsvalue.Value {
	if value != nil && (value.Kind == jsvalue.String || value.Kind == jsvalue.Number) {
		return value
	}
	return jsvalue.NewNull()
}

func orNull(value *jsvalue.Value) *jsvalue.Value {
	if value == nil {
		return jsvalue.NewNull()
	}
	return value
}

// normalize es normalizeQuote: valida el detalle y arma el snapshot saneado.
func normalize(raw *jsvalue.Value, code string, source Source, now time.Time) (*Inspection, error) {
	idText := asString(coalesce(raw.Get("_id"), raw.Get("id")))
	if idText == nil {
		return nil, fail("La cotizacion " + code + " no contiene _id.")
	}
	quoteID := *idText
	if returned := asString(coalesce(raw.Get("fullCode"), raw.Get("codigo"))); returned != nil && upper(*returned) != code {
		return nil, fail("El ID de cotizacion " + quoteID + " corresponde a " + *returned + ", no a " + code + ".")
	}
	items, err := buildItems(raw.Get("articulos"))
	if err != nil {
		return nil, err
	}
	safe := sanitized(raw)
	history, err := buildStatusHistory(raw.Get("estados"))
	if err != nil {
		return nil, err
	}
	totals := buildTotals(raw, items)

	createdBy := jsvalue.NewNull()
	if creator := asObject(safe.Get("creadoPor")); creator != nil {
		createdBy = jsvalue.Build(jsvalue.E("_id", creator.Get("_id")), jsvalue.E("name", creator.Get("name")))
	}
	itemValues := make([]*jsvalue.Value, len(items))
	for i, item := range items {
		itemValues[i] = item.value()
	}
	quote := jsvalue.Build(
		jsvalue.E("id", jsvalue.NewString(quoteID)),
		jsvalue.E("fullCode", jsvalue.Str(asString(raw.Get("fullCode")))),
		jsvalue.E("codigo", jsvalue.Str(asString(raw.Get("codigo")))),
		jsvalue.E("numericCode", jsvalue.Num(asNumber(raw.Get("code")))),
		jsvalue.E("title", jsvalue.Str(asString(raw.Get("titulo")))),
		jsvalue.E("type", stringOrNumber(raw.Get("tipo"))),
		jsvalue.E("businessUnit", orNull(asObject(safe.Get("unidad_negocio")))),
		jsvalue.E("status", orNull(asObject(safe.Get("estado")))),
		jsvalue.E("statusHistory", jsvalue.NewArray(history...)),
		jsvalue.E("spendPlan", stringOrNumber(raw.Get("spendPlan"))),
		jsvalue.E("mode", stringOrNumber(raw.Get("modo"))),
		jsvalue.E("client", orNull(asObject(safe.Get("cliente")))),
		jsvalue.E("subsidiary", orNull(asObject(safe.Get("sucursal")))),
		jsvalue.E("observations", jsvalue.Str(asString(raw.Get("obs")))),
		jsvalue.E("date", jsvalue.Str(asString(raw.Get("fecha")))),
		jsvalue.E("year", jsvalue.Num(asNumber(raw.Get("anio")))),
		jsvalue.E("month", jsvalue.Num(asNumber(raw.Get("mes")))),
		jsvalue.E("createdBy", createdBy),
		jsvalue.E("items", jsvalue.NewArray(itemValues...)),
		jsvalue.E("totals", totals.value()),
		jsvalue.E("raw", safe),
	)
	snapshot := jsvalue.Build(
		jsvalue.E("schemaVersion", jsvalue.NewString("1.0")),
		jsvalue.E("extractedAt", jsvalue.NewString(catalog.FormatISO(now))),
		jsvalue.E("code", jsvalue.NewString(code)),
		jsvalue.E("quoteId", jsvalue.NewString(quoteID)),
		jsvalue.E("source", source.value()),
		jsvalue.E("quote", quote),
	)
	return &Inspection{Code: code, QuoteID: quoteID, Items: items, Totals: totals, Snapshot: snapshot}, nil
}
