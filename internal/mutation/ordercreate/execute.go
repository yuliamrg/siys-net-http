package ordercreate

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/siysapi"
)

// DefaultTimeout es el tiempo máximo del POST (--timeout-ms), que nunca se reintenta.
const DefaultTimeout = 15 * time.Second

// API es lo que el flujo necesita de SIYS: lecturas y una única escritura sin reintento.
type API interface {
	GetJSON(ctx context.Context, path string, target any) error
	SendWithTimeout(ctx context.Context, method, path string, body any, timeout time.Duration) (siysapi.Receipt, error)
}

// Options controla Run.
type Options struct {
	Confirm bool
	// ContractPath es el contrato de escritura ya resuelto (explícito o el de la carpeta de
	// configuración); vacío significa que no hay ninguno.
	ContractPath string
	// ContractHint dice dónde se busca el contrato por omisión (solo para el mensaje de error).
	ContractHint string
	Timeout      time.Duration
	ReceiptDir   string
	// OnProgress guarda la auditoría tras cada cambio de estado. Si falla antes del POST, el
	// POST no se envía.
	OnProgress func(*Audit) error
	Now        func() time.Time
}

func (o Options) now() time.Time {
	if o.Now != nil {
		return o.Now()
	}
	return time.Now()
}

// readRequestSource lee y valida la solicitud y devuelve el SHA-256 de sus bytes.
func readRequestSource(file string) (Request, string, error) {
	root, sha, err := readJSONFile(file, "La solicitud JSON")
	if err != nil {
		return Request{}, "", err
	}
	req, err := ParseRequest(root)
	return req, sha, err
}

// Run simula la solicitud y, solo con Confirm, la ejecuta: exige status approved, contrato
// privado exacto, prevalidación sin bloqueos y recibo nuevo, y envía un único POST.
func Run(ctx context.Context, api API, file string, opts Options) (Outcome, error) {
	req, sha, err := readRequestSource(file)
	if err != nil {
		return Outcome{}, err
	}
	if !opts.Confirm {
		simulation, err := Simulate(ctx, api, file, sha, req, opts.now())
		if err != nil {
			return Outcome{}, err
		}
		return Outcome{Simulation: &simulation}, nil
	}
	if req.Status != "approved" {
		return Outcome{}, safetyf(`La escritura exige status: "approved" en la solicitud revisada.`)
	}
	if opts.ContractPath == "" {
		hint := ""
		if opts.ContractHint != "" {
			hint = " (también se busca en " + opts.ContractHint + ")"
		}
		return Outcome{}, safetyf("La escritura exige --contract <archivo> con autorización privada exacta%s.", hint)
	}
	contract, err := ReadContract(opts.ContractPath)
	if err != nil {
		return Outcome{}, err
	}
	simulation, err := Simulate(ctx, api, file, sha, req, opts.now())
	if err != nil {
		return Outcome{}, err
	}
	if !simulation.Validation.Ready {
		return Outcome{}, safetyf("La prevalidacion bloquea la creacion: %s", strings.Join(simulation.Validation.Blockers, " "))
	}
	return submit(ctx, api, simulation, contract, sha, opts)
}

// submit reserva el recibo, guarda la auditoría previa, envía el POST y verifica.
func submit(ctx context.Context, api API, simulation Simulation, contract Contract, sha string, opts Options) (Outcome, error) {
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	now := formatISO(opts.now())
	receiptFile := receiptPath(opts.ReceiptDir, sha)
	receipt := Receipt{SchemaVersion: schemaVersion, Kind: "order-create-receipt", RequestSHA256: sha, ContractSHA256: contract.SHA256, Status: StatusInProgress, ReservedAt: now, UpdatedAt: now}
	audit := &Audit{
		SchemaVersion: schemaVersion, Kind: "order-create-audit", Status: StatusInProgress, GeneratedAt: now, UpdatedAt: now,
		Simulation: simulation, Contract: contract,
		Attempt: Attempt{Method: contract.Method, Path: contract.Path, TimeoutMs: timeout.Milliseconds(), StartedAt: now, RetryAllowed: false},
		Receipt: ReceiptRef{File: receiptFile, RequestSHA256: sha},
	}
	if err := reserveReceipt(receiptFile, receipt); err != nil {
		return Outcome{}, err
	}
	progress := func() error {
		if opts.OnProgress == nil {
			return nil
		}
		return opts.OnProgress(audit)
	}
	setReceipt := func() {
		receipt.Status, receipt.UpdatedAt = audit.Status, audit.UpdatedAt
	}
	if err := progress(); err != nil {
		audit.Status, audit.UpdatedAt = StatusFailed, formatISO(opts.now())
		audit.Attempt.FinishedAt = audit.UpdatedAt
		audit.Attempt.Error = "No se guardó la auditoría previa; el POST no fue enviado: " + err.Error()
		setReceipt()
		receipt.Error = audit.Attempt.Error
		_ = updateReceipt(receiptFile, receipt) // el recibo reservado ya bloquea una repetición
		return Outcome{}, withAudit(safetyf("%s No reintentar sin revisar el recibo local.", audit.Attempt.Error), audit)
	}

	response, postErr := post(ctx, api, contract, simulation.Payload, timeout)
	if postErr != nil {
		return Outcome{}, postFailure(postErr, audit, &receipt, receiptFile, opts, progress)
	}
	audit.Status, audit.UpdatedAt = StatusSubmitted, formatISO(opts.now())
	audit.Attempt.FinishedAt = audit.UpdatedAt
	audit.Attempt.Response = response
	setReceipt()
	if err := updateReceipt(receiptFile, receipt); err != nil {
		return Outcome{}, withAudit(safetyf("SIYS aceptó el POST, pero no se pudo actualizar el recibo local: %s. No reintentar.", clierr.As(err).Message), audit)
	}
	if err := progress(); err != nil {
		return Outcome{}, withAudit(safetyf("SIYS aceptó el POST, pero no se pudo actualizar la auditoría local: %s. No reintentar.", clierr.As(err).Message), audit)
	}

	verification := verifyCreated(ctx, api, response, simulation.Payload, opts.now)
	audit.Verification = &verification
	audit.Status = StatusVerified
	if verification.Status != VerificationVerified {
		audit.Status = StatusVerificationFailed
	}
	audit.UpdatedAt = formatISO(opts.now())
	setReceipt()
	receipt.OrderID, receipt.OrderCode, receipt.Error = verification.OrderID, verification.OrderCode, verification.Error
	if err := updateReceipt(receiptFile, receipt); err != nil {
		return Outcome{}, withAudit(safetyf("La orden fue enviada, pero no se pudo actualizar su recibo de verificación: %s. No reintentar.", clierr.As(err).Message), audit)
	}
	if err := progress(); err != nil {
		return Outcome{}, withAudit(safetyf("La orden fue enviada, pero no se pudo guardar su verificación: %s. No reintentar.", clierr.As(err).Message), audit)
	}
	if audit.Status == StatusVerificationFailed {
		failure := clierr.New(clierr.Safety, "verification_failed", "SIYS recibió la creación, pero la verificación posterior falló. No reintentar automáticamente.")
		failure.Operation = "order create"
		return Outcome{}, withAudit(failure, audit)
	}
	return Outcome{Simulation: &simulation, Execution: &Execution{Simulation: simulation, Contract: contract, Response: response, Audit: audit}}, nil
}

// post envía el único POST. Una respuesta vacía es {}; una que no es JSON se trata como
// error (queda ambigua: la orden pudo crearse).
func post(ctx context.Context, api API, contract Contract, payload Payload, timeout time.Duration) (json.RawMessage, error) {
	receipt, err := api.SendWithTimeout(ctx, contract.Method, contract.Path, payload, timeout)
	if err != nil {
		return nil, err
	}
	body := strings.TrimSpace(receipt.Body)
	if body == "" {
		return json.RawMessage("{}"), nil
	}
	if !json.Valid([]byte(body)) {
		operation := contract.Method + " " + contract.Path
		failure := clierr.Newf(clierr.Network, "invalid_response", "El servicio devolvió JSON inválido durante %s.", operation)
		failure.Operation = operation
		return nil, failure
	}
	return json.RawMessage(body), nil
}

// postFailure registra un POST fallido: un rechazo 4xx inequívoco es failed; todo lo demás
// (timeout, corte de red, 5xx, respuesta inválida) es ambiguous. Nunca se reintenta ni se
// relee: sin ID de la orden no hay forma de saber si se creó.
func postFailure(cause error, audit *Audit, receipt *Receipt, receiptFile string, opts Options, progress func() error) error {
	typed := clierr.As(cause)
	message := typed.Message
	if typed.Code == "timeout" {
		message = "Tiempo de espera al escribir " + audit.Attempt.Method + " " + audit.Attempt.Path + ". No se reintentó: verifica la orden antes de continuar."
	}
	audit.Status = StatusAmbiguous
	if typed.HTTPStatus >= 400 && typed.HTTPStatus < 500 {
		audit.Status = StatusFailed
	}
	audit.UpdatedAt = formatISO(opts.now())
	audit.Attempt.FinishedAt = audit.UpdatedAt
	audit.Attempt.Error = message
	receipt.Status, receipt.UpdatedAt, receipt.Error = audit.Status, audit.UpdatedAt, message
	_ = updateReceipt(receiptFile, *receipt) // el recibo reservado ya bloquea una repetición
	_ = progress()                           // se conserva el resultado original del POST
	text := message + " Estado de creación: " + audit.Status + "; no reintentar automáticamente ni repetir el POST."
	category, code := clierr.Safety, codeSafety
	if typed.HTTPStatus == 401 || typed.HTTPStatus == 403 {
		category, code = clierr.Auth, codeAuth
	}
	failure := clierr.New(category, code, text)
	failure.Operation, failure.RequestID, failure.HTTPStatus = typed.Operation, typed.RequestID, typed.HTTPStatus
	return withAudit(failure, audit)
}
