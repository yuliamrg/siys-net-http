package ordercreate

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
)

func TestSimulationBuildsExactPayloadUsingOnlyGET(t *testing.T) {
	api := newAPI(catalogs{}, nil, nil)
	sim := mustSimulate(t, api, request(t, nil))

	if !sim.Validation.Ready || len(sim.Validation.Blockers) != 0 {
		t.Fatalf("validación %+v", sim.Validation)
	}
	want := Payload{
		Equipments: []string{"equipment-1"}, Type: "type-1", Customer: "customer-1", Subsidiary: "subsidiary-1",
		Material: "Herramientas manuales", Observations: "Prueba de simulacion sin escritura.", Users: []string{"technician-1"},
		Dates: []DatePayload{{Start: "2026-08-03T13:00:00.000Z", End: "2026-08-03T14:00:00.000Z", User: "technician-1"}},
	}
	if !reflect.DeepEqual(sim.Payload, want) {
		t.Fatalf("payload %+v", sim.Payload)
	}
	if sim.Safety != (Safety{SiysWritesAttempted: 0, CatalogAndAvailabilityMethod: "GET", OrderEndpointCalled: false}) {
		t.Fatalf("seguridad %+v", sim.Safety)
	}
	if len(api.calls) != 6 || api.count("GET") != 6 {
		t.Fatalf("llamadas %v", api.paths())
	}
	for _, path := range api.paths() {
		if path == "/order" {
			t.Fatal("la simulación no toca /order")
		}
	}
	found := false
	for _, path := range api.paths() {
		found = found || strings.Contains(path, "start=2026-08-03T08%3A00%3A00-05%3A00")
	}
	if !found {
		t.Fatalf("falta la hora con desfase en %v", api.paths())
	}
}

func TestSimulationBlocksWhenTechnicianUnavailable(t *testing.T) {
	sim := mustSimulate(t, newAPI(catalogs{available: func() bool { return false }}, nil, nil), request(t, nil))
	if sim.Validation.Ready || len(sim.Validation.Blockers) != 1 || !strings.Contains(sim.Validation.Blockers[0], "no disponible") {
		t.Fatalf("%+v", sim.Validation)
	}
	if len(sim.Payload.Dates) != 1 {
		t.Fatal("el payload se arma aunque no haya disponibilidad")
	}
}

func TestInvalidSchemasFailBeforeAnyHTTPRequest(t *testing.T) {
	cases := []struct {
		name      string
		overrides map[string]any
		want      string
	}{
		{"modo plan", map[string]any{"mode": "plan"}, `mode debe ser "manual"`},
		{"sin equipos", map[string]any{"equipmentIds": []string{}}, "al menos un equipo"},
		{"fecha inexistente", map[string]any{"schedule": []map[string]any{{"startLocal": "2026-02-30T08:00:00", "endLocal": "2026-08-03T09:00:00", "technicianId": "technician-1"}}}, "no es una fecha valida"},
		{"minutos fuera de rango", map[string]any{"schedule": []map[string]any{{"startLocal": "2026-08-03T08:15:00", "endLocal": "2026-08-03T09:00:00", "technicianId": "technician-1"}}}, "intervalos de 30 minutos"},
		{"campo prohibido", map[string]any{"users": []string{"technician-1"}}, "campos no admitidos: users"},
		{"fin antes de inicio", map[string]any{"schedule": []map[string]any{{"startLocal": "2026-08-03T08:30:00", "endLocal": "2026-08-03T08:00:00", "technicianId": "technician-1"}}}, "no puede terminar antes de iniciar"},
		{"solape", map[string]any{"schedule": []map[string]any{
			{"startLocal": "2026-08-03T08:00:00", "endLocal": "2026-08-03T09:00:00", "technicianId": "technician-1"},
			{"startLocal": "2026-08-03T08:30:00", "endLocal": "2026-08-03T09:30:00", "technicianId": "technician-1"}}}, "se solapan"},
		{"cliente id y nombre", map[string]any{"customerName": "Coopidrogas"}, "customerId y customerName"},
		{"sede id y nombre", map[string]any{"subsidiaryName": "Cali"}, "subsidiaryId y subsidiaryName"},
		{"tipo id y nombre", map[string]any{"orderTypeName": "Emergencia"}, "orderTypeId y orderTypeName"},
		{"equipos ids y nombres", map[string]any{"equipmentNames": []string{"UMA 3"}}, "equipmentIds y equipmentNames"},
		{"tecnico id y nombre", map[string]any{"schedule": []map[string]any{{"startLocal": "2026-08-03T08:00:00", "endLocal": "2026-08-03T09:00:00", "technicianId": "technician-1", "technicianName": "Heiner"}}}, "technicianId y technicianName"},
		{"zona horaria", map[string]any{"timeZone": "UTC"}, "America/Bogota"},
		{"ids repetidos", map[string]any{"equipmentIds": []string{"a", "a"}}, "ID duplicado a"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			api := newAPI(catalogs{}, nil, nil)
			_, err := Run(context.Background(), api, request(t, tc.overrides), Options{})
			typed := wantError(t, err, tc.want)
			if typed.Category != clierr.Usage {
				t.Fatalf("categoría %s", typed.Category)
			}
			if len(api.calls) != 0 {
				t.Fatalf("hubo %d llamadas", len(api.calls))
			}
		})
	}
}

func TestInvalidFiles(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, data []byte) string {
		file := filepath.Join(dir, name)
		if err := os.WriteFile(file, data, 0o600); err != nil {
			t.Fatal(err)
		}
		return file
	}
	api := newAPI(catalogs{}, nil, nil)
	for name, tc := range map[string]struct {
		data []byte
		want string
	}{
		"bom":      {[]byte("\xef\xbb\xbf{}"), "no debe contener BOM"},
		"mojibake": {[]byte(`{"material":"CÃ³digo"}`), "mojibake"},
		"json":     {[]byte(`{`), "no es JSON válido"},
		"arreglo":  {[]byte(`[]`), "debe ser un objeto JSON"},
	} {
		_, err := Run(context.Background(), api, write(name+".json", tc.data), Options{})
		wantError(t, err, tc.want)
	}
	_, err := Run(context.Background(), api, filepath.Join(dir, "no-existe.json"), Options{})
	if typed := clierr.As(err); typed.Category != clierr.IO {
		t.Fatalf("un archivo inexistente es de E/S: %+v", typed)
	}
	if len(api.calls) != 0 {
		t.Fatal("sin llamadas")
	}
}

func TestCatalogInconsistencies(t *testing.T) {
	t.Run("equipo inexistente", func(t *testing.T) {
		api := newAPI(catalogs{equipment: `[]`}, nil, nil)
		_, err := Run(context.Background(), api, request(t, nil), Options{})
		wantError(t, err, "equipo activo equipment-1 no existe")
	})
	t.Run("usuario sin marca de tecnico", func(t *testing.T) {
		api := newAPI(catalogs{user: `[{"_id":"technician-1","itIsTechnical":false}]`}, nil, nil)
		_, err := Run(context.Background(), api, request(t, nil), Options{})
		wantError(t, err, "no esta marcado como tecnico")
	})
	t.Run("lista invalida", func(t *testing.T) {
		api := newAPI(catalogs{customer: `{"docs":"x"}`}, nil, nil)
		_, err := Run(context.Background(), api, request(t, nil), Options{})
		wantError(t, err, "Respuesta invalida de clientes")
	})
	t.Run("disponibilidad sin booleano", func(t *testing.T) {
		api := &fakeAPI{get: func(path string) (string, error) {
			if strings.Contains(path, "/itAvailable?") {
				return `{"available":"si"}`, nil
			}
			return catalogs{}.handler(nil)(path)
		}}
		_, err := Run(context.Background(), api, request(t, nil), Options{})
		wantError(t, err, "no contiene available booleano")
	})
}

func TestNameResolutionThroughScopedCatalogs(t *testing.T) {
	api := newAPI(nameCatalogs(), nil, nil)
	sim := mustSimulate(t, api, request(t, nameOverrides()))

	if sim.Request.CustomerName != "COOPIDROGAS" || sim.Request.SubsidiaryName != "cali" || sim.Request.OrderTypeName != "LLAMADA DE EMERGENCIA" {
		t.Fatalf("la solicitud conserva los nombres: %+v", sim.Request)
	}
	want := Resolved{
		Customer: Entity{"customer-name-id", "Coopidrogás"}, Subsidiary: Entity{"subsidiary-name-id", "CÁLI"},
		OrderType:  Entity{"type-name-id", "Llamada de emergencia"},
		Equipments: []Entity{{"equipment-name-id", "UMA-3"}}, Technicians: []Entity{{"technician-name-id", "Heíner   Sebastián"}},
	}
	if !reflect.DeepEqual(sim.Resolved, want) {
		t.Fatalf("resuelto %+v", sim.Resolved)
	}
	if sim.Payload.Customer != "customer-name-id" || sim.Payload.Users[0] != "technician-name-id" || sim.Payload.Equipments[0] != "equipment-name-id" {
		t.Fatalf("payload %+v", sim.Payload)
	}
	paths := api.paths()
	if len(paths) != 6 || api.count("GET") != 6 {
		t.Fatalf("llamadas %v", paths)
	}
	// Sede y equipos dependen del cliente y de la sede ya resueltos.
	if !strings.HasPrefix(paths[3], "/subsidiary?customer=customer-name-id") ||
		!strings.HasPrefix(paths[4], "/equipment?subsidiary=subsidiary-name-id&active=1") ||
		!strings.HasPrefix(paths[5], "/user/technician-name-id/itAvailable?") {
		t.Fatalf("orden de las lecturas %v", paths)
	}
	first := map[string]bool{paths[0]: true, paths[1]: true, paths[2]: true}
	if !first["/customer"] || !first["/order-type"] || !first["/user"] {
		t.Fatalf("las tres primeras lecturas %v", paths[:3])
	}
}

func TestEquipmentSeparatorVariantsAndPointSchedules(t *testing.T) {
	for _, name := range []string{"UMA 3", "UMA-3", "UMA #3", "UMA#3", "uma # 3"} {
		overrides := nameOverrides()
		overrides["equipmentNames"] = []string{name}
		overrides["schedule"] = []map[string]any{{"startLocal": "2026-08-03T08:00:00", "endLocal": "2026-08-03T08:00:00", "technicianName": "heiner sebastian"}}
		sim := mustSimulate(t, newAPI(nameCatalogs(), nil, nil), request(t, overrides))
		if !reflect.DeepEqual(sim.Resolved.Equipments, []Entity{{"equipment-name-id", "UMA-3"}}) {
			t.Fatalf("%s: %+v", name, sim.Resolved.Equipments)
		}
		if !reflect.DeepEqual(sim.Payload.Dates, []DatePayload{{Start: "2026-08-03T13:00:00.000Z", End: "2026-08-03T13:00:00.000Z", User: "technician-name-id"}}) {
			t.Fatalf("franja puntual %+v", sim.Payload.Dates)
		}
	}
	for _, name := range []string{"UMA03", "Unidad Manejadora 3"} {
		overrides := nameOverrides()
		overrides["equipmentNames"] = []string{name}
		catalog := nameCatalogs()
		catalog.equipment = `[{"_id":"equipment-name-id","name":"UMA#3"}]`
		_, err := Run(context.Background(), newAPI(catalog, nil, nil), request(t, overrides), Options{})
		wantError(t, err, "equipo activo con nombre exacto", "no existe")
	}
}

func TestPointScheduleWithIDs(t *testing.T) {
	api := newAPI(catalogs{}, nil, nil)
	overrides := map[string]any{"schedule": []map[string]any{{"startLocal": "2026-08-03T08:00:00", "endLocal": "2026-08-03T08:00:00", "technicianId": "technician-1"}}}
	sim := mustSimulate(t, api, request(t, overrides))
	if sim.Payload.Dates[0].Start != "2026-08-03T13:00:00.000Z" || sim.Payload.Dates[0].End != sim.Payload.Dates[0].Start {
		t.Fatalf("%+v", sim.Payload.Dates)
	}
	if !sim.Availability[0].Available || sim.Availability[0].StartLocal != sim.Availability[0].EndLocal {
		t.Fatalf("%+v", sim.Availability)
	}
	if api.countPath("end=2026-08-03T08%3A00%3A00-05%3A00") != 1 {
		t.Fatalf("%v", api.paths())
	}
}

func TestCustomerNameZeroAndAmbiguousMatches(t *testing.T) {
	catalog := nameCatalogs()
	catalog.customer = `[{"_id":"different-customer","name":"Otra empresa"}]`
	_, err := Run(context.Background(), newAPI(catalog, nil, nil), request(t, nameOverrides()), Options{})
	wantError(t, err, `cliente con nombre exacto "COOPIDROGAS" no existe`)

	catalog.customer = `[{"_id":"customer-a","name":"Coopidrogás"},{"_id":"customer-b","name":"COOPIDROGAS"}]`
	_, err = Run(context.Background(), newAPI(catalog, nil, nil), request(t, nameOverrides()), Options{})
	typed := wantError(t, err, "ambiguo", "customer-a", "customer-b")
	if typed.Category != clierr.Safety {
		t.Fatalf("una coincidencia ambigua es de seguridad: %s", typed.Category)
	}
}

func TestSiteResolvesOnlyFromCustomerScopedResponse(t *testing.T) {
	catalog := nameCatalogs()
	catalog.subsidiary = `[{"_id":"other-customer-site","name":"Bogotá"}]`
	api := newAPI(catalog, nil, nil)
	_, err := Run(context.Background(), api, request(t, nameOverrides()), Options{})
	wantError(t, err, `sede con nombre exacto "cali" no existe del cliente "Coopidrogás" (ID: customer-name-id)`)
	if api.countPath("/subsidiary?customer=customer-name-id") != 1 || api.countPath("/equipment?") != 0 {
		t.Fatalf("%v", api.paths())
	}
}

func TestDuplicateEquipmentNamesInSite(t *testing.T) {
	catalog := nameCatalogs()
	catalog.equipment = `[{"_id":"equipment-a","name":"UMA 3"},{"_id":"equipment-b","name":"UMA-3"}]`
	api := newAPI(catalog, nil, nil)
	_, err := Run(context.Background(), api, request(t, nameOverrides()), Options{})
	wantError(t, err, "ambiguo", `sede "CÁLI" (ID: subsidiary-name-id)`, "equipment-a", "equipment-b")
	if api.countPath("/equipment?subsidiary=subsidiary-name-id&active=1") != 1 {
		t.Fatalf("%v", api.paths())
	}
}

func TestTechnicianNameIgnoresNonTechnicalUsers(t *testing.T) {
	catalog := nameCatalogs()
	catalog.user = `[{"_id":"not-a-technician","name":"Heiner Sebastian","itIsTechnical":false}]`
	api := newAPI(catalog, nil, nil)
	_, err := Run(context.Background(), api, request(t, nameOverrides()), Options{})
	wantError(t, err, `tecnico con nombre exacto "heiner sebastian" no existe`, "usuarios marcados como tecnicos")
	if api.countPath("/itAvailable?") != 0 {
		t.Fatal("no consulta disponibilidad")
	}
}

func TestOrderTypeByNameOrDescription(t *testing.T) {
	catalog := nameCatalogs()
	catalog.orderType = `[]`
	_, err := Run(context.Background(), newAPI(catalog, nil, nil), request(t, nameOverrides()), Options{})
	wantError(t, err, `tipo de orden con nombre exacto "LLAMADA DE EMERGENCIA" no existe`)

	catalog.orderType = `[{"_id":"type-a","name":"Llamada de emergencia"},{"_id":"type-b","description":"LLAMADA DE EMERGENCIA"}]`
	_, err = Run(context.Background(), newAPI(catalog, nil, nil), request(t, nameOverrides()), Options{})
	wantError(t, err, "ambiguo", "type-a", "type-b")
}

func TestScheduleOverlapAfterResolvingNames(t *testing.T) {
	overrides := nameOverrides()
	overrides["schedule"] = []map[string]any{
		{"startLocal": "2026-08-03T08:00:00", "endLocal": "2026-08-03T09:00:00", "technicianName": "heiner sebastian"},
		{"startLocal": "2026-08-03T08:30:00", "endLocal": "2026-08-03T10:00:00", "technicianId": "technician-name-id"},
	}
	_, err := Run(context.Background(), newAPI(nameCatalogs(), nil, nil), request(t, overrides), Options{})
	wantError(t, err, "se solapan para el mismo tecnico resuelto (technician-name-id)")
}

func TestSimulationJSONKeysAndOrder(t *testing.T) {
	sim := mustSimulate(t, newAPI(catalogs{}, nil, nil), request(t, nil))
	data := encode(t, sim)
	var top map[string]json.RawMessage
	if err := json.Unmarshal(data, &top); err != nil {
		t.Fatal(err)
	}
	keys := orderedKeys(t, data)
	want := []string{"schemaVersion", "kind", "dryRun", "simulatedAt", "source", "request", "resolved", "availability", "payload", "validation", "safety"}
	if !reflect.DeepEqual(keys, want) {
		t.Fatalf("claves %v", keys)
	}
	if !strings.Contains(string(data), `"siysWritesAttempted": 0`) || !strings.Contains(string(data), `"blockers": []`) {
		t.Fatalf("%s", data)
	}
	if got := SimulationOutputPath("exports", "20260802-120000"); got != filepath.Join("exports", "order-create-simulation-20260802-120000.json") {
		t.Fatal(got)
	}
	if got := AuditOutputPath("exports", "20260802-120000"); got != filepath.Join("exports", "order-create-audit-20260802-120000.json") {
		t.Fatal(got)
	}
	if got := Timestamp(fixedNow); got != "2026-08-02T12-00-00-000Z" {
		t.Fatal(got)
	}
}

func TestNormalizeName(t *testing.T) {
	for in, want := range map[string]string{
		"  Heíner   Sebastián ": "heiner sebastian", "CÁLI": "cali", "Unidad_Manejadora/3": "unidad manejadora 3",
		"a - b": "a b", "-x": " x", "COOPIDROGAS": "coopidrogas",
	} {
		if got := normalizeName(in); got != want {
			t.Errorf("normalizeName(%q) = %q, quería %q", in, got, want)
		}
	}
	if got := normalizeEquipmentName("UMA # 3"); got != "uma 3" {
		t.Errorf("normalizeEquipmentName = %q", got)
	}
}

func TestEncodeURIComponent(t *testing.T) {
	if got := encodeURIComponent("a b+c!'()*:/é"); got != "a%20b%2Bc!'()*%3A%2F%C3%A9" {
		t.Fatal(got)
	}
}
