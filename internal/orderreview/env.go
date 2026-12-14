package orderreview

import (
	"context"
	"errors"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
	"github.com/yuliamrg/siys-net-http/internal/siysapi"
)

// API es lo que el motor necesita de SIYS: lecturas GET, escrituras sin reintento y el token.
// *siysapi.Client lo implementa (con relogin automático ante 401/403 en las lecturas, salvo
// --no-auto-login); las pruebas usan un doble en memoria.
type API interface {
	GetRaw(ctx context.Context, path string) ([]byte, error)
	SendJSONText(ctx context.Context, method, path string, body *string, timeout time.Duration) (siysapi.Receipt, error)
	EnsureToken() error
}

// Options controla Apply.
type Options struct {
	// Confirm autoriza escribir; sin él solo se simula.
	Confirm      bool
	ContractPath string
	// ResumeAuditPath retoma una ejecución parcial desde su auditoría.
	ResumeAuditPath string
	// Delay es la espera entre escrituras (350 ms por defecto en la CLI).
	Delay time.Duration
	// Timeout es el tiempo máximo de una escritura; 0 usa 15 s.
	Timeout time.Duration
	// MaxChanges es el máximo de escrituras HTTP por ejecución; 0 usa 20.
	MaxChanges int
	// OnProgress se llama tras cada paso de auditoría; si falla, Apply se detiene.
	OnProgress func(*Result) error
	Now        func() time.Time
}

func (o Options) now() time.Time {
	if o.Now != nil {
		return o.Now()
	}
	return time.Now()
}

func (o Options) timeout() time.Duration {
	if o.Timeout > 0 {
		return o.Timeout
	}
	return 15 * time.Second
}

// ProducedIDs son los IDs que una operación entrega a las referencias hacia atrás.
type ProducedIDs struct {
	MaintenanceID string
	TaskID        string
	ActivityID    string
	FileID        string
}

// Targets son los IDs de una operación con las referencias ya resueltas contra Produced.
type Targets struct {
	MaintenanceID string
	TaskID        string
	ActivityID    string
	// Unresolved indica que alguna referencia aún no tiene ID (su productor no se ha ejecutado).
	Unresolved bool
}

// Env es el contexto que el motor entrega a cada ítem durante la planificación y la aplicación.
type Env struct {
	API      API
	Contract *Contract
	Review   *Review
	Opts     Options
	Result   *Result
	// Produced son los IDs entregados por operaciones anteriores o recuperados de --resume-audit
	// (runtimeProduced en TypeScript).
	Produced map[string]ProducedIDs
	// ResumeSteps son los pasos de la auditoría que se reanuda (vacío sin --resume-audit).
	ResumeSteps []AuditStep
	// Scratch es memoria libre de las acciones durante una ejecución (por ejemplo, las
	// actividades creadas por tarea); el motor no la lee.
	Scratch map[string]any

	resume  *resumeAudit
	details map[string]*jsvalue.Value
	orders  map[string]*jsvalue.Value
}

// ReadJSON hace un GET y decodifica la respuesta preservando el orden de claves.
func (e *Env) ReadJSON(ctx context.Context, path string) (*jsvalue.Value, error) {
	raw, err := e.API.GetRaw(ctx, path)
	if err != nil {
		return nil, err
	}
	value, err := jsvalue.Parse(raw)
	if err != nil {
		operation := "GET " + splitQuery(path)
		failure := clierr.Newf(clierr.Network, "invalid_response", "El servicio devolvió JSON inválido durante %s.", operation)
		failure.Operation, failure.Err = operation, err
		return nil, failure
	}
	return value, nil
}

func splitQuery(path string) string {
	for i := 0; i < len(path); i++ {
		if path[i] == '?' {
			return path[:i]
		}
	}
	return path
}

// LoadDetail lee el detalle vivo de un mantenimiento (siempre fresco).
func (e *Env) LoadDetail(ctx context.Context, maintenanceID string) (*jsvalue.Value, error) {
	value, err := e.ReadJSON(ctx, "/maintenance/"+siysapi.EncodeURIComponent(maintenanceID)+"/detail")
	if err != nil {
		return nil, err
	}
	return record(value, "mantenimiento actual")
}

// LiveDetail es LoadDetail con la lectura de planificación compartida por todo el lote.
func (e *Env) LiveDetail(ctx context.Context, maintenanceID string) (*jsvalue.Value, error) {
	if cached, ok := e.details[maintenanceID]; ok {
		return cached, nil
	}
	detail, err := e.LoadDetail(ctx, maintenanceID)
	if err != nil {
		return nil, err
	}
	e.details[maintenanceID] = detail
	return detail, nil
}

// LoadOrder lee el detalle vivo de una orden (siempre fresco); la respuesta puede venir en `doc`.
func (e *Env) LoadOrder(ctx context.Context, orderID string) (*jsvalue.Value, error) {
	value, err := e.ReadJSON(ctx, "/order/"+siysapi.EncodeURIComponent(orderID)+"/detail?full=true")
	if err != nil {
		return nil, err
	}
	response, err := record(value, "detalle de orden")
	if err != nil {
		return nil, err
	}
	if doc := response.Get("doc"); doc != nil {
		return record(doc, "doc de orden")
	}
	return response, nil
}

// LiveOrder es LoadOrder con la lectura de planificación compartida por todo el lote.
func (e *Env) LiveOrder(ctx context.Context, orderID string) (*jsvalue.Value, error) {
	if cached, ok := e.orders[orderID]; ok {
		return cached, nil
	}
	order, err := e.LoadOrder(ctx, orderID)
	if err != nil {
		return nil, err
	}
	e.orders[orderID] = order
	return order, nil
}

// Progress agrega un paso a la auditoría y la guarda (OnProgress).
func (e *Env) Progress(step AuditStep) error {
	e.Result.Steps = append(e.Result.Steps, step)
	if e.Opts.OnProgress != nil {
		return e.Opts.OnProgress(e.Result)
	}
	return nil
}

// Delay espera entre escrituras para no saturar SIYS.
func (e *Env) Delay(ctx context.Context) error {
	if e.Opts.Delay <= 0 {
		return nil
	}
	timer := time.NewTimer(e.Opts.Delay)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return clierr.New(clierr.Cancelled, "cancelled", "Operación cancelada por el usuario.")
	}
}

// SendResult es la respuesta de una escritura según la modalidad que autoriza el contrato.
type SendResult struct {
	// Value es la respuesta JSON ({} si estaba vacía o la modalidad es empty).
	Value *jsvalue.Value
	// Text es la respuesta cuando la modalidad es text.
	Text string
}

// Send replica sendApiJson(): una escritura, sin reintento. Un timeout conserva su código
// tipado y su mensaje dice que no se reintentó; una respuesta que no es JSON cuando el
// contrato la autoriza como json es invalid_response (ambigua).
func (e *Env) Send(ctx context.Context, method, path string, body *jsvalue.Value, kind ResponseKind) (SendResult, error) {
	if len(path) == 0 || path[0] != '/' {
		path = "/" + path
	}
	operation := method + " " + path
	var payload *string
	if body != nil {
		text := jsvalue.Stringify(body)
		payload = &text
	}
	receipt, err := e.API.SendJSONText(ctx, method, path, payload, e.Opts.timeout())
	if err != nil {
		var typed *clierr.Error
		if errors.As(err, &typed) && typed.Code == "timeout" {
			copied := *typed
			copied.Message = "Tiempo de espera al escribir " + method + " " + path + ". No se reintentó: verifica la orden antes de continuar."
			return SendResult{}, &copied
		}
		return SendResult{}, err
	}
	switch {
	case receipt.Body == "":
		return SendResult{Value: jsvalue.EmptyObject()}, nil
	case kind == ResponseText:
		return SendResult{Text: receipt.Body}, nil
	case kind == ResponseEmpty:
		return SendResult{Value: jsvalue.EmptyObject()}, nil
	}
	value, perr := jsvalue.Parse([]byte(receipt.Body))
	if perr != nil {
		failure := clierr.Newf(clierr.Network, "invalid_response", "El servicio devolvió JSON inválido durante %s.", operation)
		failure.Operation, failure.RequestID, failure.Err = operation, receipt.RequestID, perr
		return SendResult{}, failure
	}
	return SendResult{Value: value}, nil
}

// SendVerified replica sendVerified(): escribe una vez; si el resultado es ambiguo relee y
// decide con la verificación, y nunca reintenta. Un resultado que la relectura no confirma
// deja la auditoría ambigua y devuelve el error de la escritura.
func (e *Env) SendVerified(ctx context.Context, endpoint, method string, body *jsvalue.Value, kind ResponseKind, verify func() (bool, error), step AuditStep) error {
	if _, err := e.Send(ctx, method, endpoint, body, kind); err != nil {
		if !isAmbiguousWrite(err) {
			return err
		}
		confirmed, verr := verify()
		if verr != nil {
			return verr
		}
		if confirmed {
			return e.completed(ctx, step)
		}
		e.Result.Audit.Status = AuditAmbiguous
		ambiguous := step
		ambiguous.Status, ambiguous.Error = StepAmbiguous, errMessage(err)
		if perr := e.Progress(ambiguous); perr != nil {
			return perr
		}
		return err
	}
	confirmed, verr := verify()
	if verr != nil {
		return verr
	}
	if !confirmed {
		return plainf("Verificación fallida para %s.%s.", step.OperationID, step.Step)
	}
	return e.completed(ctx, step)
}

func (e *Env) completed(ctx context.Context, step AuditStep) error {
	step.Status = StepCompleted
	if err := e.Progress(step); err != nil {
		return err
	}
	return e.Delay(ctx)
}

// Targets resuelve las referencias de la operación contra los IDs ya producidos.
func (e *Env) Targets(item *ReviewAction) Targets {
	t := Targets{MaintenanceID: item.MaintenanceID, TaskID: item.TaskID, ActivityID: item.ActivityID}
	if item.MaintenanceRef != "" {
		t.MaintenanceID = e.Produced[item.MaintenanceRef].MaintenanceID
	}
	if item.TaskRef != "" {
		t.TaskID = e.Produced[item.TaskRef].TaskID
	}
	if item.ActivityRef != "" {
		t.ActivityID = e.Produced[item.ActivityRef].ActivityID
	}
	t.Unresolved = (item.MaintenanceRef != "" && t.MaintenanceID == "") || (item.TaskRef != "" && t.TaskID == "") || (item.ActivityRef != "" && t.ActivityID == "")
	return t
}

// RequireResolved replica requireResolved().
func RequireResolved(value, label, operationID string) (string, error) {
	if value == "" {
		return "", plainf("No se pudo resolver %s de %s.", label, operationID)
	}
	return value, nil
}

// producedFromSteps replica producedFromSteps(): los IDs de los pasos completed o alreadyApplied.
func producedFromSteps(steps []AuditStep) map[string]ProducedIDs {
	out := map[string]ProducedIDs{}
	for _, step := range steps {
		if step.Status != StepCompleted && step.Status != StepAlreadyApplied {
			continue
		}
		entry := out[step.OperationID]
		if step.MaintenanceID != "" {
			entry.MaintenanceID = step.MaintenanceID
		}
		if step.TaskID != "" {
			entry.TaskID = step.TaskID
		}
		if step.ActivityID != "" {
			entry.ActivityID = step.ActivityID
		}
		if step.FileID != "" {
			entry.FileID = step.FileID
		}
		out[step.OperationID] = entry
	}
	return out
}

// PriorStep busca un paso ya registrado (de la ejecución o de la auditoría reanudada).
func (e *Env) PriorStep(operationID, step, status string) *AuditStep {
	for i := range e.Result.Steps {
		s := &e.Result.Steps[i]
		if s.OperationID == operationID && s.Step == step && s.Status == status {
			return s
		}
	}
	return nil
}
