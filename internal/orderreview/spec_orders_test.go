package orderreview

import (
	"reflect"
	"strings"
	"testing"
)

// Escenarios portados de tests/order-review.spec.ts: updateOrder, cancelOrder, deleteMaintenance,
// deleteActivity, reopenOrder, removeFile, startOrder, finalizeOrder y closeOrder.

func singleOpDraft(version string, operation obj) obj {
	draft := ensureDraft(orderRef(), operation)
	draft["schemaVersion"] = version
	return draft
}

func updateOrderDraft(original, proposed obj) obj {
	return ensureDraft(orderRef(), obj{"operationId": "op-update-order", "action": "updateOrder", "original": original, "proposed": proposed})
}

func cancelDraft() obj {
	return singleOpDraft("1.2", obj{"operationId": "op-cancel", "action": "cancelOrder"})
}
func reopenDraft() obj {
	return singleOpDraft("1.2", obj{"operationId": "op-reopen", "action": "reopenOrder"})
}
func startDraft() obj {
	return singleOpDraft("1.2", obj{"operationId": "op-start", "action": "startOrder"})
}
func finalizeDraft() obj {
	return singleOpDraft("1.2", obj{"operationId": "op-finalize", "action": "finalizeOrder"})
}
func closeDraft(version string) obj {
	return singleOpDraft(version, obj{"operationId": "op-close", "action": "closeOrder"})
}

// orderServer sirve la orden y, ante cualquier escritura, mezcla el cuerpo JSON en ella.
func orderServer(t *testing.T, order obj, puts *[]request) *fakeAPI {
	return newFake(t, func(r request) reply {
		if r.Method == "GET" {
			return orderDoc(order)
		}
		if puts != nil {
			*puts = append(*puts, r)
		}
		for key, value := range r.json() {
			order[key] = value
		}
		return ok(obj{"ok": true})
	})
}

// spec: updateOrder verifies users when the live detail stores a single ID string
func TestUpdateOrderVerifiesUsersWhenTheLiveDetailStoresASingleIDString(t *testing.T) {
	order := formReadyOrder(obj{"users": "user-1", "equipments": []any{"eq-1"}, "maintenances": []any{link("m-1", "eq-1")}})
	api := orderServer(t, order, nil)
	result := mustApply(t, api, updateOrderDraft(obj{}, obj{"users": []any{"user-2"}}), contract12(), confirm)
	if len(result.Applied) != 1 || !reflect.DeepEqual(order["users"], []any{"user-2"}) {
		t.Fatalf("aplicados %d, usuarios %v", len(result.Applied), order["users"])
	}
}

// spec: updateOrder removes an equipment without maintenance and updates observations
func TestUpdateOrderRemovesAnEquipmentWithoutMaintenanceAndUpdatesObservations(t *testing.T) {
	order := formReadyOrder(obj{"equipments": []any{"eq-1", "eq-2"}, "maintenances": []any{link("m-1", "eq-1")}})
	var puts []request
	api := orderServer(t, order, &puts)
	draft := updateOrderDraft(obj{"equipments": []any{"eq-1", "eq-2"}, "observations": "Observación viva"}, obj{"equipments": []any{"eq-1"}, "observations": "Observación actualizada"})
	result := mustApply(t, api, draft, contract12(), confirm)
	if len(result.Applied) != 1 || len(puts) != 1 || puts[0].Method != "PUT" || puts[0].Path != "/order/order-1" {
		t.Fatalf("aplicados %d, escrituras %v", len(result.Applied), puts)
	}
	body := puts[0].json()
	if !reflect.DeepEqual(body["equipments"], []any{"eq-1"}) || body["observations"] != "Observación actualizada" {
		t.Fatalf("%v", body)
	}
}

// spec: updateOrder blocks removing an equipment that has a maintenance
func TestUpdateOrderBlocksRemovingAnEquipmentThatHasAMaintenance(t *testing.T) {
	order := formReadyOrder(obj{"equipments": []any{"eq-1", "eq-2"}, "maintenances": []any{link("m-1", "eq-1")}})
	api := orderServer(t, order, nil)
	failsWith(t, api, updateOrderDraft(obj{"equipments": []any{"eq-1", "eq-2"}}, obj{"equipments": []any{"eq-2"}}), contract12(), confirm, "mantenimiento asociado")
	equalStrings(t, api.methods(), []string{"GET"})
}

// spec: updateOrder blocks adding an equipment and points to ensureEquipmentMaintenance
func TestUpdateOrderBlocksAddingAnEquipmentAndPointsToEnsureEquipmentMaintenance(t *testing.T) {
	order := formReadyOrder(obj{"equipments": []any{"eq-1"}, "maintenances": []any{link("m-1", "eq-1")}})
	api := orderServer(t, order, nil)
	failsWith(t, api, updateOrderDraft(obj{"equipments": []any{"eq-1"}}, obj{"equipments": []any{"eq-1", "eq-3"}}), contract12(), confirm, "ensureEquipmentMaintenance")
	equalStrings(t, api.methods(), []string{"GET"})
}

// spec: cancelOrder: dry-run no envía DELETE
func TestCancelOrderDryRunDoesNotSendDelete(t *testing.T) {
	api := newFake(t, func(request) reply { return orderDoc(baseOrder(obj{"state": 2})) })
	result := mustApply(t, api, cancelDraft(), contract12(), Options{})
	if result.PlannedWrites != 1 || len(result.Planned) != 1 {
		t.Fatalf("escrituras %d, planificados %d", result.PlannedWrites, len(result.Planned))
	}
	equalStrings(t, api.methods(), []string{"GET"})
}

// spec: cancelOrder: DELETE y relectura 404 confirman la anulación
func TestCancelOrderDeleteAndA404RereadConfirmTheCancellation(t *testing.T) {
	order := baseOrder(obj{"state": 2})
	deleted := false
	api := newFake(t, func(r request) reply {
		if r.Method == "DELETE" {
			deleted = true
			return ok(obj{"ok": true})
		}
		if deleted {
			return reply{Status: 404, JSON: obj{"code": "not_found"}}
		}
		return orderDoc(order)
	})
	result := mustApply(t, api, cancelDraft(), contract12(), confirm)
	equalStrings(t, api.writes(), []string{"DELETE /order/order-1"})
	if len(result.Applied) != 1 || result.Audit.Status != AuditCompleted {
		t.Fatalf("aplicados %d, estado %s", len(result.Applied), result.Audit.Status)
	}
	if last := lastStep(t, result); last.Status != StepCompleted || float(last.StateBefore) != 2 || float(last.StateAfter) != 0 {
		t.Fatalf("%+v", last)
	}
}

// spec: cancelOrder: state 0 ya está aplicado y no escribe
func TestCancelOrderState0IsAlreadyAppliedAndDoesNotWrite(t *testing.T) {
	api := newFake(t, func(request) reply { return orderDoc(baseOrder(obj{"state": 0})) })
	result := mustApply(t, api, cancelDraft(), contract12(), confirm)
	if len(result.AlreadyApplied) != 1 || len(result.Applied) != 0 {
		t.Fatalf("ya aplicados %d, aplicados %d", len(result.AlreadyApplied), len(result.Applied))
	}
	equalStrings(t, api.methods(), []string{"GET"})
}

// spec: cancelOrder: una orden cerrada no se anula
func TestCancelOrderAClosedOrderIsNotCancelled(t *testing.T) {
	api := newFake(t, func(request) reply { return orderDoc(baseOrder(obj{"state": 6})) })
	failsWith(t, api, cancelDraft(), contract12(), confirm, "cerrada no se anula")
	equalStrings(t, api.methods(), []string{"GET"})
}

func deleteMaintenanceDraft() obj {
	return singleOpDraft("1.2", obj{"operationId": "op-del-m", "action": "deleteMaintenance", "maintenanceId": "m-1"})
}

// spec: deleteMaintenance: elimina el mantenimiento y lo confirma por relectura
func TestDeleteMaintenanceDeletesItAndConfirmsByReread(t *testing.T) {
	order := baseOrder(obj{"equipments": []any{"eq-1"}, "maintenances": []any{link("m-1", "eq-1")}})
	api := newFake(t, func(r request) reply {
		if r.Method == "DELETE" {
			order["maintenances"] = []any{}
			return ok(obj{"ok": true})
		}
		return orderDoc(order)
	})
	result := mustApply(t, api, deleteMaintenanceDraft(), contract12(), confirm)
	equalStrings(t, api.writes(), []string{"DELETE /maintenance/m-1?orderId=order-1"})
	if len(result.Applied) != 1 || result.Audit.Status != AuditCompleted {
		t.Fatalf("aplicados %d, estado %s", len(result.Applied), result.Audit.Status)
	}
}

// spec: deleteMaintenance: si ya no está asociado, no escribe
func TestDeleteMaintenanceDoesNotWriteWhenItIsNoLongerLinked(t *testing.T) {
	api := newFake(t, func(request) reply {
		return orderDoc(baseOrder(obj{"equipments": []any{"eq-1"}, "maintenances": []any{}}))
	})
	result := mustApply(t, api, deleteMaintenanceDraft(), contract12(), confirm)
	if len(result.AlreadyApplied) != 1 || len(result.Applied) != 0 {
		t.Fatalf("ya aplicados %d, aplicados %d", len(result.AlreadyApplied), len(result.Applied))
	}
	equalStrings(t, api.methods(), []string{"GET"})
}

func deleteActivityDraft() obj {
	return ensureDraft(obj{"code": "007644"}, obj{"operationId": "op-del-act", "action": "deleteActivity", "maintenanceId": "maintenance-1", "taskId": "task-1", "activityId": "activity-1"})
}

// spec: deleteActivity: elimina la actividad y la confirma por relectura
func TestDeleteActivityDeletesItAndConfirmsByReread(t *testing.T) {
	detail := defaultMaintenance()
	api := newFake(t, func(r request) reply {
		if r.Method == "DELETE" {
			task(detail)["activitys"] = []any{}
			return ok(obj{"ok": true})
		}
		return ok(detail)
	})
	result := mustApply(t, api, deleteActivityDraft(), contract12(), confirm)
	equalStrings(t, api.writes(), []string{"DELETE /maintenance/maintenance-1/task/task-1/activity/activity-1"})
	if len(result.Applied) != 1 {
		t.Fatalf("aplicados %d", len(result.Applied))
	}
}

// spec: deleteActivity: si ya no existe, no escribe
func TestDeleteActivityDoesNotWriteWhenItNoLongerExists(t *testing.T) {
	detail := defaultMaintenance()
	task(detail)["activitys"] = []any{}
	api := newFake(t, func(request) reply { return ok(detail) })
	result := mustApply(t, api, deleteActivityDraft(), contract12(), confirm)
	if len(result.AlreadyApplied) != 1 || len(result.Applied) != 0 {
		t.Fatalf("ya aplicados %d, aplicados %d", len(result.AlreadyApplied), len(result.Applied))
	}
	equalStrings(t, api.methods(), []string{"GET"})
}

// spec: reopenOrder: state 3 envía PUT state 2 y verifica
func TestReopenOrderState3SendsPutState2AndVerifies(t *testing.T) {
	order := baseOrder(obj{"state": 3, "close": false})
	var puts []request
	api := orderServer(t, order, &puts)
	result := mustApply(t, api, reopenDraft(), contract12(), confirm)
	if len(result.Applied) != 1 || len(puts) != 1 || puts[0].Method != "PUT" || puts[0].Body != `{"state":2}` || order["state"] != 2.0 {
		t.Fatalf("aplicados %d, escrituras %v, estado %v", len(result.Applied), puts, order["state"])
	}
}

// spec: reopenOrder: state 2 ya está aplicado y no escribe
func TestReopenOrderState2IsAlreadyAppliedAndDoesNotWrite(t *testing.T) {
	api := newFake(t, func(request) reply { return orderDoc(baseOrder(obj{"state": 2, "close": false})) })
	result := mustApply(t, api, reopenDraft(), contract12(), confirm)
	if len(result.AlreadyApplied) != 1 || len(result.Applied) != 0 {
		t.Fatalf("ya aplicados %d, aplicados %d", len(result.AlreadyApplied), len(result.Applied))
	}
	equalStrings(t, api.methods(), []string{"GET"})
}

// spec: reopenOrder: state 6 bloquea sin escribir
func TestReopenOrderState6BlocksWithoutWriting(t *testing.T) {
	api := newFake(t, func(request) reply { return orderDoc(baseOrder(obj{"state": 6, "close": true})) })
	failsWith(t, api, reopenDraft(), contract12(), confirm, "no se puede reabrir")
	equalStrings(t, api.methods(), []string{"GET"})
}

func removeFileDraft() obj {
	return ensureDraft(obj{"code": "007644"}, obj{"operationId": "op-rm-file", "action": "removeFile", "maintenanceId": "maintenance-1", "taskId": "task-1", "activityId": "activity-1", "fileId": "file-1"})
}

// spec: removeFile: elimina la foto y la confirma por relectura
func TestRemoveFileRemovesThePhotoAndConfirmsByReread(t *testing.T) {
	detail := defaultMaintenance()
	activity(detail)["file"] = []any{obj{"_id": "file-1"}}
	api := newFake(t, func(r request) reply {
		if r.Method == "PATCH" {
			activity(detail)["file"] = []any{}
			return ok(obj{"ok": true})
		}
		return ok(detail)
	})
	result := mustApply(t, api, removeFileDraft(), contract12(), confirm)
	if len(result.Applied) != 1 {
		t.Fatalf("aplicados %d", len(result.Applied))
	}
	var write request
	for _, call := range api.Calls {
		if call.Method == "PATCH" {
			write = call
		}
	}
	if write.Path != "/maintenance/remove-file" || !reflect.DeepEqual(write.json(), obj{"maintenance": "maintenance-1", "activity": "activity-1", "task": "task-1", "file": "file-1"}) {
		t.Fatalf("%s %s", write.Path, write.Body)
	}
}

// spec: removeFile: si la foto ya no está, no escribe
func TestRemoveFileDoesNotWriteWhenThePhotoIsGone(t *testing.T) {
	detail := defaultMaintenance()
	activity(detail)["file"] = []any{}
	api := newFake(t, func(request) reply { return ok(detail) })
	result := mustApply(t, api, removeFileDraft(), contract12(), confirm)
	if len(result.AlreadyApplied) != 1 || len(result.Applied) != 0 {
		t.Fatalf("ya aplicados %d, aplicados %d", len(result.AlreadyApplied), len(result.Applied))
	}
	equalStrings(t, api.methods(), []string{"GET"})
}

// spec: startOrder: state 1 en dry-run cuenta una escritura y no envía PUT
func TestStartOrderState1DryRunCountsOneWriteAndDoesNotSendPut(t *testing.T) {
	api := newFake(t, func(request) reply { return orderDoc(baseOrder(obj{"state": 1, "close": false})) })
	result := mustApply(t, api, startDraft(), contract12(), Options{})
	if result.PlannedWrites != 1 || len(result.Planned) != 1 || len(result.Applied) != 0 {
		t.Fatalf("escrituras %d, planificados %d, aplicados %d", result.PlannedWrites, len(result.Planned), len(result.Applied))
	}
	onlyReads(t, api)
}

// spec: startOrder: state 1 confirmado envía un único PUT {"state":2} y verifica
func TestStartOrderState1ConfirmedSendsASinglePutAndVerifies(t *testing.T) {
	order := baseOrder(obj{"state": 1, "close": false})
	var puts []request
	api := orderServer(t, order, &puts)
	result := mustApply(t, api, startDraft(), contract12(), confirm)
	if result.PlannedWrites != 1 || len(result.Applied) != 1 || len(puts) != 1 || !strings.HasPrefix(puts[0].Path, "/order/order-1") || puts[0].Body != `{"state":2}` {
		t.Fatalf("escrituras %d, aplicados %d, %v", result.PlannedWrites, len(result.Applied), puts)
	}
	last := lastStep(t, result)
	if last.OperationID != "op-start" || last.Step != "start" || last.Status != StepCompleted || float(last.StateBefore) != 1 || float(last.StateAfter) != 2 || *last.CloseBefore || *last.CloseAfter {
		t.Fatalf("%+v", last)
	}
}

// spec: startOrder: state 2 queda alreadyApplied sin escribir
func TestStartOrderState2IsAlreadyAppliedWithoutWriting(t *testing.T) {
	api := newFake(t, func(request) reply { return orderDoc(baseOrder(obj{"state": 2, "close": false})) })
	result := mustApply(t, api, startDraft(), contract12(), confirm)
	if result.PlannedWrites != 0 || len(result.Applied) != 0 || len(result.AlreadyApplied) != 1 {
		t.Fatalf("escrituras %d, aplicados %d, ya aplicados %d", result.PlannedWrites, len(result.Applied), len(result.AlreadyApplied))
	}
	onlyReads(t, api)
}

// spec: startOrder: state 3 o state 6 no degradan y no escriben
func TestStartOrderState3Or6DoNotDowngradeAndDoNotWrite(t *testing.T) {
	for _, state := range []int{3, 6} {
		api := newFake(t, func(request) reply { return orderDoc(baseOrder(obj{"state": state, "close": false})) })
		result := mustApply(t, api, startDraft(), contract12(), confirm)
		if result.PlannedWrites != 0 || len(result.Applied) != 0 || len(result.AlreadyApplied) != 1 {
			t.Fatalf("state %d: escrituras %d, aplicados %d, ya aplicados %d", state, result.PlannedWrites, len(result.Applied), len(result.AlreadyApplied))
		}
		onlyReads(t, api)
	}
}

// spec: startOrder: transición desconocida bloquea sin escribir
func TestStartOrderAnUnknownTransitionBlocksWithoutWriting(t *testing.T) {
	api := newFake(t, func(r request) reply {
		if r.Method == "GET" {
			return orderDoc(baseOrder(obj{"state": 4, "close": false}))
		}
		return ok(obj{"ok": true})
	})
	failsWith(t, api, startDraft(), contract12(), confirm, "unsupported_order_state_transition")
	onlyReads(t, api)
}

// spec: startOrder: un 500 con state 2 confirmado reconcilia como completed sin reintentar
func TestStartOrderA500WithState2ConfirmedReconcilesAsCompletedWithoutRetrying(t *testing.T) {
	order := baseOrder(obj{"state": 1, "close": false})
	puts := 0
	api := newFake(t, func(r request) reply {
		if r.Method == "GET" {
			return orderDoc(order)
		}
		puts++
		order["state"] = 2
		return reply{Status: 500, JSON: obj{"message": "boom"}}
	})
	result := mustApply(t, api, startDraft(), contract12(), confirm)
	last := lastStep(t, result)
	if puts != 1 || len(result.Applied) != 1 || last.Step != "start" || last.Status != StepCompleted || float(last.StateAfter) != 2 {
		t.Fatalf("PUT %d, aplicados %d, %+v", puts, len(result.Applied), last)
	}
}

// spec: startOrder: close inesperado queda ambiguous aun con state 2 y no reintenta
func TestStartOrderAnUnexpectedCloseStaysAmbiguousEvenWithState2AndDoesNotRetry(t *testing.T) {
	order := baseOrder(obj{"state": 1, "close": false})
	puts := 0
	api := newFake(t, func(r request) reply {
		if r.Method == "GET" {
			return orderDoc(order)
		}
		puts++
		order["state"], order["close"] = 2, true
		return ok(obj{"ok": true})
	})
	err, partial := applyFails(t, api, startDraft(), contract12(), confirm)
	if puts != 1 || !strings.Contains(err.Error(), "unexpected_close_transition") || partial.Audit.Status != AuditAmbiguous {
		t.Fatalf("PUT %d, %v, %+v", puts, err, partial)
	}
}

// spec: startOrder: no se combina con finalizeOrder en el mismo lote
func TestStartOrderDoesNotCombineWithFinalizeOrderInTheSameBatch(t *testing.T) {
	draft := ensureDraft(orderRef(), obj{"operationId": "op-start", "action": "startOrder"}, obj{"operationId": "op-finalize", "action": "finalizeOrder"})
	api := newFake(t, func(request) reply { return ok(obj{}) })
	failsWith(t, api, draft, contract12(), confirm, "lotes separados")
	noRequests(t, api)
}

// spec: startOrder: un lote no admite dos startOrder
func TestStartOrderABatchDoesNotAllowTwoStartOrders(t *testing.T) {
	draft := ensureDraft(orderRef(), obj{"operationId": "op-start-a", "action": "startOrder"}, obj{"operationId": "op-start-b", "action": "startOrder"})
	api := newFake(t, func(request) reply { return ok(obj{}) })
	failsWith(t, api, draft, contract12(), confirm, "solo puede contener un startOrder")
	noRequests(t, api)
}

// spec: normaliza dates[].user y dates[].users sin alterar start ni end
func TestNormalizesDatesUserAndUsersWithoutChangingStartOrEnd(t *testing.T) {
	order := formReadyOrder(obj{
		"equipments": []any{obj{"_id": "eq-existing"}}, "maintenances": []any{},
		"dates": []any{
			obj{"_id": "d1", "date": "2026-01-01", "start": "08:00", "end": "10:00", "user": obj{"_id": "tech-user"}, "users": []any{obj{"_id": "tech-a"}, obj{"_id": "tech-b"}}},
			obj{"_id": "d2", "date": "2026-01-02", "start": "11:00", "end": "12:00", "user": "tech-string"},
		},
	})
	var put obj
	api := newFake(t, func(r request) reply {
		if r.Method == "GET" {
			return orderDoc(order)
		}
		switch r.Path {
		case "/order/order-1":
			put = r.json()
			for key, value := range put {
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
	draft := ensureDraft(obj{"code": "007644", "orderId": "order-1", "approved": obj{"material": "M"}}, ensureOp())
	mustApply(t, api, draft, contract12(), confirm)
	want := []any{
		obj{"_id": "d1", "date": "2026-01-01", "start": "08:00", "end": "10:00", "user": "tech-user", "users": []any{"tech-a", "tech-b"}},
		obj{"_id": "d2", "date": "2026-01-02", "start": "11:00", "end": "12:00", "user": "tech-string"},
	}
	if !reflect.DeepEqual(put["dates"], want) {
		t.Fatalf("%v", put["dates"])
	}
}

// spec: finalizeOrder: state 2 en dry-run con código numérico vivo 7644 cuenta una escritura y no envía PUT
func TestFinalizeOrderState2DryRunWithANumericLiveCode7644CountsOneWriteAndDoesNotSendPut(t *testing.T) {
	api := newFake(t, func(request) reply { return orderDoc(baseOrder(obj{"code": 7644, "state": 2, "close": false})) })
	result := mustApply(t, api, finalizeDraft(), contract12(), Options{})
	if result.PlannedWrites != 1 || len(result.Planned) != 1 || len(result.Applied) != 0 {
		t.Fatalf("escrituras %d, planificados %d", result.PlannedWrites, len(result.Planned))
	}
	onlyReads(t, api)
}

// spec: normalizeCode: códigos equivalentes aceptan numérico y ceros a la izquierda en el flujo 1.2
func TestNormalizeCodeEquivalentCodesAcceptNumericAndLeadingZerosInTheFlow12(t *testing.T) {
	for _, liveCode := range []any{7644, "7644"} {
		api := newFake(t, func(request) reply { return orderDoc(baseOrder(obj{"code": liveCode, "state": 2, "close": false})) })
		result := mustApply(t, api, finalizeDraft(), contract12(), Options{})
		if result.PlannedWrites != 1 || len(result.Applied) != 0 {
			t.Fatalf("%v: escrituras %d", liveCode, result.PlannedWrites)
		}
		onlyReads(t, api)
	}
}

// spec: normalizeCode: código decimal vivo sigue rechazado por conflicto
func TestNormalizeCodeALiveDecimalCodeIsStillRejectedAsAConflict(t *testing.T) {
	api := newFake(t, func(request) reply { return orderDoc(baseOrder(obj{"code": 7644.5, "state": 2, "close": false})) })
	failsWith(t, api, finalizeDraft(), contract12(), Options{}, "Conflicto")
}

// spec: normalizeCode: código alfanumérico vivo sigue rechazado por conflicto
func TestNormalizeCodeALiveAlphanumericCodeIsStillRejectedAsAConflict(t *testing.T) {
	api := newFake(t, func(request) reply { return orderDoc(baseOrder(obj{"code": "007a44", "state": 2, "close": false})) })
	failsWith(t, api, finalizeDraft(), contract12(), Options{}, "Conflicto")
}

// spec: finalizeOrder: state 2 confirmado envía un único PUT {"state":3} y verifica
func TestFinalizeOrderState2ConfirmedSendsASinglePutAndVerifies(t *testing.T) {
	order := baseOrder(obj{"state": 2, "close": false})
	var puts []request
	api := orderServer(t, order, &puts)
	result := mustApply(t, api, finalizeDraft(), contract12(), confirm)
	if len(puts) != 1 || puts[0].Method != "PUT" || puts[0].Body != `{"state":3}` || order["state"] != 3.0 || len(result.Applied) != 1 || result.Audit.Status != AuditCompleted {
		t.Fatalf("%v, estado %v, aplicados %d", puts, order["state"], len(result.Applied))
	}
	last := lastStep(t, result)
	if last.OperationID != "op-finalize" || last.Step != "finalize" || last.Status != StepCompleted || float(last.StateBefore) != 2 || float(last.StateAfter) != 3 || *last.CloseBefore || *last.CloseAfter {
		t.Fatalf("%+v", last)
	}
}

// spec: finalizeOrder: state 3 queda alreadyApplied sin escribir
func TestFinalizeOrderState3IsAlreadyAppliedWithoutWriting(t *testing.T) {
	api := newFake(t, func(request) reply { return orderDoc(baseOrder(obj{"state": 3, "close": false})) })
	result := mustApply(t, api, finalizeDraft(), contract12(), confirm)
	if result.PlannedWrites != 0 || len(result.Applied) != 0 || len(result.AlreadyApplied) != 1 {
		t.Fatalf("escrituras %d, aplicados %d, ya aplicados %d", result.PlannedWrites, len(result.Applied), len(result.AlreadyApplied))
	}
	onlyReads(t, api)
}

// spec: finalizeOrder: rechaza si hay una mutación posterior antes de cualquier HTTP
func TestFinalizeOrderRejectsALaterMutationBeforeAnyHTTP(t *testing.T) {
	draft := ensureDraft(orderRef(), obj{"operationId": "op-finalize", "action": "finalizeOrder"}, obj{"operationId": "op-task", "action": "addTaskGeneral", "maintenanceId": "m-1"})
	api := newFake(t, func(request) reply { return ok(obj{}) })
	failsWith(t, api, draft, contract12(), confirm, "finalizeOrder debe ser la última mutación efectiva")
	noRequests(t, api)
}

// spec: finalizeOrder: state 6 no degrada y no escribe
func TestFinalizeOrderState6DoesNotDowngradeAndDoesNotWrite(t *testing.T) {
	api := newFake(t, func(request) reply { return orderDoc(baseOrder(obj{"state": 6, "close": false})) })
	result := mustApply(t, api, finalizeDraft(), contract12(), confirm)
	if result.PlannedWrites != 0 || len(result.Applied) != 0 || len(result.AlreadyApplied) != 1 {
		t.Fatalf("escrituras %d, aplicados %d, ya aplicados %d", result.PlannedWrites, len(result.Applied), len(result.AlreadyApplied))
	}
	onlyReads(t, api)
}

// spec: close=true sin state 6 no se interpreta como cerrada en start/finalize
func TestCloseTrueWithoutState6IsNotTreatedAsClosedInStartOrFinalize(t *testing.T) {
	started := baseOrder(obj{"state": 1, "close": true})
	api := orderServer(t, started, nil)
	result := mustApply(t, api, startDraft(), contract12(), confirm)
	if len(result.Applied) != 1 || started["state"] != 2.0 {
		t.Fatalf("aplicados %d, estado %v", len(result.Applied), started["state"])
	}
	finalized := baseOrder(obj{"state": 2, "close": true})
	api = orderServer(t, finalized, nil)
	result = mustApply(t, api, finalizeDraft(), contract12(), confirm)
	if len(result.Applied) != 1 || finalized["state"] != 3.0 {
		t.Fatalf("aplicados %d, estado %v", len(result.Applied), finalized["state"])
	}
}

// spec: finalizeOrder: cambio externo a finalizada no escribe; transición desconocida bloquea
func TestFinalizeOrderAnExternalChangeToFinalizedDoesNotWriteAndAnUnknownTransitionBlocks(t *testing.T) {
	gets, puts := 0, 0
	api := newFake(t, func(r request) reply {
		if r.Method == "GET" {
			gets++
			state := 3
			if gets == 1 {
				state = 2
			}
			return orderDoc(baseOrder(obj{"state": state, "close": false}))
		}
		puts++
		return ok(obj{"ok": true})
	})
	result := mustApply(t, api, finalizeDraft(), contract12(), confirm)
	if puts != 0 || len(result.Applied) != 0 || len(result.AlreadyApplied) != 1 {
		t.Fatalf("PUT %d, aplicados %d, ya aplicados %d", puts, len(result.Applied), len(result.AlreadyApplied))
	}

	reads, blockedPuts := 0, 0
	api = newFake(t, func(r request) reply {
		if r.Method == "GET" {
			reads++
			state := 1
			if reads == 1 {
				state = 2
			}
			return orderDoc(baseOrder(obj{"state": state, "close": false}))
		}
		blockedPuts++
		return ok(obj{"ok": true})
	})
	failsWith(t, api, finalizeDraft(), contract12(), confirm, "unsupported_order_state_transition")
	if blockedPuts != 0 {
		t.Fatalf("PUT %d", blockedPuts)
	}
}

// spec: finalizeOrder: un 500 con state 3 confirmado reconcilia como completed sin reintentar
func TestFinalizeOrderA500WithState3ConfirmedReconcilesAsCompletedWithoutRetrying(t *testing.T) {
	order := baseOrder(obj{"state": 2, "close": false})
	puts := 0
	api := newFake(t, func(r request) reply {
		if r.Method == "GET" {
			return orderDoc(order)
		}
		puts++
		order["state"] = 3
		return reply{Status: 500, JSON: obj{"message": "boom"}}
	})
	result := mustApply(t, api, finalizeDraft(), contract12(), confirm)
	if puts != 1 || result.Audit.Status != AuditCompleted || len(result.Applied) != 1 {
		t.Fatalf("PUT %d, estado %s, aplicados %d", puts, result.Audit.Status, len(result.Applied))
	}
}

// spec: finalizeOrder: un PUT ambiguo sin state 3 queda ambiguous sin reintentar
func TestFinalizeOrderAnAmbiguousPutWithoutState3StaysAmbiguousWithoutRetrying(t *testing.T) {
	order := baseOrder(obj{"state": 2, "close": false})
	puts := 0
	api := newFake(t, func(r request) reply {
		if r.Method == "GET" {
			return orderDoc(order)
		}
		puts++
		return reply{Status: 500, JSON: obj{"message": "boom"}}
	})
	_, partial := applyFails(t, api, finalizeDraft(), contract12(), confirm)
	if puts != 1 || partial.Audit.Status != AuditAmbiguous {
		t.Fatalf("PUT %d, estado %s", puts, partial.Audit.Status)
	}
}

// spec: finalizeOrder: close inesperado queda ambiguous aun con state 3 y no reintenta
func TestFinalizeOrderAnUnexpectedCloseStaysAmbiguousEvenWithState3AndDoesNotRetry(t *testing.T) {
	order := baseOrder(obj{"state": 2, "close": false})
	puts := 0
	api := newFake(t, func(r request) reply {
		if r.Method == "GET" {
			return orderDoc(order)
		}
		puts++
		order["state"], order["close"] = 3, true
		return ok(obj{"ok": true})
	})
	_, partial := applyFails(t, api, finalizeDraft(), contract12(), confirm)
	last := lastStep(t, partial)
	if puts != 1 || partial.Audit.Status != AuditAmbiguous || last.Status != StepAmbiguous || !strings.Contains(last.Error, "unexpected_close_transition") {
		t.Fatalf("PUT %d, estado %s, %+v", puts, partial.Audit.Status, last)
	}
}

// spec: finalizeOrder: cadena ensure→task→activity→finalize deja la finalización de último
func TestFinalizeOrderChainEnsureTaskActivityFinalizeLeavesTheFinalizationLast(t *testing.T) {
	world := newChainWorld12(baseOrder(obj{"equipments": []any{"eq-1"}, "maintenances": []any{}, "state": 2, "close": false, "material": "M"}))
	var writes []string
	api := world.api(t, &writes)
	operations := chainOperations(obj{"operationId": "op-finalize", "action": "finalizeOrder"})
	result := mustApply(t, api, ensureDraft(orderRef(), operations...), contract12(), confirm)
	if result.PlannedWrites != 6 || len(result.Applied) != 4 || result.Audit.Status != AuditCompleted {
		t.Fatalf("escrituras %d, aplicados %d, estado %s", result.PlannedWrites, len(result.Applied), result.Audit.Status)
	}
	last := lastStep(t, result)
	if writes[len(writes)-1] != "PUT /order/order-1" || last.OperationID != "op-finalize" || last.Step != "finalize" || last.Status != StepCompleted || float(last.StateBefore) != 2 || float(last.StateAfter) != 3 || world.order["state"] != 3.0 {
		t.Fatalf("%v, %+v", writes, last)
	}
}

// spec: finalizeOrder: una operación previa fallida no llega a finalizar
func TestFinalizeOrderAFailedEarlierOperationNeverReachesTheFinalization(t *testing.T) {
	order := baseOrder(obj{"equipments": []any{"eq-1"}, "maintenances": []any{}, "state": 2, "close": false, "material": "M"})
	detail := obj{"_id": "m-1", "tasks": []any{obj{"_id": "t1", "name": "Otra tarea", "activitys": []any{}}}}
	puts := 0
	api := newFake(t, func(r request) reply {
		switch {
		case isOrderRead(r):
			return orderDoc(order)
		case r.Method == "GET" && r.Path == "/maintenance/m-1/detail":
			return ok(detail)
		case r.Method == "PUT" && r.Path == "/order/order-1":
			puts++
			return ok(obj{"ok": true})
		}
		t.Fatalf("ruta inesperada %s %s", r.Method, r.Path)
		return reply{}
	})
	draft := ensureDraft(orderRef(), obj{"operationId": "op-task", "action": "addTaskGeneral", "maintenanceId": "m-1"}, obj{"operationId": "op-finalize", "action": "finalizeOrder"})
	failsWith(t, api, draft, contract12(), confirm, "generic_task_create_not_supported")
	if puts != 0 {
		t.Fatalf("PUT %d", puts)
	}
}

// spec: closeOrder: state 3 confirmado envía un único PUT {"state":6} y verifica
func TestCloseOrderState3ConfirmedSendsASinglePutAndVerifies(t *testing.T) {
	order := baseOrder(obj{"state": 3, "close": false})
	var puts []request
	api := orderServer(t, order, &puts)
	result := mustApply(t, api, closeDraft("1.3"), contract13(), confirm)
	if result.PlannedWrites != 1 || len(result.Applied) != 1 || result.Audit.Status != AuditCompleted {
		t.Fatalf("escrituras %d, aplicados %d, estado %s", result.PlannedWrites, len(result.Applied), result.Audit.Status)
	}
	if len(puts) != 1 || puts[0].Method != "PUT" || !strings.Contains(puts[0].Path, "/order/order-1") || puts[0].Body != `{"state":6}` || order["state"] != 6.0 || order["close"] != false {
		t.Fatalf("%v, %v", puts, order)
	}
	last := lastStep(t, result)
	if last.OperationID != "op-close" || last.Step != "close" || last.Status != StepCompleted || float(last.StateBefore) != 3 || float(last.StateAfter) != 6 || *last.CloseBefore || *last.CloseAfter {
		t.Fatalf("%+v", last)
	}
}

// spec: closeOrder: close true con state 3 no está cerrada y escribe state 6
func TestCloseOrderCloseTrueWithState3IsNotClosedAndWritesState6(t *testing.T) {
	order := baseOrder(obj{"state": 3, "close": true})
	var puts []request
	api := orderServer(t, order, &puts)
	result := mustApply(t, api, closeDraft("1.3"), contract13(), confirm)
	if result.PlannedWrites != 1 || len(result.Applied) != 1 || len(puts) != 1 || puts[0].Body != `{"state":6}` || order["state"] != 6.0 {
		t.Fatalf("escrituras %d, aplicados %d, %v", result.PlannedWrites, len(result.Applied), puts)
	}
}

// spec: closeOrder: state 6 se acepta como cerrada y no escribe
func TestCloseOrderState6IsAcceptedAsClosedAndDoesNotWrite(t *testing.T) {
	api := newFake(t, func(request) reply { return orderDoc(baseOrder(obj{"state": 6, "close": false})) })
	result := mustApply(t, api, closeDraft("1.3"), contract13(), confirm)
	if result.PlannedWrites != 0 || len(result.Applied) != 0 || len(result.AlreadyApplied) != 1 {
		t.Fatalf("escrituras %d, aplicados %d, ya aplicados %d", result.PlannedWrites, len(result.Applied), len(result.AlreadyApplied))
	}
	onlyReads(t, api)
}

// spec: closeOrder: state 1 o 2 se rechaza con unsupported_order_state_transition sin escribir
func TestCloseOrderState1Or2IsRejectedWithUnsupportedOrderStateTransitionWithoutWriting(t *testing.T) {
	for _, state := range []int{1, 2} {
		api := newFake(t, func(r request) reply {
			if r.Method == "GET" {
				return orderDoc(baseOrder(obj{"state": state, "close": false}))
			}
			return ok(obj{"ok": true})
		})
		failsWith(t, api, closeDraft("1.3"), contract13(), confirm, "unsupported_order_state_transition")
		onlyReads(t, api)
	}
}

// spec: closeOrder: si la relectura previa detecta state 6 no escribe
func TestCloseOrderIfThePreWriteRereadDetectsState6ItDoesNotWrite(t *testing.T) {
	reads, puts := 0, 0
	api := newFake(t, func(r request) reply {
		if r.Method == "GET" {
			reads++
			state := 3
			if reads >= 2 {
				state = 6
			}
			return orderDoc(baseOrder(obj{"state": state, "close": false}))
		}
		puts++
		return ok(obj{"ok": true})
	})
	result := mustApply(t, api, closeDraft("1.3"), contract13(), confirm)
	last := lastStep(t, result)
	if puts != 0 || len(result.Applied) != 0 || len(result.AlreadyApplied) != 1 || last.Step != "close" || last.Status != StepAlreadyApplied || float(last.StateAfter) != 6 {
		t.Fatalf("PUT %d, %+v", puts, last)
	}
}

// spec: closeOrder: un 500 con state 6 confirmado reconcilia como completed sin reintentar
func TestCloseOrderA500WithState6ConfirmedReconcilesAsCompletedWithoutRetrying(t *testing.T) {
	order := baseOrder(obj{"state": 3, "close": false})
	puts := 0
	api := newFake(t, func(r request) reply {
		if r.Method == "GET" {
			return orderDoc(order)
		}
		puts++
		order["state"] = 6
		return reply{Status: 500, JSON: obj{"message": "boom"}}
	})
	result := mustApply(t, api, closeDraft("1.3"), contract13(), confirm)
	if puts != 1 || result.Audit.Status != AuditCompleted || len(result.Applied) != 1 {
		t.Fatalf("PUT %d, estado %s, aplicados %d", puts, result.Audit.Status, len(result.Applied))
	}
}

// spec: closeOrder: una relectura posterior en state 3 queda failed sin reintentar
func TestCloseOrderALaterRereadInState3StaysFailedWithoutRetrying(t *testing.T) {
	order := baseOrder(obj{"state": 3, "close": false})
	puts := 0
	api := newFake(t, func(r request) reply {
		if r.Method == "GET" {
			return orderDoc(order)
		}
		puts++
		return ok(obj{"ok": true})
	})
	err, partial := applyFails(t, api, closeDraft("1.3"), contract13(), confirm)
	last := lastStep(t, partial)
	if puts != 1 || partial.Audit.Status != AuditFailed || last.Step != "close" || last.Status != StepFailed || !strings.Contains(err.Error(), "close=true no acredita cierre") {
		t.Fatalf("PUT %d, estado %s, %+v", puts, partial.Audit.Status, last)
	}
}

// spec: closeOrder: rechaza si hay una mutación posterior antes de cualquier HTTP
func TestCloseOrderRejectsALaterMutationBeforeAnyHTTP(t *testing.T) {
	draft := closeDraft("1.3")
	operations := draft["reviews"].([]any)[0].(obj)
	operations["operations"] = append(operations["operations"].([]any), obj{"operationId": "op-task", "action": "addTaskGeneral", "maintenanceId": "m-1"})
	api := newFake(t, func(request) reply { return ok(obj{}) })
	failsWith(t, api, draft, contract13(), confirm, "closeOrder debe ser la última mutación efectiva")
	noRequests(t, api)
}

// spec: closeOrder y finalizeOrder no pueden coexistir en el mismo lote
func TestCloseOrderAndFinalizeOrderCannotCoexistInTheSameBatch(t *testing.T) {
	draft := closeDraft("1.3")
	operations := draft["reviews"].([]any)[0].(obj)
	operations["operations"] = append(operations["operations"].([]any), obj{"operationId": "op-finalize", "action": "finalizeOrder"})
	api := newFake(t, func(request) reply { return ok(obj{}) })
	failsWith(t, api, draft, contract13(), confirm, "closeOrder y finalizeOrder no pueden coexistir")
	noRequests(t, api)
}

// spec: closeOrder es la única operación del lote: una mejora previa también se rechaza
func TestCloseOrderIsTheOnlyOperationOfTheBatchAnEarlierImprovementIsAlsoRejected(t *testing.T) {
	draft := closeDraft("1.3")
	operations := draft["reviews"].([]any)[0].(obj)
	operations["operations"] = append([]any{obj{"operationId": "op-task", "action": "addTaskGeneral", "maintenanceId": "m-1"}}, operations["operations"].([]any)...)
	api := newFake(t, func(request) reply { return ok(obj{}) })
	failsWith(t, api, draft, contract13(), confirm, "closeOrder debe ser la única operación del lote")
	noRequests(t, api)
}

// spec: closeOrder: un borrador 1.2 se rechaza en lugar de reinterpretarse
func TestCloseOrderA12DraftIsRejectedInsteadOfBeingReinterpreted(t *testing.T) {
	api := newFake(t, func(request) reply { return ok(obj{}) })
	failsWith(t, api, closeDraft("1.2"), contract12(), confirm, `schemaVersion "1.3"`)
	noRequests(t, api)
}

// spec: closeOrder: un contrato 1.2 no autoriza la acción
func TestCloseOrderA12ContractDoesNotAuthorizeTheAction(t *testing.T) {
	api := newFake(t, func(request) reply { return ok(obj{}) })
	failsWith(t, api, closeDraft("1.3"), contract12(), confirm, `schemaVersion "1.3"`)
	noRequests(t, api)
}

// spec: un borrador 1.2 sigue siendo válido con un contrato 1.3
func TestA12DraftIsStillValidWithA13ContractForOrderTransitions(t *testing.T) {
	api := newFake(t, func(request) reply { return orderDoc(baseOrder(obj{"state": 2, "close": false})) })
	result := mustApply(t, api, finalizeDraft(), contract13(), Options{})
	if result.PlannedWrites != 1 || len(result.Planned) != 1 {
		t.Fatalf("escrituras %d, planificados %d", result.PlannedWrites, len(result.Planned))
	}
	onlyReads(t, api)
}
