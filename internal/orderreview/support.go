package orderreview

import (
	"context"
	"strconv"

	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

// Ayudas compartidas por las acciones: lo común de la ficha de cada acción y el registro de
// pasos fallidos o ambiguos en la auditoría. Ninguna conoce una acción concreta.

// actionInfo es la ficha común de una acción: nombre, lo que produce, qué exige del borrador
// y las escrituras estimadas. Las acciones la incrustan y definen el resto (Parse, Plan, Apply).
type actionInfo struct {
	name             string
	produces         ProducedType
	needsOrderID     bool
	needsMaintenance bool
	finalStep        string
	writes           int
}

func (a actionInfo) Name() string                      { return a.name }
func (a actionInfo) Produces() ProducedType            { return a.produces }
func (a actionInfo) NeedsOrderID() bool                { return a.needsOrderID }
func (a actionInfo) NeedsMaintenance() bool            { return a.needsMaintenance }
func (a actionInfo) FinalStep() string                 { return a.finalStep }
func (a actionInfo) EstimatedWrites(*ReviewAction) int { return a.writes }

// CheckContract no exige nada más: parseContract ya obliga a declarar todos los pasos de la
// acción con su ruta exacta.
func (actionInfo) CheckContract(ActionContract) error { return nil }

// newAction crea el ítem de la auditoría con `original: {}` (la forma de TypeScript para las
// acciones que no declaran un original).
func newAction(in *ParseInput, name string) *ReviewAction {
	return &ReviewAction{OperationIDValue: in.OperationID, Action: name, Original: jsvalue.EmptyObject()}
}

// fail replica `result.audit.status = 'failed'; await progress({ ...step, status: 'failed', error })`.
// Devuelve un error solo si el registro del paso falla; en ese caso reemplaza al error original.
func (e *Env) fail(step AuditStep, message string) error {
	e.Result.Audit.Status = AuditFailed
	step.Status, step.Error = StepFailed, message
	return e.Progress(step)
}

// ambiguous replica `result.audit.status = 'ambiguous'; await progress({ ...step, status: 'ambiguous', error })`.
func (e *Env) ambiguous(step AuditStep, message string) error {
	e.Result.Audit.Status = AuditAmbiguous
	step.Status, step.Error = StepAmbiguous, message
	return e.Progress(step)
}

// failedStep registra el paso fallido sin cambiar el estado de la auditoría (el motor lo deja
// en failed al capturar el error), como el `progress(... status: 'failed')` sin asignación previa.
func (e *Env) failedStep(step AuditStep, message string) error {
	step.Status, step.Error = StepFailed, message
	return e.Progress(step)
}

// completedStep registra un paso cumplido y espera el retraso configurado.
func (e *Env) completedStep(ctx context.Context, step AuditStep) error {
	step.Status = StepCompleted
	if err := e.Progress(step); err != nil {
		return err
	}
	return e.Delay(ctx)
}

// abort devuelve el error del registro del paso si lo hubo, y si no el error que la acción lanza.
func abort(progressErr, thrown error) error {
	if progressErr != nil {
		return progressErr
	}
	return thrown
}

// unsupportedTransition replica unsupportedTransition(): la orden está en un estado sin contrato.
func unsupportedTransition(operationID string, state *jsvalue.Value) error {
	return plainf("Transición no soportada en %s: unsupported_order_state_transition (state=%s).", operationID, textOr(state, "(sin estado)"))
}

// blocked es el error de una acción que se detiene antes de escribir.
func blocked(operationID, reason string) error {
	return plainf("Bloqueado en %s: %s.", operationID, reason)
}

// statePtr es stateNumber(value) como puntero (nil si no es un número legible).
func statePtr(value *jsvalue.Value) *float64 {
	if n, ok := stateNumber(value); ok {
		return &n
	}
	return nil
}

func floatPtr(v float64) *float64 { return &v }
func boolPtr(v bool) *bool        { return &v }

func itoa(n int) string { return strconv.Itoa(n) }
