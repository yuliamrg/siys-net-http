package orderreview

import (
	"context"
	"errors"
	"math"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
	"github.com/yuliamrg/siys-net-http/internal/siysapi"
)

func parsed(t *testing.T, text string) *jsvalue.Value {
	t.Helper()
	value, err := jsvalue.Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func TestRegisteredActionsHaveACatalogEntryAndEveryOtherActionFailsClosed(t *testing.T) {
	implemented := []string{}
	for name := range actions {
		if _, known := specOf(name); !known {
			t.Errorf("%s no está en el catálogo", name)
		}
		implemented = append(implemented, name)
	}
	sort.Strings(implemented)
	equalStrings(t, implemented, []string{"setActivityVisibility", "setImageVisibility"})

	// Las acciones del catálogo que esta CLI todavía no porta se rechazan antes de cualquier
	// HTTP con el mismo error que TypeScript da a una acción desconocida.
	for _, spec := range actionSpecs {
		if _, ok := actions[spec.Name]; ok {
			continue
		}
		draft := obj{"schemaVersion": "1.3", "status": "approved", "order": obj{"code": "007644", "orderId": "order-1"},
			"reviews": []any{obj{"original": obj{}, "proposed": obj{}, "operations": []any{obj{"operationId": "op-" + spec.Name, "action": spec.Name}}}}}
		api := newFake(t, nil)
		failsWith(t, api, draft, contract13(), confirm, "Operación op-"+spec.Name+" inválida.")
		noRequests(t, api)
	}
}

func TestRegisterRejectsDuplicatesAndActionsWithoutACatalogEntry(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("registrar dos veces la misma acción debe fallar")
		}
	}()
	Register(visibility{name: "setActivityVisibility"})
}

func TestRegisterRejectsActionsWithoutACatalogEntry(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("una acción sin ficha en el catálogo no puede registrarse")
		}
	}()
	Register(visibility{name: "inventada"})
}

func TestUnknownActionsAndShapes(t *testing.T) {
	cases := map[string]obj{
		"acción desconocida":  {"operationId": "frob-op-1", "action": "frobnicate"},
		"sin acción":          {"operationId": "frob-op-1"},
		"operationId corto":   {"operationId": "ab", "action": "setActivityVisibility"},
		"sin operationId":     {"action": "setActivityVisibility"},
		"operación no objeto": nil,
		"visible no booleano": {"operationId": "vis-bool-1", "action": "setActivityVisibility", "taskId": "t", "activityId": "a", "original": obj{"visible": "si"}, "proposed": obj{"visible": false}},
		"imagen sin archivo":  {"operationId": "vis-img-1", "action": "setImageVisibility", "taskId": "t", "activityId": "a", "original": obj{"visible": true}, "proposed": obj{"visible": false}},
		"sin propuesta":       {"operationId": "vis-prop-1", "action": "setActivityVisibility", "taskId": "t", "activityId": "a", "original": obj{"visible": true}},
		"sin estado original": {"operationId": "vis-orig-1", "action": "setActivityVisibility", "taskId": "t", "activityId": "a", "proposed": obj{"visible": true}},
	}
	for name, operation := range cases {
		t.Run(name, func(t *testing.T) {
			var op any = operation
			if operation == nil {
				op = "texto"
			}
			api := newFake(t, nil)
			failsWith(t, api, draft11("approved", op), contract11(), confirm, "")
			noRequests(t, api)
		})
	}
}

func TestBatchRulesAreEvaluatedByNameInTheOrderOfTypeScript(t *testing.T) {
	item := func(action string) WorkItem { return &ReviewAction{OperationIDValue: "op-" + action, Action: action} }
	field := &Change{Entity: "maintenance", MaintenanceID: "m", Field: "observations"}
	cases := []struct {
		name    string
		items   []WorkItem
		message string
	}{
		{"dos finalizeOrder", []WorkItem{item("finalizeOrder"), item("finalizeOrder")}, "solo puede contener un finalizeOrder"},
		{"dos closeOrder", []WorkItem{item("closeOrder"), item("closeOrder")}, "solo puede contener un closeOrder"},
		{"close y finalize", []WorkItem{item("closeOrder"), item("finalizeOrder")}, "closeOrder y finalizeOrder no pueden coexistir"},
		{"finalize no es la última mutación", []WorkItem{item("finalizeOrder"), item("addTaskGeneral")}, "finalizeOrder debe ser la última mutación efectiva"},
		{"close no es la última mutación", []WorkItem{item("closeOrder"), item("addTaskGeneral")}, "closeOrder debe ser la última mutación efectiva"},
		{"dos startOrder", []WorkItem{item("startOrder"), item("startOrder")}, "solo puede contener un startOrder"},
		{"start y finalize", []WorkItem{item("startOrder"), item("finalizeOrder")}, "lotes separados"},
		{"close con una mejora previa", []WorkItem{item("addTaskGeneral"), item("closeOrder")}, "closeOrder debe ser la única operación del lote"},
		{"close con un cambio de campo previo", []WorkItem{field, item("closeOrder")}, "closeOrder debe ser la única operación del lote"},
		{"lote vacío", nil, "no contiene cambios ni operaciones"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := validateBatch(c.items); err == nil || !strings.Contains(err.Error(), c.message) {
				t.Fatalf("%v", err)
			}
		})
	}
	for _, valid := range [][]WorkItem{
		{item("startOrder")}, {item("addTaskGeneral"), item("finalizeOrder")}, {field, item("setActivityVisibility"), item("finalizeOrder")}, {item("closeOrder")},
	} {
		if err := validateBatch(valid); err != nil {
			t.Fatalf("%v", err)
		}
	}
}

func TestNormalizeNameMatchesTheTypeScriptRules(t *testing.T) {
	for input, want := range map[string]string{
		"General": "general", "  GENERAL  ": "general", "Revisión-General": "revision general", "a_b/c": "a b c",
		"-a-": " a ", "a  -  b": "a b", "ÁÉÍÓÚ ñ": "aeiou n", "": "", "a b\tc": "a b c",
	} {
		if got := normalizeName(input); got != want {
			t.Errorf("normalizeName(%q) = %q, esperado %q", input, got, want)
		}
	}
}

func TestJSNumberFollowsJavaScript(t *testing.T) {
	cases := map[string]float64{`2`: 2, `"2"`: 2, `" 2 "`: 2, `true`: 1, `false`: 0, `null`: 0, `""`: 0, `[2]`: 2, `[]`: 0, `"0x10"`: 16}
	for text, want := range cases {
		if got := jsNumber(parsed(t, text)); got != want {
			t.Errorf("Number(%s) = %v, esperado %v", text, got, want)
		}
	}
	for _, text := range []string{`"x"`, `{}`, `[1,2]`, `"1,2"`} {
		if got := jsNumber(parsed(t, text)); !math.IsNaN(got) {
			t.Errorf("Number(%s) = %v, esperado NaN", text, got)
		}
	}
	if !math.IsNaN(jsNumber(nil)) {
		t.Error("Number(undefined) es NaN")
	}
}

func TestEqualityAndPathsFollowJavaScript(t *testing.T) {
	null, missing, text := parsed(t, `null`), (*jsvalue.Value)(nil), parsed(t, `"a"`)
	if !equalFieldValue(null, missing) || !equalFieldValue(missing, null) || !equalFieldValue(null, null) || equalFieldValue(text, missing) || equalFieldValue(null, text) {
		t.Fatal("null y ausente son el mismo vacío, y solo ellos")
	}
	if equal(null, missing) || !equal(missing, missing) || !equal(parsed(t, `{"a":[1,2]}`), parsed(t, ` {"a": [1, 2]}`)) || equal(parsed(t, `{"a":1,"b":2}`), parsed(t, `{"b":2,"a":1}`)) {
		t.Fatal("equal compara JSON.stringify")
	}
	tree := parsed(t, `{"a":{"b":[{"c":"x"}]},"n":null,"s":"txt"}`)
	if got := getPath(tree, "a.b.0.c"); got == nil || got.Str != "x" {
		t.Fatalf("%v", got)
	}
	for _, path := range []string{"a.x", "n.z", "s.length", "a.b.9", "z"} {
		if getPath(tree, path) != nil {
			t.Errorf("getPath(%s) debe ser undefined", path)
		}
	}
	body := jsvalue.EmptyObject()
	setPath(body, "observationsCorrected.reply", jsvalue.NewString("x"))
	setPath(body, "other", jsvalue.NewNumber(1))
	if got := jsvalue.Stringify(body); got != `{"observationsCorrected":{"reply":"x"},"other":1}` {
		t.Fatal(got)
	}
}

func TestEndpointForEncodesValuesAndRequiresEveryPlaceholder(t *testing.T) {
	got, err := EndpointFor("/maintenance/{maintenanceId}/task/{taskIndex}/x/{fileId}?o={orderId}", map[string]string{"maintenanceId": "a b/ñ", "taskIndex": "1", "fileId": "id", "orderId": "o"})
	if err != nil || got != "/maintenance/a%20b%2F%C3%B1/task/1/x/id?o=o" {
		t.Fatalf("%q %v", got, err)
	}
	_, err = EndpointFor("/maintenance/{maintenanceId}/task/{taskId}", map[string]string{"maintenanceId": "m"})
	if err == nil || err.Error() != "El contrato exige taskId, pero la operación no lo tiene." {
		t.Fatalf("%v", err)
	}
	if got, _ := EndpointFor("/literal/{otro}", nil); got != "/literal/{otro}" {
		t.Fatalf("los marcadores desconocidos no se tocan: %s", got)
	}
}

func TestAuditEncodingUsesTheTypeScriptKeyOrder(t *testing.T) {
	two, zero := 2, 0
	stateTwo, stateZero := 2.0, 0.0
	yes, no := true, false
	step := AuditStep{OperationID: "op", Action: "a", Step: "s", Status: StepCompleted, OrderID: "o", MaintenanceID: "m", TaskID: "t", ActivityID: "x", FileID: "f",
		TaskIndex: &zero, ActivityIndex: &two, StateBefore: &stateTwo, StateAfter: &stateZero, CloseBefore: &yes, CloseAfter: &no, Error: "e"}
	want := `{"operationId":"op","action":"a","step":"s","status":"completed","orderId":"o","maintenanceId":"m","taskId":"t","activityId":"x","fileId":"f","taskIndex":0,"activityIndex":2,"stateBefore":2,"stateAfter":0,"closeBefore":true,"closeAfter":false,"error":"e"}`
	if got := jsvalue.Stringify(step.Encode()); got != want {
		t.Fatalf("\n%s\n%s", got, want)
	}
	if got := jsvalue.Stringify(AuditStep{OperationID: "op", Action: "a", Step: "s", Status: StepFailed}.Encode()); got != `{"operationId":"op","action":"a","step":"s","status":"failed"}` {
		t.Fatal(got)
	}

	change := &Change{Entity: "activity", MaintenanceID: "m", TaskID: "t", ActivityID: "a", Field: "reply", Original: nil, Proposed: parsed(t, `"x"`), Force: true}
	change.SetWrites(1)
	if got := jsvalue.Stringify(change.Encode()); got != `{"kind":"field","entity":"activity","maintenanceId":"m","taskId":"t","activityId":"a","field":"reply","proposed":"x","force":true,"writes":1}` {
		t.Fatal(got)
	}
	action := &ReviewAction{OperationIDValue: "op-vis-1", Action: "setImageVisibility", MaintenanceID: "m", TaskID: "t", ActivityID: "a", FileID: "f", Original: parsed(t, `{"visible":true}`), Proposed: parsed(t, `{"visible":false}`)}
	if got := jsvalue.Stringify(action.Encode()); got != `{"kind":"action","operationId":"op-vis-1","action":"setImageVisibility","maintenanceId":"m","taskId":"t","activityId":"a","fileId":"f","original":{"visible":true},"proposed":{"visible":false}}` {
		t.Fatal(got)
	}
}

func TestOperationIDsOfFieldChangesDependOnTheirPositionInTheBatch(t *testing.T) {
	change := &Change{Entity: "task", MaintenanceID: "maintenance-1", Field: "name"}
	if got := change.OperationID(1); got != "field-2-maintenance-1-task-name" {
		t.Fatal(got)
	}
}

func TestSendKeepsTheTypedTimeoutAndSaysTheWriteWasNotRetried(t *testing.T) {
	api := newFake(t, func(request) reply {
		return reply{Err: &clierr.Error{Category: clierr.Network, Code: "timeout", Message: "Tiempo de espera agotado después de 1 ms durante PUT /x.", Operation: "PUT /x", Retryable: true}}
	})
	env := &Env{API: api}
	_, err := env.Send(context.Background(), "PUT", "maintenance/a?field=visible", jsvalue.EmptyObject(), ResponseJSON)
	typed := clierr.As(err)
	if typed.Code != "timeout" || typed.Message != "Tiempo de espera al escribir PUT /maintenance/a?field=visible. No se reintentó: verifica la orden antes de continuar." || !isAmbiguousWrite(err) {
		t.Fatalf("%+v", typed)
	}
	if api.Calls[0].Path != "/maintenance/a?field=visible" {
		t.Fatalf("la ruta se normaliza con barra inicial: %s", api.Calls[0].Path)
	}
}

func TestSendInterpretsTheResponseAccordingToTheContractModality(t *testing.T) {
	respond := func(text string) *Env {
		return &Env{API: newFake(t, func(request) reply { return reply{Text: text} })}
	}
	if result, err := respond("").Send(context.Background(), "POST", "/x", nil, ResponseJSON); err != nil || jsvalue.Stringify(result.Value) != "{}" {
		t.Fatalf("una respuesta vacía es {}: %v", err)
	}
	if result, err := respond("ok").Send(context.Background(), "POST", "/x", nil, ResponseText); err != nil || result.Text != "ok" {
		t.Fatalf("modalidad text: %v", err)
	}
	if result, err := respond("cualquier cosa").Send(context.Background(), "POST", "/x", nil, ResponseEmpty); err != nil || jsvalue.Stringify(result.Value) != "{}" {
		t.Fatalf("modalidad empty: %v", err)
	}
	if result, err := respond(`{"_id":"a"}`).Send(context.Background(), "POST", "/x", nil, ResponseJSON); err != nil || result.Value.Get("_id").Str != "a" {
		t.Fatalf("modalidad json: %v", err)
	}
	_, err := respond("ok").Send(context.Background(), "POST", "/x?q=1", nil, ResponseJSON)
	typed := clierr.As(err)
	if typed.Code != "invalid_response" || typed.Message != "El servicio devolvió JSON inválido durante POST /x?q=1." || !isAmbiguousWrite(err) {
		t.Fatalf("%+v", typed)
	}
}

func TestAmbiguityIsDecidedByTypedCodesNeverByMessageText(t *testing.T) {
	for _, c := range []struct {
		err       error
		ambiguous bool
	}{
		{&clierr.Error{Code: "timeout"}, true},
		{&clierr.Error{Code: "transport_error"}, true},
		{&clierr.Error{Code: "invalid_response"}, true},
		{&clierr.Error{Code: "http_error", HTTPStatus: 500}, true},
		{&clierr.Error{Code: "http_error", HTTPStatus: 503}, true},
		{&clierr.Error{Code: "http_error", HTTPStatus: 400}, false},
		{&clierr.Error{Code: "rate_limited", HTTPStatus: 429}, false},
		{&clierr.Error{Code: "unauthorized", Category: clierr.Auth, HTTPStatus: 401}, false},
		{errors.New("Tiempo de espera al escribir PUT /x"), false},
		{&clierr.Error{Code: "internal_error", Message: "Tiempo de espera agotado timeout 500"}, false},
	} {
		if got := isAmbiguousWrite(c.err); got != c.ambiguous {
			t.Errorf("%v: ambigua=%v", c.err, got)
		}
	}
	if !IsNotFound(&clierr.Error{HTTPStatus: 404}) || IsNotFound(&clierr.Error{Message: "404"}) || IsNotFound(errors.New("404")) {
		t.Error("IsNotFound lee el estado HTTP tipado")
	}
	if !IsAuthError(&clierr.Error{Category: clierr.Auth}) || IsAuthError(&clierr.Error{Message: "401 token"}) {
		t.Error("IsAuthError lee la categoría tipada")
	}
}

func TestProgressErrorsStopTheRunAndKeepThePartialAudit(t *testing.T) {
	state := defaultMaintenance()
	api := newFake(t, legacyServer(state))
	boom := errors.New("corte simulado")
	_, err := apply(t, api, draft10("approved"), contract10(), Options{Confirm: true, OnProgress: func(r *Result) error {
		if len(r.Steps) == 1 {
			return boom
		}
		return nil
	}})
	partial := PartialResult(err)
	if !errors.Is(err, boom) || partial == nil || partial.Audit.Status != AuditFailed {
		t.Fatalf("%v %+v", err, partial)
	}
	// El primer cambio se escribió y su paso completed quedó en la auditoría (el corte llegó
	// antes de contarlo como aplicado): la reanudación lo da por hecho y no lo repite.
	if len(api.writes()) != 1 || partial.Steps[0].Status != StepCompleted || len(partial.Applied) != 0 {
		t.Fatalf("escrituras %v, pasos %+v", api.writes(), partial.Steps)
	}
	last := partial.Steps[len(partial.Steps)-1]
	if last.Step != "operation" || last.Status != StepFailed || last.Error != "corte simulado" {
		t.Fatalf("%+v", last)
	}
}

func TestAuditIsWrittenAtomicallyWithTheTypeScriptFileFormat(t *testing.T) {
	api := newFake(t, func(request) reply { return ok(defaultMaintenance()) })
	result := mustApply(t, api, draft10("draft"), contract10(), Options{Now: func() time.Time { return time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC) }})
	dir := t.TempDir()
	output := AuditOutputPath(result.OrderCode, dir, time.Date(2026, 12, 14, 12, 0, 0, 123_000_000, time.UTC))
	if !strings.HasSuffix(output, "order-apply-007393-2026-12-14T12-00-00-123Z.json") {
		t.Fatal(output)
	}
	if err := WriteAudit(output, result); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(output)
	if err != nil || !strings.HasSuffix(string(raw), "\n") || !strings.HasPrefix(string(raw), "{\n  \"dryRun\": true,\n  \"orderCode\": \"007393\",") {
		t.Fatalf("%v\n%s", err, raw)
	}
	if result.Audit.GeneratedAt != "2026-12-14T12:00:00.000Z" {
		t.Fatal(result.Audit.GeneratedAt)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Fatalf("no deben quedar temporales: %v", entries)
	}
}

func TestSupportedSchemaVersions(t *testing.T) {
	equalStrings(t, SupportedSchemas, []string{"1.0", "1.1", "1.2", "1.3"})
	for schema, want := range map[string]string{"1.0": "", "1.1": "", "1.2": "0.4.0", "1.3": "0.5.0"} {
		if got, known := MinimumCLIVersion(schema); !known || got != want {
			t.Errorf("MinimumCLIVersion(%s) = %q, %v", schema, got, known)
		}
	}
	if _, known := MinimumCLIVersion("1.4"); known {
		t.Error("una versión desconocida no tiene mínimo")
	}
	for _, version := range []string{"", "1", "1.4", "2.0", "1.0.0"} {
		if isSupportedSchema(version) {
			t.Errorf("%q no es una versión admitida", version)
		}
	}
}

var _ = siysapi.EncodeURIComponent
