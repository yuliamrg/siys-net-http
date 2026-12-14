package orderreview

import (
	"context"

	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

// updateOrder edita campos de la orden: `PUT /order/{orderId}` con el formulario completo
// armado desde la lectura viva (equipments, users como lista de IDs, dates, material y
// observations). No agrega equipos (para eso está ensureEquipmentMaintenance) ni quita uno que
// tenga mantenimiento. `original` protege contra cambios externos; la verificación relee la
// orden y compara los campos propuestos.
func init() {
	Register(updateOrder{actionInfo{name: "updateOrder", needsOrderID: true, finalStep: "update", writes: 1}})
}

type updateOrder struct{ actionInfo }

var updatableOrderFields = []string{"equipments", "users", "dates", "material", "observations"}

func (u updateOrder) Parse(in *ParseInput) (*ReviewAction, error) {
	id := in.OperationID
	if in.MaintenanceID != "" || in.MaintenanceRef != "" || in.TaskID != "" || in.TaskRef != "" || in.ActivityID != "" || in.ActivityRef != "" ||
		strOrEmpty(in.Item.Get("equipmentId")) != "" || strOrEmpty(in.Item.Get("fileId")) != "" {
		return nil, plainf("%s no admite referencias de mantenimiento, tarea, actividad, equipo ni archivo.", id)
	}
	original, err := record(orEmptyObject(in.Item.Get("original")), "original de "+id)
	if err != nil {
		return nil, err
	}
	proposed, err := record(in.Item.Get("proposed"), "proposed de "+id)
	if err != nil {
		return nil, err
	}
	if len(proposed.Keys) == 0 {
		return nil, plainf("%s.proposed debe contener al menos un campo de la orden.", id)
	}
	for _, key := range proposed.Keys {
		if !contains(updatableOrderFields, key) {
			return nil, plainf("%s.proposed.%s no está permitido.", id, key)
		}
	}
	if value := proposed.Get("equipments"); value != nil {
		if _, err := parseStringList(value, id+".proposed.equipments"); err != nil {
			return nil, err
		}
	}
	if value := proposed.Get("users"); value != nil {
		if _, err := parseStringList(value, id+".proposed.users"); err != nil {
			return nil, err
		}
	}
	if value := proposed.Get("material"); value != nil && value.Kind != jsvalue.String {
		return nil, plainf("%s.proposed.material debe ser texto.", id)
	}
	if value := proposed.Get("observations"); value != nil && value.Kind != jsvalue.String {
		return nil, plainf("%s.proposed.observations debe ser texto.", id)
	}
	if value := proposed.Get("dates"); value != nil && value.Kind != jsvalue.Array {
		return nil, plainf("%s.proposed.dates debe ser una lista.", id)
	}
	return &ReviewAction{OperationIDValue: id, Action: u.name, Original: original, Proposed: proposed}, nil
}

func (u updateOrder) Plan(ctx context.Context, env *Env, plan *Plan, item *ReviewAction) error {
	operationID := item.OperationIDValue
	orderID, err := RequireResolved(env.Review.OrderID, "orderId", operationID)
	if err != nil {
		return err
	}
	order, err := env.LiveOrder(ctx, orderID)
	if err != nil {
		return err
	}
	if err := assertOrderCode(order, env.Review.OrderCode); err != nil {
		return err
	}
	mismatch, err := orderOriginalMismatch(order, item.Original)
	if err != nil {
		return err
	}
	if mismatch != "" {
		return plainf("Conflicto en %s: el campo %s cambió en SIYS desde la revisión.", operationID, mismatch)
	}
	if _, err := orderFormPutBodyForUpdate(order, item.Proposed); err != nil {
		return err
	}
	matches, err := orderMatchesProposed(order, item.Proposed)
	if err != nil {
		return err
	}
	if matches {
		item.SetWrites(0)
		plan.DoneWithStep(item, AuditStep{OperationID: operationID, Action: item.Action, Step: "update", Status: StepAlreadyApplied, OrderID: orderID})
		return nil
	}
	item.SetWrites(1)
	plan.Pend(item)
	return nil
}

func (u updateOrder) Apply(ctx context.Context, env *Env, item *ReviewAction) error {
	operationID := item.OperationIDValue
	orderID, err := RequireResolved(env.Review.OrderID, "orderId", operationID)
	if err != nil {
		return err
	}
	update := env.Contract.Actions[u.name]["update"]
	base := AuditStep{OperationID: operationID, Action: item.Action, Step: "update", OrderID: orderID}
	current, err := env.LoadOrder(ctx, orderID)
	if err != nil {
		return err
	}
	if err := assertOrderCode(current, env.Review.OrderCode); err != nil {
		return err
	}
	mismatch, err := orderOriginalMismatch(current, item.Original)
	if err != nil {
		return err
	}
	if mismatch != "" {
		return abort(env.fail(base, "conflict:"+mismatch), plainf("Conflicto en %s: el campo %s cambió en SIYS antes de actualizar la orden.", operationID, mismatch))
	}
	matches, err := orderMatchesProposed(current, item.Proposed)
	if err != nil {
		return err
	}
	if matches {
		item.SetWrites(0)
		env.MarkAlreadyApplied(item)
		step := base
		step.Status = StepAlreadyApplied
		return env.Progress(step)
	}
	body, err := orderFormPutBodyForUpdate(current, item.Proposed)
	if err != nil {
		return err
	}
	path, err := EndpointFor(update.Path, map[string]string{"orderId": orderID})
	if err != nil {
		return err
	}
	_, writeErr := env.Send(ctx, update.Method, path, body, update.Response)
	if writeErr != nil && !isAmbiguousWrite(writeErr) {
		return abort(env.fail(base, errMessage(writeErr)), writeErr)
	}
	after, err := env.LoadOrder(ctx, orderID)
	if err != nil {
		return err
	}
	reflected, err := orderMatchesProposed(after, item.Proposed)
	if err != nil {
		return err
	}
	if reflected {
		item.SetWrites(1)
		env.MarkApplied(item)
		return env.completedStep(ctx, base)
	}
	if writeErr != nil {
		return abort(env.ambiguous(base, errMessage(writeErr)), writeErr)
	}
	message := "Verificación fallida para " + operationID + ".update: la orden no refleja los campos propuestos."
	return abort(env.fail(base, message), plain(message))
}
