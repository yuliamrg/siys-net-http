package orderreview

import (
	"errors"
	"strings"
	"testing"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
)

// Escenarios portados de tests/order-review.spec.ts: ediciones heredadas (esquemas 1.0 y 1.1),
// campos estructurales de mantenimiento, conflictos, reanudación y límites.

// legacyServer atiende GET con el estado y aplica los PATCH/PUT de campos como los fetch del spec.
func legacyServer(state obj) func(request) reply {
	return func(r request) reply {
		if r.Method == "GET" {
			return ok(state)
		}
		body := r.json()
		switch {
		case r.Path == "/maintenance/maintenance-1":
			for key, value := range body {
				state[key] = value
			}
		case r.Path == "/maintenance/maintenance-1/task/task-1/activity/activity-1":
			for key, value := range body {
				activity(state)[key] = value
			}
		case r.Path == "/maintenance/maintenance-1/task/task-1":
			for key, value := range body {
				task(state)[key] = value
			}
		default:
			return reply{Err: errors.New("Ruta inesperada " + r.Path)}
		}
		return ok(obj{"ok": true})
	}
}

// spec: dry-run reads and detects changes without sending mutations
func TestDryRunReadsAndDetectsChangesWithoutSendingMutations(t *testing.T) {
	api := newFake(t, func(request) reply { return ok(defaultMaintenance()) })
	result := mustApply(t, api, draft10("draft"), contract10(), Options{})
	if !result.DryRun || len(result.Planned) != 4 || len(result.Applied) != 0 || result.PlannedWrites != 4 {
		t.Fatalf("%+v", result)
	}
	for _, method := range api.methods() {
		if method != "GET" {
			t.Fatalf("la simulación envió %v", api.methods())
		}
	}
	if result.Audit.Status != AuditPlanned {
		t.Fatalf("estado %s", result.Audit.Status)
	}
}

// spec: requires approval and verifies every serialized update
func TestRequiresApprovalAndVerifiesEverySerializedUpdate(t *testing.T) {
	api := newFake(t, legacyServer(defaultMaintenance()))
	result := mustApply(t, api, draft10("approved"), contract10(), confirm)
	if len(result.Applied) != 4 {
		t.Fatalf("aplicados %d", len(result.Applied))
	}
	equalStrings(t, api.writes(), []string{
		`PATCH /maintenance/maintenance-1 {"observations":"Texto claro"}`,
		`PATCH /maintenance/maintenance-1/task/task-1 {"name":"Tarea general"}`,
		`PATCH /maintenance/maintenance-1/task/task-1/activity/activity-1 {"name":"Mantenimiento general"}`,
		`PATCH /maintenance/maintenance-1/task/task-1/activity/activity-1 {"reply":"Texto claro"}`,
	})
	// Un draft no se escribe: la escritura exige status approved antes de leer nada.
	noWrite := newFake(t, legacyServer(defaultMaintenance()))
	failsWith(t, noWrite, draft10("draft"), contract10(), confirm, `status "approved"`)
	noRequests(t, noWrite)
}

// spec: applies a captured equipment state with the maintenance PATCH contract
func TestAppliesACapturedEquipmentStateWithTheMaintenancePatchContract(t *testing.T) {
	state := defaultMaintenance()
	state["equipmentState"] = 2.0
	draft := withReview(draft10("approved"), obj{"original": obj{"equipmentState": 2}, "proposed": obj{"equipmentState": 3}, "tasks": []any{}, "activities": []any{}})
	api := newFake(t, legacyServer(state))
	result := mustApply(t, api, draft, contract10(), confirm)
	if len(result.Applied) != 1 {
		t.Fatalf("aplicados %d", len(result.Applied))
	}
	equalStrings(t, api.writes(), []string{`PATCH /maintenance/maintenance-1 {"equipmentState":3}`})
}

// spec: applies maintenance equipmentState, end and status with the maintenance PATCH contract
func TestAppliesEquipmentStateEndAndStatusWithTheMaintenancePatchContract(t *testing.T) {
	state := defaultMaintenance()
	state["equipmentState"], state["end"], state["status"] = nil, nil, 0.0
	draft := withReview(draft10("approved"), obj{
		"original": obj{"equipmentState": nil, "end": nil, "status": 0},
		"proposed": obj{"equipmentState": 1, "end": "2026-11-23T21:12:29.398Z", "status": 2},
		"tasks":    []any{}, "activities": []any{},
	})
	api := newFake(t, legacyServer(state))
	result := mustApply(t, api, draft, contract10(), confirm)
	if len(result.Applied) != 3 {
		t.Fatalf("aplicados %d", len(result.Applied))
	}
	equalStrings(t, api.writes(), []string{
		`PATCH /maintenance/maintenance-1 {"equipmentState":1}`,
		`PATCH /maintenance/maintenance-1 {"end":"2026-11-23T21:12:29.398Z"}`,
		`PATCH /maintenance/maintenance-1 {"status":2}`,
	})
}

// spec: applies maintenance user and start with the maintenance PATCH contract
func TestAppliesMaintenanceUserAndStart(t *testing.T) {
	state := defaultMaintenance()
	state["user"], state["start"] = obj{"_id": "user-1"}, "2026-01-01T08:00:00.000Z"
	draft := withReview(draft10("approved"), obj{
		"original": obj{"user": "user-1", "start": "2026-01-01T08:00:00.000Z"},
		"proposed": obj{"user": "user-2", "start": "2026-01-02T08:00:00.000Z"},
		"tasks":    []any{}, "activities": []any{},
	})
	api := newFake(t, func(r request) reply {
		if r.Method == "GET" {
			return ok(state)
		}
		body := r.json()
		if user, found := body["user"]; found {
			state["user"] = obj{"_id": user}
		}
		if start, found := body["start"]; found {
			state["start"] = start
		}
		return ok(obj{"ok": true})
	})
	result := mustApply(t, api, draft, contract10(), confirm)
	if len(result.Applied) != 2 {
		t.Fatalf("aplicados %d", len(result.Applied))
	}
	equalStrings(t, api.writes(), []string{
		`PATCH /maintenance/maintenance-1 {"user":"user-2"}`,
		`PATCH /maintenance/maintenance-1 {"start":"2026-01-02T08:00:00.000Z"}`,
	})
}

// spec: blocks closing a maintenance without equipmentState before any write
func TestBlocksClosingAMaintenanceWithoutEquipmentStateBeforeAnyWrite(t *testing.T) {
	draft := withReview(draft10("approved"), obj{
		"original": obj{"end": nil, "status": 0}, "proposed": obj{"end": "2026-11-23T21:12:29.398Z", "status": 2},
		"tasks": []any{}, "activities": []any{},
	})
	api := newFake(t, func(request) reply { return ok(defaultMaintenance()) })
	err := failsWith(t, api, draft, contract10(), confirm, "sin equipmentState")
	noRequests(t, api)
	if typed := clierr.As(err); typed.Category != clierr.Safety && typed.Category != clierr.Usage && typed.Category != clierr.Internal {
		t.Fatalf("categoría %s", typed.Category)
	}
}

func TestClosingStatusAcceptsEachEquipmentStateAndRejectsTheRest(t *testing.T) {
	for _, state := range []any{1, 2, 3, "2"} {
		draft := withReview(draft10("approved"), obj{"original": obj{"status": 0}, "proposed": obj{"status": 2, "equipmentState": state}, "tasks": []any{}, "activities": []any{}})
		if _, err := parseReviewFromObject(t, draft); err != nil {
			t.Fatalf("equipmentState %v: %v", state, err)
		}
	}
	for _, state := range []any{0, 4, nil, "x"} {
		proposed := obj{"status": 2}
		if state != nil {
			proposed["equipmentState"] = state
		}
		draft := withReview(draft10("approved"), obj{"original": obj{"status": 0}, "proposed": proposed, "tasks": []any{}, "activities": []any{}})
		if _, err := parseReviewFromObject(t, draft); err == nil || !strings.Contains(err.Error(), "sin equipmentState") {
			t.Fatalf("equipmentState %v: %v", state, err)
		}
	}
}

// spec: blocks conflicts before it writes
func TestBlocksConflictsBeforeItWrites(t *testing.T) {
	api := newFake(t, func(request) reply {
		return ok(maintenance("Texto editado por técnico", "General", "General", "Texto básico"))
	})
	err := failsWith(t, api, draft10("approved"), contract10(), confirm, "Conflicto")
	equalStrings(t, api.methods(), []string{"GET"})
	if typed := clierr.As(err); typed.Category != clierr.Safety {
		t.Fatalf("un conflicto sale con código de seguridad: %s", typed.Category)
	}
}

// spec: requires an explicit larger limit for a large review batch
func TestRequiresAnExplicitLargerLimitForALargeReviewBatch(t *testing.T) {
	api := newFake(t, legacyServer(defaultMaintenance()))
	failsWith(t, api, draft10("approved"), contract10(), Options{Confirm: true, MaxChanges: 3}, "supera el límite de seguridad")
	noRequests(t, api)
	// El tope por defecto son 20 escrituras; un lote de 4 lo cumple y 4 exactas también.
	result := mustApply(t, newFake(t, legacyServer(defaultMaintenance())), draft10("approved"), contract10(), Options{Confirm: true, MaxChanges: 4})
	if len(result.Applied) != 4 {
		t.Fatalf("aplicados %d", len(result.Applied))
	}
	failsWith(t, newFake(t, nil), draft10("approved"), contract10(), Options{Confirm: true, MaxChanges: -1}, "maxChanges debe ser un entero positivo")
}

func separateEndpointsContract() obj {
	value := contract10()
	fields := value["operations"].(obj)["activity"].(obj)["fields"].(obj)
	fields["name"] = obj{"originalPath": "name", "verifyPath": "nameCorrected.reply", "bodyPath": "reply", "method": "PUT", "path": "/maintenance/{maintenanceId}/task/{taskId}/activity/{activityId}?field=nameCorrected"}
	fields["reply"] = obj{"originalPath": "reply", "verifyPath": "replyCorrected.reply", "bodyPath": "reply", "method": "PUT", "path": "/maintenance/{maintenanceId}/task/{taskId}/activity/{activityId}?field=replyCorrected"}
	return value
}

// spec: uses the field-specific correction endpoint and is safe to resume
func TestUsesTheFieldSpecificCorrectionEndpointAndIsSafeToResume(t *testing.T) {
	state := defaultMaintenance()
	api := newFake(t, func(r request) reply {
		if r.Method == "GET" {
			return ok(state)
		}
		body := r.json()
		switch {
		case strings.Contains(r.Path, "nameCorrected"):
			activity(state)["nameCorrected"] = obj{"reply": body["reply"]}
		case strings.Contains(r.Path, "replyCorrected"):
			activity(state)["replyCorrected"] = obj{"reply": body["reply"]}
		case r.Path == "/maintenance/maintenance-1":
			state["observations"] = body["observations"]
		case r.Path == "/maintenance/maintenance-1/task/task-1":
			task(state)["name"] = body["name"]
		}
		return ok(obj{"ok": true})
	})
	first := mustApply(t, api, draft10("approved"), separateEndpointsContract(), confirm)
	if len(first.Applied) != 4 {
		t.Fatalf("aplicados %d", len(first.Applied))
	}
	joined := strings.Join(api.writes(), "\n")
	if !strings.Contains(joined, "PUT /maintenance/maintenance-1/task/task-1/activity/activity-1?field=nameCorrected") ||
		!strings.Contains(joined, "?field=replyCorrected") {
		t.Fatalf("faltan las rutas por campo:\n%s", joined)
	}
	before := len(api.writes())
	resumed := mustApply(t, api, draft10("approved"), separateEndpointsContract(), confirm)
	if len(resumed.Applied) != 0 || len(resumed.AlreadyApplied) != 4 || len(api.writes()) != before {
		t.Fatalf("la repetición no debía escribir: aplicados %d, ya aplicados %d", len(resumed.Applied), len(resumed.AlreadyApplied))
	}
}

// spec: does not overwrite a different existing correction
func TestDoesNotOverwriteADifferentExistingCorrection(t *testing.T) {
	contract := contract10()
	contract["operations"].(obj)["activity"].(obj)["fields"].(obj)["name"] = obj{"originalPath": "name", "verifyPath": "nameCorrected.reply", "bodyPath": "reply"}
	state := defaultMaintenance()
	activity(state)["nameCorrected"] = obj{"reply": "Corrección de otro usuario"}
	api := newFake(t, func(request) reply { return ok(state) })
	failsWith(t, api, draft10("approved"), contract, confirm, "corrección distinta")
	equalStrings(t, api.methods(), []string{"GET"})
}

// spec: permits an explicit same-text test only for a separate correction field
func TestPermitsAnExplicitSameTextTestOnlyForASeparateCorrectionField(t *testing.T) {
	draft := withReview(draft10("approved"), obj{
		"original": obj{"observations": "Texto básico"}, "proposed": obj{"observations": "Texto básico"},
		"forceApply": []any{"observations"}, "tasks": []any{}, "activities": []any{},
	})
	separate := contract10()
	separate["operations"].(obj)["maintenance"].(obj)["fields"].(obj)["observations"] = obj{"originalPath": "observations", "verifyPath": "observationsCorrected.reply", "bodyPath": "observationsCorrected.reply"}
	state := defaultMaintenance()
	api := newFake(t, func(r request) reply {
		if r.Method == "GET" {
			return ok(state)
		}
		state["observationsCorrected"] = r.json()["observationsCorrected"]
		return ok(obj{"ok": true})
	})
	result := mustApply(t, api, draft, separate, confirm)
	if len(result.Applied) != 1 || len(api.writes()) != 1 {
		t.Fatalf("aplicados %d, escrituras %v", len(result.Applied), api.writes())
	}
	equalStrings(t, api.writes(), []string{`PATCH /maintenance/maintenance-1 {"observationsCorrected":{"reply":"Texto básico"}}`})

	// Un campo que escribe sobre el original no puede forzarse: el contrato no distingue la corrección.
	rejected := newFake(t, nil)
	failsWith(t, rejected, draft, contract10(), confirm, "No se puede forzar maintenance.observations")
	noRequests(t, rejected)
}

// spec: treats null and missing source text as the same empty value
func TestTreatsNullAndMissingSourceTextAsTheSameEmptyValue(t *testing.T) {
	draft := withReview(draft10("approved"), obj{
		"original": obj{}, "proposed": obj{}, "tasks": []any{},
		"activities": []any{obj{"taskId": "task-1", "activityId": "activity-1", "action": "edit", "original": obj{"reply": nil}, "proposed": obj{"reply": "Descripción de prueba"}}},
	})
	state := defaultMaintenance()
	delete(activity(state), "reply")
	api := newFake(t, func(r request) reply {
		if r.Method == "GET" {
			return ok(state)
		}
		activity(state)["reply"] = r.json()["reply"]
		return ok(obj{"ok": true})
	})
	if result := mustApply(t, api, draft, contract10(), confirm); len(result.Applied) != 1 {
		t.Fatalf("aplicados %d", len(result.Applied))
	}
}

// spec: stops on a rate-limit response without retrying an ambiguous write and exposes partial progress
func TestStopsOnARateLimitResponseWithoutRetryingAndExposesPartialProgress(t *testing.T) {
	state := defaultMaintenance()
	writes := 0
	api := newFake(t, func(r request) reply {
		if r.Method == "GET" {
			return ok(state)
		}
		writes++
		if writes == 3 {
			return reply{Status: 429, JSON: obj{"message": "slow down"}}
		}
		return legacyServer(state)(r)
	})
	_, err := apply(t, api, draft10("approved"), contract10(), confirm)
	partial := PartialResult(err)
	if err == nil || !strings.Contains(err.Error(), "429") || partial == nil {
		t.Fatalf("error %v, parcial %v", err, partial)
	}
	if len(partial.Applied) != 2 || partial.Audit.Status != AuditFailed || writes != 3 {
		t.Fatalf("aplicados %d, estado %s, escrituras %d", len(partial.Applied), partial.Audit.Status, writes)
	}
	last := partial.Steps[len(partial.Steps)-1]
	if last.Step != "operation" || last.Status != StepFailed || !strings.Contains(last.Error, "429") {
		t.Fatalf("último paso %+v", last)
	}
	if clierr.As(err).Category != clierr.Network {
		t.Fatalf("el error original conserva su categoría tipada: %s", clierr.As(err).Category)
	}
}

func TestResumeSkipsStepsAlreadyConfirmedAndRejectsAnotherReview(t *testing.T) {
	state := defaultMaintenance()
	failWrite := 3
	writes := 0
	api := newFake(t, func(r request) reply {
		if r.Method == "GET" {
			return ok(state)
		}
		writes++
		if writes == failWrite {
			return reply{Status: 429, JSON: obj{"message": "slow down"}}
		}
		return legacyServer(state)(r)
	})
	draftPath, contractPath := files(t, draft10("approved"), contract10())
	_, err := Apply(t.Context(), api, draftPath, Options{Confirm: true, ContractPath: contractPath})
	partial := PartialResult(err)
	if partial == nil {
		t.Fatalf("sin auditoría parcial: %v", err)
	}
	auditPath := draftPath + ".audit.json"
	if err := WriteAudit(auditPath, partial); err != nil {
		t.Fatal(err)
	}
	resumed, err := Apply(t.Context(), api, draftPath, Options{Confirm: true, ContractPath: contractPath, ResumeAuditPath: auditPath})
	if err != nil {
		t.Fatal(err)
	}
	if len(resumed.Applied) != 2 || len(resumed.AlreadyApplied) != 2 || writes != 5 {
		t.Fatalf("aplicados %d, ya aplicados %d, escrituras %d", len(resumed.Applied), len(resumed.AlreadyApplied), writes)
	}
	if resumed.Audit.ResumeAuditPath == "" {
		t.Fatal("la auditoría debe registrar de dónde se reanudó")
	}
	// Los hashes deben coincidir: otro borrador no puede reutilizar la auditoría.
	other := draft10("approved")
	withReview(other, obj{"proposed": obj{"observations": "Otro texto"}})
	otherPath, _ := files(t, other, contract10())
	_, err = Apply(t.Context(), api, otherPath, Options{Confirm: true, ContractPath: contractPath, ResumeAuditPath: auditPath})
	if err == nil || !strings.Contains(err.Error(), "no corresponde a esta revisión y contrato") {
		t.Fatalf("%v", err)
	}
}

func TestSchema10AndSchema11RemainValid(t *testing.T) {
	api := newFake(t, func(request) reply { return ok(defaultMaintenance()) })
	result := mustApply(t, api, draft10("draft"), contract10(), Options{})
	if len(result.Planned) != 4 || result.PlannedWrites != 4 {
		t.Fatalf("1.0: %d planificados, %d escrituras", len(result.Planned), result.PlannedWrites)
	}
	visibility := newFake(t, func(request) reply { return ok(actionState()) })
	result = mustApply(t, visibility, draft11("draft", activityVisibilityOp("keep-11", true, false)), contract11(), Options{})
	if len(result.Planned) != 1 || result.PlannedWrites != 1 {
		t.Fatalf("1.1: %d planificados, %d escrituras", len(result.Planned), result.PlannedWrites)
	}
}
