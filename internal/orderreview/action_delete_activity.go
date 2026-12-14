package orderreview

import (
	"context"
)

// deleteActivity elimina una actividad: `DELETE /maintenance/{maintenanceId}/task/{taskId}/activity/{activityId}`
// sin cuerpo. Se confirma releyendo el mantenimiento: la actividad ya no debe existir. Una
// actividad que ya no existe (cualquier fallo al ubicarla) queda alreadyApplied.
func init() {
	Register(deleteActivity{actionInfo{name: "deleteActivity", needsMaintenance: true, finalStep: "delete", writes: 1}})
}

type deleteActivity struct{ actionInfo }

func (d deleteActivity) Parse(in *ParseInput) (*ReviewAction, error) {
	id := in.OperationID
	if in.MaintenanceID == "" && in.MaintenanceRef == "" {
		return nil, plainf("%s requiere maintenanceId o maintenanceRef.", id)
	}
	if in.TaskID == "" && in.TaskRef == "" {
		return nil, plainf("%s requiere taskId o taskRef.", id)
	}
	if in.ActivityID == "" && in.ActivityRef == "" {
		return nil, plainf("%s requiere activityId o activityRef.", id)
	}
	action := newAction(in, d.name)
	action.MaintenanceID, action.MaintenanceRef = in.MaintenanceID, in.MaintenanceRef
	action.TaskID, action.TaskRef = in.TaskID, in.TaskRef
	action.ActivityID, action.ActivityRef = in.ActivityID, in.ActivityRef
	return action, nil
}

func (d deleteActivity) Plan(ctx context.Context, env *Env, plan *Plan, item *ReviewAction) error {
	operationID := item.OperationIDValue
	targets := env.Targets(item)
	if targets.Unresolved {
		plan.Pend(item)
		return nil
	}
	maintenanceID, taskID, activityID, err := requireActivityTargets(targets, operationID)
	if err != nil {
		return err
	}
	detail, err := env.LiveDetail(ctx, maintenanceID)
	if err != nil {
		return err
	}
	if _, err := activityCurrent(detail, taskID, activityID); err != nil {
		item.SetWrites(0)
		plan.DoneWithStep(item, AuditStep{OperationID: operationID, Action: item.Action, Step: "delete", Status: StepAlreadyApplied, MaintenanceID: maintenanceID, TaskID: taskID, ActivityID: activityID})
		return nil
	}
	item.SetWrites(1)
	plan.Pend(item)
	return nil
}

// requireActivityTargets resuelve maintenanceId, taskId y activityId (en ese orden, como TypeScript).
func requireActivityTargets(targets Targets, operationID string) (maintenanceID, taskID, activityID string, err error) {
	if maintenanceID, err = RequireResolved(targets.MaintenanceID, "maintenanceId", operationID); err != nil {
		return
	}
	if taskID, err = RequireResolved(targets.TaskID, "taskId", operationID); err != nil {
		return
	}
	activityID, err = RequireResolved(targets.ActivityID, "activityId", operationID)
	return
}

func (d deleteActivity) Apply(ctx context.Context, env *Env, item *ReviewAction) error {
	operationID := item.OperationIDValue
	maintenanceID, taskID, activityID, err := requireActivityTargets(env.Targets(item), operationID)
	if err != nil {
		return err
	}
	remove := env.Contract.Actions[d.name]["delete"]
	base := AuditStep{OperationID: operationID, Action: item.Action, Step: "delete", MaintenanceID: maintenanceID, TaskID: taskID, ActivityID: activityID}
	before, err := env.LoadDetail(ctx, maintenanceID)
	if err != nil {
		return err
	}
	if _, err := activityCurrent(before, taskID, activityID); err != nil {
		item.SetWrites(0)
		env.MarkAlreadyApplied(item)
		step := base
		step.Status = StepAlreadyApplied
		return env.Progress(step)
	}
	path, err := EndpointFor(remove.Path, map[string]string{"maintenanceId": maintenanceID, "taskId": taskID, "activityId": activityID})
	if err != nil {
		return err
	}
	_, writeErr := env.Send(ctx, remove.Method, path, nil, remove.Response)
	if writeErr != nil && !isAmbiguousWrite(writeErr) {
		return abort(env.fail(base, errMessage(writeErr)), writeErr)
	}
	after, err := env.LoadDetail(ctx, maintenanceID)
	if err != nil {
		return err
	}
	if _, err := activityCurrent(after, taskID, activityID); err != nil {
		item.SetWrites(1)
		env.MarkApplied(item)
		return env.completedStep(ctx, base)
	}
	if writeErr != nil {
		return abort(env.ambiguous(base, errMessage(writeErr)), writeErr)
	}
	message := "Verificación fallida para " + operationID + ".delete: la actividad " + activityID + " sigue existiendo."
	return abort(env.fail(base, message), plain(message))
}
