package quote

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
)

var fixedNow = time.Date(2026, 7, 15, 12, 0, 0, 0, time.UTC)

func inspector(api *fakeapi.API) Inspector {
	return Inspector{API: api, Now: func() time.Time { return fixedNow }}
}

func str(s string) *string { return &s }

func wantError(t *testing.T, err error, category clierr.Category, fragment string) {
	t.Helper()
	if err == nil {
		t.Fatalf("se esperaba un error que contenga %q", fragment)
	}
	typed := clierr.As(err)
	if typed.Category != category || !strings.Contains(typed.Message, fragment) {
		t.Fatalf("error = %s/%q; se esperaba %s con %q", typed.Category, typed.Message, category, fragment)
	}
}

func writeAndRead(t *testing.T, inspection *Inspection) string {
	t.Helper()
	output := filepath.Join(t.TempDir(), "quote.json")
	if err := Write(output, inspection.Snapshot); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func expected(t *testing.T, name string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

// Los dos snapshots salen idénticos, byte a byte, a los que escribe src/quote-inspect.ts con
// las mismas respuestas (los esperados se generaron ejecutando el TypeScript).
func TestInspectMatchesTypeScriptSnapshots(t *testing.T) {
	api := fakeapi.FromDir(t, "testdata")
	inspection, err := inspector(api).Inspect(context.Background(), "c20260734", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := writeAndRead(t, inspection); got != expected(t, "expected.json") {
		t.Fatalf("el snapshot difiere del de TypeScript:\n%s", got)
	}
	want := []string{"/cotizacion?fullCode=C20260734", "/cotizacion/quote-id"}
	if calls := api.Calls(); !slices.Equal(calls, want) {
		t.Fatalf("lecturas = %v; se esperaban %v", calls, want)
	}
	if inspection.BillableItems() != 3 || len(inspection.Items) != 5 {
		t.Fatalf("artículos = %d, líneas = %d", len(inspection.Items), inspection.BillableItems())
	}

	warnings, err := inspector(fakeapi.FromDir(t, "testdata")).Inspect(context.Background(), "C20260734", str("q warn/1"))
	if err != nil {
		t.Fatal(err)
	}
	if got := writeAndRead(t, warnings); got != expected(t, "expected-warnings.json") {
		t.Fatalf("el snapshot con advertencias difiere del de TypeScript:\n%s", got)
	}
	if warnings.Totals.Subtotal != nil || len(warnings.Totals.Warnings) != 3 {
		t.Fatalf("totales = %+v", warnings.Totals)
	}
}

func TestInspectCalculatesTotalsAndRedactsCreator(t *testing.T) {
	api := fakeapi.New().
		Set("/cotizacion?fullCode=C20260734", `[{"_id":"quote-id","fullCode":"C20260734"}]`).
		Set("/cotizacion/quote-id", `{"_id":"quote-id","fullCode":"C20260734","codigo":"C20260734","code":34,"iva":19,"descuento":2,
"estados":[{"_id":"h","usuario":{"_id":"user-id","name":"Coordinador"},"estado":{"_id":"s","nombre":"En estudio"},"fecha":"2026-07-26"}],
"creadoPor":{"_id":"user-id","name":"Coordinador","password":"hash","pushToken":"secret-token"},
"articulos":[{"tipo":0,"descripcion":"Equipo paquete"},{"tipo":1,"unidad":"UND","cantidad":2,"factorVenta":50,
"materiales":{"valor":100,"desglose":[{"item":"Componente","valor":100}]},"contratista":{"valor":50,"desglose":[{"item":"Instalacion","valor":50}]},
"equipos":{"valor":0,"desglose":[{}]},"mano_de_obra":{"valor":0,"desglose":[{}]},"transporte":{"valor":0,"desglose":[{}]},"viaticos":{"valor":0,"desglose":[{}]}}]}`)
	inspection, err := inspector(api).Inspect(context.Background(), "c20260734", nil)
	if err != nil {
		t.Fatal(err)
	}
	totals := inspection.Totals
	for name, pair := range map[string][2]float64{
		"subtotal": {*totals.Subtotal, 600}, "descuento": {*totals.DiscountAmount, 12},
		"después": {*totals.SubtotalAfterDiscount, 588}, "iva": {*totals.VATAmount, 111.72}, "total": {*totals.Total, 699.72},
	} {
		if pair[0] != pair[1] {
			t.Errorf("%s = %v; se esperaba %v", name, pair[0], pair[1])
		}
	}
	kinds := []string{inspection.Items[0].Kind, inspection.Items[1].Kind}
	if !slices.Equal(kinds, []string{"group", "line"}) {
		t.Fatalf("tipos = %v", kinds)
	}
	snapshot := writeAndRead(t, inspection)
	for _, fragment := range []string{`"password": "[REDACTED]"`, `"pushToken": "[REDACTED]"`, `"userName": "Coordinador"`, `"statusName": "En estudio"`} {
		if !strings.Contains(snapshot, fragment) {
			t.Errorf("falta %s en el snapshot", fragment)
		}
	}
	createdBy := inspection.Snapshot.Get("quote").Get("createdBy")
	if len(createdBy.Keys) != 2 || createdBy.Get("_id").Str != "user-id" || createdBy.Get("name").Str != "Coordinador" {
		t.Fatalf("createdBy = %v", createdBy.Keys)
	}
	if strings.Contains(snapshot, "hash") || strings.Contains(snapshot, "secret-token") {
		t.Fatal("el snapshot no debe contener secretos")
	}
}

func TestInspectWithQuoteIDSkipsListAndChecksCode(t *testing.T) {
	api := fakeapi.New().Set("/cotizacion/quote-id", `{"_id":"quote-id","fullCode":"C20260734","articulos":[],"iva":19,"descuento":0}`)
	inspection, err := inspector(api).Inspect(context.Background(), "C20260734", str(" quote-id "))
	if err != nil {
		t.Fatal(err)
	}
	if source := inspection.Snapshot.Get("source"); source.Get("listPath") != nil || source.Get("detailPath").Str != "/cotizacion/quote-id" {
		t.Fatalf("source = %v", source.Keys)
	}
	if calls := api.Calls(); len(calls) != 1 || calls[0] != "/cotizacion/quote-id" {
		t.Fatalf("lecturas = %v", calls)
	}
	if inspection.Totals.Subtotal != nil || len(inspection.Totals.Warnings) != 0 {
		t.Fatalf("sin líneas no hay subtotal ni advertencias: %+v", inspection.Totals)
	}

	other := fakeapi.New().Set("/cotizacion/quote-id", `{"_id":"quote-id","fullCode":"C20260735","articulos":[]}`)
	_, err = inspector(other).Inspect(context.Background(), "C20260734", str("quote-id"))
	wantError(t, err, clierr.Internal, "corresponde a C20260735")
}

func TestInspectListErrors(t *testing.T) {
	path := "/cotizacion?fullCode=C1"
	cases := []struct {
		name, body string
		category   clierr.Category
		fragment   string
	}{
		{"inexistente", `[]`, clierr.Internal, "No se encontro la cotizacion C1."},
		{"repetida", `[{"_id":"a","fullCode":"C1"},{"_id":"b","codigo":"c1"}]`, clierr.Internal, "devolvio 2 coincidencias; usa --quote-id <id>."},
		{"no es arreglo", `{}`, clierr.Internal, "Respuesta invalida del listado de cotizaciones."},
		{"entrada inválida", `[1]`, clierr.Internal, "Respuesta invalida de cotizacion del listado."},
		{"sin _id", `[{"fullCode":"C1"}]`, clierr.Internal, "La cotizacion C1 no contiene _id."},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := inspector(fakeapi.New().Set(path, c.body)).Inspect(context.Background(), "C1", nil)
			wantError(t, err, c.category, c.fragment)
		})
	}
}

func TestInspectValidations(t *testing.T) {
	api := fakeapi.New()
	_, err := inspector(api).Inspect(context.Background(), "20260734", nil)
	wantError(t, err, clierr.Usage, "Codigo de cotizacion invalido: 20260734. Usa, por ejemplo, C20260734.")
	_, err = inspector(api).Inspect(context.Background(), "C1", str(" "))
	wantError(t, err, clierr.Internal, "El ID de cotizacion no puede estar vacio.")
	if len(api.Calls()) != 0 {
		t.Fatal("no debe leer SIYS con una entrada inválida")
	}
}

func TestDetailErrors(t *testing.T) {
	cases := []struct{ name, body, fragment string }{
		{"detalle no objeto", `[]`, "Respuesta invalida de detalle de cotizacion."},
		{"sin _id", `{"fullCode":"C1"}`, "La cotizacion C1 no contiene _id."},
		{"artículo no objeto", `{"_id":"q","articulos":[null]}`, "Respuesta invalida de articulo 1."},
		{"estado histórico no objeto", `{"_id":"q","estados":[3]}`, "Respuesta invalida de estado historico 1."},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := inspector(fakeapi.New().Set("/cotizacion/q", c.body)).Inspect(context.Background(), "C1", str("q"))
			wantError(t, err, clierr.Internal, c.fragment)
		})
	}
}

func TestOutputPathAndAtomicWrite(t *testing.T) {
	path, err := OutputPath("c20260734", "exports", "20260726-000000")
	if err != nil || path != filepath.Join("exports", "quote-C20260734-20260726-000000.json") {
		t.Fatalf("OutputPath = %q, %v", path, err)
	}
	if _, err := OutputPath("zz", "exports", "s"); err == nil {
		t.Fatal("un código inválido debe fallar")
	}
	inspection, err := inspector(fakeapi.New().Set("/cotizacion/q", `{"_id":"q","fullCode":"C1","articulos":[],"iva":19,"descuento":0}`)).Inspect(context.Background(), "C1", str("q"))
	if err != nil {
		t.Fatal(err)
	}
	directory := t.TempDir()
	output := filepath.Join(directory, "nested", "quote.json")
	if err := Write(output, inspection.Snapshot); err != nil {
		t.Fatal(err)
	}
	content, _ := os.ReadFile(output)
	if !strings.Contains(string(content), `"schemaVersion": "1.0"`) {
		t.Fatalf("contenido = %s", content)
	}
	entries, _ := os.ReadDir(filepath.Dir(output))
	if len(entries) != 1 {
		t.Fatalf("no deben quedar temporales: %v", entries)
	}
	if _, err := jsonfile.Read(output, "La cotización"); err != nil {
		t.Fatal(err)
	}
}

func TestRoundMoneyMatchesJavaScript(t *testing.T) {
	// Math.round((v + Number.EPSILON) * 100) / 100 evaluado en Node.
	cases := map[float64]float64{1.005: 1.01, 2.675: 2.68, 0.1 + 0.2: 0.3, 1.255: 1.26, -1.005: -1, 999999999999999900000: 999999999999999900000, 0.004: 0, 0.285: 0.29, 1.115: 1.12}
	for input, want := range cases {
		if got := roundMoney(input); got != want {
			t.Errorf("roundMoney(%v) = %v; se esperaba %v", input, got, want)
		}
	}
}
