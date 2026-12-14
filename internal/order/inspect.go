package order

import (
	"context"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/catalog"
	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
	"github.com/yuliamrg/siys-net-http/internal/pool"
	"github.com/yuliamrg/siys-net-http/internal/siysapi"
)

// defaultConcurrency son los detalles de mantenimiento que se piden a la vez.
const defaultConcurrency = 5

// Inspector exporta una orden con sus mantenimientos y su entrega. Todas las lecturas pasan
// por API, que las archiva en la caché local.
type Inspector struct {
	API         siysapi.Reader
	Now         func() time.Time
	Concurrency int
}

// Inspection es el snapshot de una orden (OrderInspection, esquema 1.0).
type Inspection struct {
	Code         string // código a seis dígitos
	OrderID      string
	Maintenances int
	Snapshot     *jsvalue.Value // documento listo para escribir
}

func (i Inspector) now() time.Time {
	if i.Now != nil {
		return i.Now()
	}
	return time.Now()
}

// Inspect replica inspectOrder. orderID, si no es nil, selecciona la orden exacta sin
// consultar el listado por código (el código histórico puede repetirse).
func (i Inspector) Inspect(ctx context.Context, codeInput string, orderID *string) (*Inspection, error) {
	code, err := normalizeCode(codeInput)
	if err != nil {
		return nil, err
	}
	if orderID == nil {
		return i.loadByCode(ctx, code)
	}
	explicit := jsvalue.TrimSpace(*orderID)
	if explicit == "" {
		return nil, fail("El ID de orden no puede estar vacío.")
	}
	list := jsvalue.Build(jsvalue.E("total", jsvalue.NewNumber(1)), jsvalue.E("page", jsvalue.NewNumber(1)))
	return i.loadByID(ctx, code, explicit, list)
}

func (i Inspector) loadByCode(ctx context.Context, code string) (*Inspection, error) {
	path := "/order/v2?page=1&limit=10&total=0&code=" + siysapi.EncodeURIComponent(code)
	list, err := readJSON(ctx, i.API, path)
	if err != nil {
		return nil, err
	}
	docs, err := property(list, "docs")
	if err != nil {
		return nil, err
	}
	var rows []*jsvalue.Value
	switch {
	case docs == nil || docs.Kind == jsvalue.Null:
	case docs.Kind == jsvalue.Array:
		rows = docs.Arr
	default:
		return nil, fail("(list.docs ?? []).filter is not a function")
	}
	var matches []*jsvalue.Value
	for _, row := range rows {
		if matchesCode(row, code) {
			matches = append(matches, row)
		}
	}
	if len(matches) != 1 {
		if len(matches) == 0 {
			return nil, fail("No se encontro la orden " + formatCode(code) + ".")
		}
		return nil, fail("El filtro de la orden " + formatCode(code) + " devolvio " + itoa(len(matches)) + " coincidencias.")
	}
	orderID, ok := asString(matches[0].Get("_id"))
	if !ok {
		return nil, fail("La orden " + formatCode(code) + " no contiene _id.")
	}
	return i.loadByID(ctx, code, orderID, jsvalue.Build(
		jsvalue.E("total", list.Get("total")),
		jsvalue.E("page", list.Get("page")),
	))
}

// matchesCode es el filtro del listado: el código, como texto, normalizado, igual al pedido.
func matchesCode(order *jsvalue.Value, code string) bool {
	if order == nil {
		return false
	}
	raw := ""
	if value := order.Get("code"); value != nil && value.Kind != jsvalue.Null {
		raw = value.ToString()
	}
	normalized, err := normalizeCode(raw)
	return err == nil && normalized == code
}

func (i Inspector) loadByID(ctx context.Context, code, orderID string, list *jsvalue.Value) (*Inspection, error) {
	response, err := readJSON(ctx, i.API, "/order/"+siysapi.EncodeURIComponent(orderID)+"/detail?full=true")
	if err != nil {
		return nil, err
	}
	doc, err := property(response, "doc")
	if err != nil {
		return nil, err
	}
	order, err := asRecord(doc, "detalle de orden")
	if err != nil {
		return nil, err
	}
	if err := checkReturnedCode(order, orderID, code); err != nil {
		return nil, err
	}
	links, err := maintenanceLinks(order)
	if err != nil {
		return nil, err
	}
	concurrency := i.Concurrency
	if concurrency == 0 {
		concurrency = defaultConcurrency
	}
	maintenances, err := pool.Map(links, concurrency, func(link *jsvalue.Value) (*jsvalue.Value, error) {
		return i.loadMaintenance(ctx, code, link)
	})
	if err != nil {
		return nil, err
	}
	delivery := jsvalue.NewNull()
	if deliveryID, ok := identifier(order.Get("deliverOrder")); ok {
		raw, err := readJSON(ctx, i.API, "/deliver-order/"+siysapi.EncodeURIComponent(deliveryID))
		if err != nil {
			return nil, err
		}
		if delivery, err = asRecord(raw, "entrega de orden"); err != nil {
			return nil, err
		}
	}
	snapshot := jsvalue.Build(
		jsvalue.E("schemaVersion", jsvalue.NewString("1.0")),
		jsvalue.E("extractedAt", jsvalue.NewString(catalog.FormatISO(i.now()))),
		jsvalue.E("code", jsvalue.NewString(formatCode(code))),
		jsvalue.E("source", jsvalue.Build(
			jsvalue.E("list", list),
			jsvalue.E("orderId", jsvalue.NewString(orderID)),
		)),
		jsvalue.E("order", order),
		jsvalue.E("maintenances", jsvalue.NewArray(maintenances...)),
		jsvalue.E("delivery", delivery),
	)
	return &Inspection{Code: formatCode(code), OrderID: orderID, Maintenances: len(maintenances), Snapshot: snapshot}, nil
}

// checkReturnedCode confirma que el detalle corresponde al código pedido.
func checkReturnedCode(order *jsvalue.Value, orderID, code string) error {
	raw := ""
	if value := order.Get("code"); value != nil && value.Kind != jsvalue.Null {
		raw = value.ToString()
	}
	returned, err := normalizeCode(raw)
	if err != nil {
		return fail("El ID de orden " + orderID + " no contiene un código de orden válido.")
	}
	if returned != code {
		return fail("El ID de orden " + orderID + " corresponde a la orden " + formatCode(returned) + ", no a la orden " + formatCode(code) + " solicitada.")
	}
	return nil
}

func maintenanceLinks(order *jsvalue.Value) ([]*jsvalue.Value, error) {
	field := order.Get("maintenances")
	if field == nil || field.Kind != jsvalue.Array {
		return nil, nil
	}
	links := make([]*jsvalue.Value, len(field.Arr))
	for index, value := range field.Arr {
		link, err := asRecord(value, "mantenimiento resumido")
		if err != nil {
			return nil, err
		}
		links[index] = link
	}
	return links, nil
}

// loadMaintenance lee el detalle de un mantenimiento enlazado desde la orden.
func (i Inspector) loadMaintenance(ctx context.Context, code string, link *jsvalue.Value) (*jsvalue.Value, error) {
	maintenanceID, ok := identifier(link.Get("maintenance"))
	if !ok {
		return nil, fail("La orden " + formatCode(code) + " contiene un mantenimiento sin identificador.")
	}
	raw, err := readJSON(ctx, i.API, "/maintenance/"+siysapi.EncodeURIComponent(maintenanceID)+"/detail")
	if err != nil {
		return nil, err
	}
	detail, err := asRecord(raw, "detalle de mantenimiento")
	if err != nil {
		return nil, err
	}
	entry := jsvalue.EmptyObject()
	if id, ok := asString(link.Get("_id")); ok {
		entry.Set("orderMaintenanceId", jsvalue.NewString(id))
	}
	entry.Set("maintenanceId", jsvalue.NewString(maintenanceID))
	if id, ok := identifier(link.Get("equipment")); ok {
		entry.Set("equipmentId", jsvalue.NewString(id))
	}
	entry.Set("detail", detail)
	return entry, nil
}

func itoa(n int) string { return jsvalue.FormatNumber(float64(n)) }
