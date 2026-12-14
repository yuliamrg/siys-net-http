package orderreview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Mecánica del núcleo ejercida con las acciones reales: referencias hacia atrás resueltas al
// aplicar el lote, pasos de productores ya aplicados, reanudación, SHA-256 de imágenes y reglas
// de lote por el camino real de parseReview.

// chainWorld es un mantenimiento sin tareas: la tarea la crea addTaskGeneral y luego se oculta su actividad.
func chainWorld(t *testing.T, writes *[]string) *fakeAPI {
	state := obj{"_id": "maintenance-1", "tasks": []any{}}
	return newFake(t, func(r request) reply {
		if r.Method == "GET" {
			return ok(state)
		}
		*writes = append(*writes, r.Method+" "+r.Path+" "+r.Body)
		switch {
		case strings.HasSuffix(r.Path, "/add-task-general"):
			state["tasks"] = []any{obj{"_id": "task-new", "name": "General", "activitys": []any{obj{"_id": "activity-1", "visible": true, "file": []any{}, "hiddenFile": []any{}}}}}
			return reply{Text: "ok"}
		default:
			state["tasks"].([]any)[0].(obj)["activitys"].([]any)[0].(obj)["visible"] = false
			return ok(obj{})
		}
	})
}

func TestBackwardReferencesAreResolvedWhileApplyingTheBatch(t *testing.T) {
	var writes []string
	api := chainWorld(t, &writes)
	draft := draft12(taskOp("op-task", nil), visibilityViaTaskRef("op-task"))

	// Simulación: el productor aún no ejecutó, así que la operación que lo referencia queda pendiente sin leer.
	dry := mustApply(t, api, draft, contract12(), Options{})
	if len(dry.Planned) != 2 || dry.PlannedWrites != 2 || len(api.writes()) != 0 {
		t.Fatalf("planificados %d, escrituras %d", len(dry.Planned), dry.PlannedWrites)
	}

	api = chainWorld(t, &writes)
	result := mustApply(t, api, draft, contract12(), confirm)
	if len(result.Applied) != 2 || result.Audit.Status != AuditCompleted {
		t.Fatalf("aplicados %d, estado %s", len(result.Applied), result.Audit.Status)
	}
	equalStrings(t, writes, []string{
		"POST /maintenance/maintenance-1/add-task-general ",
		`PUT /maintenance/maintenance-1/task/task-new/activity/activity-1?field=visible {"visible":false}`,
	})
}

func TestProducersAlreadyAppliedFeedLaterOperationsAndLogTheirStepFirst(t *testing.T) {
	state := obj{"_id": "maintenance-1", "tasks": []any{obj{"_id": "task-1", "name": "General", "activitys": []any{obj{"_id": "activity-1", "visible": true, "file": []any{}, "hiddenFile": []any{}}}}}}
	api := newFake(t, func(r request) reply {
		if r.Method == "GET" {
			return ok(state)
		}
		state["tasks"].([]any)[0].(obj)["activitys"].([]any)[0].(obj)["visible"] = false
		return ok(obj{})
	})
	draft := draft12(taskOp("op-task", nil), visibilityViaTaskRef("op-task"))
	result := mustApply(t, api, draft, contract12(), confirm)
	if len(result.AlreadyApplied) != 1 || len(result.Applied) != 1 || result.PlannedWrites != 1 {
		t.Fatalf("ya aplicados %d, aplicados %d, escrituras %d", len(result.AlreadyApplied), len(result.Applied), result.PlannedWrites)
	}
	first := result.Steps[0]
	if first.OperationID != "op-task" || first.Status != StepAlreadyApplied || first.TaskID != "task-1" {
		t.Fatalf("el paso del productor ya aplicado va primero: %+v", result.Steps)
	}
	equalStrings(t, api.writes(), []string{`PUT /maintenance/maintenance-1/task/task-1/activity/activity-1?field=visible {"visible":false}`})
}

func TestResumingKeepsTheIDsProducedByAnInterruptedRun(t *testing.T) {
	var writes []string
	api := chainWorld(t, &writes)
	draftPath, contractPath := files(t, draft12(taskOp("op-task", nil), visibilityViaTaskRef("op-task")), contract12())
	interrupted := false
	_, err := Apply(t.Context(), api, draftPath, Options{Confirm: true, ContractPath: contractPath, OnProgress: func(r *Result) error {
		for _, step := range r.Steps {
			if step.OperationID == "op-task" && step.Status == StepCompleted && !interrupted {
				interrupted = true
				return os.ErrDeadlineExceeded
			}
		}
		return nil
	}})
	partial := PartialResult(err)
	if partial == nil {
		t.Fatalf("%v", err)
	}
	auditPath := filepath.Join(filepath.Dir(draftPath), "parcial.json")
	if err := WriteAudit(auditPath, partial); err != nil {
		t.Fatal(err)
	}
	resumed, err := Apply(t.Context(), api, draftPath, Options{Confirm: true, ContractPath: contractPath, ResumeAuditPath: auditPath})
	if err != nil {
		t.Fatal(err)
	}
	// La tarea se creó una sola vez y la operación que la referencia usa el taskId de la auditoría.
	if len(writes) != 2 || !strings.Contains(writes[0], "add-task-general") || !strings.Contains(writes[1], "/task/task-new/") || len(resumed.Applied) != 1 {
		t.Fatalf("escrituras %v, aplicados %d", writes, len(resumed.Applied))
	}
}

func TestChangedSourceHashesAreRejectedBeforeAnyRead(t *testing.T) {
	image, sum := imageFile(t, "evidence.png", []byte("changed"))
	operation := func(hash string) obj {
		return imageOp("image-op-1", obj{"source": obj{"path": image, "sha256": hash}})
	}
	api := newFake(t, nil)
	failsWith(t, api, draft12(merged(operation(strings.Repeat("0", 64)), obj{"maintenanceId": "maintenance-1"})), contract12(), confirm, "El SHA-256 de image-op-1 no coincide con la imagen aprobada.")
	noRequests(t, api)
	// Con el hash correcto la imagen pasa la comprobación y el lote sigue su curso.
	api = newFake(t, func(request) reply { return ok(actionState()) })
	if _, err := apply(t, api, draft12(merged(operation(sum), obj{"maintenanceId": "maintenance-1"})), contract12(), Options{}); err != nil {
		t.Fatalf("%v", err)
	}
	// Una imagen que ya no existe es un error de disco, no de uso.
	missing := merged(imageOp("image-op-2", obj{"source": obj{"path": filepath.Join(filepath.Dir(image), "no-existe.png"), "sha256": strings.Repeat("0", 64)}}), obj{"maintenanceId": "maintenance-1"})
	failsWith(t, newFake(t, nil), draft12(missing), contract12(), confirm, "ENOENT")
}

func TestBatchRulesApplyThroughTheRealDraftParser(t *testing.T) {
	step := func(name string) obj { return obj{"operationId": "op-" + name, "action": name} }
	cases := []struct {
		name       string
		operations []any
		message    string
	}{
		{"finalizeOrder debe ir al final", []any{step("finalizeOrder"), taskOp("op-task", nil)}, "finalizeOrder debe ser la última mutación efectiva"},
		{"dos startOrder", []any{step("startOrder"), obj{"operationId": "op-start-2", "action": "startOrder"}}, "solo puede contener un startOrder"},
		{"startOrder con finalizeOrder", []any{step("startOrder"), step("finalizeOrder")}, "deben aplicarse en lotes separados"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			api := newFake(t, nil)
			failsWith(t, api, draft12(c.operations...), contract12(), confirm, c.message)
			noRequests(t, api)
		})
	}
	// Las acciones de orden exigen order.orderId inequívoco; no se elige una orden solo por su código.
	noOrderID := draft12(step("finalizeOrder"))
	delete(noOrderID["order"].(obj), "orderId")
	api := newFake(t, nil)
	failsWith(t, api, noOrderID, contract12(), confirm, "exigen order.orderId inequívoco")
	noRequests(t, api)
	// finalizeOrder al final de un lote válido es aceptable.
	if _, err := parseReviewFromObject(t, draft12(taskOp("op-task", nil), step("finalizeOrder"))); err != nil {
		t.Fatalf("%v", err)
	}
}

func TestACatalogActionNeedsItsContractDeclaration(t *testing.T) {
	contract := contract12()
	delete(contract["actions"].(obj), "addTaskGeneral")
	api := newFake(t, nil)
	failsWith(t, api, draft12(taskOp("op-task", nil)), contract, confirm, "El contrato no autoriza addTaskGeneral.")
	noRequests(t, api)
}
