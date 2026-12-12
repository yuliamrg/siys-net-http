package catalog

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

func values(p Params) map[string][]string {
	out := map[string][]string{}
	for _, item := range p.Items() {
		out[item.Key] = item.Values
	}
	return out
}

// Porta tests/order-filters.spec.ts.
func TestOrderFilterBuildsTheExactSIYSParams(t *testing.T) {
	params, err := OrderFilter{Start: "2026-01-01", End: "2026-07-20", State: "Finalizada", CreatedBy: "user-id"}.Params()
	if err != nil {
		t.Fatal(err)
	}
	got := values(params)
	if got["state"][0] != "3" || got["created_by"][0] != "user-id" || got["start"][0] != "2026-01-01" || got["end"][0] != "2026-07-20" {
		t.Fatalf("%v", got)
	}
	if !reflect.DeepEqual(got["range[]"], []string{`"2026-01-01T05:00:00.000Z"`, `"2026-07-21T04:59:59.999Z"`}) {
		t.Fatalf("range[] %v", got["range[]"])
	}
	// Orden de claves de buildOrderFilterParams.
	var keys []string
	for _, item := range params.Items() {
		keys = append(keys, item.Key)
	}
	if want := []string{"code", "causa", "raiz", "state", "checkIn", "subsidiary", "start", "end", "range[]", "created_by"}; !reflect.DeepEqual(keys, want) {
		t.Fatalf("claves %v", keys)
	}
	if got["code"][0] != "" || got["causa"][0] != "" || got["checkIn"][0] != "" {
		t.Fatalf("los filtros vacíos se envían vacíos: %v", got)
	}
}

func TestOrderStateAndInvoiced(t *testing.T) {
	for input, want := range map[string]string{"En ejecución": "2", "Finalizada": "3", "pendiente por cotizar": "4", "Anulada": "0", "6": "6", "CERRADA": "6"} {
		if got, err := ParseOrderState(input); err != nil || got != want {
			t.Errorf("%q: %q, %v", input, got, err)
		}
	}
	if _, err := ParseOrderState("rara"); err == nil || !strings.Contains(err.Error(), "Estado de orden invalido: rara.") {
		t.Fatalf("%v", err)
	}
	for input, want := range map[string]string{"si": "true", "Sí": "true", "YES": "true", "no": "false", "false": "false"} {
		if got, err := ParseInvoiced(input); err != nil || got != want {
			t.Errorf("%q: %q, %v", input, got, err)
		}
	}
	if _, err := ParseInvoiced("quizas"); err == nil {
		t.Fatal("debe rechazar")
	}
}

func TestOrderDatesAreValidatedNotNormalized(t *testing.T) {
	for _, start := range []string{"2026-02-29", "2026-02-31", "26-01-01"} {
		if _, err := (OrderFilter{Start: start, End: "2026-03-01"}).Params(); err == nil || !strings.Contains(err.Error(), "--start") {
			t.Errorf("%s: %v", start, err)
		}
	}
	params, err := OrderFilter{Start: "2028-02-29", End: "2028-02-29"}.Params()
	if err != nil || values(params)["start"][0] != "2028-02-29" {
		t.Fatalf("%v %v", params, err)
	}
	if _, err := (OrderFilter{Start: "2026-03-02", End: "2026-03-01"}).Params(); err == nil || !strings.Contains(err.Error(), "posterior") {
		t.Fatalf("%v", err)
	}
}

func TestParamsKeepInsertionOrderAndEncodeLikeURLSearchParams(t *testing.T) {
	var p Params
	p.Set("b", "1")
	p.Set("a", "x y&z")
	p.SetList("range[]", `"2026-01-01T05:00:00.000Z"`, "ñ*~")
	p.Set("b", "2") // conserva su posición
	if got := p.Encode(); got != "b=2&a=x+y%26z&range%5B%5D=%222026-01-01T05%3A00%3A00.000Z%22&range%5B%5D=%C3%B1*%7E" {
		t.Fatal(got)
	}
	merged := p.Merge(func() Params { var q Params; q.Set("a", "9"); q.Set("c", "3"); return q }())
	if got := merged.Encode(); !strings.HasPrefix(got, "b=2&a=9&") || !strings.HasSuffix(got, "&c=3") {
		t.Fatal(got)
	}
	if text, ok := merged.Text("a"); !ok || text != "9" {
		t.Fatal("Text")
	}
	if _, ok := merged.Text("range[]"); ok {
		t.Fatal("un arreglo no es texto")
	}
}

func TestDefaultParams(t *testing.T) {
	now := time.Date(2026, 12, 9, 10, 11, 12, 345_000_000, time.UTC)
	if got := values(DefaultParams(Orders, now)); !reflect.DeepEqual(got, map[string][]string{"start": {"2026-01-01"}, "end": {"2026-12-09"}}) {
		t.Fatal(got)
	}
	if got := values(DefaultParams(Quotes, now)); !reflect.DeepEqual(got, map[string][]string{"fecha_busqueda": {"1"}, "inicio": {"2026-01-01T05:00:00.000Z"}, "fin": {"2026-12-09T10:11:12.345Z"}}) {
		t.Fatal(got)
	}
	if DefaultParams(Users, now).Len() != 0 {
		t.Fatal("users no tiene filtros por defecto")
	}
}

func TestModuleTTLAndFreshness(t *testing.T) {
	fetched := time.Date(2026, 9, 24, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		module Module
		age    time.Duration
		fresh  bool
	}{
		{Orders, 15 * time.Minute, true}, {Orders, 15*time.Minute + time.Millisecond, false},
		{Quotes, 0, true}, {Users, 24 * time.Hour, true}, {Equipment, 24*time.Hour + time.Millisecond, false},
		{Sites, -time.Millisecond, false},
	}
	for _, c := range cases {
		if got := c.module.IsFresh("2026-09-24T12:00:00.000Z", fetched.Add(c.age)); got != c.fresh {
			t.Errorf("%s %v: %v", c.module, c.age, got)
		}
	}
	if Orders.IsFresh("no es fecha", fetched) {
		t.Fatal("fecha ilegible no vigente")
	}
}

func TestEndpointValidation(t *testing.T) {
	good, _ := jsvalue.Parse([]byte(`[{"module":"quotes","method":"GET","path":"/cotizacion"},{"module":"orders","method":"GET","path":"/order/v3","dataPath":"docs","pagination":{"pageParam":"page","pageSizeParam":"limit","pageSize":50,"totalPath":"total"},"defaultParams":{"a":"1"}}]`))
	endpoints, err := ValidateEndpoints(good)
	if err != nil || len(endpoints) != 2 || endpoints[1].Pagination.PageSize != 50 {
		t.Fatalf("%+v %v", endpoints, err)
	}
	merged := MergeEndpoints(endpoints)
	if len(merged) != 2+5 { // los 6 canónicos menos quotes /cotizacion, que ya estaba
		t.Fatalf("%d endpoints", len(merged))
	}
	for _, bad := range []string{
		`[]`, `{}`, `[{"module":"x","method":"GET","path":"/a"}]`, `[{"module":"users","method":"POST","path":"/a"}]`,
		`[{"module":"users","method":"GET","path":"a"}]`, `[{"module":"users","method":"GET","path":"/a/../b"}]`,
		`[{"module":"users","method":"GET","path":"/a","extra":1}]`,
		`[{"module":"users","method":"GET","path":"/a"},{"module":"users","method":"GET","path":"/a"}]`,
		`[{"module":"users","method":"GET","path":"/a","pagination":{"pageParam":"p","pageSizeParam":"l","pageSize":0}}]`,
		`[{"module":"users","method":"GET","path":"/a","defaultParams":{"a":1}}]`,
	} {
		raw, _ := jsvalue.Parse([]byte(bad))
		if _, err := ValidateEndpoints(raw); err == nil {
			t.Errorf("debe rechazar %s", bad)
		}
	}
}

func TestRecordIdentity(t *testing.T) {
	row, _ := jsvalue.Parse([]byte(`{"_id":" a1 ","firstName":"Ana","lastName":"Pérez","customer":{"id":"c1"},"status":"Activo"}`))
	identity := IdentityOf(Users, row)
	if identity.ID != "a1" || identity.Label != "Ana Pérez" || identity.CustomerID != "c1" || identity.State != "Activo" {
		t.Fatalf("%+v", identity)
	}
	noID, _ := jsvalue.Parse([]byte(`{"name":"x"}`))
	if got := RecordID(Users, noID); len(got) != 64 {
		t.Fatalf("hash esperado: %s", got)
	}
}

func TestSplitListMatchesJavaScriptRegex(t *testing.T) {
	if got := SplitList("orders,quotes  clients,\tusers,,"); !reflect.DeepEqual(got, []string{"orders", "quotes", "clients", "users"}) {
		t.Fatal(got)
	}
}
