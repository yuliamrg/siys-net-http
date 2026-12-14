package orderreview

import (
	"context"

	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

// reopenOrder reabre una orden finalizada: `PUT /order/{orderId}` con `{"state":2}` solo desde
// state 3 y close=false. Una orden en state 1 o 2 queda alreadyApplied; una con close=true o en
// cualquier otro estado se bloquea.
func init() {
	Register(reopenOrder{actionInfo{name: "reopenOrder", needsOrderID: true, finalStep: "reopen", writes: 1}})
}

type reopenOrder struct{ actionInfo }

func (r reopenOrder) Parse(in *ParseInput) (*ReviewAction, error) {
	return parseOrderOnly(in, r.name)
}

func (r reopenOrder) Plan(ctx context.Context, env *Env, plan *Plan, item *ReviewAction) error {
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
	state, readable := stateNumber(order.Get("state"))
	if readable && (state == 1 || state == 2) {
		item.SetWrites(0)
		plan.DoneWithStep(item, AuditStep{OperationID: operationID, Action: item.Action, Step: "reopen", Status: StepAlreadyApplied, OrderID: orderID, StateBefore: floatPtr(state), StateAfter: floatPtr(state)})
		return nil
	}
	if readable && state == 3 {
		if isTrue(order.Get("close")) {
			return blocked(operationID, "una orden con close=true no se reabre; usar closeOrder si corresponde")
		}
		item.SetWrites(1)
		plan.Pend(item)
		return nil
	}
	return blocked(operationID, "no se puede reabrir una orden en state="+textOr(order.Get("state"), "(sin estado)"))
}

func (r reopenOrder) Apply(ctx context.Context, env *Env, item *ReviewAction) error {
	operationID := item.OperationIDValue
	orderID, err := RequireResolved(env.Review.OrderID, "orderId", operationID)
	if err != nil {
		return err
	}
	update := env.Contract.Actions[r.name]["update"]
	base := AuditStep{OperationID: operationID, Action: item.Action, Step: "reopen", OrderID: orderID}
	current, err := env.LoadOrder(ctx, orderID)
	if err != nil {
		return err
	}
	if err := assertOrderCode(current, env.Review.OrderCode); err != nil {
		return err
	}
	stateBefore, readable := stateNumber(current.Get("state"))
	before := statePtr(current.Get("state"))
	closeBefore := isTrue(current.Get("close"))
	if readable && (stateBefore == 1 || stateBefore == 2) {
		item.SetWrites(0)
		env.MarkAlreadyApplied(item)
		step := base
		step.Status, step.StateBefore, step.StateAfter = StepAlreadyApplied, before, before
		step.CloseBefore, step.CloseAfter = boolPtr(closeBefore), boolPtr(closeBefore)
		return env.Progress(step)
	}
	if closeBefore {
		step := base
		step.StateBefore = before
		return abort(env.fail(step, "close_true_cannot_reopen"), blocked(operationID, "una orden con close=true no se reabre; usar closeOrder si corresponde"))
	}
	if !readable || stateBefore != 3 {
		step := base
		step.StateBefore = before
		return abort(env.fail(step, "unsupported_order_state_transition"), unsupportedTransition(operationID, current.Get("state")))
	}
	fresh, err := env.LoadOrder(ctx, orderID)
	if err != nil {
		return err
	}
	if err := assertOrderCode(fresh, env.Review.OrderCode); err != nil {
		return err
	}
	if rechecked, ok := stateNumber(fresh.Get("state")); !ok || rechecked != 3 {
		step := base
		step.StateBefore = before
		return abort(env.fail(step, "unsupported_order_state_transition"), unsupportedTransition(operationID, fresh.Get("state")))
	}
	path, err := EndpointFor(update.Path, map[string]string{"orderId": orderID})
	if err != nil {
		return err
	}
	body := jsvalue.Build(jsvalue.E("state", jsvalue.NewNumber(2)))
	_, writeErr := env.Send(ctx, update.Method, path, body, update.Response)
	if writeErr != nil && !isAmbiguousWrite(writeErr) {
		step := base
		step.StateBefore = before
		return abort(env.fail(step, errMessage(writeErr)), writeErr)
	}
	after, err := env.LoadOrder(ctx, orderID)
	if err != nil {
		return err
	}
	stateAfter := statePtr(after.Get("state"))
	closeAfter := isTrue(after.Get("close"))
	observed := base
	observed.StateBefore, observed.StateAfter = before, stateAfter
	observed.CloseBefore, observed.CloseAfter = boolPtr(closeBefore), boolPtr(closeAfter)
	if stateAfter != nil && *stateAfter == 2 && closeAfter == closeBefore {
		item.SetWrites(1)
		env.MarkApplied(item)
		return env.completedStep(ctx, observed)
	}
	if writeErr != nil {
		return abort(env.ambiguous(observed, errMessage(writeErr)), writeErr)
	}
	message := "Verificación fallida para " + operationID + ".reopen: state=" + textOr(after.Get("state"), "(sin estado)") + "."
	return abort(env.fail(observed, message), plain(message))
}
