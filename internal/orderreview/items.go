package orderreview

import (
	"context"

	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

// WorkItem es una unidad del lote: un cambio de campo heredado (Change) o una operación
// nombrada de reviews[].operations (ReviewAction). El motor solo conoce esta interfaz.
type WorkItem interface {
	// OperationID es el operationId de la auditoría; los cambios de campo reciben uno derivado
	// de su posición en el lote.
	OperationID(index int) string
	// AuditAction es el texto del campo `action` de cada paso (nombre de acción o entidad.campo).
	AuditAction() string
	// FinalStep es el paso cuyo estado completed/alreadyApplied indica que el ítem terminó
	// (lo que decide la reanudación).
	FinalStep() string
	// EstimatedWrites son las escrituras HTTP máximas del ítem antes de leer el estado vivo.
	EstimatedWrites() int
	// Writes devuelve las escrituras resueltas en la preclasificación (ok=false si no se resolvieron).
	Writes() (n int, ok bool)
	SetWrites(n int)
	// Refs son los IDs declarados (no resueltos) del ítem, para el paso de auditoría de fallo.
	Refs() (maintenanceID, taskID, activityID, fileID string)
	// Authorize comprueba que el contrato autorice el ítem; se evalúa antes de leer nada de SIYS.
	Authorize(contract *Contract) error
	// Encode es la forma JSON del ítem en la auditoría, con el orden de claves de TypeScript.
	Encode() *jsvalue.Value
	// Plan lee el estado vivo y clasifica el ítem como pendiente o ya aplicado.
	Plan(ctx context.Context, env *Env, plan *Plan, index int) error
	// Apply escribe, verifica y registra los pasos de auditoría del ítem.
	Apply(ctx context.Context, env *Env, index int) error
}

// writes es el contador común de escrituras resueltas.
type writes struct {
	n   int
	set bool
}

func (w *writes) Writes() (int, bool) { return w.n, w.set }
func (w *writes) SetWrites(n int)     { w.n, w.set = n, true }

// Change es un cambio de campo de texto o estructural de maintenance, task o activity
// (los `changes` de los esquemas 1.0 y 1.1). La implementación vive en action_field.go.
type Change struct {
	writes
	Entity        string // maintenance, task o activity
	MaintenanceID string
	TaskID        string
	ActivityID    string
	Field         string
	Original      *jsvalue.Value // nil es undefined
	Proposed      *jsvalue.Value
	Force         bool
}

// Source es la imagen aprobada de un addImage.
type Source struct {
	Path   string
	SHA256 string
}

// ReviewAction es una operación nombrada. Los campos que una acción no usa quedan vacíos; cada
// acción registrada en el registro (registry.go) decide cuáles lee. La forma JSON de la
// auditoría es única y respeta el orden de claves de TypeScript.
type ReviewAction struct {
	writes
	OperationIDValue string
	Action           string
	MaintenanceID    string
	MaintenanceRef   string
	TaskID           string
	TaskRef          string
	ActivityID       string
	ActivityRef      string
	EquipmentID      string
	FileID           string
	Name             string
	Maintenance      *jsvalue.Value
	Source           *Source
	Original         *jsvalue.Value
	Proposed         *jsvalue.Value
}

func (a *ReviewAction) OperationID(int) string { return a.OperationIDValue }
func (a *ReviewAction) AuditAction() string    { return a.Action }
func (a *ReviewAction) Refs() (string, string, string, string) {
	return a.MaintenanceID, a.TaskID, a.ActivityID, a.FileID
}

func (a *ReviewAction) impl() Action { return actions[a.Action] }

// Authorize exige que el contrato declare la acción y que defina los pasos que ella usa.
func (a *ReviewAction) Authorize(contract *Contract) error {
	declared, ok := contract.Actions[a.Action]
	if !ok {
		return plainf("El contrato no autoriza %s.", a.Action)
	}
	return a.impl().CheckContract(declared)
}

func (a *ReviewAction) FinalStep() string    { return a.impl().FinalStep() }
func (a *ReviewAction) EstimatedWrites() int { return a.impl().EstimatedWrites(a) }
func (a *ReviewAction) Plan(ctx context.Context, env *Env, plan *Plan, index int) error {
	return a.impl().Plan(ctx, env, plan, a)
}
func (a *ReviewAction) Apply(ctx context.Context, env *Env, index int) error {
	return a.impl().Apply(ctx, env, a)
}

// Encode escribe las claves en el orden único de TypeScript (kind, operationId, action,
// equipmentId, maintenanceId, maintenanceRef, taskId, taskRef, activityId, activityRef,
// fileId, name, maintenance, source, original, proposed, writes): las propiedades undefined
// se omiten, como JSON.stringify.
func (a *ReviewAction) Encode() *jsvalue.Value {
	optional := func(s string) *jsvalue.Value {
		if s == "" {
			return nil
		}
		return jsvalue.NewString(s)
	}
	var source *jsvalue.Value
	if a.Source != nil {
		source = jsvalue.Build(jsvalue.E("path", jsvalue.NewString(a.Source.Path)), jsvalue.E("sha256", jsvalue.NewString(a.Source.SHA256)))
	}
	var count *jsvalue.Value
	if n, ok := a.Writes(); ok {
		count = jsvalue.NewNumber(float64(n))
	}
	return jsvalue.Build(
		jsvalue.E("kind", jsvalue.NewString("action")),
		jsvalue.E("operationId", jsvalue.NewString(a.OperationIDValue)),
		jsvalue.E("action", jsvalue.NewString(a.Action)),
		jsvalue.E("equipmentId", optional(a.EquipmentID)),
		jsvalue.E("maintenanceId", optional(a.MaintenanceID)),
		jsvalue.E("maintenanceRef", optional(a.MaintenanceRef)),
		jsvalue.E("taskId", optional(a.TaskID)),
		jsvalue.E("taskRef", optional(a.TaskRef)),
		jsvalue.E("activityId", optional(a.ActivityID)),
		jsvalue.E("activityRef", optional(a.ActivityRef)),
		jsvalue.E("fileId", optional(a.FileID)),
		jsvalue.E("name", optional(a.Name)),
		jsvalue.E("maintenance", a.Maintenance),
		jsvalue.E("source", source),
		jsvalue.E("original", a.Original),
		jsvalue.E("proposed", a.Proposed),
		jsvalue.E("writes", count),
	)
}
