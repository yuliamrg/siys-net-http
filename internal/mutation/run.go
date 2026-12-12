package mutation

import (
	"context"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
)

// Modos de ejecución.
const (
	ModeSimulation = "simulation"
	ModeConfirmed  = "confirmed"
)

// WriteInfo describe la escritura de un ítem (sin cuerpos sensibles).
type WriteInfo struct {
	Method    string `json:"method"`
	Path      string `json:"path"`
	Body      any    `json:"body,omitempty"`
	HTTP      int    `json:"httpStatus,omitempty"`
	RequestID string `json:"requestId,omitempty"`
}

// VerificationInfo es lo que concluyó la relectura.
type VerificationInfo struct {
	Verdict Verdict `json:"verdict"`
	Reason  string  `json:"reason,omitempty"`
}

// ItemResult es el resultado de un ítem.
type ItemResult struct {
	Key          string            `json:"key"`
	Label        string            `json:"label"`
	Status       string            `json:"status"`
	Reconciled   bool              `json:"reconciled,omitempty"`
	Notes        []string          `json:"notes,omitempty"`
	Details      map[string]any    `json:"details,omitempty"`
	Changes      []Change          `json:"changes,omitempty"`
	Write        *WriteInfo        `json:"write,omitempty"`
	Verification *VerificationInfo `json:"verification,omitempty"`
	Error        *clierr.Payload   `json:"error,omitempty"`
}

// Result es lo que imprime el comando con --json y lo que se guarda como auditoría. Nunca
// incluye el token.
type Result struct {
	Operation  string          `json:"operation"`
	Mode       string          `json:"mode"`
	Status     string          `json:"status"`
	StartedAt  string          `json:"startedAt"`
	FinishedAt string          `json:"finishedAt"`
	Params     map[string]any  `json:"params,omitempty"`
	Items      []ItemResult    `json:"items"`
	Notices    []string        `json:"notices,omitempty"`
	Error      *clierr.Payload `json:"error,omitempty"`
	AuditPath  string          `json:"auditPath,omitempty"`
}

// Run ejecuta la operación. Siempre devuelve el Result (aunque falle) y escribe la auditoría.
// El error devuelto es el que fija el código de salida: el de la escritura si falló sin
// ambigüedad, y de categoría safety si la verificación falló o el resultado quedó ambiguo.
func (e Engine) Run(ctx context.Context, op Operation, opts RunOptions) (Result, error) {
	res := Result{Operation: op.Name, Mode: ModeSimulation, Params: op.Params, Items: []ItemResult{}, StartedAt: formatTime(e.now())}
	if opts.Confirm {
		res.Mode = ModeConfirmed
	}
	primary := e.execute(ctx, op, opts, &res)
	res.FinishedAt = formatTime(e.now())
	if primary != nil {
		payload := clierr.As(primary).ToPayload()
		res.Error = &payload
	}
	path, auditErr := e.writeAudit(res, opts.AuditOutput)
	res.AuditPath = path
	if primary != nil {
		return res, primary
	}
	if auditErr != nil {
		return res, auditErr
	}
	return res, nil
}

func (e Engine) execute(ctx context.Context, op Operation, opts RunOptions, res *Result) error {
	plan, err := op.Plan(ctx)
	if err != nil {
		res.Status = StatusFailed
		return err
	}
	res.Notices = append(res.Notices, plan.Notices...)
	confirm := opts.Confirm
	var blocked error
	if plan.Blocked != nil {
		if confirm {
			blocked = plan.Blocked
		}
		confirm = false
		res.Notices = append(res.Notices, plan.Blocked.Message)
	}
	for _, item := range plan.Items {
		res.Items = append(res.Items, newItemResult(item))
	}
	if !confirm {
		res.Status = StatusPlanned
		if blocked != nil {
			res.Status = StatusBlocked
		}
		return blocked
	}
	var primary error
	for i, item := range plan.Items {
		ir := &res.Items[i]
		if item.Write == nil || item.Status != "" {
			continue // nada que escribir: ya aplicado o ya existente
		}
		if primary != nil {
			ir.Status = StatusNotAttempted
			continue
		}
		if err := e.apply(ctx, item, ir); err != nil {
			primary = err
		}
	}
	res.Status = overallStatus(res.Items)
	return primary
}

func newItemResult(item Item) ItemResult {
	ir := ItemResult{Key: item.Key, Label: item.Label, Status: item.Status, Notes: item.Notes, Details: item.Details, Changes: item.Changes}
	if ir.Status == "" {
		ir.Status = StatusPlanned
	}
	if item.Write != nil {
		body := item.Write.Body
		if item.Write.AuditBody != nil {
			body = item.Write.AuditBody
		}
		ir.Write = &WriteInfo{Method: item.Write.Method, Path: item.Write.Path, Body: body}
	}
	return ir
}

func overallStatus(items []ItemResult) string {
	status := StatusCompleted
	for _, ir := range items {
		switch ir.Status {
		case StatusAmbiguous:
			return StatusAmbiguous
		case StatusFailed, StatusNotAttempted:
			status = StatusFailed
		}
	}
	return status
}

// apply escribe un ítem una sola vez, verifica y reconcilia. Devuelve el error que fija el
// código de salida, o nil si el ítem quedó completado.
func (e Engine) apply(ctx context.Context, item Item, ir *ItemResult) error {
	receipt, writeErr := e.Send(ctx, *item.Write)
	if writeErr == nil {
		ir.Write.HTTP, ir.Write.RequestID = receipt.Status, receipt.RequestID
	}
	if writeErr != nil && !IsAmbiguousWrite(writeErr) {
		ir.Status = StatusFailed
		fillError(ir, writeErr)
		return writeErr
	}
	check, verifyErr := item.Verify(ctx)
	if verifyErr != nil {
		ir.Status = StatusAmbiguous
		ir.Reconciled = writeErr != nil
		ir.Verification = &VerificationInfo{Reason: "no se pudo releer para verificar: " + verifyErr.Error()}
		cause := writeErr
		if cause == nil {
			cause = verifyErr
		}
		return ambiguous(ir, item, cause, "El resultado de la escritura no pudo verificarse: relee el equipo antes de continuar.")
	}
	ir.Verification = &VerificationInfo{Verdict: check.Verdict, Reason: check.Reason}
	for k, v := range check.Details {
		if ir.Details == nil {
			ir.Details = map[string]any{}
		}
		ir.Details[k] = v
	}
	if writeErr != nil {
		ir.Reconciled = true
		fillError(ir, writeErr)
	}
	switch {
	case check.Verdict == Applied:
		ir.Status = StatusCompleted
		return nil
	case writeErr != nil && check.Verdict == NotApplied:
		// La escritura ambigua no tuvo efecto: se informa el error original.
		ir.Status = StatusFailed
		return writeErr
	case writeErr != nil:
		ir.Status = StatusAmbiguous
		return ambiguous(ir, item, writeErr, "La escritura terminó de forma ambigua y la relectura no coincide con lo pedido ni con el estado anterior: "+check.Reason)
	}
	ir.Status = StatusFailed
	e2 := clierr.Newf(clierr.Safety, "mutation.verification_failed", "La verificación posterior a la escritura de %s falló: %s", item.Label, check.Reason)
	e2.Operation = item.Write.Method + " /" + item.Write.Path
	fillError(ir, e2)
	return e2
}

func ambiguous(ir *ItemResult, item Item, cause error, message string) error {
	err := clierr.New(clierr.Safety, "mutation.ambiguous", message)
	err.Operation, err.Err = item.Write.Method+" /"+item.Write.Path, cause
	typed := clierr.As(cause)
	ir.Notes = append(ir.Notes, "causa: "+typed.Code)
	fillError(ir, err)
	return err
}

func fillError(ir *ItemResult, err error) {
	payload := clierr.As(err).ToPayload()
	ir.Error = &payload
}
