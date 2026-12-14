package orderreview

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

// Las acciones estructurales llegan en la segunda tanda. Estas acciones de prueba, con los
// nombres del catálogo, ejercen la mecánica del núcleo que ellas necesitarán: referencias
// hacia atrás resueltas en la aplicación, pasos de productores ya aplicados, reanudación,
// reglas de lote por el camino real de parseReview y la comprobación del SHA-256 de imágenes.

// stubTask imita a addTaskGeneral: crea una tarea y produce su taskId.
type stubTask struct{}

func (stubTask) Name() string                      { return "addTaskGeneral" }
func (stubTask) Produces() ProducedType            { return ProducesTask }
func (stubTask) NeedsOrderID() bool                { return false }
func (stubTask) NeedsMaintenance() bool            { return true }
func (stubTask) FinalStep() string                 { return "task" }
func (stubTask) EstimatedWrites(*ReviewAction) int { return 1 }
func (stubTask) CheckContract(ActionContract) error {
	return nil
}
func (stubTask) Parse(in *ParseInput) (*ReviewAction, error) {
	return &ReviewAction{OperationIDValue: in.OperationID, Action: "addTaskGeneral", MaintenanceID: in.BaseMaintenanceID, MaintenanceRef: in.MaintenanceRef, Original: jsvalue.EmptyObject()}, nil
}
func (stubTask) Plan(ctx context.Context, env *Env, plan *Plan, item *ReviewAction) error {
	item.SetWrites(1)
	detail, err := env.LiveDetail(ctx, item.MaintenanceID)
	if err != nil {
		return err
	}
	tasks, err := tasksOf(detail)
	if err != nil {
		return err
	}
	if len(tasks) > 0 {
		taskID := idOf(tasks[0].Get("_id"))
		item.SetWrites(0)
		env.Produced[item.OperationIDValue] = ProducedIDs{TaskID: taskID}
		plan.DoneWithStep(item, AuditStep{OperationID: item.OperationIDValue, Action: item.Action, Step: "task", Status: StepAlreadyApplied, MaintenanceID: item.MaintenanceID, TaskID: taskID})
		return nil
	}
	plan.Pend(item)
	return nil
}
func (stubTask) Apply(ctx context.Context, env *Env, item *ReviewAction) error {
	if _, err := env.Send(ctx, "POST", "/maintenance/"+item.MaintenanceID+"/add-task-general", nil, ResponseText); err != nil {
		return err
	}
	detail, err := env.LoadDetail(ctx, item.MaintenanceID)
	if err != nil {
		return err
	}
	tasks, _ := tasksOf(detail)
	taskID := idOf(tasks[len(tasks)-1].Get("_id"))
	env.Produced[item.OperationIDValue] = ProducedIDs{TaskID: taskID}
	env.MarkApplied(item)
	return env.Progress(AuditStep{OperationID: item.OperationIDValue, Action: item.Action, Step: "task", Status: StepCompleted, MaintenanceID: item.MaintenanceID, TaskID: taskID})
}

// stubImage imita a addImage solo en lo que el núcleo ve: una imagen aprobada con su SHA-256.
type stubImage struct{ stubTask }

func (stubImage) Name() string           { return "addImage" }
func (stubImage) Produces() ProducedType { return ProducesNothing }
func (stubImage) FinalStep() string      { return "attach" }
func (stubImage) Parse(in *ParseInput) (*ReviewAction, error) {
	source := in.Item.Get("source")
	return &ReviewAction{OperationIDValue: in.OperationID, Action: "addImage", MaintenanceID: in.BaseMaintenanceID, Original: jsvalue.EmptyObject(),
		Source: &Source{Path: strOrEmpty(source.Get("path")), SHA256: strOrEmpty(source.Get("sha256"))}}, nil
}

// stubOrder imita a las transiciones de estado de la orden (finalizeOrder, closeOrder, startOrder).
type stubOrder struct {
	stubTask
	name string
}

func (s stubOrder) Name() string         { return s.name }
func (stubOrder) Produces() ProducedType { return ProducesNothing }
func (stubOrder) NeedsOrderID() bool     { return true }
func (stubOrder) NeedsMaintenance() bool { return false }
func (s stubOrder) Parse(in *ParseInput) (*ReviewAction, error) {
	return &ReviewAction{OperationIDValue: in.OperationID, Action: s.name, Original: jsvalue.EmptyObject()}, nil
}

func installStubs(t *testing.T, stubs ...Action) {
	t.Helper()
	for _, stub := range stubs {
		if _, exists := actions[stub.Name()]; exists {
			t.Fatalf("%s ya está registrada", stub.Name())
		}
		actions[stub.Name()] = stub
	}
	t.Cleanup(func() {
		for _, stub := range stubs {
			delete(actions, stub.Name())
		}
	})
}

func taskOp(id string, extra obj) obj {
	op := obj{"operationId": id, "action": "addTaskGeneral", "maintenanceId": "maintenance-1"}
	for key, value := range extra {
		op[key] = value
	}
	return op
}

func visibilityViaTaskRef(taskOperation string) obj {
	return obj{"operationId": "op-vis-1", "action": "setActivityVisibility", "maintenanceId": "maintenance-1", "taskRef": taskOperation, "activityId": "activity-1", "original": obj{"visible": true}, "proposed": obj{"visible": false}}
}

// chainWorld es un mantenimiento sin tareas: la tarea la crea el productor y luego se oculta su actividad.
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
	installStubs(t, stubTask{})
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
	installStubs(t, stubTask{})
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
	installStubs(t, stubTask{})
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
	installStubs(t, stubImage{})
	dir := t.TempDir()
	image := filepath.Join(dir, "evidence.png")
	if err := os.WriteFile(image, []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("changed"))
	operation := func(hash string) obj {
		return obj{"operationId": "image-op-1", "action": "addImage", "maintenanceId": "maintenance-1", "source": obj{"path": image, "sha256": hash}}
	}
	api := newFake(t, nil)
	failsWith(t, api, draft12(operation(strings.Repeat("0", 64))), contract12(), confirm, "El SHA-256 de image-op-1 no coincide con la imagen aprobada.")
	noRequests(t, api)
	// Con el hash correcto la imagen pasa la comprobación y el lote sigue su curso.
	api = newFake(t, func(request) reply { return ok(obj{"_id": "maintenance-1", "tasks": []any{}}) })
	if _, err := apply(t, api, draft12(operation(hex.EncodeToString(sum[:]))), contract12(), Options{}); err != nil {
		t.Fatalf("%v", err)
	}
	// Una imagen que ya no existe es un error de disco, no de uso.
	missing := obj{"operationId": "image-op-2", "action": "addImage", "maintenanceId": "maintenance-1", "source": obj{"path": filepath.Join(dir, "no-existe.png"), "sha256": strings.Repeat("0", 64)}}
	failsWith(t, newFake(t, nil), draft12(missing), contract12(), confirm, "ENOENT")
}

func TestBatchRulesApplyThroughTheRealDraftParser(t *testing.T) {
	installStubs(t, stubTask{}, stubOrder{name: "finalizeOrder"}, stubOrder{name: "startOrder"})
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
	installStubs(t, stubTask{})
	contract := contract12()
	delete(contract["actions"].(obj), "addTaskGeneral")
	api := newFake(t, nil)
	failsWith(t, api, draft12(taskOp("op-task", nil)), contract, confirm, "El contrato no autoriza addTaskGeneral.")
	noRequests(t, api)
}
