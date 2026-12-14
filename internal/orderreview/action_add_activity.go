package orderreview

import (
	"context"

	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

// addActivity crea una actividad en una tarea y le fija el nombre y la descripción aprobados:
// `PATCH .../add-activity` (sin cuerpo) y dos `PUT` de corrección (name y reply). Produce el
// activityId. `original.activityIds` protege la lista de actividades de la tarea: una actividad
// extra que otra persona creó con el mismo nombre y texto se adopta (alreadyApplied); cualquier
// otro cambio detiene la acción antes del PATCH.
func init() {
	Register(addActivity{actionInfo{name: "addActivity", produces: ProducesActivity, needsMaintenance: true, finalStep: "reply", writes: 3}})
}

type addActivity struct{ actionInfo }

const createdActivitiesKey = "addActivity.created"

func (a addActivity) Parse(in *ParseInput) (*ReviewAction, error) {
	id := in.OperationID
	if in.TaskID == "" && in.TaskRef == "" {
		return nil, plainf("%s requiere taskId o taskRef.", id)
	}
	original, err := record(in.Item.Get("original"), "original de "+id)
	if err != nil {
		return nil, err
	}
	if _, err := parseStringList(original.Get("activityIds"), id+".original.activityIds"); err != nil {
		return nil, err
	}
	proposed, err := record(in.Item.Get("proposed"), "proposed de "+id)
	if err != nil {
		return nil, err
	}
	if strOrEmpty(proposed.Get("name")) == "" || strOrEmpty(proposed.Get("reply")) == "" {
		return nil, plainf("%s requiere proposed.name y proposed.reply.", id)
	}
	return &ReviewAction{
		OperationIDValue: id, Action: a.name, MaintenanceID: in.BaseMaintenanceID, MaintenanceRef: in.MaintenanceRef,
		TaskID: in.TaskID, TaskRef: in.TaskRef, Original: original, Proposed: proposed,
	}, nil
}

// baselineIDs son los activityIds aprobados en original.
func baselineIDs(item *ReviewAction) []string {
	list, _ := parseStringList(item.Original.Get("activityIds"), "")
	return list
}

func sameIDs(a []string, b []string) bool { return equal(jsvalue.Strings(a), jsvalue.Strings(b)) }

func (a addActivity) Plan(ctx context.Context, env *Env, plan *Plan, item *ReviewAction) error {
	operationID := item.OperationIDValue
	item.SetWrites(3)
	targets := env.Targets(item)
	if targets.Unresolved {
		plan.Pend(item)
		return nil
	}
	maintenanceID, err := RequireResolved(targets.MaintenanceID, "maintenanceId", operationID)
	if err != nil {
		return err
	}
	detail, err := env.LiveDetail(ctx, maintenanceID)
	if err != nil {
		return err
	}
	taskID, err := RequireResolved(targets.TaskID, "taskId", operationID)
	if err != nil {
		return err
	}
	task, _, err := taskCurrent(detail, taskID)
	if err != nil {
		return err
	}
	current := idsOf(task.Get("activitys"))
	var priorCreate *AuditStep
	for i := range env.ResumeSteps {
		s := &env.ResumeSteps[i]
		if s.OperationID == operationID && s.Step == "create" && s.Status == StepCompleted {
			priorCreate = s
			break
		}
	}
	if priorCreate != nil && priorCreate.ActivityID != "" {
		if !contains(current, priorCreate.ActivityID) {
			return plainf("Conflicto en %s: la actividad creada ya no existe.", operationID)
		}
	} else if !sameIDs(current, baselineIDs(item)) {
		return plainf("Conflicto en %s: cambió la lista de actividades.", operationID)
	}
	plan.Pend(item)
	return nil
}

// extraActivityMatching replica extraActivityMatching(): la única actividad extra con el mismo
// nombre y descripción que se aprobó.
func extraActivityMatching(task *jsvalue.Value, extras []string, proposed *jsvalue.Value) (string, error) {
	desiredName := normalizeName(textOr(proposed.Get("name"), ""))
	desiredReply := textOr(proposed.Get("reply"), "")
	activities, err := activitiesOf(task)
	if err != nil {
		return "", err
	}
	var matches []string
	for _, activity := range activities {
		id := idOf(activity)
		if id != "" && contains(extras, id) && normalizeName(textOr(activity.Get("name"), "")) == desiredName && textOr(activity.Get("reply"), "") == desiredReply {
			matches = append(matches, id)
		}
	}
	if len(matches) == 1 {
		return matches[0], nil
	}
	return "", nil
}

func (a addActivity) Apply(ctx context.Context, env *Env, item *ReviewAction) error {
	operationID := item.OperationIDValue
	targets := env.Targets(item)
	maintenanceID, err := RequireResolved(targets.MaintenanceID, "maintenanceId", operationID)
	if err != nil {
		return err
	}
	taskID, err := RequireResolved(targets.TaskID, "taskId", operationID)
	if err != nil {
		return err
	}
	contract := env.Contract.Actions[a.name]
	base := func(step string) AuditStep {
		return AuditStep{OperationID: operationID, Action: item.Action, Step: step, MaintenanceID: maintenanceID, TaskID: taskID}
	}
	activityID := ""
	if prior := env.PriorStep(operationID, "create", StepCompleted); prior != nil {
		activityID = prior.ActivityID
	}
	taskKey := maintenanceID + "|" + taskID
	created, _ := env.Scratch[createdActivitiesKey].(map[string][]string)
	if created == nil {
		created = map[string][]string{}
		env.Scratch[createdActivitiesKey] = created
	}
	if activityID == "" {
		detail, err := env.LoadDetail(ctx, maintenanceID)
		if err != nil {
			return err
		}
		task, _, err := taskCurrent(detail, taskID)
		if err != nil {
			return err
		}
		current := idsOf(task.Get("activitys"))
		baseline := baselineIDs(item)
		batchCreated := created[taskKey]
		if !sameIDs(current, baseline) && !sameIDs(current, append(append([]string{}, baseline...), batchCreated...)) {
			var extras []string
			for _, id := range current {
				if !contains(baseline, id) && !contains(batchCreated, id) {
					extras = append(extras, id)
				}
			}
			matched, err := extraActivityMatching(task, extras, item.Proposed)
			if err != nil {
				return err
			}
			if matched == "" {
				return plainf("Conflicto en %s: la lista de actividades cambió justo antes de crear; no se envió el PATCH.", operationID)
			}
			activityID = matched
			step := base("create")
			step.Status, step.ActivityID = StepAlreadyApplied, matched
			if err := env.Progress(step); err != nil {
				return err
			}
		}
		if activityID == "" {
			if activityID, err = a.create(ctx, env, item, contract["create"], maintenanceID, taskID, current, batchCreated, created, taskKey); err != nil {
				return err
			}
		}
	}
	for _, field := range []string{"name", "reply"} {
		endpoint := contract[field]
		bodyPath := endpoint.BodyPath
		if bodyPath == "" {
			bodyPath = "reply"
		}
		body := jsvalue.EmptyObject()
		setPath(body, bodyPath, item.Proposed.Get(field))
		if env.PriorStep(operationID, field, StepCompleted) != nil {
			continue
		}
		path, err := EndpointFor(endpoint.Path, map[string]string{"maintenanceId": maintenanceID, "taskId": taskID, "activityId": activityID})
		if err != nil {
			return err
		}
		verifyPath := endpoint.VerifyPath
		if verifyPath == "" {
			verifyPath = field + "Corrected.reply"
		}
		field := field
		verify := func() (bool, error) {
			fresh, err := env.LoadDetail(ctx, maintenanceID)
			if err != nil {
				return false, err
			}
			located, err := activityCurrent(fresh, taskID, activityID)
			if err != nil {
				return false, err
			}
			return equal(getPath(located.Activity, verifyPath), item.Proposed.Get(field)), nil
		}
		step := base(field)
		step.Status, step.ActivityID = StepCompleted, activityID
		if err := env.SendVerified(ctx, path, endpoint.Method, body, endpoint.Response, verify, step); err != nil {
			return err
		}
	}
	env.Produced[operationID] = ProducedIDs{MaintenanceID: maintenanceID, TaskID: taskID, ActivityID: activityID}
	env.MarkApplied(item)
	return nil
}

// create hace el PATCH y atribuye la actividad nueva por relectura: debe aparecer exactamente
// una que no estuviera antes ni la hubiera creado otra operación del mismo lote.
func (a addActivity) create(ctx context.Context, env *Env, item *ReviewAction, create Endpoint, maintenanceID, taskID string, before, batchCreated []string, created map[string][]string, taskKey string) (string, error) {
	operationID := item.OperationIDValue
	base := AuditStep{OperationID: operationID, Action: item.Action, Step: "create", MaintenanceID: maintenanceID, TaskID: taskID}
	path, err := EndpointFor(create.Path, map[string]string{"maintenanceId": maintenanceID, "taskId": taskID})
	if err != nil {
		return "", err
	}
	_, createErr := env.Send(ctx, create.Method, path, nil, create.Response)
	detail, err := env.LoadDetail(ctx, maintenanceID)
	if err != nil {
		return "", err
	}
	task, _, err := taskCurrent(detail, taskID)
	if err != nil {
		return "", err
	}
	var newIDs []string
	for _, id := range idsOf(task.Get("activitys")) {
		if !contains(before, id) && !contains(batchCreated, id) {
			newIDs = append(newIDs, id)
		}
	}
	switch {
	case len(newIDs) == 1:
		activityID := newIDs[0]
		created[taskKey] = append(append([]string{}, batchCreated...), activityID)
		step := base
		step.ActivityID = activityID
		if err := env.completedStep(ctx, step); err != nil {
			return "", err
		}
		return activityID, nil
	case len(newIDs) == 0:
		if createErr != nil && !isAmbiguousWrite(createErr) {
			return "", createErr
		}
		message := "No se creó la actividad de " + operationID + "."
		thrown := createErr
		if createErr != nil {
			message = errMessage(createErr)
		} else {
			thrown = plain(message)
		}
		return "", abort(env.ambiguous(base, message), thrown)
	}
	env.Result.Audit.Status = AuditAmbiguous
	return "", plainf("No se pudo identificar inequívocamente la actividad creada por %s.", operationID)
}
