// Package orderreview porta `order apply-review` de TypeScript (src/order-review.ts): lee un
// borrador de revisión aprobado y un contrato de escritura, simula o aplica los cambios con
// relectura previa, detección de conflictos, una sola escritura por cambio (sin reintento),
// reconciliación por relectura y una auditoría JSON local.
//
// El paquete tiene un núcleo y acciones. El núcleo (este archivo, draft.go, contract.go,
// batch.go, env.go, result.go) valida el borrador y el contrato, ordena el lote, resuelve la
// reanudación y registra la auditoría; no nombra ninguna acción. Cada acción vive en su
// archivo action_<nombre>.go y se registra con Register (ver README.md).
//
// No usa internal/mutation.Engine: la auditoría de apply-review es una bitácora de pasos con
// reanudación (--resume-audit), IDs producidos entre operaciones y una forma JSON fija que
// consumen siys-order-improver y la skill mejorar-ordenes-siys-net; el ciclo plan → relectura →
// una escritura sin reintento → reconciliación → verificación es el mismo.
package orderreview

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/yuliamrg/siys-net-http/internal/catalog"
	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/jsonfile"
	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

// DefaultMaxChanges es el tope de escrituras HTTP por ejecución si no se indica otro.
const DefaultMaxChanges = 20

// resumeAudit es la auditoría de una ejecución parcial que --resume-audit retoma.
type resumeAudit struct {
	Steps []AuditStep
}

func (r *resumeAudit) hasDone(operationID, step string) bool {
	if r == nil {
		return false
	}
	for _, s := range r.Steps {
		if s.OperationID == operationID && s.Step == step && (s.Status == StepCompleted || s.Status == StepAlreadyApplied) {
			return true
		}
	}
	return false
}

// nodeFSMessage reproduce el texto de los errores de disco de Node (`ENOENT: no such file or
// directory, open '<ruta>'`), que TypeScript incluye en «No se pudo leer ...».
func nodeFSMessage(err error, path string) string {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "ENOENT: no such file or directory, open '" + path + "'"
	case errors.Is(err, fs.ErrPermission):
		return "EACCES: permission denied, open '" + path + "'"
	}
	return err.Error()
}

// readJSONObject replica readJson(): el archivo debe ser un objeto JSON válido (sin BOM ni
// texto mal codificado). Devuelve también el SHA-256 de los bytes leídos.
func readJSONObject(path, label string) (*jsvalue.Value, string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, "", plainf("No se pudo leer %s %s: %s", label, path, nodeFSMessage(err, path))
	}
	value, err := jsonfile.Parse(raw, label)
	if err != nil {
		return nil, "", plainf("No se pudo leer %s %s: %s", label, path, clierr.As(err).Message)
	}
	object, err := record(value, label)
	if err != nil {
		return nil, "", plainf("No se pudo leer %s %s: %s", label, path, clierr.As(err).Message)
	}
	sum := sha256.Sum256(raw)
	return object, hex.EncodeToString(sum[:]), nil
}

func sha256File(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", clierr.Newf(clierr.IO, "local_io", "%s", nodeFSMessage(err, path))
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

func absolute(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		return abs
	}
	return path
}

// Apply simula (sin Confirm) o aplica (con Confirm) el borrador de revisión de draftPath. Con
// éxito devuelve el resultado completo. Si falla después de planificar, el error es un
// *ApplyError con la auditoría parcial (PartialResult) para que quien llama la guarde.
func Apply(ctx context.Context, api API, draftPath string, opts Options) (*Result, error) {
	dryRun := !opts.Confirm
	draft, reviewSHA, err := readJSONObject(draftPath, "borrador")
	if err != nil {
		return nil, err
	}
	review, err := parseReview(draft, !dryRun)
	if err != nil {
		return nil, err
	}
	contractValue, contractSHA, err := readJSONObject(opts.ContractPath, "contrato de escritura")
	if err != nil {
		return nil, err
	}
	contract, err := parseContract(contractValue)
	if err != nil {
		return nil, err
	}
	if review.SchemaVersion == Schema12 && contract.SchemaVersion != Schema12 && contract.SchemaVersion != Schema13 {
		return nil, plain(`Un borrador schemaVersion "1.2" exige un contrato schemaVersion "1.2" o "1.3". No se reinterpreta como un contrato anterior.`)
	}
	if review.SchemaVersion == Schema13 && contract.SchemaVersion != Schema13 {
		return nil, plain(`Un borrador schemaVersion "1.3" exige un contrato schemaVersion "1.3". No se reinterpreta como un contrato anterior.`)
	}
	for _, item := range review.Items {
		if err := item.Authorize(contract); err != nil {
			return nil, err
		}
	}
	maxChanges := opts.MaxChanges
	if maxChanges < 0 {
		return nil, plain("maxChanges debe ser un entero positivo.")
	}
	if maxChanges == 0 {
		maxChanges = DefaultMaxChanges
	}
	estimated := 0
	for _, item := range review.Items {
		estimated += item.EstimatedWrites()
	}
	if estimated > maxChanges {
		return nil, plainf("La revisión contiene %d escrituras y supera el límite de seguridad de %d. Divide el lote o aumenta --max-changes tras revisar la simulación.", estimated, maxChanges)
	}
	for _, item := range review.Items {
		action, ok := item.(*ReviewAction)
		if !ok || action.Source == nil {
			continue
		}
		sum, err := sha256File(action.Source.Path)
		if err != nil {
			return nil, err
		}
		if sum != action.Source.SHA256 {
			return nil, plainf("El SHA-256 de %s no coincide con la imagen aprobada.", action.OperationIDValue)
		}
	}

	var resume *resumeAudit
	if opts.ResumeAuditPath != "" {
		if resume, err = readResume(opts.ResumeAuditPath, reviewSHA, contractSHA); err != nil {
			return nil, err
		}
	}
	if err := api.EnsureToken(); err != nil {
		return nil, err
	}

	env := &Env{
		API: api, Contract: contract, Review: review, Opts: opts,
		Produced: map[string]ProducedIDs{}, Scratch: map[string]any{},
		resume: resume, details: map[string]*jsvalue.Value{}, orders: map[string]*jsvalue.Value{},
	}
	if resume != nil {
		env.Produced = producedFromSteps(resume.Steps)
		env.ResumeSteps = append([]AuditStep(nil), resume.Steps...)
	}
	plan := &Plan{}
	for index, item := range review.Items {
		if resume.hasDone(item.OperationID(index), item.FinalStep()) {
			plan.MarkDone(item)
			continue
		}
		if err := item.Plan(ctx, env, plan, index); err != nil {
			return nil, err
		}
	}

	plannedWrites := 0
	for _, item := range review.Items {
		if n, ok := item.Writes(); ok {
			plannedWrites += n
		} else {
			plannedWrites += item.EstimatedWrites()
		}
	}
	result := &Result{
		DryRun: dryRun, OrderCode: review.OrderCode, Planned: plan.Pending, Applied: []WorkItem{},
		AlreadyApplied: plan.Done, PlannedWrites: plannedWrites, Steps: append([]AuditStep(nil), env.ResumeSteps...),
		Audit: Audit{
			GeneratedAt: catalog.FormatISO(opts.now()), ContractPath: absolute(opts.ContractPath), ContractSHA256: contractSHA,
			ReviewPath: absolute(draftPath), ReviewSHA256: reviewSHA, OrderID: review.OrderID, Status: AuditInProgress,
		},
	}
	if opts.ResumeAuditPath != "" {
		result.Audit.ResumeAuditPath = absolute(opts.ResumeAuditPath)
	}
	if dryRun {
		result.Audit.Status = AuditPlanned
		return result, nil
	}
	env.Result = result

	runErr := run(ctx, env, plan, review.Items)
	if runErr == nil {
		return result, nil
	}
	if result.Audit.Status != AuditAmbiguous {
		result.Audit.Status = AuditFailed
	}
	result.Audit.Error = runErr.Error()
	if last := firstUnapplied(plan.Pending, result.Applied); last != nil {
		index := indexOfItem(review.Items, last)
		operationID := last.OperationID(index)
		if !hasFailedStep(result.Steps, operationID) {
			status := StepFailed
			if result.Audit.Status == AuditAmbiguous {
				status = StepAmbiguous
			}
			maintenanceID, taskID, activityID, fileID := last.Refs()
			step := AuditStep{
				OperationID: operationID, Action: last.AuditAction(), Step: "operation", Status: status,
				MaintenanceID: maintenanceID, TaskID: taskID, ActivityID: activityID, FileID: fileID, Error: result.Audit.Error,
			}
			if err := env.Progress(step); err != nil {
				return nil, err
			}
		}
	}
	return nil, &ApplyError{Err: runErr, Result: result}
}

// run ejecuta los pasos de ítems ya aplicados que producen IDs y luego cada ítem pendiente.
func run(ctx context.Context, env *Env, plan *Plan, items []WorkItem) error {
	for _, step := range plan.ProducerSteps {
		if err := env.Progress(step); err != nil {
			return err
		}
	}
	for _, item := range plan.Pending {
		if err := item.Apply(ctx, env, indexOfItem(items, item)); err != nil {
			return err
		}
	}
	env.Result.Audit.Status = AuditCompleted
	if env.Opts.OnProgress != nil {
		return env.Opts.OnProgress(env.Result)
	}
	return nil
}

func readResume(path, reviewSHA, contractSHA string) (*resumeAudit, error) {
	value, _, err := readJSONObject(path, "auditoría de reanudación")
	if err != nil {
		return nil, err
	}
	audit := value.Get("audit")
	if audit == nil || audit.Get("reviewSha256") == nil || audit.Get("reviewSha256").Kind != jsvalue.String || audit.Get("reviewSha256").Str != reviewSHA ||
		audit.Get("contractSha256") == nil || audit.Get("contractSha256").Kind != jsvalue.String || audit.Get("contractSha256").Str != contractSHA {
		return nil, plain("La auditoría de reanudación no corresponde a esta revisión y contrato.")
	}
	list := value.Get("steps")
	if list == nil || list.Kind != jsvalue.Array {
		return nil, plain("La auditoría de reanudación no contiene steps.")
	}
	resume := &resumeAudit{}
	for _, raw := range list.Arr {
		if raw.Kind != jsvalue.Object {
			return nil, plain("La auditoría de reanudación contiene un paso inválido.")
		}
		resume.Steps = append(resume.Steps, stepFromValue(raw))
	}
	return resume, nil
}

func firstUnapplied(pending, applied []WorkItem) WorkItem {
	for _, item := range pending {
		done := false
		for _, a := range applied {
			if a == item {
				done = true
				break
			}
		}
		if !done {
			return item
		}
	}
	return nil
}

func indexOfItem(items []WorkItem, target WorkItem) int {
	for i, item := range items {
		if item == target {
			return i
		}
	}
	return -1
}

func hasFailedStep(steps []AuditStep, operationID string) bool {
	for _, s := range steps {
		if s.OperationID == operationID && (s.Status == StepFailed || s.Status == StepAmbiguous) {
			return true
		}
	}
	return false
}

// MarkApplied registra el ítem como aplicado en este lote.
func (e *Env) MarkApplied(item WorkItem) { e.Result.Applied = append(e.Result.Applied, item) }

// MarkAlreadyApplied registra el ítem como ya aplicado al releer antes de escribir.
func (e *Env) MarkAlreadyApplied(item WorkItem) {
	e.Result.AlreadyApplied = append(e.Result.AlreadyApplied, item)
}
