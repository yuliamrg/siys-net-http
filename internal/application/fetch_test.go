package application

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/catalog"
	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

// script responde por ruta (sin query) con una lista de cuerpos, uno por página.
type script struct {
	mu    sync.Mutex
	pages map[string][]string
	paths []string
}

func (s *script) GetRaw(_ context.Context, path string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.paths = append(s.paths, path)
	route, _, _ := strings.Cut(path, "?")
	list := s.pages[route]
	if len(list) == 0 {
		return []byte(`[]`), nil
	}
	body := list[0]
	if len(list) > 1 {
		s.pages[route] = list[1:]
	}
	return []byte(body), nil
}

func newCatalog(api RawReader) *Catalog {
	return &Catalog{API: api, endpoints: catalog.CanonicalEndpoints()}
}

func ordersEndpoint() catalog.Endpoint { return catalog.CanonicalEndpoints()[0] }

func page(n, total int) string {
	rows := make([]string, n)
	for i := range rows {
		rows[i] = fmt.Sprintf(`{"_id":"%d"}`, i)
	}
	return fmt.Sprintf(`{"docs":[%s],"total":%d}`, strings.Join(rows, ","), total)
}

func TestFetchEndpointPaginatesUntilAShortPage(t *testing.T) {
	api := &script{pages: map[string][]string{"/order/v2": {page(100, 230), page(100, 230), page(30, 230)}}}
	var params catalog.Params
	params.Set("start", "2026-01-01")
	got, err := newCatalog(api).fetchEndpoint(context.Background(), ordersEndpoint(), params, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Rows) != 230 || got.PagesFetched != 3 || got.Truncated || got.TotalAvailable == nil || *got.TotalAvailable != 230 {
		t.Fatalf("%d filas, %d páginas, truncado %v", len(got.Rows), got.PagesFetched, got.Truncated)
	}
	want := []string{"/order/v2?start=2026-01-01&page=1&limit=100", "/order/v2?start=2026-01-01&page=2&limit=100", "/order/v2?start=2026-01-01&page=3&limit=100"}
	if !reflect.DeepEqual(api.paths, want) {
		t.Fatalf("%v", api.paths)
	}
}

func TestTruncationRules(t *testing.T) {
	// Con total: truncado si se leyeron menos filas que el total.
	api := &script{pages: map[string][]string{"/order/v2": {page(100, 250)}}}
	got, _ := newCatalog(api).fetchEndpoint(context.Background(), ordersEndpoint(), catalog.Params{}, 1)
	if !got.Truncated || got.PagesFetched != 1 {
		t.Fatalf("%+v", got)
	}
	// Sin total: truncado si la última página permitida salió llena.
	api = &script{pages: map[string][]string{"/order/v2": {`{"docs":[` + strings.Repeat(`{"a":1},`, 99) + `{"a":1}]}`}}}
	got, _ = newCatalog(api).fetchEndpoint(context.Background(), ordersEndpoint(), catalog.Params{}, 1)
	if !got.Truncated || got.TotalAvailable != nil {
		t.Fatalf("%+v", got)
	}
	// Total exacto: no hay truncamiento aunque se agote el límite.
	api = &script{pages: map[string][]string{"/order/v2": {page(100, 100)}}}
	got, _ = newCatalog(api).fetchEndpoint(context.Background(), ordersEndpoint(), catalog.Params{}, 1)
	if got.Truncated {
		t.Fatal("100 de 100 no es truncado")
	}
	// Un endpoint sin paginación nunca se trunca y pide una sola página.
	api = &script{pages: map[string][]string{"/user": {`[{"_id":"1"}]`}}}
	got, _ = newCatalog(api).fetchEndpoint(context.Background(), catalog.CanonicalEndpoints()[3], catalog.Params{}, 50)
	if got.Truncated || got.PagesFetched != 1 || api.paths[0] != "/user" {
		t.Fatalf("%+v %v", got, api.paths)
	}
}

func TestRowShapes(t *testing.T) {
	// Un objeto es una sola fila; los escalares se envuelven en {value}.
	api := &script{pages: map[string][]string{"/user": {`{"_id":"solo"}`}, "/customer": {`[1,"a",null,{"_id":"c"}]`}}}
	endpoints := catalog.CanonicalEndpoints()
	one, _ := newCatalog(api).fetchEndpoint(context.Background(), endpoints[3], catalog.Params{}, 1)
	if len(one.Rows) != 1 || jsvalue.Stringify(one.Rows[0]) != `{"_id":"solo"}` {
		t.Fatalf("%v", one.Rows)
	}
	many, _ := newCatalog(api).fetchEndpoint(context.Background(), endpoints[2], catalog.Params{}, 1)
	var texts []string
	for _, row := range many.Rows {
		texts = append(texts, jsvalue.Stringify(row))
	}
	if !reflect.DeepEqual(texts, []string{`{"value":1}`, `{"value":"a"}`, `{"value":null}`, `{"_id":"c"}`}) {
		t.Fatalf("%v", texts)
	}
}

func TestFanOutByCustomerRules(t *testing.T) {
	customers := `[{"_id":"c1"},{"_id":"c2"},{"name":"sin id"},{"_id":"c4"},{"_id":"c5"},{"_id":"c6"}]`
	api := &script{pages: map[string][]string{"/customer": {customers}, "/equipment": {`[{"_id":"e"}]`}}}
	c := newCatalog(api)
	got, err := c.fetchModule(context.Background(), catalog.Equipment, catalog.Params{}, 10, false)
	if err != nil {
		t.Fatal(err)
	}
	// 5 clientes con ID piden equipos; el sexto cliente cae en el segundo lote.
	var customerIDs []string
	for _, row := range got.Rows {
		customerIDs = append(customerIDs, row.Get("_customerId").Str)
	}
	if !reflect.DeepEqual(customerIDs, []string{"c1", "c2", "c4", "c5", "c6"}) || got.PagesFetched != 6 {
		t.Fatalf("%v, %d páginas", customerIDs, got.PagesFetched)
	}
	if got.Rows[0].Keys[0] != "_customerId" || got.TotalAvailable != nil {
		t.Fatalf("%v %v", got.Rows[0].Keys, got.TotalAvailable)
	}
	// Con un cliente en --param no hay fan-out y las filas llevan `_endpoint`.
	api2 := &script{pages: map[string][]string{"/equipment": {`[{"_id":"e"}]`}}}
	var params catalog.Params
	params.Set("customer", "c9")
	single, _ := newCatalog(api2).fetchModule(context.Background(), catalog.Equipment, params, 10, false)
	if single.Rows[0].Keys[0] != "_endpoint" || api2.paths[0] != "/equipment?customer=c9" || len(api2.paths) != 1 {
		t.Fatalf("%v %v", single.Rows[0].Keys, api2.paths)
	}
}

func TestParseModulesAndFormats(t *testing.T) {
	modules, err := ParseModules([]string{"orders,quotes", "clients", "orders"})
	if err != nil || !reflect.DeepEqual(modules, []catalog.Module{catalog.Orders, catalog.Quotes, catalog.Clients}) {
		t.Fatalf("%v %v", modules, err)
	}
	if all, _ := ParseModules([]string{"all"}); len(all) != 6 {
		t.Fatal(all)
	}
	if def, _ := ParseModules(nil); len(def) != 6 {
		t.Fatal("sin --module es all")
	}
	if two, _ := ParseModules([]string{"users sites"}); len(two) != 2 {
		t.Fatal(two)
	}
	formats, _ := ParseFormats([]string{"json,csv", "xlsx"})
	if !reflect.DeepEqual(formats, []catalog.Format{catalog.JSON, catalog.CSV, catalog.XLSX}) {
		t.Fatal(formats)
	}
	if def, _ := ParseFormats(nil); !reflect.DeepEqual(def, []catalog.Format{catalog.XLSX}) {
		t.Fatal(def)
	}
	if _, err := ParseFormats([]string{"parquet"}); err == nil || !strings.Contains(err.Error(), "Formato invalido: parquet") {
		t.Fatal(err)
	}
}

func TestTimestampFormat(t *testing.T) {
	// outputPathFor usa timestamp() con «:» y «.» reemplazados.
	if got := timestamp(time.Date(2026, 12, 9, 10, 11, 12, 345_000_000, time.UTC)); got != "2026-12-09T10-11-12-345Z" {
		t.Fatal(got)
	}
}
