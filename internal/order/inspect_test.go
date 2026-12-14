package order

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/fakeapi"
	"github.com/yuliamrg/siys-net-http/internal/jsonfile"
	"github.com/yuliamrg/siys-net-http/internal/stamp"
)

var fixedNow = time.Date(2026, 7, 15, 12, 0, 0, 0, time.UTC)

func inspector(api *fakeapi.API) Inspector {
	return Inspector{API: api, Now: func() time.Time { return fixedNow }}
}

func str(s string) *string { return &s }

func wantCode(t *testing.T, err error, category clierr.Category, fragment string) {
	t.Helper()
	if err == nil {
		t.Fatalf("se esperaba un error que contenga %q", fragment)
	}
	typed := clierr.As(err)
	if typed.Category != category || !strings.Contains(typed.Message, fragment) {
		t.Fatalf("error = %s/%q; se esperaba %s con %q", typed.Category, typed.Message, category, fragment)
	}
}

// El snapshot sale idéntico, byte a byte, al que escribe src/order-inspect.ts con las mismas
// respuestas (expected.json se generó ejecutando el TypeScript con fetch simulado).
func TestInspectMatchesTypeScriptSnapshot(t *testing.T) {
	api := fakeapi.FromDir(t, filepath.Join("testdata", "inspect"))
	inspection, err := inspector(api).Inspect(context.Background(), "007393", nil)
	if err != nil {
		t.Fatal(err)
	}
	if inspection.Code != "007393" || inspection.OrderID != "ord-7393" || inspection.Maintenances != 2 {
		t.Fatalf("resumen = %+v", inspection)
	}
	want, err := os.ReadFile(filepath.Join("testdata", "inspect", "expected.json"))
	if err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(t.TempDir(), "nested", "inspection.json")
	if err := Write(output, inspection.Snapshot); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(output)
	if string(got) != string(want) {
		t.Fatalf("el snapshot difiere del de TypeScript:\n%s\n--- esperado ---\n%s", got, want)
	}
	wantCalls := []string{
		"/order/v2?page=1&limit=10&total=0&code=7393",
		"/order/ord-7393/detail?full=true",
		"/maintenance/maint-1/detail",
		"/maintenance/m%202%2F%C3%A9/detail",
		"/deliver-order/delivery-1",
	}
	calls := api.Calls()
	slices.Sort(calls)
	slices.Sort(wantCalls)
	if !slices.Equal(calls, wantCalls) {
		t.Fatalf("lecturas = %v; se esperaban %v", calls, wantCalls)
	}
}

func TestInspectKeepsNestedMaintenanceAndDelivery(t *testing.T) {
	api := fakeapi.New().
		Set("/order/v2?page=1&limit=10&total=0&code=7393", `{"docs":[{"_id":"order-id","code":"007393"}],"total":1,"page":1}`).
		Set("/order/order-id/detail?full=true", `{"doc":{"_id":"order-id","code":7393,"maintenances":[{"_id":"link-1","maintenance":{"_id":"maintenance-1"},"equipment":{"_id":"equipment-1"}}],"deliverOrder":{"_id":"delivery-1"}}}`).
		Set("/maintenance/maintenance-1/detail", `{"_id":"maintenance-1","equipment":{"_id":"equipment-1","name":"Equipo"},"tasks":{"activitys":[{"file":{"path":"files","name":"photo.jpg"},"hiddenFile":null},{"file":null,"hiddenFile":[]}]}}`).
		Set("/deliver-order/delivery-1", `{"show":true,"questions":[]}`)
	inspection, err := inspector(api).Inspect(context.Background(), "007393", nil)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := inspection.Snapshot
	maintenance := snapshot.Get("maintenances").Arr[0]
	if maintenance.Get("maintenanceId").Str != "maintenance-1" || maintenance.Get("equipmentId").Str != "equipment-1" || maintenance.Get("orderMaintenanceId").Str != "link-1" {
		t.Fatalf("mantenimiento = %s", maintenance.Keys)
	}
	if got := snapshot.Get("delivery").Get("show"); got == nil || !got.B {
		t.Fatal("la entrega no se conservó")
	}
	if len(api.Calls()) != 4 {
		t.Fatalf("lecturas = %v", api.Calls())
	}
}

func TestInspectRejectsMissingOrdersAndIncompleteLinks(t *testing.T) {
	empty := fakeapi.New().Set("/order/v2?page=1&limit=10&total=0&code=7393", `{"docs":[],"total":0,"page":1}`)
	_, err := inspector(empty).Inspect(context.Background(), "7393", nil)
	wantCode(t, err, clierr.Internal, "No se encontro la orden 007393.")

	api := fakeapi.New().
		Set("/order/v2?page=1&limit=10&total=0&code=7393", `{"docs":[{"_id":"order-id","code":7393}]}`).
		Set("/order/order-id/detail?full=true", `{"doc":{"_id":"order-id","code":7393,"maintenances":[{"_id":"link-1"}]}}`)
	_, err = inspector(api).Inspect(context.Background(), "7393", nil)
	wantCode(t, err, clierr.Internal, "sin identificador")
}

func TestInspectExactOrderIDSkipsCodeList(t *testing.T) {
	api := fakeapi.New().Set("/order/order-exacto/detail?full=true", `{"doc":{"_id":"order-exacto","code":462,"maintenances":[]}}`)
	inspection, err := inspector(api).Inspect(context.Background(), "000462", str(" order-exacto "))
	if err != nil {
		t.Fatal(err)
	}
	if inspection.OrderID != "order-exacto" || inspection.Code != "000462" {
		t.Fatalf("resumen = %+v", inspection)
	}
	list := inspection.Snapshot.Get("source").Get("list")
	if list.Get("total").Num != 1 || list.Get("page").Num != 1 {
		t.Fatal("source.list debe ser {total: 1, page: 1}")
	}
	if calls := api.Calls(); len(calls) != 1 || !strings.Contains(calls[0], "/order/order-exacto/detail?full=true") {
		t.Fatalf("lecturas = %v", calls)
	}
}

func TestInspectValidations(t *testing.T) {
	api := fakeapi.New()
	_, err := inspector(api).Inspect(context.Background(), "12a", nil)
	wantCode(t, err, clierr.Usage, "Codigo de orden invalido: 12a. Usa solo numeros.")
	_, err = inspector(api).Inspect(context.Background(), "7393", str("  "))
	wantCode(t, err, clierr.Internal, "El ID de orden no puede estar vacío.")
	if len(api.Calls()) != 0 {
		t.Fatal("no debe leer SIYS con una entrada inválida")
	}

	ambiguous := fakeapi.New().Set("/order/v2?page=1&limit=10&total=0&code=7", `{"docs":[{"_id":"a","code":"7"},{"_id":"b","code":"000007"}]}`)
	_, err = inspector(ambiguous).Inspect(context.Background(), "000007", nil)
	wantCode(t, err, clierr.Internal, "El filtro de la orden 000007 devolvio 2 coincidencias.")

	noID := fakeapi.New().Set("/order/v2?page=1&limit=10&total=0&code=7", `{"docs":[{"_id":" ","code":"7"}]}`)
	_, err = inspector(noID).Inspect(context.Background(), "7", nil)
	wantCode(t, err, clierr.Internal, "La orden 000007 no contiene _id.")
}

func TestInspectDetailChecks(t *testing.T) {
	cases := []struct {
		name, detail, fragment string
	}{
		{"otro código", `{"doc":{"code":8}}`, "El ID de orden x corresponde a la orden 000008, no a la orden 000007 solicitada."},
		{"sin código", `{"doc":{"maintenances":[]}}`, "El ID de orden x no contiene un código de orden válido."},
		{"sin doc", `{}`, "Respuesta invalida de detalle de orden."},
		{"mantenimiento no objeto", `{"doc":{"code":7,"maintenances":[1]}}`, "Respuesta invalida de mantenimiento resumido."},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			api := fakeapi.New().Set("/order/x/detail?full=true", c.detail)
			_, err := inspector(api).Inspect(context.Background(), "7", str("x"))
			wantCode(t, err, clierr.Internal, c.fragment)
		})
	}
	t.Run("detalle de mantenimiento inválido", func(t *testing.T) {
		api := fakeapi.New().
			Set("/order/x/detail?full=true", `{"doc":{"code":7,"maintenances":[{"maintenance":"m"}]}}`).
			Set("/maintenance/m/detail", `[]`)
		_, err := inspector(api).Inspect(context.Background(), "7", str("x"))
		wantCode(t, err, clierr.Internal, "Respuesta invalida de detalle de mantenimiento.")
	})
	t.Run("error de SIYS se propaga", func(t *testing.T) {
		_, err := inspector(fakeapi.New()).Inspect(context.Background(), "7", str("x"))
		wantCode(t, err, clierr.Network, "HTTP 404")
	})
}

func TestOutputPathAndAtomicWrite(t *testing.T) {
	path, err := OutputPath("7393", "exports", "20260715-000000")
	if err != nil || path != filepath.Join("exports", "order-007393-20260715-000000.json") {
		t.Fatalf("OutputPath = %q, %v", path, err)
	}
	if _, err := OutputPath("x", "exports", "s"); err == nil {
		t.Fatal("un código inválido debe fallar")
	}
	if got := stamp.Of(fixedNow); got != "2026-07-15T12-00-00-000Z" {
		t.Fatalf("sello = %q", got)
	}

	directory := t.TempDir()
	output := filepath.Join(directory, "inspection.json")
	inspection, err := inspector(fakeapi.New().Set("/order/o/detail?full=true", `{"doc":{"_id":"o","code":1}}`)).Inspect(context.Background(), "1", str("o"))
	if err != nil {
		t.Fatal(err)
	}
	if err := Write(output, inspection.Snapshot); err != nil {
		t.Fatal(err)
	}
	content, _ := os.ReadFile(output)
	if !strings.Contains(string(content), `"schemaVersion": "1.0"`) || !strings.HasSuffix(string(content), "}\n") {
		t.Fatalf("contenido = %s", content)
	}
	entries, _ := os.ReadDir(directory)
	if len(entries) != 1 {
		t.Fatalf("no deben quedar temporales: %v", entries)
	}
	if _, err := jsonfile.Read(output, "El snapshot"); err != nil {
		t.Fatal(err)
	}
}
