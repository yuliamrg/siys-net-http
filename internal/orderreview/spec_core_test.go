package orderreview

import (
	"testing"

	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

// Escenarios de tests/order-review.spec.ts que solo dependen del núcleo (versiones, contratos,
// referencias y reglas de lote). Las acciones estructurales aún no están portadas, así que se
// ejercen con las acciones de prueba de stub_actions_test.go, que llevan los nombres del catálogo.

// stubEnsure imita a ensureEquipmentMaintenance: exige equipmentId y produce un maintenanceId.
type stubEnsure struct{ stubTask }

func (stubEnsure) Name() string           { return "ensureEquipmentMaintenance" }
func (stubEnsure) Produces() ProducedType { return ProducesMaintenance }
func (stubEnsure) NeedsOrderID() bool     { return true }
func (stubEnsure) NeedsMaintenance() bool { return false }
func (stubEnsure) Parse(in *ParseInput) (*ReviewAction, error) {
	if in.MaintenanceID != "" || in.MaintenanceRef != "" || in.TaskID != "" || in.TaskRef != "" || in.ActivityID != "" || in.ActivityRef != "" {
		return nil, plainf("%s no admite referencias de mantenimiento, tarea o actividad.", in.OperationID)
	}
	equipmentID := strOrEmpty(in.Item.Get("equipmentId"))
	if equipmentID == "" {
		return nil, plainf("%s requiere equipmentId.", in.OperationID)
	}
	return &ReviewAction{OperationIDValue: in.OperationID, Action: "ensureEquipmentMaintenance", EquipmentID: equipmentID, Maintenance: in.Item.Get("maintenance"), Original: jsvalue.EmptyObject()}, nil
}

func ensureOp() obj {
	return obj{"operationId": "op-ensure", "action": "ensureEquipmentMaintenance", "equipmentId": "eq-1",
		"maintenance": obj{"user": "user-1", "equipmentState": 2, "start": "2026-01-01T08:00:00", "end": "2026-01-01T09:00:00"}}
}

func orderDraft(version string, operations ...any) obj {
	draft := draft12(operations...)
	draft["schemaVersion"] = version
	return draft
}

func TestSchema11ContractRejectsThe12ActionsAsInTypeScript(t *testing.T) {
	installStubs(t, stubEnsure{})
	contract := obj{"schemaVersion": "1.1", "enabled": true, "operations": obj{}, "actions": obj{
		"ensureEquipmentMaintenance": obj{"linkEquipment": obj{"method": "PUT", "path": "/order/{orderId}"}, "createMaintenance": obj{"method": "POST", "path": "/maintenance/empty"}},
	}}
	api := newFake(t, nil)
	failsWith(t, api, orderDraft("1.2", ensureOp()), contract, Options{}, `schemaVersion "1.2"`)
	noRequests(t, api)
}

func TestReferencesToTheWrongProducerAreRejectedBeforeAnyWrite(t *testing.T) {
	installStubs(t, stubTask{}, stubEnsure{})
	cases := []struct {
		name       string
		operations []any
		message    string
	}{
		{"referencia hacia adelante", []any{obj{"operationId": "op-task", "action": "addTaskGeneral", "maintenanceRef": "op-ensure"}, ensureOp()}, "no aparece antes"},
		{"id y ref a la vez", []any{ensureOp(), taskOp("op-task", obj{"maintenanceRef": "op-ensure"})}, "no puede declarar"},
		{"tipo producido distinto", []any{ensureOp(), obj{"operationId": "op-task", "action": "addTaskGeneral", "taskRef": "op-ensure", "maintenanceRef": "op-ensure"}}, "produce maintenance"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			api := newFake(t, nil)
			failsWith(t, api, orderDraft("1.2", c.operations...), contract12(), Options{}, c.message)
			noRequests(t, api)
		})
	}
	// Una referencia hacia atrás al tipo correcto es válida y no necesita maintenanceId en la revisión.
	valid := orderDraft("1.2", ensureOp(), obj{"operationId": "op-task", "action": "addTaskGeneral", "maintenanceRef": "op-ensure"})
	if _, err := parseReviewFromObject(t, valid); err != nil {
		t.Fatalf("%v", err)
	}
}

func TestEnsureEquipmentMaintenanceRequiresTheOrderID(t *testing.T) {
	installStubs(t, stubEnsure{})
	draft := orderDraft("1.2", ensureOp())
	delete(draft["order"].(obj), "orderId")
	api := newFake(t, nil)
	failsWith(t, api, draft, contract12(), confirm, "orderId")
	noRequests(t, api)
}

func TestOrderTransitionsFollowTheBatchRulesForEachSchema(t *testing.T) {
	installStubs(t, stubTask{}, stubOrder{name: "startOrder"}, stubOrder{name: "finalizeOrder"}, stubOrder{name: "closeOrder"})
	step := func(name string) obj { return obj{"operationId": "op-" + name, "action": name} }
	cases := []struct {
		name     string
		draft    obj
		contract obj
		message  string
	}{
		{"startOrder no se combina con finalizeOrder", orderDraft("1.2", step("startOrder"), step("finalizeOrder")), contract12(), "lotes separados"},
		{"un lote no admite dos startOrder", orderDraft("1.2", obj{"operationId": "op-start-a", "action": "startOrder"}, obj{"operationId": "op-start-b", "action": "startOrder"}), contract12(), "solo puede contener un startOrder"},
		{"finalizeOrder rechaza una mutación posterior", orderDraft("1.2", step("finalizeOrder"), taskOp("op-task", nil)), contract12(), "finalizeOrder debe ser la última mutación efectiva"},
		{"closeOrder rechaza una mutación posterior", orderDraft("1.3", step("closeOrder"), taskOp("op-task", nil)), contract13(), "closeOrder debe ser la última mutación efectiva"},
		{"closeOrder y finalizeOrder no coexisten", orderDraft("1.3", step("closeOrder"), step("finalizeOrder")), contract13(), "closeOrder y finalizeOrder no pueden coexistir"},
		{"closeOrder es la única operación", orderDraft("1.3", taskOp("op-task", nil), step("closeOrder")), contract13(), "closeOrder debe ser la única operación del lote"},
		{"un borrador 1.2 no se reinterpreta como 1.3", orderDraft("1.2", step("closeOrder")), contract12(), `schemaVersion "1.3"`},
		{"un borrador 1.1 no se reinterpreta como 1.3", withMaintenance(orderDraft("1.1", step("closeOrder"))), contract13(), `schemaVersion "1.3"`},
		{"un contrato 1.2 no autoriza closeOrder", orderDraft("1.3", step("closeOrder")), contract12(), `schemaVersion "1.3"`},
		{"un contrato 1.3 sin closeOrder no autoriza la acción", orderDraft("1.3", step("closeOrder")), withoutAction(contract13(), "closeOrder"), "El contrato no autoriza closeOrder."},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			api := newFake(t, nil)
			failsWith(t, api, c.draft, c.contract, confirm, c.message)
			noRequests(t, api)
		})
	}
	// Un contrato 1.3 admite el cierre como única operación y un 1.2 admite finalizar al final.
	if _, err := parseReviewFromObject(t, orderDraft("1.3", step("closeOrder"))); err != nil {
		t.Fatalf("%v", err)
	}
	if _, err := parseReviewFromObject(t, orderDraft("1.2", taskOp("op-task", nil), step("finalizeOrder"))); err != nil {
		t.Fatalf("%v", err)
	}
}

// withMaintenance da a la revisión el maintenanceId que exigen los esquemas 1.0 y 1.1.
func withMaintenance(draft obj) obj {
	draft["reviews"].([]any)[0].(obj)["maintenanceId"] = "maintenance-1"
	return draft
}

func withoutAction(contract obj, name string) obj {
	delete(contract["actions"].(obj), name)
	return contract
}
