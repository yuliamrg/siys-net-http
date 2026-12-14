package orderreview

import (
	"context"

	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

// addTaskGeneral crea la tarea «General» de un mantenimiento sin tareas:
// `POST /maintenance/{maintenanceId}/add-task-general` (respuesta de texto) y, si el borrador
// pide otro nombre, la renombra con el campo task.name del contrato. Produce el taskId. Un
// mantenimiento con una tarea equivalente ya está aplicado; con otras tareas bloquea, porque
// SIYS no crea tareas genéricas.
func init() {
	Register(addTaskGeneral{actionInfo{name: "addTaskGeneral", produces: ProducesTask, needsMaintenance: true, finalStep: "task", writes: 2}})
}

type addTaskGeneral struct{ actionInfo }

func (a addTaskGeneral) Parse(in *ParseInput) (*ReviewAction, error) {
	id := in.OperationID
	if in.MaintenanceID == "" && in.MaintenanceRef == "" {
		return nil, plainf("%s requiere maintenanceId o maintenanceRef.", id)
	}
	name := ""
	if raw := in.Item.Get("name"); raw != nil {
		if name = strOrEmpty(raw); name == "" {
			return nil, plainf("%s.name debe ser texto.", id)
		}
	}
	action := newAction(in, a.name)
	action.MaintenanceID, action.MaintenanceRef, action.Name = in.MaintenanceID, in.MaintenanceRef, name
	return action, nil
}

// taskGuardClass es el resultado de taskGuard().
type taskGuardClass struct {
	status string // alreadyApplied, pending, blocked o ambiguous
	taskID string
	reason string
}

// taskGuard replica taskGuard(): ¿ya existe la tarea pedida (o «General»)?
func taskGuard(detail *jsvalue.Value, requestedName string) (taskGuardClass, error) {
	tasks, err := tasksOf(detail)
	if err != nil {
		return taskGuardClass{}, err
	}
	if requestedName == "" {
		requestedName = "General"
	}
	desired := normalizeName(requestedName)
	var matches []*jsvalue.Value
	for _, task := range tasks {
		if normalizeName(textOr(task.Get("name"), "")) == desired {
			matches = append(matches, task)
		}
	}
	switch {
	case len(matches) == 1:
		taskID := idOf(matches[0].Get("_id"))
		if taskID == "" {
			return taskGuardClass{status: "ambiguous", reason: "la tarea equivalente no tiene _id"}, nil
		}
		return taskGuardClass{status: "alreadyApplied", taskID: taskID}, nil
	case len(matches) > 1:
		return taskGuardClass{status: "ambiguous", reason: "hay " + itoa(len(matches)) + " tareas equivalentes"}, nil
	case len(tasks) == 0:
		return taskGuardClass{status: "pending"}, nil
	}
	return taskGuardClass{status: "blocked"}, nil
}

func taskIDsOf(detail *jsvalue.Value) ([]string, error) {
	tasks, err := tasksOf(detail)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, task := range tasks {
		if id := idOf(task.Get("_id")); id != "" {
			out = append(out, id)
		}
	}
	return out, nil
}

func (a addTaskGeneral) Plan(ctx context.Context, env *Env, plan *Plan, item *ReviewAction) error {
	operationID := item.OperationIDValue
	if item.Name != "" && normalizeName(item.Name) != "general" {
		item.SetWrites(2)
	} else {
		item.SetWrites(1)
	}
	maintenanceID := item.MaintenanceID
	if item.MaintenanceRef != "" {
		maintenanceID = env.Produced[item.MaintenanceRef].MaintenanceID
	}
	if maintenanceID == "" {
		plan.Pend(item)
		return nil
	}
	detail, err := env.LiveDetail(ctx, maintenanceID)
	if err != nil {
		return err
	}
	guard, err := taskGuard(detail, item.Name)
	if err != nil {
		return err
	}
	switch guard.status {
	case "alreadyApplied":
		item.SetWrites(0)
		env.Produced[operationID] = ProducedIDs{TaskID: guard.taskID}
		plan.DoneWithStep(item, AuditStep{OperationID: operationID, Action: item.Action, Step: "task", Status: StepAlreadyApplied, MaintenanceID: maintenanceID, TaskID: guard.taskID})
		return nil
	case "ambiguous":
		return blocked(operationID, guard.reason)
	case "blocked":
		return blocked(operationID, "generic_task_create_not_supported")
	}
	plan.Pend(item)
	return nil
}

func (a addTaskGeneral) Apply(ctx context.Context, env *Env, item *ReviewAction) error {
	operationID := item.OperationIDValue
	maintenanceID, err := RequireResolved(env.Targets(item).MaintenanceID, "maintenanceId", operationID)
	if err != nil {
		return err
	}
	create := env.Contract.Actions[a.name]["create"]
	base := func(step string) AuditStep {
		return AuditStep{OperationID: operationID, Action: item.Action, Step: step, MaintenanceID: maintenanceID}
	}
	detail, err := env.LoadDetail(ctx, maintenanceID)
	if err != nil {
		return err
	}
	guard, err := taskGuard(detail, item.Name)
	if err != nil {
		return err
	}
	switch guard.status {
	case "alreadyApplied":
		env.Produced[operationID] = ProducedIDs{MaintenanceID: maintenanceID, TaskID: guard.taskID}
		env.MarkAlreadyApplied(item)
		step := base("task")
		step.Status, step.TaskID = StepAlreadyApplied, guard.taskID
		return env.Progress(step)
	case "ambiguous":
		return blocked(operationID, guard.reason)
	case "blocked":
		return abort(env.fail(base("task"), "generic_task_create_not_supported"), blocked(operationID, "generic_task_create_not_supported"))
	}
	beforeDetail, err := env.LoadDetail(ctx, maintenanceID)
	if err != nil {
		return err
	}
	before, err := taskIDsOf(beforeDetail)
	if err != nil {
		return err
	}
	path, err := EndpointFor(create.Path, map[string]string{"maintenanceId": maintenanceID})
	if err != nil {
		return err
	}
	_, createErr := env.Send(ctx, create.Method, path, nil, create.Response)
	afterDetail, err := env.LoadDetail(ctx, maintenanceID)
	if err != nil {
		return err
	}
	afterIDs, err := taskIDsOf(afterDetail)
	if err != nil {
		return err
	}
	var newIDs []string
	for _, id := range afterIDs {
		if !contains(before, id) {
			newIDs = append(newIDs, id)
		}
	}
	taskID := ""
	switch {
	case len(newIDs) == 1:
		taskID = newIDs[0]
		step := base("create")
		step.TaskID = taskID
		if err := env.completedStep(ctx, step); err != nil {
			return err
		}
	case len(newIDs) == 0:
		if createErr != nil && !isAmbiguousWrite(createErr) {
			return abort(env.failedStep(base("create"), errMessage(createErr)), createErr)
		}
		message := "No se pudo confirmar la tarea General."
		thrown := createErr
		if createErr != nil {
			message = errMessage(createErr)
		} else {
			thrown = plain(message)
		}
		return abort(env.ambiguous(base("create"), message), thrown)
	default:
		message := "Se detectaron " + itoa(len(newIDs)) + " tareas nuevas; no se puede atribuir la creada."
		return abort(env.ambiguous(base("create"), message), plain(message))
	}
	if item.Name != "" {
		if err := a.rename(ctx, env, item, maintenanceID, taskID); err != nil {
			return err
		}
	}
	env.Produced[operationID] = ProducedIDs{MaintenanceID: maintenanceID, TaskID: taskID}
	env.MarkApplied(item)
	step := base("task")
	step.Status, step.TaskID = StepCompleted, taskID
	return env.Progress(step)
}

// rename da a la tarea recién creada el nombre del borrador con el campo task.name del contrato.
func (a addTaskGeneral) rename(ctx context.Context, env *Env, item *ReviewAction, maintenanceID, taskID string) error {
	operationID := item.OperationIDValue
	detail, err := env.LoadDetail(ctx, maintenanceID)
	if err != nil {
		return err
	}
	task, _, err := taskCurrent(detail, taskID)
	if err != nil {
		return err
	}
	if normalizeName(textOr(task.Get("name"), "")) == normalizeName(item.Name) {
		return nil
	}
	operation, ok := env.Contract.Operations["task"]
	field, hasField := operation.Fields["name"]
	if !ok || !hasField {
		return plainf("El contrato no autoriza task.name para renombrar la tarea de %s.", operationID)
	}
	body := jsvalue.EmptyObject()
	setPath(body, field.BodyPath, jsvalue.NewString(item.Name))
	template, method := operation.Path, operation.Method
	if field.Path != "" {
		template = field.Path
	}
	if field.Method != "" {
		method = field.Method
	}
	path, err := EndpointFor(template, map[string]string{"maintenanceId": maintenanceID, "taskId": taskID})
	if err != nil {
		return err
	}
	verify := func() (bool, error) {
		fresh, err := env.LoadDetail(ctx, maintenanceID)
		if err != nil {
			return false, err
		}
		located, _, err := taskCurrent(fresh, taskID)
		if err != nil {
			return false, err
		}
		return normalizeName(textOr(getPath(located, field.VerifyPath), "")) == normalizeName(item.Name), nil
	}
	step := AuditStep{OperationID: operationID, Action: item.Action, Step: "rename", Status: StepCompleted, MaintenanceID: maintenanceID, TaskID: taskID}
	return env.SendVerified(ctx, path, method, body, ResponseJSON, verify, step)
}
