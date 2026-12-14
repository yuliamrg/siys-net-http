package orderreview

import (
	"context"

	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

// ProducedType es el tipo de ID que una acción entrega a las referencias hacia atrás
// (maintenanceRef, taskRef y activityRef) de las operaciones posteriores.
type ProducedType string

// Tipos que una acción puede producir.
const (
	ProducesNothing     ProducedType = ""
	ProducesMaintenance ProducedType = "maintenance"
	ProducesTask        ProducedType = "task"
	ProducesActivity    ProducedType = "activity"
)

// ParseInput es lo que el núcleo ya validó de una operación de reviews[].operations antes de
// entregarla a su acción: identidad, versión de esquema, IDs y referencias de la forma común.
type ParseInput struct {
	Item          *jsvalue.Value
	OperationID   string
	SchemaVersion string

	MaintenanceID  string
	MaintenanceRef string
	TaskID         string
	TaskRef        string
	ActivityID     string
	ActivityRef    string
	// BaseMaintenanceID es MaintenanceID o, en los esquemas 1.0 y 1.1 sin ID propio, el
	// maintenanceId de la revisión.
	BaseMaintenanceID string
}

// Action es una acción de reviews[].operations. Cada acción vive en su propio archivo
// (action_<nombre>.go) y se registra con Register desde init(); el núcleo (engine.go,
// draft.go, contract.go) no la nombra. Ver README.md.
type Action interface {
	Name() string
	// Produces es el tipo de ID que la acción deja para las referencias de operaciones posteriores.
	Produces() ProducedType
	// NeedsOrderID indica que la acción exige order.orderId inequívoco en el borrador.
	NeedsOrderID() bool
	// NeedsMaintenance indica que la operación debe declarar maintenanceId o maintenanceRef
	// (o heredar el de la revisión en los esquemas 1.0 y 1.1).
	NeedsMaintenance() bool
	// FinalStep es el paso de auditoría que, completado, da la acción por terminada.
	FinalStep() string
	// EstimatedWrites son las escrituras HTTP máximas antes de leer el estado vivo.
	EstimatedWrites(item *ReviewAction) int
	// Parse valida la forma específica de la operación y devuelve el ítem del lote.
	Parse(in *ParseInput) (*ReviewAction, error)
	// CheckContract valida que el contrato autorizado defina los pasos que la acción usa.
	CheckContract(c ActionContract) error
	// Plan lee el estado vivo y clasifica el ítem (plan.Pend o plan.Done).
	Plan(ctx context.Context, env *Env, plan *Plan, item *ReviewAction) error
	// Apply ejecuta el ítem: relee, escribe sin reintento, verifica y deja los pasos de auditoría.
	Apply(ctx context.Context, env *Env, item *ReviewAction) error
}

// actions es el registro de acciones por nombre.
var actions = map[string]Action{}

// Register agrega una acción al registro; se llama desde init() del archivo de la acción.
func Register(action Action) {
	if _, dup := actions[action.Name()]; dup {
		panic("orderreview: acción duplicada " + action.Name())
	}
	if _, known := specOf(action.Name()); !known {
		panic("orderreview: acción sin ficha en catalog.go " + action.Name())
	}
	actions[action.Name()] = action
}

// Plan reúne la clasificación de los ítems del lote.
type Plan struct {
	// Pending son los ítems que Apply escribirá; Done los que ya estaban aplicados.
	Pending []WorkItem
	Done    []WorkItem
	// ProducerSteps son pasos de auditoría de ítems ya aplicados que producen IDs
	// (se registran antes de ejecutar el primer ítem pendiente).
	ProducerSteps []AuditStep
}

// Pend marca el ítem como pendiente de escritura.
func (p *Plan) Pend(item WorkItem) { p.Pending = append(p.Pending, item) }

// MarkDone marca el ítem como ya aplicado, sin pasos de auditoría propios.
func (p *Plan) MarkDone(item WorkItem) { p.Done = append(p.Done, item) }

// DoneWithStep marca el ítem como ya aplicado y deja su paso de auditoría para el inicio de Apply.
func (p *Plan) DoneWithStep(item WorkItem, step AuditStep) {
	p.Done = append(p.Done, item)
	p.ProducerSteps = append(p.ProducerSteps, step)
}
