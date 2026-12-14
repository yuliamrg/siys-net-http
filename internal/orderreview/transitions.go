package orderreview

import (
	"context"

	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

// transition es la lógica común de startOrder, finalizeOrder y closeOrder: una sola transición
// de estado de la orden mediante `PUT /order/{orderId}` con `{"state": N}`.
//
//	startOrder     state 1 → 2 (2, 3 y 6 ya cuentan como iniciada)
//	finalizeOrder  state 2 → 3 (3 y 6 ya cuentan como finalizada)
//	closeOrder     state 3 → 6 (solo 6 cuenta como cerrada: `close=true` no acredita cierre)
//
// Un estado ya alcanzado o posterior se respeta sin degradarlo ni volver a escribir; cualquier
// otro queda sin contrato y se bloquea. Cada acción vive en su archivo y solo declara estos datos.
type transition struct {
	actionInfo
	step     string    // paso de auditoría y del contrato: start, finalize o close
	contract string    // nombre del paso en el contrato (start, update o close)
	from     float64   // estado desde el que se escribe
	reached  []float64 // estados que ya cuentan como aplicados
	target   float64   // estado que se escribe
	// watchClose exige que `close` no cambie junto con el estado (start y finalize); closeOrder
	// solo informa la bandera.
	watchClose bool
}

type transitionStatus int

const (
	transitionUnsupported transitionStatus = iota
	transitionReached
	transitionPending
)

// transitionClass es la clasificación de la orden viva (StartClass, FinalizeClass y CloseClass).
type transitionClass struct {
	status transitionStatus
	state  float64
	close  bool
	raw    *jsvalue.Value // order.state tal cual, para el mensaje de «sin soporte»
}

func (t transition) classify(order *jsvalue.Value) transitionClass {
	state, ok := stateNumber(order.Get("state"))
	class := transitionClass{state: state, close: isTrue(order.Get("close")), raw: order.Get("state")}
	switch {
	case ok && containsState(t.reached, state):
		class.status = transitionReached
	case ok && state == t.from:
		class.status = transitionPending
	}
	return class
}

func containsState(list []float64, state float64) bool {
	for _, item := range list {
		if item == state {
			return true
		}
	}
	return false
}

func (t transition) Parse(in *ParseInput) (*ReviewAction, error) {
	return parseOrderOnly(in, t.name)
}

// parseOrderOnly valida una operación sobre la orden completa: no admite mantenimiento, tarea,
// actividad ni equipo.
func parseOrderOnly(in *ParseInput, name string) (*ReviewAction, error) {
	if in.MaintenanceID != "" || in.MaintenanceRef != "" || in.TaskID != "" || in.TaskRef != "" || in.ActivityID != "" || in.ActivityRef != "" || strOrEmpty(in.Item.Get("equipmentId")) != "" {
		return nil, plainf("%s no admite referencias de mantenimiento, tarea, actividad ni equipo.", in.OperationID)
	}
	return newAction(in, name), nil
}

func (t transition) stepBase(item *ReviewAction, orderID string) AuditStep {
	return AuditStep{OperationID: item.OperationIDValue, Action: item.Action, Step: t.step, OrderID: orderID}
}

func (t transition) Plan(ctx context.Context, env *Env, plan *Plan, item *ReviewAction) error {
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
	class := t.classify(order)
	switch class.status {
	case transitionUnsupported:
		return unsupportedTransition(operationID, class.raw)
	case transitionReached:
		item.SetWrites(0)
		step := t.stepBase(item, orderID)
		step.Status, step.StateBefore, step.StateAfter = StepAlreadyApplied, floatPtr(class.state), floatPtr(class.state)
		step.CloseBefore, step.CloseAfter = boolPtr(class.close), boolPtr(class.close)
		plan.DoneWithStep(item, step)
		return nil
	}
	item.SetWrites(1)
	plan.Pend(item)
	return nil
}

// Apply relee dos veces (planificación y justo antes de escribir), escribe una vez sin
// reintento y verifica por relectura. Un error ambiguo se concilia: si la relectura muestra el
// estado deseado, el paso queda completed; si no, ambiguous.
func (t transition) Apply(ctx context.Context, env *Env, item *ReviewAction) error {
	operationID := item.OperationIDValue
	orderID, err := RequireResolved(env.Review.OrderID, "orderId", operationID)
	if err != nil {
		return err
	}
	endpoint := env.Contract.Actions[t.name][t.contract]
	planOrder, err := env.LoadOrder(ctx, orderID)
	if err != nil {
		return err
	}
	if err := assertOrderCode(planOrder, env.Review.OrderCode); err != nil {
		return err
	}
	planned := t.classify(planOrder)
	base := t.stepBase(item, orderID)
	if planned.status == transitionUnsupported {
		step := base
		step.StateBefore = statePtr(planned.raw)
		return abort(env.fail(step, "unsupported_order_state_transition"), unsupportedTransition(operationID, planned.raw))
	}
	if planned.status == transitionReached {
		item.SetWrites(0)
		env.MarkAlreadyApplied(item)
		step := base
		step.Status, step.StateBefore, step.StateAfter = StepAlreadyApplied, floatPtr(planned.state), floatPtr(planned.state)
		step.CloseBefore, step.CloseAfter = boolPtr(planned.close), boolPtr(planned.close)
		return env.Progress(step)
	}
	stateBefore, closeBefore := planned.state, planned.close
	freshOrder, err := env.LoadOrder(ctx, orderID)
	if err != nil {
		return err
	}
	if err := assertOrderCode(freshOrder, env.Review.OrderCode); err != nil {
		return err
	}
	rechecked := t.classify(freshOrder)
	if rechecked.status == transitionUnsupported {
		step := base
		step.StateBefore = floatPtr(stateBefore)
		return abort(env.fail(step, "unsupported_order_state_transition"), unsupportedTransition(operationID, rechecked.raw))
	}
	if rechecked.status == transitionReached {
		item.SetWrites(0)
		env.MarkAlreadyApplied(item)
		step := base
		step.Status, step.StateBefore, step.StateAfter = StepAlreadyApplied, floatPtr(stateBefore), floatPtr(rechecked.state)
		step.CloseBefore, step.CloseAfter = boolPtr(closeBefore), boolPtr(rechecked.close)
		return env.Progress(step)
	}
	// start y finalize comparan `close` contra la lectura inmediatamente anterior a escribir.
	closeRef := closeBefore
	if t.watchClose {
		closeRef = rechecked.close
	}
	body := jsvalue.Build(jsvalue.E("state", jsvalue.NewNumber(t.target)))
	path, err := EndpointFor(endpoint.Path, map[string]string{"orderId": orderID})
	if err != nil {
		return err
	}
	_, writeErr := env.Send(ctx, endpoint.Method, path, body, endpoint.Response)
	if writeErr != nil && !isAmbiguousWrite(writeErr) {
		step := base
		step.StateBefore = floatPtr(stateBefore)
		return abort(env.fail(step, errMessage(writeErr)), writeErr)
	}
	after, err := env.LoadOrder(ctx, orderID)
	if err != nil {
		return err
	}
	stateAfter, readable := stateNumber(after.Get("state"))
	closeAfter := isTrue(after.Get("close"))
	observed := base
	observed.StateBefore, observed.CloseBefore, observed.CloseAfter = floatPtr(stateBefore), boolPtr(closeRef), boolPtr(closeAfter)
	if readable {
		observed.StateAfter = floatPtr(stateAfter)
	}
	if readable && stateAfter == t.target {
		if t.watchClose && closeAfter != closeRef {
			message := "unexpected_close_transition: " + t.name + " cambió close junto con state=" + jsvalue.FormatNumber(t.target) + "; no se reintentará."
			return abort(env.ambiguous(observed, message), plain(message))
		}
		item.SetWrites(1)
		env.MarkApplied(item)
		if err := env.completedStep(ctx, observed); err != nil {
			return err
		}
		return nil
	}
	if writeErr != nil {
		return abort(env.ambiguous(observed, errMessage(writeErr)), writeErr)
	}
	var message string
	if t.step == "close" {
		message = "Verificación fallida para " + operationID + ".close: se exige state=6 (Cerrada) y se observó state=" + textOr(after.Get("state"), "(sin estado)") + " con close=" + after.Get("close").ToString() + ". close=true no acredita cierre."
	} else {
		message = "Verificación fallida para " + operationID + "." + t.step + ": state=" + textOr(after.Get("state"), "(sin estado)") + "."
	}
	return abort(env.fail(observed, message), plain(message))
}
