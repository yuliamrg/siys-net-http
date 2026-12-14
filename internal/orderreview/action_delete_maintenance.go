package orderreview

import (
	"context"
)

// deleteMaintenance desvincula un mantenimiento de la orden:
// `DELETE /maintenance/{maintenanceId}?orderId={orderId}` sin cuerpo. Se confirma releyendo la
// orden: el mantenimiento ya no debe aparecer en order.maintenances.
func init() {
	Register(deleteMaintenance{actionInfo{name: "deleteMaintenance", needsOrderID: true, needsMaintenance: true, finalStep: "delete", writes: 1}})
}

type deleteMaintenance struct{ actionInfo }

func (d deleteMaintenance) Parse(in *ParseInput) (*ReviewAction, error) {
	id := in.OperationID
	if in.MaintenanceID == "" && in.MaintenanceRef == "" {
		return nil, plainf("%s requiere maintenanceId o maintenanceRef.", id)
	}
	if in.TaskID != "" || in.TaskRef != "" || in.ActivityID != "" || in.ActivityRef != "" || strOrEmpty(in.Item.Get("equipmentId")) != "" || strOrEmpty(in.Item.Get("fileId")) != "" {
		return nil, plainf("%s no admite tarea, actividad, equipo ni archivo.", id)
	}
	action := newAction(in, d.name)
	action.MaintenanceID, action.MaintenanceRef = in.MaintenanceID, in.MaintenanceRef
	return action, nil
}

func (d deleteMaintenance) Plan(ctx context.Context, env *Env, plan *Plan, item *ReviewAction) error {
	operationID := item.OperationIDValue
	orderID, err := RequireResolved(env.Review.OrderID, "orderId", operationID)
	if err != nil {
		return err
	}
	targets := env.Targets(item)
	if targets.Unresolved {
		plan.Pend(item)
		return nil
	}
	maintenanceID, err := RequireResolved(targets.MaintenanceID, "maintenanceId", operationID)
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
	if !isLinked(order, maintenanceID) {
		item.SetWrites(0)
		plan.DoneWithStep(item, AuditStep{OperationID: operationID, Action: item.Action, Step: "delete", Status: StepAlreadyApplied, OrderID: orderID, MaintenanceID: maintenanceID})
		return nil
	}
	item.SetWrites(1)
	plan.Pend(item)
	return nil
}

func (d deleteMaintenance) Apply(ctx context.Context, env *Env, item *ReviewAction) error {
	operationID := item.OperationIDValue
	orderID, err := RequireResolved(env.Review.OrderID, "orderId", operationID)
	if err != nil {
		return err
	}
	maintenanceID, err := RequireResolved(env.Targets(item).MaintenanceID, "maintenanceId", operationID)
	if err != nil {
		return err
	}
	remove := env.Contract.Actions[d.name]["delete"]
	base := AuditStep{OperationID: operationID, Action: item.Action, Step: "delete", OrderID: orderID, MaintenanceID: maintenanceID}
	before, err := env.LoadOrder(ctx, orderID)
	if err != nil {
		return err
	}
	if err := assertOrderCode(before, env.Review.OrderCode); err != nil {
		return err
	}
	if !isLinked(before, maintenanceID) {
		item.SetWrites(0)
		env.MarkAlreadyApplied(item)
		step := base
		step.Status = StepAlreadyApplied
		return env.Progress(step)
	}
	path, err := EndpointFor(remove.Path, map[string]string{"maintenanceId": maintenanceID, "orderId": orderID})
	if err != nil {
		return err
	}
	_, writeErr := env.Send(ctx, remove.Method, path, nil, remove.Response)
	if writeErr != nil && !isAmbiguousWrite(writeErr) {
		return abort(env.fail(base, errMessage(writeErr)), writeErr)
	}
	after, err := env.LoadOrder(ctx, orderID)
	if err != nil {
		return err
	}
	if !isLinked(after, maintenanceID) {
		item.SetWrites(1)
		env.MarkApplied(item)
		return env.completedStep(ctx, base)
	}
	if writeErr != nil {
		return abort(env.ambiguous(base, errMessage(writeErr)), writeErr)
	}
	message := "Verificación fallida para " + operationID + ".delete: el mantenimiento " + maintenanceID + " sigue asociado a la orden."
	return abort(env.fail(base, message), plain(message))
}
