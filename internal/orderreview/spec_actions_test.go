package orderreview

import (
	"errors"
	"strings"
	"testing"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

// parseReviewFromObject valida un borrador sin leer archivos ni contrato.
func parseReviewFromObject(t *testing.T, draft obj) (*Review, error) {
	t.Helper()
	text := jsonText(t, draft)
	value, err := jsvalue.Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return parseReview(value, false)
}

// Escenarios portados de tests/order-review.spec.ts: visibilidad (esquema 1.1), versiones y
// referencias (esquema 1.2 y 1.3) y reconciliación tras una escritura ambigua.

// spec: exposes desired image visibility while using the SIYS toggle endpoint
func TestExposesDesiredImageVisibilityWhileUsingTheSiysToggleEndpoint(t *testing.T) {
	state := actionState()
	api := newFake(t, func(r request) reply {
		if r.Method == "GET" {
			return ok(state)
		}
		targetActivity(state)["hiddenFile"] = []any{obj{"_id": "file-1"}}
		return ok(obj{})
	})
	result := mustApply(t, api, draft11("approved", imageVisibilityOp("image-visible-1", true, false)), contract11(), confirm)
	if len(result.Applied) != 1 {
		t.Fatalf("aplicados %d", len(result.Applied))
	}
	// Los índices de tarea y actividad se resuelven por ID: la tarea es la segunda y la actividad la segunda.
	equalStrings(t, api.writes(), []string{`PATCH /maintenance/maintenance-1/task/1/activity/1/file/file-1/toggle-hidden`})
	last := result.Steps[len(result.Steps)-1]
	if last.Step != "visibility" || last.Status != StepCompleted || last.FileID != "file-1" || *last.TaskIndex != 1 || *last.ActivityIndex != 1 {
		t.Fatalf("paso %+v", last)
	}
}

// spec: sets whole-activity visibility with a boolean body and supports alreadyApplied
func TestSetsWholeActivityVisibilityWithABooleanBodyAndSupportsAlreadyApplied(t *testing.T) {
	state := actionState()
	api := newFake(t, func(r request) reply {
		if r.Method == "GET" {
			return ok(state)
		}
		targetActivity(state)["visible"] = false
		return ok(obj{})
	})
	draft := draft11("approved", activityVisibilityOp("activity-visible-1", true, false))
	first := mustApply(t, api, draft, contract11(), confirm)
	if len(first.Applied) != 1 {
		t.Fatalf("aplicados %d", len(first.Applied))
	}
	equalStrings(t, api.writes(), []string{`PUT /maintenance/maintenance-1/task/task-1/activity/activity-1?field=visible {"visible":false}`})
	before := len(api.writes())
	second := mustApply(t, api, draft, contract11(), Options{})
	if len(second.AlreadyApplied) != 1 || len(api.writes()) != before {
		t.Fatalf("ya aplicados %d, escrituras %v", len(second.AlreadyApplied), api.writes())
	}
}

func TestVisibilityConflictsAndForeignImagesStopBeforeWriting(t *testing.T) {
	foreign := imageVisibilityOp("conflict-image-1", true, false)
	foreign["fileId"] = "file-ghost"
	cases := map[string]obj{
		// La actividad está visible, pero la revisión esperaba verla oculta y quiere dejarla oculta.
		"la visibilidad cambió":           activityVisibilityOp("conflict-visible-1", false, false),
		"el archivo es de otra actividad": foreign,
	}
	for name, operation := range cases {
		t.Run(name, func(t *testing.T) {
			state := actionState()
			api := newFake(t, func(request) reply { return ok(state) })
			err := failsWith(t, api, draft11("approved", operation), contract11(), confirm, "Conflicto")
			equalStrings(t, api.methods(), []string{"GET"})
			if clierr.As(err).Category != clierr.Safety {
				t.Fatalf("categoría %s", clierr.As(err).Category)
			}
		})
	}
}

// spec: re-reads once after an ambiguous visibility timeout and does not retry the write
func TestReReadsOnceAfterAnAmbiguousVisibilityTimeoutAndDoesNotRetryTheWrite(t *testing.T) {
	state := actionState()
	writes := 0
	api := newFake(t, func(r request) reply {
		if r.Method == "GET" {
			return ok(state)
		}
		writes++
		targetActivity(state)["visible"] = false
		return reply{Err: &clierr.Error{Category: clierr.Network, Code: "timeout", Message: "Tiempo de espera agotado", Retryable: true}}
	})
	result := mustApply(t, api, draft11("approved", activityVisibilityOp("timeout-visible-1", true, false)), contract11(), confirm)
	if writes != 1 || len(result.Applied) != 1 || result.Audit.Status != AuditCompleted {
		t.Fatalf("escrituras %d, aplicados %d, estado %s", writes, len(result.Applied), result.Audit.Status)
	}
}

func TestAnAmbiguousWriteThatTheRereadDoesNotConfirmIsAmbiguousAndNeverRetried(t *testing.T) {
	for name, failure := range map[string]reply{
		"5xx":      {Status: 500, JSON: obj{"message": "boom"}},
		"timeout":  {Err: &clierr.Error{Category: clierr.Network, Code: "timeout", Message: "agotado"}},
		"corte":    {Err: &clierr.Error{Category: clierr.Network, Code: "transport_error", Message: "corte"}},
		"no-json":  {Text: "texto"},
		"429":      {Status: 429, JSON: obj{}},
		"conflict": {Status: 409, JSON: obj{}},
	} {
		t.Run(name, func(t *testing.T) {
			writes := 0
			api := newFake(t, func(r request) reply {
				if r.Method == "GET" {
					return ok(actionState())
				}
				writes++
				return failure
			})
			err := func() error {
				_, err := apply(t, api, draft11("approved", activityVisibilityOp("ambiguous-vis-1", true, false)), contract11(), confirm)
				return err
			}()
			partial := PartialResult(err)
			if err == nil || partial == nil || writes != 1 {
				t.Fatalf("error %v, parcial %v, escrituras %d", err, partial, writes)
			}
			wantAmbiguous := name == "5xx" || name == "timeout" || name == "corte" || name == "no-json"
			if wantAmbiguous != (partial.Audit.Status == AuditAmbiguous) || (!wantAmbiguous && partial.Audit.Status != AuditFailed) {
				t.Fatalf("estado %s", partial.Audit.Status)
			}
		})
	}
}

func TestRejectsDuplicateOperationIDsBeforeAnyMutation(t *testing.T) {
	operation := activityVisibilityOp("duplicate-op", true, false)
	api := newFake(t, func(request) reply { return ok(actionState()) })
	failsWith(t, api, draft11("approved", operation, operation), contract11(), confirm, "operationId duplicado")
	noRequests(t, api)
}

func TestOperationIDsMustHaveTheDocumentedShape(t *testing.T) {
	for _, id := range []string{"", "ab", "-abc", "con espacio", strings.Repeat("a", 81)} {
		api := newFake(t, nil)
		failsWith(t, api, draft11("approved", activityVisibilityOp(id, true, false)), contract11(), confirm, "operationId único (3-80 caracteres)")
		noRequests(t, api)
	}
	for _, id := range []string{"abc", "a.b-c_d", strings.Repeat("a", 80)} {
		if _, err := parseReviewFromObject(t, draft11("approved", activityVisibilityOp(id, true, false))); err != nil {
			t.Fatalf("%q: %v", id, err)
		}
	}
}

// spec: a 1.1 draft rejects the 1.2 actions instead of reinterpreting them
func TestA11DraftRejectsThe12ActionsInsteadOfReinterpretingThem(t *testing.T) {
	ensure := obj{"operationId": "op-ensure", "action": "ensureEquipmentMaintenance", "equipmentId": "eq-1", "maintenance": obj{"user": "u", "equipmentState": 2, "start": "a", "end": "b"}}
	draft := draft11("approved", ensure)
	api := newFake(t, nil)
	failsWith(t, api, draft, contract12(), confirm, `schemaVersion "1.2"`)
	noRequests(t, api)
}

func TestSchema11ContractRejectsThe12Actions(t *testing.T) {
	contract := obj{"schemaVersion": "1.1", "enabled": true, "operations": obj{}, "actions": obj{
		"ensureEquipmentMaintenance": obj{"linkEquipment": obj{"method": "PUT", "path": "/order/{orderId}"}, "createMaintenance": obj{"method": "POST", "path": "/maintenance/empty"}},
	}}
	api := newFake(t, nil)
	failsWith(t, api, draft11("draft", activityVisibilityOp("op-vis-1", true, false)), contract, Options{}, `schemaVersion "1.2"`)
	noRequests(t, api)
}

func TestContractsMustDeclareTheExactRouteOfEveryStep(t *testing.T) {
	cases := map[string]func(obj){
		"ruta distinta":    func(c obj) { c["actions"].(obj)["setActivityVisibility"].(obj)["update"].(obj)["path"] = "/otra/ruta" },
		"método distinto":  func(c obj) { c["actions"].(obj)["setActivityVisibility"].(obj)["update"].(obj)["method"] = "PATCH" },
		"paso ausente":     func(c obj) { delete(c["actions"].(obj)["setActivityVisibility"].(obj), "update") },
		"respuesta ajena":  func(c obj) { c["actions"].(obj)["setActivityVisibility"].(obj)["update"].(obj)["response"] = "text" },
		"campo sin valor":  func(c obj) { c["actions"].(obj)["setActivityVisibility"].(obj)["update"].(obj)["bodyPath"] = "  " },
		"deshabilitado":    func(c obj) { c["enabled"] = false },
		"versión ajena":    func(c obj) { c["schemaVersion"] = "2.0" },
		"acciones no obj.": func(c obj) { c["actions"] = "x" },
		"closeOrder en 1.1": func(c obj) {
			c["actions"].(obj)["closeOrder"] = obj{"close": obj{"method": "PUT", "path": "/order/{orderId}"}}
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			contract := contract11()
			mutate(contract)
			api := newFake(t, nil)
			err := failsWith(t, api, draft11("draft", activityVisibilityOp("op-vis-1", true, false)), contract, Options{}, "")
			noRequests(t, api)
			if clierr.As(err).Category == clierr.Cancelled {
				t.Fatalf("categoría inesperada %s", clierr.As(err).Category)
			}
		})
	}
	// Un contrato 1.1 válido autoriza la respuesta vacía de una modalidad permitida.
	allowed := contract11()
	allowed["actions"].(obj)["setActivityVisibility"].(obj)["update"].(obj)["response"] = "empty"
	api := newFake(t, func(request) reply { return ok(actionState()) })
	mustApply(t, api, draft11("draft", activityVisibilityOp("op-vis-1", true, false)), allowed, Options{})
}

// spec: schema 1.1 still requires reviews[].maintenanceId
func TestSchema11StillRequiresReviewMaintenanceID(t *testing.T) {
	draft := obj{"schemaVersion": "1.1", "status": "approved", "order": obj{"code": "007644"}, "reviews": []any{obj{"original": obj{}, "proposed": obj{}}}}
	api := newFake(t, nil)
	failsWith(t, api, draft, contract12(), confirm, "maintenanceId")
	noRequests(t, api)
}

// spec: schema 1.2 sin maintenanceId rechaza ediciones legacy antes de escribir
func TestSchema12WithoutMaintenanceIDRejectsLegacyEditsBeforeWriting(t *testing.T) {
	draft := obj{"schemaVersion": "1.2", "status": "approved", "order": obj{"code": "007644"}, "reviews": []any{obj{
		"original": obj{"observations": "Anterior"}, "proposed": obj{"observations": "Corregida"},
		"tasks":      []any{obj{"taskId": "task-1", "original": obj{"name": "General"}, "proposed": obj{"name": "Tarea corregida"}}},
		"activities": []any{obj{"taskId": "task-1", "activityId": "activity-1", "action": "edit", "original": obj{"reply": "Anterior"}, "proposed": obj{"reply": "Corregida"}}},
	}}}
	api := newFake(t, nil)
	err := failsWith(t, api, draft, contract12(), confirm, "sin maintenanceId")
	if !strings.Contains(err.Error(), "ediciones legacy") {
		t.Fatalf("%v", err)
	}
	noRequests(t, api)
}

func TestReferencesMustPointBackwardAndNeverMixIDAndRef(t *testing.T) {
	withRef := func(extra obj) obj {
		operation := obj{"operationId": "op-vis-1", "action": "setActivityVisibility", "maintenanceId": "maintenance-1", "taskId": "task-1", "original": obj{"visible": true}, "proposed": obj{"visible": false}}
		for key, value := range extra {
			operation[key] = value
		}
		return operation
	}
	cases := []struct {
		name    string
		draft   obj
		message string
	}{
		{"referencia a una operación que no aparece antes", draft12(withRef(obj{"activityRef": "op-futura"})), "no aparece antes"},
		{"id y ref a la vez", draft12(withRef(obj{"activityId": "activity-1", "activityRef": "op-x"})), "no puede declarar"},
		{"ref vacía", draft12(withRef(obj{"activityRef": ""})), "debe ser un operationId no vacío"},
		{"sin actividad", draft12(withRef(obj{})), "requiere activityId o activityRef"},
		{"sin mantenimiento en 1.2", draft12(obj{"operationId": "op-vis-1", "action": "setActivityVisibility", "taskId": "task-1", "activityId": "activity-1", "original": obj{"visible": true}, "proposed": obj{"visible": false}}), "debe declarar maintenanceId o maintenanceRef"},
		{"referencias en 1.1", draft11("approved", withRef(obj{"activityRef": "op-x"})), `requieren schemaVersion "1.2"`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			api := newFake(t, nil)
			failsWith(t, api, c.draft, contract13(), confirm, c.message)
			noRequests(t, api)
		})
	}
}

func TestA12DraftIsStillValidWithA13Contract(t *testing.T) {
	state := actionState()
	api := newFake(t, func(request) reply { return ok(state) })
	draft := draft12(obj{"operationId": "op-vis-1", "action": "setActivityVisibility", "maintenanceId": "maintenance-1", "taskId": "task-1", "activityId": "activity-1", "original": obj{"visible": true}, "proposed": obj{"visible": false}})
	result := mustApply(t, api, draft, contract13(), Options{})
	if result.PlannedWrites != 1 || len(result.Planned) != 1 {
		t.Fatalf("escrituras %d", result.PlannedWrites)
	}
	for _, method := range api.methods() {
		if method != "GET" {
			t.Fatalf("la simulación escribió: %v", api.methods())
		}
	}
	// Un borrador 1.3 exige un contrato 1.3 y uno 1.2 exige un contrato 1.2 o 1.3.
	draft["schemaVersion"] = "1.3"
	failsWith(t, newFake(t, nil), draft, contract12(), Options{}, `schemaVersion "1.3"`)
	draft["schemaVersion"] = "1.2"
	failsWith(t, newFake(t, nil), draft, contract11(), Options{}, `schemaVersion "1.2" o "1.3"`)
}

func TestVisibilityOperationsResolveReferencesProducedByTheRun(t *testing.T) {
	// Un productor de activityRef (addActivity) llega en la segunda tanda; mientras tanto el
	// núcleo ya resuelve los IDs producidos por una auditoría reanudada.
	steps := []AuditStep{{OperationID: "op-activity", Action: "addActivity", Step: "reply", Status: StepCompleted, MaintenanceID: "maintenance-1", TaskID: "task-1", ActivityID: "activity-1"}, {OperationID: "op-other", Status: StepFailed, ActivityID: "ignorado"}}
	produced := producedFromSteps(steps)
	env := &Env{Produced: produced}
	got := env.Targets(&ReviewAction{MaintenanceID: "m", TaskID: "t", ActivityRef: "op-activity"})
	if got.ActivityID != "activity-1" || got.Unresolved || got.MaintenanceID != "m" {
		t.Fatalf("%+v", got)
	}
	if pending := env.Targets(&ReviewAction{ActivityRef: "op-other"}); !pending.Unresolved {
		t.Fatalf("un paso fallido no produce IDs: %+v", pending)
	}
}

func TestAMissingTokenStopsTheRunBeforeAnyRead(t *testing.T) {
	api := newFake(t, func(request) reply { return ok(defaultMaintenance()) })
	api.tokenErr = clierr.New(clierr.Auth, "session.missing", "No se encontro un token.")
	_, err := apply(t, api, draft10("draft"), contract10(), Options{})
	if err == nil || clierr.As(err).Category != clierr.Auth {
		t.Fatalf("%v", err)
	}
	noRequests(t, api)
}

func TestUnreachableServerErrorsKeepTheirTypedCategory(t *testing.T) {
	for _, c := range []struct {
		status   int
		category clierr.Category
	}{{401, clierr.Auth}, {403, clierr.Auth}, {404, clierr.Network}, {500, clierr.Network}} {
		api := newFake(t, func(request) reply { return reply{Status: c.status, JSON: obj{}} })
		_, err := apply(t, api, draft10("draft"), contract10(), Options{})
		if err == nil || clierr.As(err).Category != c.category || PartialResult(err) != nil {
			t.Fatalf("HTTP %d: %v", c.status, err)
		}
	}
	api := newFake(t, func(request) reply { return reply{Err: errors.New("corte")} })
	if _, err := apply(t, api, draft10("draft"), contract10(), Options{}); err == nil {
		t.Fatal("un error sin tipo también detiene la ejecución")
	}
}
