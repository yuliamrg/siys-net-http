package orderreview

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
	"github.com/yuliamrg/siys-net-http/internal/stamp"
)

// Estados de un paso de auditoría.
const (
	StepCompleted      = "completed"
	StepAlreadyApplied = "alreadyApplied"
	StepAmbiguous      = "ambiguous"
	StepFailed         = "failed"
)

// Estados de la auditoría completa.
const (
	AuditPlanned    = "planned"
	AuditInProgress = "in_progress"
	AuditCompleted  = "completed"
	AuditFailed     = "failed"
	AuditAmbiguous  = "ambiguous"
)

// AuditStep es un paso de la auditoría. Los campos vacíos o nulos se omiten, como las
// propiedades undefined en JSON.stringify.
type AuditStep struct {
	OperationID string
	Action      string
	Step        string
	Status      string

	OrderID       string
	MaintenanceID string
	TaskID        string
	ActivityID    string
	FileID        string
	TaskIndex     *int
	ActivityIndex *int
	// Estado de la orden observado antes y después de una transición, y su bandera close.
	StateBefore *float64
	StateAfter  *float64
	CloseBefore *bool
	CloseAfter  *bool
	Error       string
}

// Encode escribe las claves en el único orden compatible con todas las formas de TypeScript.
func (s AuditStep) Encode() *jsvalue.Value {
	text := func(v string) *jsvalue.Value {
		if v == "" {
			return nil
		}
		return jsvalue.NewString(v)
	}
	number := func(v *int) *jsvalue.Value {
		if v == nil {
			return nil
		}
		return jsvalue.NewNumber(float64(*v))
	}
	state := func(v *float64) *jsvalue.Value {
		if v == nil {
			return nil
		}
		return jsvalue.NewNumber(*v)
	}
	flag := func(v *bool) *jsvalue.Value {
		if v == nil {
			return nil
		}
		return jsvalue.NewBool(*v)
	}
	return jsvalue.Build(
		jsvalue.E("operationId", jsvalue.NewString(s.OperationID)),
		jsvalue.E("action", jsvalue.NewString(s.Action)),
		jsvalue.E("step", jsvalue.NewString(s.Step)),
		jsvalue.E("status", jsvalue.NewString(s.Status)),
		jsvalue.E("orderId", text(s.OrderID)),
		jsvalue.E("maintenanceId", text(s.MaintenanceID)),
		jsvalue.E("taskId", text(s.TaskID)),
		jsvalue.E("activityId", text(s.ActivityID)),
		jsvalue.E("fileId", text(s.FileID)),
		jsvalue.E("taskIndex", number(s.TaskIndex)),
		jsvalue.E("activityIndex", number(s.ActivityIndex)),
		jsvalue.E("stateBefore", state(s.StateBefore)),
		jsvalue.E("stateAfter", state(s.StateAfter)),
		jsvalue.E("closeBefore", flag(s.CloseBefore)),
		jsvalue.E("closeAfter", flag(s.CloseAfter)),
		jsvalue.E("error", text(s.Error)),
	)
}

// stepFromValue lee un paso de una auditoría guardada (para --resume-audit).
func stepFromValue(value *jsvalue.Value) AuditStep {
	number := func(key string) *int {
		v := value.Get(key)
		if v == nil || v.Kind != jsvalue.Number {
			return nil
		}
		n := int(v.Num)
		return &n
	}
	state := func(key string) *float64 {
		v := value.Get(key)
		if v == nil || v.Kind != jsvalue.Number {
			return nil
		}
		n := v.Num
		return &n
	}
	flag := func(key string) *bool {
		v := value.Get(key)
		if v == nil || v.Kind != jsvalue.Bool {
			return nil
		}
		b := v.B
		return &b
	}
	text := func(key string) string {
		if v := value.Get(key); v != nil && v.Kind == jsvalue.String {
			return v.Str
		}
		return ""
	}
	return AuditStep{
		OperationID: text("operationId"), Action: text("action"), Step: text("step"), Status: text("status"),
		OrderID: text("orderId"), MaintenanceID: text("maintenanceId"), TaskID: text("taskId"),
		ActivityID: text("activityId"), FileID: text("fileId"),
		TaskIndex: number("taskIndex"), ActivityIndex: number("activityIndex"),
		StateBefore: state("stateBefore"), StateAfter: state("stateAfter"),
		CloseBefore: flag("closeBefore"), CloseAfter: flag("closeAfter"), Error: text("error"),
	}
}

// Audit es el bloque `audit` del resultado.
type Audit struct {
	GeneratedAt     string
	ContractPath    string
	ContractSHA256  string
	ReviewPath      string
	ReviewSHA256    string
	ResumeAuditPath string
	OrderID         string
	Status          string
	Error           string
}

// Result es el resultado de Apply y, tal cual, la auditoría JSON que se guarda.
type Result struct {
	DryRun         bool
	OrderCode      string
	Planned        []WorkItem
	Applied        []WorkItem
	AlreadyApplied []WorkItem
	PlannedWrites  int
	Steps          []AuditStep
	Audit          Audit
}

func encodeItems(items []WorkItem) *jsvalue.Value {
	out := make([]*jsvalue.Value, len(items))
	for i, item := range items {
		out[i] = item.Encode()
	}
	return jsvalue.NewArray(out...)
}

// Encode produce el árbol JSON de la auditoría con el orden de claves de TypeScript.
func (r *Result) Encode() *jsvalue.Value {
	text := func(v string) *jsvalue.Value {
		if v == "" {
			return nil
		}
		return jsvalue.NewString(v)
	}
	steps := make([]*jsvalue.Value, len(r.Steps))
	for i, step := range r.Steps {
		steps[i] = step.Encode()
	}
	audit := jsvalue.Build(
		jsvalue.E("generatedAt", jsvalue.NewString(r.Audit.GeneratedAt)),
		jsvalue.E("contractPath", jsvalue.NewString(r.Audit.ContractPath)),
		jsvalue.E("contractSha256", jsvalue.NewString(r.Audit.ContractSHA256)),
		jsvalue.E("reviewPath", jsvalue.NewString(r.Audit.ReviewPath)),
		jsvalue.E("reviewSha256", jsvalue.NewString(r.Audit.ReviewSHA256)),
		jsvalue.E("resumeAuditPath", text(r.Audit.ResumeAuditPath)),
		jsvalue.E("orderId", text(r.Audit.OrderID)),
		jsvalue.E("status", jsvalue.NewString(r.Audit.Status)),
		jsvalue.E("error", text(r.Audit.Error)),
	)
	return jsvalue.Build(
		jsvalue.E("dryRun", jsvalue.NewBool(r.DryRun)),
		jsvalue.E("orderCode", jsvalue.NewString(r.OrderCode)),
		jsvalue.E("planned", encodeItems(r.Planned)),
		jsvalue.E("applied", encodeItems(r.Applied)),
		jsvalue.E("alreadyApplied", encodeItems(r.AlreadyApplied)),
		jsvalue.E("plannedWrites", jsvalue.NewNumber(float64(r.PlannedWrites))),
		jsvalue.E("steps", jsvalue.NewArray(steps...)),
		jsvalue.E("audit", audit),
	)
}

// AuditOutputPath replica applyAuditOutputPath(): <dir>/order-apply-<código>-<sello>.json.
func AuditOutputPath(code, outDir string, now time.Time) string {
	return filepath.Join(outDir, "order-apply-"+code+"-"+stamp.Of(now)+".json")
}

// WriteAudit replica writeApplyAudit(): JSON con sangría de dos espacios y salto final,
// escrito en un temporal junto al destino y renombrado. No redacta: la auditoría solo lleva
// IDs, rutas del contrato, hashes y mensajes de error.
func WriteAudit(output string, result *Result) error {
	if err := os.MkdirAll(filepath.Dir(output), 0o755); err != nil {
		return clierr.Newf(clierr.IO, "local_io", "No fue posible crear la carpeta de %s: %v", output, err)
	}
	temporary := fmt.Sprintf("%s.%d.%d.tmp", output, os.Getpid(), time.Now().UnixMilli())
	data := []byte(jsvalue.StringifyIndent(result.Encode(), "  ") + "\n")
	if err := os.WriteFile(temporary, data, 0o644); err != nil {
		_ = os.Remove(temporary)
		return clierr.Newf(clierr.IO, "local_io", "No fue posible escribir %s: %v", output, err)
	}
	if err := os.Rename(temporary, output); err != nil {
		_ = os.Remove(temporary)
		return clierr.Newf(clierr.IO, "local_io", "No fue posible escribir %s: %v", output, err)
	}
	return nil
}
