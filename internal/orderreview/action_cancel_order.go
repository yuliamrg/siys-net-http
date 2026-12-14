package orderreview

import (
	"context"

	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

// cancelOrder anula la orden: `DELETE /order/{orderId}` sin cuerpo. Una orden en state 0 (o que
// ya no existe: 404) queda alreadyApplied; una cerrada (state 6) no se anula. La anulación se
// confirma porque la relectura devuelve state 0 o 404.
func init() {
	Register(cancelOrder{actionInfo{name: "cancelOrder", needsOrderID: true, finalStep: "cancel", writes: 1}})
}

type cancelOrder struct{ actionInfo }

func (c cancelOrder) Parse(in *ParseInput) (*ReviewAction, error) {
	return parseOrderOnly(in, c.name)
}

func (c cancelOrder) Plan(ctx context.Context, env *Env, plan *Plan, item *ReviewAction) error {
	operationID := item.OperationIDValue
	orderID, err := RequireResolved(env.Review.OrderID, "orderId", operationID)
	if err != nil {
		return err
	}
	step := AuditStep{OperationID: operationID, Action: item.Action, Step: "cancel", Status: StepAlreadyApplied, OrderID: orderID}
	order, err := env.LiveOrder(ctx, orderID)
	if err != nil {
		if !IsNotFound(err) {
			return err
		}
		item.SetWrites(0)
		step.StateAfter = floatPtr(0)
		plan.DoneWithStep(item, step)
		return nil
	}
	if err := assertOrderCode(order, env.Review.OrderCode); err != nil {
		return err
	}
	state, readable := stateNumber(order.Get("state"))
	switch {
	case readable && state == 0:
		item.SetWrites(0)
		step.StateBefore, step.StateAfter = floatPtr(state), floatPtr(state)
		plan.DoneWithStep(item, step)
		return nil
	case readable && state == 6:
		return blocked(operationID, "una orden cerrada no se anula")
	case !readable:
		return blocked(operationID, "la orden no expone un estado legible")
	}
	item.SetWrites(1)
	plan.Pend(item)
	return nil
}

func (c cancelOrder) Apply(ctx context.Context, env *Env, item *ReviewAction) error {
	operationID := item.OperationIDValue
	orderID, err := RequireResolved(env.Review.OrderID, "orderId", operationID)
	if err != nil {
		return err
	}
	cancel := env.Contract.Actions[c.name]["cancel"]
	base := AuditStep{OperationID: operationID, Action: item.Action, Step: "cancel", OrderID: orderID}
	current, err := env.LoadOrder(ctx, orderID)
	if err != nil {
		if !IsNotFound(err) {
			return err
		}
		item.SetWrites(0)
		env.MarkAlreadyApplied(item)
		step := base
		step.Status, step.StateAfter = StepAlreadyApplied, floatPtr(0)
		return env.Progress(step)
	}
	if err := assertOrderCode(current, env.Review.OrderCode); err != nil {
		return err
	}
	stateBefore, readable := stateNumber(current.Get("state"))
	if readable && stateBefore == 0 {
		item.SetWrites(0)
		env.MarkAlreadyApplied(item)
		step := base
		step.Status, step.StateBefore, step.StateAfter = StepAlreadyApplied, floatPtr(stateBefore), floatPtr(stateBefore)
		return env.Progress(step)
	}
	before := statePtr(current.Get("state"))
	if readable && stateBefore == 6 {
		step := base
		step.StateBefore = before
		return abort(env.fail(step, "closed_order_cannot_be_cancelled"), blocked(operationID, "una orden cerrada no se anula"))
	}
	path, err := EndpointFor(cancel.Path, map[string]string{"orderId": orderID})
	if err != nil {
		return err
	}
	_, writeErr := env.Send(ctx, cancel.Method, path, nil, cancel.Response)
	if writeErr != nil && !isAmbiguousWrite(writeErr) && !IsNotFound(writeErr) {
		step := base
		step.StateBefore = before
		return abort(env.fail(step, errMessage(writeErr)), writeErr)
	}
	var after *jsvalue.Value
	if after, err = env.LoadOrder(ctx, orderID); err != nil {
		if !IsNotFound(err) {
			return err
		}
		after = nil
	}
	observed := base
	observed.StateBefore = before
	var stateAfter *float64
	if after != nil {
		stateAfter = statePtr(after.Get("state"))
	} else {
		stateAfter = floatPtr(0)
	}
	if after == nil || (stateAfter != nil && *stateAfter == 0) {
		item.SetWrites(1)
		env.MarkApplied(item)
		observed.StateAfter = floatPtr(0)
		return env.completedStep(ctx, observed)
	}
	observed.StateAfter = stateAfter
	if writeErr != nil {
		return abort(env.ambiguous(observed, errMessage(writeErr)), writeErr)
	}
	message := "Verificación fallida para " + operationID + ".cancel: la orden sigue presente con state=" + textOr(after.Get("state"), "(sin estado)") + "."
	return abort(env.fail(observed, message), plain(message))
}
