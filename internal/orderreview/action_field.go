package orderreview

import (
	"context"
	"regexp"

	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
	"github.com/yuliamrg/siys-net-http/internal/siysapi"
)

// Cambios de campo (esquemas 1.0 y 1.1): texto de mantenimiento, tarea y actividad, y los
// campos estructurales de un mantenimiento existente (equipmentState, end, status, user,
// start). No es una acción nombrada de reviews[].operations: sale de reviews[].original,
// proposed, tasks[] y activities[], y el contrato `operations` decide a qué ruta y con qué
// cuerpo se escribe cada campo.

// maintenanceEditableFields son los campos de mantenimiento que el contrato puede editar,
// en el orden en que se planifican. `end` y `status` cierran un mantenimiento existente sin
// crear uno nuevo.
var maintenanceEditableFields = []string{"observations", "equipmentState", "end", "status", "user", "start"}

// forcedFields replica forcedFields(): los nombres de campo de forceApply.
func forcedFields(value *jsvalue.Value, label string) (map[string]bool, error) {
	forced := map[string]bool{}
	list := value.Get("forceApply")
	if list == nil {
		return forced, nil
	}
	if list.Kind != jsvalue.Array {
		return nil, plainf("%s.forceApply debe ser una lista de nombres de campo.", label)
	}
	for _, item := range list.Arr {
		if item.Kind != jsvalue.String {
			return nil, plainf("%s.forceApply debe ser una lista de nombres de campo.", label)
		}
		forced[item.Str] = true
	}
	return forced, nil
}

// orEmptyObject replica `value ?? {}` para un objeto de revisión.
func orEmptyObject(value *jsvalue.Value) *jsvalue.Value {
	if value == nil || value.Kind == jsvalue.Null {
		return jsvalue.EmptyObject()
	}
	return value
}

func arrayLen(value *jsvalue.Value) int {
	if value == nil || value.Kind != jsvalue.Array {
		return 0
	}
	return len(value.Arr)
}

// changesFromReview replica changesFromReview(): los cambios de campo de una revisión.
func changesFromReview(review *jsvalue.Value, maintenanceID, schemaVersion string) ([]*Change, error) {
	manual := review.Get("manualReview")
	if maintenanceID == "" {
		if !supportsRefs(schemaVersion) {
			return nil, plain("Una revisión no tiene maintenanceId.")
		}
		if manual != nil && manual.Kind == jsvalue.Bool && manual.B {
			return nil, plain("Una revisión sin maintenanceId no puede declarar manualReview.")
		}
		original, err := record(orEmptyObject(review.Get("original")), "original de revisión sin maintenanceId")
		if err != nil {
			return nil, err
		}
		proposed, err := record(orEmptyObject(review.Get("proposed")), "proposed de revisión sin maintenanceId")
		if err != nil {
			return nil, err
		}
		forced, err := forcedFields(review, "revisión sin maintenanceId")
		if err != nil {
			return nil, err
		}
		hasMaintenanceEdit := false
		for _, field := range maintenanceEditableFields {
			if p := proposed.Get(field); p != nil && (!equal(original.Get(field), p) || forced[field]) {
				hasMaintenanceEdit = true
			}
		}
		if hasMaintenanceEdit || arrayLen(review.Get("tasks")) > 0 || arrayLen(review.Get("activities")) > 0 {
			return nil, plain("Una revisión 1.2 sin maintenanceId no puede contener ediciones legacy de maintenance, tasks o activities.")
		}
		return nil, nil
	}
	if manual != nil && manual.Kind == jsvalue.Bool && manual.B {
		return nil, plainf("El mantenimiento %s requiere revisión manual y no se puede aplicar.", maintenanceID)
	}
	original, err := record(orEmptyObject(review.Get("original")), "original de "+maintenanceID)
	if err != nil {
		return nil, err
	}
	proposed, err := record(orEmptyObject(review.Get("proposed")), "proposed de "+maintenanceID)
	if err != nil {
		return nil, err
	}
	// Cerrar un mantenimiento (status 2) exige declarar el estado del equipo: 1, 2 o 3.
	if jsNumber(proposed.Get("status")) == 2 {
		if state := jsNumber(proposed.Get("equipmentState")); state != 1 && state != 2 && state != 3 {
			return nil, plainf("El mantenimiento %s no puede cerrarse sin equipmentState (1, 2 o 3).", maintenanceID)
		}
	}
	forced, err := forcedFields(review, "revisión "+maintenanceID)
	if err != nil {
		return nil, err
	}
	var changes []*Change
	for _, field := range maintenanceEditableFields {
		if p := proposed.Get(field); p != nil && (!equal(original.Get(field), p) || forced[field]) {
			changes = append(changes, &Change{Entity: "maintenance", MaintenanceID: maintenanceID, Field: field, Original: original.Get(field), Proposed: p, Force: forced[field]})
		}
	}
	if tasks := review.Get("tasks"); tasks != nil && tasks.Kind == jsvalue.Array {
		for _, taskValue := range tasks.Arr {
			task, err := record(taskValue, "tarea propuesta")
			if err != nil {
				return nil, err
			}
			taskID := strOrEmpty(task.Get("taskId"))
			before, err := record(task.Get("original"), "original de tarea")
			if err != nil {
				return nil, err
			}
			after, err := record(task.Get("proposed"), "propuesta de tarea")
			if err != nil {
				return nil, err
			}
			name := after.Get("name")
			if taskID == "" || name == nil || name.Kind != jsvalue.String {
				return nil, plainf("Tarea inválida en %s.", maintenanceID)
			}
			taskForced, err := forcedFields(task, "tarea "+taskID)
			if err != nil {
				return nil, err
			}
			if !equal(before.Get("name"), name) || taskForced["name"] {
				changes = append(changes, &Change{Entity: "task", MaintenanceID: maintenanceID, TaskID: taskID, Field: "name", Original: before.Get("name"), Proposed: name, Force: taskForced["name"]})
			}
		}
	}
	if activities := review.Get("activities"); activities != nil && activities.Kind == jsvalue.Array {
		for _, activityValue := range activities.Arr {
			activity, err := record(activityValue, "actividad propuesta")
			if err != nil {
				return nil, err
			}
			taskID := strOrEmpty(activity.Get("taskId"))
			activityID := strOrEmpty(activity.Get("activityId"))
			if act := activity.Get("action"); act == nil || act.Kind != jsvalue.String || act.Str != "edit" {
				label := activityID
				if label == "" {
					label = "(sin id)"
				}
				return nil, plainf("La actividad %s no es una edición permitida.", label)
			}
			before, err := record(activity.Get("original"), "original de actividad")
			if err != nil {
				return nil, err
			}
			after, err := record(activity.Get("proposed"), "propuesta de actividad")
			if err != nil {
				return nil, err
			}
			if taskID == "" || activityID == "" {
				return nil, plainf("Actividad sin taskId o activityId en %s.", maintenanceID)
			}
			for _, field := range []string{"name", "reply"} {
				activityForced, err := forcedFields(activity, "actividad "+activityID)
				if err != nil {
					return nil, err
				}
				force := activityForced[field]
				if p := after.Get(field); p != nil && (!equal(before.Get(field), p) || force) {
					changes = append(changes, &Change{Entity: "activity", MaintenanceID: maintenanceID, TaskID: taskID, ActivityID: activityID, Field: field, Original: before.Get(field), Proposed: p, Force: force})
				}
			}
		}
	}
	return changes, nil
}

func (c *Change) OperationID(index int) string {
	return "field-" + jsvalue.FormatNumber(float64(index+1)) + "-" + c.MaintenanceID + "-" + c.Entity + "-" + c.Field
}
func (c *Change) AuditAction() string  { return c.Entity + "." + c.Field }
func (c *Change) FinalStep() string    { return "write" }
func (c *Change) EstimatedWrites() int { return 1 }
func (c *Change) Refs() (string, string, string, string) {
	return c.MaintenanceID, c.TaskID, c.ActivityID, ""
}

// Authorize replica la comprobación del contrato para un cambio de campo.
func (c *Change) Authorize(contract *Contract) error {
	field, ok := contract.Operations[c.Entity].Fields[c.Field]
	if !ok {
		return plainf("El contrato no autoriza %s.%s.", c.Entity, c.Field)
	}
	if equal(c.Original, c.Proposed) && field.OriginalPath == field.VerifyPath {
		return plainf("No se puede forzar %s.%s: el contrato no distingue corrección y valor original.", c.Entity, c.Field)
	}
	return nil
}

// Encode escribe el cambio con el orden de claves de TypeScript.
func (c *Change) Encode() *jsvalue.Value {
	optional := func(s string) *jsvalue.Value {
		if s == "" {
			return nil
		}
		return jsvalue.NewString(s)
	}
	var count *jsvalue.Value
	if n, ok := c.Writes(); ok {
		count = jsvalue.NewNumber(float64(n))
	}
	return jsvalue.Build(
		jsvalue.E("kind", jsvalue.NewString("field")),
		jsvalue.E("entity", jsvalue.NewString(c.Entity)),
		jsvalue.E("maintenanceId", jsvalue.NewString(c.MaintenanceID)),
		jsvalue.E("taskId", optional(c.TaskID)),
		jsvalue.E("activityId", optional(c.ActivityID)),
		jsvalue.E("field", jsvalue.NewString(c.Field)),
		jsvalue.E("original", c.Original),
		jsvalue.E("proposed", c.Proposed),
		jsvalue.E("force", jsvalue.NewBool(c.Force)),
		jsvalue.E("writes", count),
	)
}

// entityCurrent replica entityCurrent(): el objeto vivo que contiene el campo.
func (c *Change) entityCurrent(detail *jsvalue.Value) (*jsvalue.Value, error) {
	if c.Entity == "maintenance" {
		return detail, nil
	}
	task, _, err := taskCurrent(detail, c.TaskID)
	if err != nil {
		return nil, err
	}
	if c.Entity == "task" {
		return task, nil
	}
	location, err := activityCurrent(detail, c.TaskID, c.ActivityID)
	if err != nil {
		return nil, err
	}
	return location.Activity, nil
}

// stateOf replica stateOf(): ya aplicado, pendiente o conflicto. Una corrección distinta
// ya guardada en un campo separado (verifyPath != originalPath) es un conflicto salvo que se
// fuerce el mismo texto; un valor original que cambió también.
func (c *Change) stateOf(current *jsvalue.Value, field FieldContract) (alreadyApplied bool, err error) {
	verified := getPath(current, field.VerifyPath)
	if equalFieldValue(verified, c.Proposed) {
		return true, nil
	}
	if field.VerifyPath != field.OriginalPath && verified != nil && verified.Kind != jsvalue.Null && !(verified.Kind == jsvalue.String && verified.Str == "") {
		if c.Force && equalFieldValue(getPath(current, field.OriginalPath), c.Original) {
			return false, nil
		}
		return false, plainf("Conflicto en %s.%s (%s): ya existe una corrección distinta en SIYS.", c.Entity, c.Field, c.MaintenanceID)
	}
	if !equalFieldValue(getPath(current, field.OriginalPath), c.Original) {
		return false, plainf("Conflicto en %s.%s (%s): SIYS cambió desde la revisión.", c.Entity, c.Field, c.MaintenanceID)
	}
	return false, nil
}

func (c *Change) values() map[string]string {
	values := map[string]string{"maintenanceId": c.MaintenanceID}
	if c.TaskID != "" {
		values["taskId"] = c.TaskID
	}
	if c.ActivityID != "" {
		values["activityId"] = c.ActivityID
	}
	return values
}

// Plan lee el estado vivo del mantenimiento y clasifica el cambio.
func (c *Change) Plan(ctx context.Context, env *Env, plan *Plan, _ int) error {
	field := env.Contract.Operations[c.Entity].Fields[c.Field]
	c.SetWrites(1)
	detail, err := env.LiveDetail(ctx, c.MaintenanceID)
	if err != nil {
		return err
	}
	current, err := c.entityCurrent(detail)
	if err != nil {
		return err
	}
	applied, err := c.stateOf(current, field)
	if err != nil {
		return err
	}
	if applied {
		plan.MarkDone(c)
	} else {
		plan.Pend(c)
	}
	return nil
}

// Apply relee, comprueba que el cambio siga pendiente, escribe una vez y verifica por relectura.
func (c *Change) Apply(ctx context.Context, env *Env, index int) error {
	operationID := c.OperationID(index)
	detail, err := env.LoadDetail(ctx, c.MaintenanceID)
	if err != nil {
		return err
	}
	operation := env.Contract.Operations[c.Entity]
	field := operation.Fields[c.Field]
	current, err := c.entityCurrent(detail)
	if err != nil {
		return err
	}
	applied, err := c.stateOf(current, field)
	if err != nil {
		return err
	}
	step := AuditStep{OperationID: operationID, Action: c.AuditAction(), Step: "write", Status: StepCompleted, MaintenanceID: c.MaintenanceID, TaskID: c.TaskID, ActivityID: c.ActivityID}
	if applied {
		env.MarkAlreadyApplied(c)
		step.Status = StepAlreadyApplied
		return env.Progress(step)
	}
	body := jsvalue.EmptyObject()
	setPath(body, field.BodyPath, c.Proposed)
	template, method := operation.Path, operation.Method
	if field.Path != "" {
		template = field.Path
	}
	if field.Method != "" {
		method = field.Method
	}
	endpoint, err := EndpointFor(template, c.values())
	if err != nil {
		return err
	}
	verify := func() (bool, error) {
		detail, err := env.LoadDetail(ctx, c.MaintenanceID)
		if err != nil {
			return false, err
		}
		current, err := c.entityCurrent(detail)
		if err != nil {
			return false, err
		}
		return equal(getPath(current, field.VerifyPath), c.Proposed), nil
	}
	if err := env.SendVerified(ctx, endpoint, method, body, ResponseJSON, verify, step); err != nil {
		return err
	}
	env.MarkApplied(c)
	return nil
}

var placeholder = regexp.MustCompile(`\{(maintenanceId|taskId|activityId|taskIndex|activityIndex|fileId|orderId)\}`)

// EndpointFor replica endpointFor(): sustituye los marcadores {maintenanceId}, {taskId}, ... de
// la plantilla del contrato por los valores codificados como encodeURIComponent. Un valor
// ausente es un error: el contrato exige un dato que la operación no tiene.
func EndpointFor(template string, values map[string]string) (string, error) {
	var failure error
	out := placeholder.ReplaceAllStringFunc(template, func(match string) string {
		key := match[1 : len(match)-1]
		value, ok := values[key]
		if !ok {
			if failure == nil {
				failure = plainf("El contrato exige %s, pero la operación no lo tiene.", key)
			}
			return match
		}
		return siysapi.EncodeURIComponent(value)
	})
	if failure != nil {
		return "", failure
	}
	return out, nil
}
