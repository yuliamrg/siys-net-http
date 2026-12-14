package orderreview

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Escenarios portados de tests/order-review.spec.ts: actividades, imágenes, equipos con su
// mantenimiento (plantillas A a D) y tareas generales. Cada prueba lleva su título del spec
// en la línea «// spec:».

// secondTask es la tarea «task-1» de actionState (la segunda tarea del mantenimiento).
func secondTask(state obj) obj { return state["tasks"].([]any)[1].(obj) }

func imageOp(id string, extra obj) obj {
	return merged(obj{"operationId": id, "action": "addImage", "taskId": "task-1", "activityId": "activity-1", "original": obj{"fileIds": []any{"file-1"}}}, extra)
}

func addActivityOp(id string, activityIDs []any, name, reply string) obj {
	return obj{"operationId": id, "action": "addActivity", "taskId": "task-1", "original": obj{"activityIds": activityIDs}, "proposed": obj{"name": name, "reply": reply}}
}

// activityWorld atiende add-activity y las dos correcciones como los fetch del spec.
func activityWorld(t *testing.T, state obj, creates *int) *fakeAPI {
	return newFake(t, func(r request) reply {
		if r.Method == "GET" {
			return ok(state)
		}
		task := secondTask(state)
		if strings.HasSuffix(r.Path, "/add-activity") {
			if creates != nil {
				*creates++
			}
			task["activitys"] = append(task["activitys"].([]any), obj{"_id": "activity-new", "visible": true, "file": []any{}, "hiddenFile": []any{}})
			return ok(obj{"_id": "activity-new"})
		}
		activity := task["activitys"].([]any)[2].(obj)
		body := r.json()
		if strings.Contains(r.Path, "field=nameCorrected") {
			activity["nameCorrected"] = obj{"reply": body["reply"]}
		}
		if strings.Contains(r.Path, "field=replyCorrected") {
			activity["replyCorrected"] = obj{"reply": body["reply"]}
		}
		return ok(obj{})
	})
}

// spec: schema 1.1 creates an activity and completes its approved name and description
func TestSchema11CreatesAnActivityAndCompletesItsApprovedNameAndDescription(t *testing.T) {
	state := actionState()
	api := activityWorld(t, state, nil)
	draft := draft11("approved", addActivityOp("activity-audit-1", []any{"other-activity", "activity-1"}, "Validación de gestión de evidencia", "Prueba controlada."))
	result := mustApply(t, api, draft, contract11(), confirm)
	if result.PlannedWrites != 3 || len(result.Applied) != 1 {
		t.Fatalf("escrituras %d, aplicados %d", result.PlannedWrites, len(result.Applied))
	}
	equalStrings(t, api.writes(), []string{
		"PATCH /maintenance/maintenance-1/task/task-1/add-activity",
		`PUT /maintenance/maintenance-1/task/task-1/activity/activity-new?field=nameCorrected {"reply":"Validación de gestión de evidencia"}`,
		`PUT /maintenance/maintenance-1/task/task-1/activity/activity-new?field=replyCorrected {"reply":"Prueba controlada."}`,
	})
	var steps []string
	for _, step := range result.Steps {
		steps = append(steps, step.Step)
	}
	equalStrings(t, steps, []string{"create", "name", "reply"})
}

// spec: uploads and attaches an approved image using freshly resolved task and activity indices
func TestUploadsAndAttachesAnApprovedImageUsingFreshlyResolvedTaskAndActivityIndices(t *testing.T) {
	image, sum := imageFile(t, "evidence.jpg", []byte{0xff, 0xd8, 0xff, 0xd9})
	state := actionState()
	api := newFake(t, func(r request) reply {
		if r.Method == "GET" {
			return ok(state)
		}
		if r.Path == "/file" {
			return ok(obj{"_id": "file-new"})
		}
		activity := secondTask(state)["activitys"].([]any)[1].(obj)
		activity["file"] = append(activity["file"].([]any), obj{"_id": "file-new"})
		return ok(obj{})
	})
	draft := draft11("approved", imageOp("image-audit-1", obj{"source": obj{"path": image, "sha256": sum}}))
	result := mustApply(t, api, draft, contract11(), confirm)
	if result.PlannedWrites != 2 {
		t.Fatalf("escrituras %d", result.PlannedWrites)
	}
	writes := api.writes()
	if len(writes) != 2 || !strings.HasPrefix(writes[0], "POST /file ") {
		t.Fatalf("%v", writes)
	}
	var upload request
	for _, call := range api.Calls {
		if call.Method == "POST" {
			upload = call
		}
	}
	if !reflect.DeepEqual(upload.json(), obj{"content": "/9j/2Q==", "folder": "maintenance-files", "miniatura": "1", "fileName": "evidence.jpg"}) {
		t.Fatalf("cuerpo de la subida: %s", upload.Body)
	}
	if !strings.HasPrefix(writes[1], "PATCH ") || !strings.HasSuffix(writes[1], "/task/1/activity/1/add-file/file-new") {
		t.Fatalf("%s", writes[1])
	}
}

// spec: rejects changed source hashes and duplicate operation IDs before any mutation
func TestRejectsChangedSourceHashesAndDuplicateOperationIDsBeforeAnyMutation(t *testing.T) {
	image, _ := imageFile(t, "evidence.png", []byte("changed"))
	operation := imageOp("duplicate-op", obj{"source": obj{"path": image, "sha256": strings.Repeat("0", 64)}})
	api := newFake(t, func(request) reply { return ok(actionState()) })
	failsWith(t, api, draft11("approved", operation), contract11(), confirm, "SHA-256")
	noRequests(t, api)
	failsWith(t, api, draft11("approved", operation, operation), contract11(), confirm, "operationId duplicado")
	noRequests(t, api)
}

// spec: resumes addActivity after creation without creating a duplicate activity
func TestResumesAddActivityAfterCreationWithoutCreatingADuplicateActivity(t *testing.T) {
	state := actionState()
	creates := 0
	api := activityWorld(t, state, &creates)
	draftPath, contractPath := files(t, draft11("approved", addActivityOp("resume-activity-1", []any{"other-activity", "activity-1"}, "Actividad auditada", "Descripción auditada")), contract11())
	failProgress := true
	_, err := Apply(t.Context(), api, draftPath, Options{Confirm: true, ContractPath: contractPath, OnProgress: func(r *Result) error {
		for _, step := range r.Steps {
			if step.Step == "create" && failProgress {
				failProgress = false
				return plainf("corte simulado")
			}
		}
		return nil
	}})
	partial := PartialResult(err)
	if partial == nil {
		t.Fatalf("%v", err)
	}
	auditPath := filepath.Join(filepath.Dir(draftPath), "partial-audit.json")
	if err := WriteAudit(auditPath, partial); err != nil {
		t.Fatal(err)
	}
	resumed, err := Apply(t.Context(), api, draftPath, Options{Confirm: true, ContractPath: contractPath, ResumeAuditPath: auditPath})
	if err != nil {
		t.Fatal(err)
	}
	if creates != 1 || len(resumed.Applied) != 1 {
		t.Fatalf("creaciones %d, aplicados %d", creates, len(resumed.Applied))
	}
	activity := secondTask(state)["activitys"].([]any)[2].(obj)
	if !reflect.DeepEqual(activity["nameCorrected"], obj{"reply": "Actividad auditada"}) || !reflect.DeepEqual(activity["replyCorrected"], obj{"reply": "Descripción auditada"}) {
		t.Fatalf("%v", activity)
	}
}

// spec: plans multiple schema 1.1 operations and counts their underlying writes
func TestPlansMultipleSchema11OperationsAndCountsTheirUnderlyingWrites(t *testing.T) {
	image, sum := imageFile(t, "evidence.gif", []byte("GIF89a"))
	api := newFake(t, func(request) reply { return ok(actionState()) })
	draft := draft11("approved",
		addActivityOp("multi-add-activity", []any{"other-activity", "activity-1"}, "Nueva", "Descripción"),
		imageOp("multi-add-image", obj{"source": obj{"path": image, "sha256": sum}}),
		imageVisibilityOp("multi-image-visible", true, false),
		activityVisibilityOp("multi-activity-visible", true, false),
	)
	result := mustApply(t, api, draft, contract11(), Options{})
	if len(result.Planned) != 4 || result.PlannedWrites != 7 {
		t.Fatalf("planificados %d, escrituras %d", len(result.Planned), result.PlannedWrites)
	}
	equalStrings(t, api.methods(), []string{"GET"})
}

// spec: schema 1.0 remains valid and unchanged
func TestSchema10RemainsValidAndUnchanged(t *testing.T) {
	api := newFake(t, func(request) reply { return ok(defaultMaintenance()) })
	result := mustApply(t, api, draft10("draft"), contract10(), Options{})
	if len(result.Planned) != 4 || result.PlannedWrites != 4 {
		t.Fatalf("%d planificados, %d escrituras", len(result.Planned), result.PlannedWrites)
	}
}

// spec: schema 1.1 remains valid
func TestSchema11RemainsValid(t *testing.T) {
	api := newFake(t, func(request) reply { return ok(actionState()) })
	result := mustApply(t, api, draft11("draft", addActivityOp("keep-11", []any{"other-activity", "activity-1"}, "N", "D")), contract11(), Options{})
	if len(result.Planned) != 1 || result.PlannedWrites != 3 {
		t.Fatalf("%d planificados, %d escrituras", len(result.Planned), result.PlannedWrites)
	}
}

// spec: schema 1.2 sin maintenanceId resuelve ensure→task mediante maintenanceRef
func TestSchema12WithoutMaintenanceIDResolvesEnsureThenTaskThroughMaintenanceRef(t *testing.T) {
	order := formReadyOrder(obj{"equipments": []any{obj{"_id": "eq-1"}}, "maintenances": []any{link("m-existing", "eq-1")}})
	maintenance12 := obj{"_id": "m-existing", "tasks": []any{}}
	posts := 0
	api := newFake(t, func(r request) reply {
		switch {
		case isOrderRead(r):
			return orderDoc(order)
		case r.Method == "GET" && r.Path == "/maintenance/m-existing/detail":
			return ok(maintenance12)
		case r.Method == "POST" && r.Path == "/maintenance/m-existing/add-task-general":
			posts++
			maintenance12["tasks"] = append(maintenance12["tasks"].([]any), obj{"_id": "task-new", "name": "General", "activitys": []any{}})
			return reply{Text: "ok"}
		}
		t.Fatalf("ruta inesperada %s %s", r.Method, r.Path)
		return reply{}
	})
	draft := ensureDraft(orderRef(), ensureOp(), obj{"operationId": "op-task", "action": "addTaskGeneral", "maintenanceRef": "op-ensure"})
	result := mustApply(t, api, draft, contract12(), confirm)
	if posts != 1 || result.PlannedWrites != 1 || len(result.Applied) != 1 {
		t.Fatalf("POST %d, escrituras %d, aplicados %d", posts, result.PlannedWrites, len(result.Applied))
	}
	equalStrings(t, stepList(result.Steps), []string{"ensure:alreadyApplied", "create:completed", "task:completed"})
}

// spec: exige order.orderId para ensureEquipmentMaintenance
func TestRequiresOrderIDForEnsureEquipmentMaintenance(t *testing.T) {
	draft := ensureDraft(obj{"code": "007644"}, ensureOp())
	api := newFake(t, nil)
	failsWith(t, api, draft, contract12(), confirm, "orderId")
	noRequests(t, api)
}

// spec: plantilla A: equipo ya con mantenimiento produce cero escrituras
func TestTemplateAEquipmentWithMaintenanceProducesZeroWrites(t *testing.T) {
	order := baseOrder(obj{"equipments": []any{"eq-1"}, "maintenances": []any{link("m-1", "eq-1")}})
	api := newFake(t, func(request) reply { return orderDoc(order) })
	result := mustApply(t, api, ensureDraft(orderRef(), ensureOp()), contract12(), Options{})
	if result.PlannedWrites != 0 || len(result.AlreadyApplied) != 1 || len(result.Planned) != 0 {
		t.Fatalf("escrituras %d, ya aplicados %d, planificados %d", result.PlannedWrites, len(result.AlreadyApplied), len(result.Planned))
	}
	onlyReads(t, api)
}

// spec: plantilla B: equipo en la orden sin mantenimiento solo hace POST
func TestTemplateBEquipmentInTheOrderWithoutMaintenanceOnlyPosts(t *testing.T) {
	order := baseOrder(obj{"equipments": []any{"eq-1"}, "maintenances": []any{}})
	api := newFake(t, func(r request) reply {
		if r.Method == "GET" {
			return orderDoc(order)
		}
		if r.Path != "/maintenance/empty" {
			t.Fatalf("ruta inesperada %s", r.Path)
		}
		order["maintenances"] = []any{link("m-2", "eq-1")}
		return ok(obj{"_id": "m-2"})
	})
	result := mustApply(t, api, ensureDraft(orderRef(), ensureOp()), contract12(), confirm)
	writes := 0
	for _, call := range api.Calls {
		if call.Method != "GET" {
			writes++
			want := obj{"equipment": "eq-1", "order": "order-1", "preview": false, "user": "user-1", "equipmentState": 2.0, "start": "2026-01-01T08:00:00", "end": "2026-01-01T09:00:00"}
			if call.Method != "POST" || !reflect.DeepEqual(call.json(), want) {
				t.Fatalf("%s %s", call.Method, call.Body)
			}
		}
	}
	if result.PlannedWrites != 1 || writes != 1 {
		t.Fatalf("escrituras planificadas %d, enviadas %d", result.PlannedWrites, writes)
	}
	equalStrings(t, stepList(result.Steps), []string{"createMaintenance:completed", "ensure:completed"})
}

// spec: plantilla C: equipo faltante hace PUT de la orden y POST del mantenimiento
func TestTemplateCMissingEquipmentPutsTheOrderThenPostsTheMaintenance(t *testing.T) {
	stale := formReadyOrder(obj{
		"type": obj{"_id": "type-stale"}, "customer": obj{"_id": "customer-stale"}, "subsidiary": obj{"_id": "subsidiary-stale"},
		"material": "Material vivo", "observations": "Observación anterior", "users": []any{obj{"_id": "user-stale"}},
		"dates":      []any{obj{"_id": "date-stale", "date": "2025-12-31", "start": "07:00", "end": "08:00", "users": []any{obj{"_id": "tech-stale"}}}},
		"equipments": []any{obj{"_id": "eq-existing"}}, "maintenances": []any{},
	})
	order := formReadyOrder(obj{
		"type": obj{"_id": "type-live"}, "customer": obj{"_id": "customer-live"}, "subsidiary": obj{"_id": "subsidiary-live"},
		"material": "Material vivo", "observations": "Observación viva", "users": []any{obj{"_id": "user-live-1"}, obj{"_id": "user-live-2"}},
		"dates":      []any{obj{"_id": "date-live", "date": "2026-01-01", "start": "08:00", "end": "10:00", "users": []any{obj{"_id": "tech-live-1"}, obj{"_id": "tech-live-2"}}}},
		"equipments": []any{obj{"_id": "eq-existing"}}, "maintenances": []any{},
	})
	reads := 0
	var methods []string
	var putBody obj
	api := newFake(t, func(r request) reply {
		if r.Method == "GET" {
			reads++
			if reads <= 2 {
				return orderDoc(stale)
			}
			return orderDoc(order)
		}
		methods = append(methods, r.Method)
		switch r.Path {
		case "/order/order-1":
			body := r.json()
			if len(body) == 1 {
				t.Fatal("PUT parcial rechazado por el mock del formulario")
			}
			putBody = body
			for key, value := range body {
				order[key] = value
			}
			return ok(obj{"ok": true})
		case "/maintenance/empty":
			order["maintenances"] = []any{link("m-2", "eq-1")}
			return ok(obj{"_id": "m-2"})
		}
		t.Fatalf("ruta inesperada %s", r.Path)
		return reply{}
	})
	draft := ensureDraft(obj{"code": "007644", "orderId": "order-1", "approved": obj{"material": "Material vivo"}}, ensureOp())
	result := mustApply(t, api, draft, contract12(), confirm)
	want := obj{
		"type": "type-live", "customer": "customer-live", "subsidiary": "subsidiary-live", "material": "Material vivo",
		"observations": "Observación viva", "users": []any{"user-live-1", "user-live-2"},
		"dates":      []any{obj{"_id": "date-live", "date": "2026-01-01", "start": "08:00", "end": "10:00", "users": []any{"tech-live-1", "tech-live-2"}}},
		"equipments": []any{"eq-existing", "eq-1"},
	}
	if !reflect.DeepEqual(putBody, want) {
		t.Fatalf("PUT %v\n esperado %v", putBody, want)
	}
	equalStrings(t, methods, []string{"PUT", "POST"})
	if result.PlannedWrites != 2 || len(result.Applied) != 1 {
		t.Fatalf("escrituras %d, aplicados %d", result.PlannedWrites, len(result.Applied))
	}
	equalStrings(t, stepList(result.Steps), []string{"equipmentLink:completed", "createMaintenance:completed", "ensure:completed"})
}

// spec: plantilla C bloquea el PUT si un campo obligatorio no tiene ID resoluble
func TestTemplateCBlocksThePutWhenARequiredFieldHasNoResolvableID(t *testing.T) {
	order := formReadyOrder(obj{"customer": obj{"name": "Cliente sin ID"}, "equipments": []any{}, "maintenances": []any{}})
	api := newFake(t, func(request) reply { return orderDoc(order) })
	draft := ensureDraft(obj{"code": "007644", "orderId": "order-1", "approved": obj{}}, ensureOp())
	failsWith(t, api, draft, contract12(), confirm, "customer no contiene un ID inequívoco")
	onlyReads(t, api)
}

// spec: plantilla 1.2: un cambio concurrente en campo protegido evita el PUT
func TestTemplate12AConcurrentChangeToAProtectedFieldPreventsThePut(t *testing.T) {
	order := baseOrder(obj{"equipments": []any{}, "maintenances": []any{}, "material": "Cambiado por otro"})
	api := newFake(t, func(request) reply { return orderDoc(order) })
	draft := ensureDraft(obj{"code": "007644", "orderId": "order-1", "approved": obj{"material": "M"}}, ensureOp())
	failsWith(t, api, draft, contract12(), confirm, "campo protegido material")
	onlyReads(t, api)
}

// spec: plantilla 1.2: un 500 al crear mantenimiento se reconcilia por relectura sin reintentar
func TestTemplate12A500WhileCreatingTheMaintenanceIsReconciledByRereadWithoutRetrying(t *testing.T) {
	order := baseOrder(obj{"equipments": []any{"eq-1"}, "maintenances": []any{}})
	posts := 0
	api := newFake(t, func(r request) reply {
		if r.Method == "GET" {
			return orderDoc(order)
		}
		posts++
		order["maintenances"] = []any{link("m-2", "eq-1")}
		return reply{Status: 500, JSON: obj{"message": "boom"}}
	})
	result := mustApply(t, api, ensureDraft(orderRef(), ensureOp()), contract12(), confirm)
	if posts != 1 || result.Audit.Status != AuditCompleted || len(result.Applied) != 1 {
		t.Fatalf("POST %d, estado %s, aplicados %d", posts, result.Audit.Status, len(result.Applied))
	}
}

// spec: plantilla 1.2: un 500 sin persistencia no reintenta y queda ambiguo
func TestTemplate12A500WithoutPersistenceDoesNotRetryAndStaysAmbiguous(t *testing.T) {
	order := baseOrder(obj{"equipments": []any{"eq-1"}, "maintenances": []any{}})
	posts := 0
	api := newFake(t, func(r request) reply {
		if r.Method == "GET" {
			return orderDoc(order)
		}
		posts++
		return reply{Status: 500, JSON: obj{"message": "boom"}}
	})
	_, partial := applyFails(t, api, ensureDraft(orderRef(), ensureOp()), contract12(), confirm)
	if posts != 1 || partial == nil || partial.Audit.Status != AuditAmbiguous {
		t.Fatalf("POST %d, parcial %+v", posts, partial)
	}
	if last := lastStep(t, partial); last.Step != "createMaintenance" || last.Status != StepAmbiguous {
		t.Fatalf("%+v", last)
	}
}

func taskWorld(t *testing.T, detail obj, posts *int, create func()) *fakeAPI {
	return newFake(t, func(r request) reply {
		if r.Method == "GET" {
			return ok(detail)
		}
		*posts++
		create()
		return reply{Text: "ok"}
	})
}

func addTask(detail obj, id string) {
	detail["tasks"] = append(detail["tasks"].([]any), obj{"_id": id, "name": "General", "activitys": []any{}})
}

func addTaskDraft() obj {
	return ensureDraft(obj{"code": "007644"}, obj{"operationId": "op-task", "action": "addTaskGeneral", "maintenanceId": "m-1"})
}

// spec: plantilla 1.2: add-task-general acepta texto ok y verifica la tarea
func TestTemplate12AddTaskGeneralAcceptsTextOKAndVerifiesTheTask(t *testing.T) {
	detail := obj{"_id": "m-1", "tasks": []any{}}
	posts := 0
	api := taskWorld(t, detail, &posts, func() { addTask(detail, "task-new") })
	result := mustApply(t, api, addTaskDraft(), contract12(), confirm)
	if posts != 1 || result.PlannedWrites != 1 || len(result.Applied) != 1 {
		t.Fatalf("POST %d, escrituras %d, aplicados %d", posts, result.PlannedWrites, len(result.Applied))
	}
	equalStrings(t, stepList(result.Steps), []string{"create:completed", "task:completed"})
	if last := lastStep(t, result); last.TaskID != "task-new" {
		t.Fatalf("%+v", last)
	}
}

// spec: plantilla 1.2: timeout de add-task-general se reconcilia por relectura
func TestTemplate12AddTaskGeneralTimeoutIsReconciledByReread(t *testing.T) {
	detail := obj{"_id": "m-1", "tasks": []any{}}
	api := newFake(t, func(r request) reply {
		if r.Method == "GET" {
			return ok(detail)
		}
		addTask(detail, "task-new")
		return timeoutFailure()
	})
	result := mustApply(t, api, addTaskDraft(), contract12(), confirm)
	if len(result.Applied) != 1 || result.Audit.Status != AuditCompleted {
		t.Fatalf("aplicados %d, estado %s", len(result.Applied), result.Audit.Status)
	}
}

// spec: plantilla 1.2: tareas existentes sin coincidencia bloquean add-task-general
func TestTemplate12ExistingTasksWithoutAMatchBlockAddTaskGeneral(t *testing.T) {
	detail := obj{"_id": "m-1", "tasks": []any{obj{"_id": "t1", "name": "Otra tarea", "activitys": []any{}}}}
	posts := 0
	api := taskWorld(t, detail, &posts, func() {})
	failsWith(t, api, addTaskDraft(), contract12(), confirm, "generic_task_create_not_supported")
	if posts != 0 {
		t.Fatalf("POST %d", posts)
	}
}

// spec: plantilla 1.2: una tarea equivalente ya aplicada no escribe
func TestTemplate12AnEquivalentTaskAlreadyAppliedDoesNotWrite(t *testing.T) {
	detail := obj{"_id": "m-1", "tasks": []any{obj{"_id": "t1", "name": "General", "activitys": []any{}}}}
	api := newFake(t, func(request) reply { return ok(detail) })
	result := mustApply(t, api, addTaskDraft(), contract12(), confirm)
	if result.PlannedWrites != 0 || len(result.Applied) != 0 || len(result.AlreadyApplied) != 1 {
		t.Fatalf("escrituras %d, aplicados %d, ya aplicados %d", result.PlannedWrites, len(result.Applied), len(result.AlreadyApplied))
	}
	if first := result.Steps[0]; first.Step != "task" || first.TaskID != "t1" {
		t.Fatalf("%+v", first)
	}
}

// spec: plantilla 1.2: una carrera externa antes del PATCH de addActivity no escribe
func TestTemplate12AnExternalRaceBeforeTheAddActivityPatchDoesNotWrite(t *testing.T) {
	detail := obj{"_id": "m-1", "tasks": []any{obj{"_id": "task-1", "activitys": []any{obj{"_id": "a1", "name": "", "reply": "", "file": []any{}, "hiddenFile": []any{}}}}}}
	gets, patches := 0, 0
	api := newFake(t, func(r request) reply {
		if r.Method == "GET" {
			gets++
			if gets == 2 {
				task := detail["tasks"].([]any)[0].(obj)
				task["activitys"] = append(task["activitys"].([]any), obj{"_id": "external", "name": "De otro usuario", "reply": "Cambio externo"})
			}
			return ok(detail)
		}
		patches++
		return ok(obj{"_id": "a-new"})
	})
	op := obj{"operationId": "op-activity", "action": "addActivity", "maintenanceId": "m-1", "taskId": "task-1", "original": obj{"activityIds": []any{"a1"}}, "proposed": obj{"name": "Nueva", "reply": "Descripción"}}
	failsWith(t, api, ensureDraft(obj{"code": "007644"}, op), contract12(), confirm, "Conflicto")
	if patches != 0 {
		t.Fatalf("PATCH %d", patches)
	}
}

// chainWorldFor es el mundo de las cadenas ensure→task→activity→(image|finalize) del spec.
type chainWorld12 struct {
	order, maintenance obj
}

func newChainWorld12(order obj) *chainWorld12 {
	return &chainWorld12{order: order, maintenance: obj{"_id": "m-2", "tasks": []any{}}}
}

func (w *chainWorld12) api(t *testing.T, writes *[]string) *fakeAPI {
	return newFake(t, func(r request) reply {
		switch {
		case isOrderRead(r):
			return orderDoc(w.order)
		case r.Method == "GET" && r.Path == "/maintenance/m-2/detail":
			return ok(w.maintenance)
		}
		if writes != nil {
			*writes = append(*writes, r.Method+" "+r.Path)
		}
		tasks := w.maintenance["tasks"].([]any)
		switch {
		case r.Method == "PUT" && r.Path == "/order/order-1":
			body := r.json()
			if equipments, ok := body["equipments"]; ok {
				w.order["equipments"] = equipments
			}
			if state, ok := body["state"]; ok {
				w.order["state"] = state
			}
			return ok(obj{"ok": true})
		case r.Method == "POST" && r.Path == "/maintenance/empty":
			w.order["maintenances"] = []any{link("m-2", "eq-1")}
			return ok(obj{"_id": "m-2"})
		case r.Method == "POST" && r.Path == "/maintenance/m-2/add-task-general":
			w.maintenance["tasks"] = append(tasks, obj{"_id": "t-2", "name": "General", "activitys": []any{}})
			return reply{Text: "ok"}
		case r.Method == "PATCH" && strings.HasSuffix(r.Path, "/add-activity"):
			task := tasks[0].(obj)
			task["activitys"] = append(task["activitys"].([]any), obj{"_id": "a-2", "name": "", "reply": "", "file": []any{}, "hiddenFile": []any{}})
			return ok(obj{"_id": "a-2"})
		case r.Method == "PUT" && strings.Contains(r.Path, "field=nameCorrected"):
			tasks[0].(obj)["activitys"].([]any)[0].(obj)["nameCorrected"] = obj{"reply": r.json()["reply"]}
			return ok(obj{})
		case r.Method == "PUT" && strings.Contains(r.Path, "field=replyCorrected"):
			tasks[0].(obj)["activitys"].([]any)[0].(obj)["replyCorrected"] = obj{"reply": r.json()["reply"]}
			return ok(obj{})
		case r.Method == "POST" && r.Path == "/file":
			return ok(obj{"_id": "file-2"})
		case r.Method == "PATCH" && strings.Contains(r.Path, "/add-file/file-2"):
			activity := tasks[0].(obj)["activitys"].([]any)[0].(obj)
			activity["file"] = append(activity["file"].([]any), obj{"_id": "file-2"})
			return ok(obj{})
		}
		t.Fatalf("ruta inesperada %s %s", r.Method, r.Path)
		return reply{}
	})
}

func chainOperations(extra ...any) []any {
	return append([]any{
		ensureOp(),
		obj{"operationId": "op-task", "action": "addTaskGeneral", "maintenanceRef": "op-ensure"},
		obj{"operationId": "op-activity", "action": "addActivity", "maintenanceRef": "op-ensure", "taskRef": "op-task", "original": obj{"activityIds": []any{}}, "proposed": obj{"name": "Nueva", "reply": "Descripción"}},
	}, extra...)
}

// spec: plantilla 1.2: cadena ensure→task→activity→image con refs
func TestTemplate12ChainEnsureTaskActivityImageWithRefs(t *testing.T) {
	image, sum := imageFile(t, "evidence.jpg", []byte{0xff, 0xd8, 0xff, 0xd9})
	world := newChainWorld12(formReadyOrder(obj{"equipments": []any{obj{"_id": "eq-0"}}, "maintenances": []any{}, "material": "M"}))
	api := world.api(t, nil)
	operations := chainOperations(obj{"operationId": "op-image", "action": "addImage", "maintenanceRef": "op-ensure", "taskRef": "op-task", "activityRef": "op-activity", "original": obj{"fileIds": []any{}}, "source": obj{"path": image, "sha256": sum}})
	draft := ensureDraft(obj{"code": "007644", "orderId": "order-1", "approved": obj{"material": "M"}}, operations...)
	result := mustApply(t, api, draft, contract12(), confirm)
	if result.PlannedWrites != 8 || len(result.Applied) != 4 || result.Audit.Status != AuditCompleted {
		t.Fatalf("escrituras %d, aplicados %d, estado %s", result.PlannedWrites, len(result.Applied), result.Audit.Status)
	}
	task := world.maintenance["tasks"].([]any)[0].(obj)
	activity := task["activitys"].([]any)[0].(obj)
	if task["name"] != "General" || !reflect.DeepEqual(activity["nameCorrected"], obj{"reply": "Nueva"}) || !reflect.DeepEqual(activity["replyCorrected"], obj{"reply": "Descripción"}) || !reflect.DeepEqual(activity["file"], []any{obj{"_id": "file-2"}}) {
		t.Fatalf("%v", task)
	}
}

// spec: plantilla 1.2: reanudar conserva los IDs producidos por ensure
func TestTemplate12ResumingKeepsTheIDsProducedByEnsure(t *testing.T) {
	world := newChainWorld12(formReadyOrder(obj{"equipments": []any{obj{"_id": "eq-0"}}, "maintenances": []any{}, "material": "M"}))
	posts := 0
	api := newFake(t, nil)
	inner := world.api(t, nil)
	api.handle = func(r request) reply {
		if r.Method == "POST" && r.Path == "/maintenance/empty" {
			posts++
		}
		return inner.handle(r)
	}
	draft := ensureDraft(obj{"code": "007644", "orderId": "order-1", "approved": obj{"material": "M"}}, ensureOp(), obj{"operationId": "op-task", "action": "addTaskGeneral", "maintenanceRef": "op-ensure"})
	draftPath, contractPath := files(t, draft, contract12())
	interrupted := false
	_, err := Apply(t.Context(), api, draftPath, Options{Confirm: true, ContractPath: contractPath, OnProgress: func(r *Result) error {
		for _, step := range r.Steps {
			if !interrupted && step.OperationID == "op-ensure" && step.Step == "ensure" {
				interrupted = true
				return plainf("corte simulado")
			}
		}
		return nil
	}})
	partial := PartialResult(err)
	if partial == nil {
		t.Fatalf("%v", err)
	}
	auditPath := filepath.Join(filepath.Dir(draftPath), "partial.json")
	if err := WriteAudit(auditPath, partial); err != nil {
		t.Fatal(err)
	}
	resumed, err := Apply(t.Context(), api, draftPath, Options{Confirm: true, ContractPath: contractPath, ResumeAuditPath: auditPath})
	if err != nil {
		t.Fatal(err)
	}
	if posts != 1 || len(resumed.Applied) != 1 || world.maintenance["tasks"].([]any)[0].(obj)["_id"] != "t-2" {
		t.Fatalf("POST %d, aplicados %d, tareas %v", posts, len(resumed.Applied), world.maintenance["tasks"])
	}
}

// spec: plantilla 1.2: plannedWrites refleja cada estado simulado
func TestTemplate12PlannedWritesReflectsEachSimulatedState(t *testing.T) {
	scenarios := []struct {
		order    obj
		approved obj
		expected int
	}{
		{baseOrder(obj{"equipments": []any{"eq-1"}, "maintenances": []any{link("m-1", "eq-1")}}), nil, 0},
		{baseOrder(obj{"equipments": []any{"eq-1"}, "maintenances": []any{}}), nil, 1},
		{baseOrder(obj{"equipments": []any{}, "maintenances": []any{}, "material": "M"}), obj{"material": "M"}, 2},
	}
	for _, scenario := range scenarios {
		order := obj{"code": "007644", "orderId": "order-1"}
		if scenario.approved != nil {
			order["approved"] = scenario.approved
		}
		api := newFake(t, func(request) reply { return orderDoc(scenario.order) })
		result := mustApply(t, api, ensureDraft(order, ensureOp()), contract12(), Options{})
		if result.PlannedWrites != scenario.expected {
			t.Fatalf("escrituras %d, esperadas %d", result.PlannedWrites, scenario.expected)
		}
	}
}

// spec: plantilla D: un equipo duplicado bloquea sin escribir
func TestTemplateDADuplicatedEquipmentBlocksWithoutWriting(t *testing.T) {
	order := baseOrder(obj{"equipments": []any{"eq-1", "eq-1"}, "maintenances": []any{}})
	api := newFake(t, func(request) reply { return orderDoc(order) })
	failsWith(t, api, ensureDraft(obj{"code": "007644", "orderId": "order-1", "approved": obj{"material": "M"}}, ensureOp()), contract12(), confirm, "Bloqueado")
	onlyReads(t, api)
}

// spec: plantilla 1.2: addImage reutiliza un fileId existente sin subir el binario
func TestTemplate12AddImageReusesAnExistingFileIDWithoutUploadingTheBinary(t *testing.T) {
	detail := obj{"_id": "m-1", "tasks": []any{obj{"_id": "task-1", "activitys": []any{obj{"_id": "activity-1", "name": "", "reply": "", "file": []any{obj{"_id": "file-1"}}, "hiddenFile": []any{}}}}}}
	api := newFake(t, func(r request) reply {
		if r.Method == "GET" {
			return ok(detail)
		}
		if !strings.Contains(r.Path, "/add-file/file-existing") {
			t.Fatalf("ruta inesperada %s", r.Path)
		}
		activity := detail["tasks"].([]any)[0].(obj)["activitys"].([]any)[0].(obj)
		activity["file"] = append(activity["file"].([]any), obj{"_id": "file-existing"})
		return ok(obj{})
	})
	op := obj{"operationId": "op-attach", "action": "addImage", "maintenanceId": "m-1", "taskId": "task-1", "activityId": "activity-1", "fileId": "file-existing", "original": obj{"fileIds": []any{"file-1"}}}
	result := mustApply(t, api, ensureDraft(obj{"code": "007644"}, op), contract12(), confirm)
	writes := api.writes()
	if result.PlannedWrites != 1 || len(result.Applied) != 1 || len(writes) != 1 || !strings.HasPrefix(writes[0], "PATCH ") || !strings.Contains(writes[0], "/add-file/file-existing") {
		t.Fatalf("escrituras %d, aplicados %d, %v", result.PlannedWrites, len(result.Applied), writes)
	}
	activity := detail["tasks"].([]any)[0].(obj)["activitys"].([]any)[0].(obj)
	if !reflect.DeepEqual(activity["file"], []any{obj{"_id": "file-1"}, obj{"_id": "file-existing"}}) {
		t.Fatalf("%v", activity["file"])
	}
}

// El estado de la subida pendiente se conserva si el contrato lo ofrece: una subida ambigua se
// relee, queda ambigua y nunca se repite.
func TestAnAmbiguousUploadRereadsTheMaintenanceAndIsNeverRepeated(t *testing.T) {
	image, sum := imageFile(t, "evidence.png", []byte("png"))
	state := actionState()
	uploads := 0
	api := newFake(t, func(r request) reply {
		if r.Method == "GET" {
			return ok(state)
		}
		uploads++
		return reply{Status: 502, JSON: obj{}}
	})
	_, partial := applyFails(t, api, draft11("approved", imageOp("image-audit-2", obj{"source": obj{"path": image, "sha256": sum}})), contract11(), confirm)
	if uploads != 1 || partial == nil || partial.Audit.Status != AuditAmbiguous {
		t.Fatalf("subidas %d, parcial %+v", uploads, partial)
	}
	if last := lastStep(t, partial); last.Step != "upload" || last.Status != StepAmbiguous {
		t.Fatalf("%+v", last)
	}
	// planificación, subida y la relectura del mantenimiento que TypeScript hace tras una subida ambigua
	equalStrings(t, api.methods(), []string{"GET", "POST", "GET"})
	if !strings.Contains(partial.Audit.Error, "502") {
		t.Fatalf("%s", partial.Audit.Error)
	}
}

// spec: rejects a forward reference before any write
func TestRejectsAForwardReferenceBeforeAnyWrite(t *testing.T) {
	draft := ensureDraft(orderRef(), obj{"operationId": "op-task", "action": "addTaskGeneral", "maintenanceRef": "op-ensure"}, ensureOp())
	api := newFake(t, nil)
	failsWith(t, api, draft, contract12(), Options{}, "no aparece antes")
	noRequests(t, api)
}

// spec: rejects declaring an id and a ref for the same entity
func TestRejectsDeclaringAnIDAndARefForTheSameEntity(t *testing.T) {
	draft := ensureDraft(orderRef(), ensureOp(), obj{"operationId": "op-task", "action": "addTaskGeneral", "maintenanceId": "m-1", "maintenanceRef": "op-ensure"})
	api := newFake(t, nil)
	failsWith(t, api, draft, contract12(), Options{}, "no puede declarar")
	noRequests(t, api)
}

// spec: rejects a ref whose produced type does not match
func TestRejectsARefWhoseProducedTypeDoesNotMatch(t *testing.T) {
	draft := ensureDraft(orderRef(), ensureOp(), obj{"operationId": "op-task", "action": "addTaskGeneral", "taskRef": "op-ensure"})
	api := newFake(t, nil)
	failsWith(t, api, draft, contract12(), Options{}, "produce maintenance")
	noRequests(t, api)
}
