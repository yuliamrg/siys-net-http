package orderreview

import (
	"context"

	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

// removeFile quita una foto de una actividad: `PATCH /maintenance/remove-file` con
// `{maintenance, activity, task, file}`. Se confirma releyendo el mantenimiento: el archivo ya
// no debe estar en la actividad. Una foto que ya no está queda alreadyApplied.
func init() {
	Register(removeFile{actionInfo{name: "removeFile", needsMaintenance: true, finalStep: "remove", writes: 1}})
}

type removeFile struct{ actionInfo }

func (r removeFile) Parse(in *ParseInput) (*ReviewAction, error) {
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
	fileID := strOrEmpty(in.Item.Get("fileId"))
	if fileID == "" {
		return nil, plainf("%s requiere fileId.", id)
	}
	action := newAction(in, r.name)
	action.MaintenanceID, action.MaintenanceRef = in.MaintenanceID, in.MaintenanceRef
	action.TaskID, action.TaskRef = in.TaskID, in.TaskRef
	action.ActivityID, action.ActivityRef = in.ActivityID, in.ActivityRef
	action.FileID = fileID
	return action, nil
}

func (r removeFile) Plan(ctx context.Context, env *Env, plan *Plan, item *ReviewAction) error {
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
	located, err := activityCurrent(detail, taskID, activityID)
	if err != nil {
		return err
	}
	if !contains(idsOf(located.Activity.Get("file")), item.FileID) {
		item.SetWrites(0)
		plan.DoneWithStep(item, AuditStep{OperationID: operationID, Action: item.Action, Step: "remove", Status: StepAlreadyApplied, MaintenanceID: maintenanceID, TaskID: taskID, ActivityID: activityID, FileID: item.FileID})
		return nil
	}
	item.SetWrites(1)
	plan.Pend(item)
	return nil
}

func (r removeFile) Apply(ctx context.Context, env *Env, item *ReviewAction) error {
	operationID := item.OperationIDValue
	maintenanceID, taskID, activityID, err := requireActivityTargets(env.Targets(item), operationID)
	if err != nil {
		return err
	}
	remove := env.Contract.Actions[r.name]["remove"]
	base := AuditStep{OperationID: operationID, Action: item.Action, Step: "remove", MaintenanceID: maintenanceID, TaskID: taskID, ActivityID: activityID, FileID: item.FileID}
	before, err := env.LoadDetail(ctx, maintenanceID)
	if err != nil {
		return err
	}
	located, err := activityCurrent(before, taskID, activityID)
	if err != nil {
		return err
	}
	if !contains(idsOf(located.Activity.Get("file")), item.FileID) {
		item.SetWrites(0)
		env.MarkAlreadyApplied(item)
		step := base
		step.Status = StepAlreadyApplied
		return env.Progress(step)
	}
	body := jsvalue.Build(
		jsvalue.E("maintenance", jsvalue.NewString(maintenanceID)),
		jsvalue.E("activity", jsvalue.NewString(activityID)),
		jsvalue.E("task", jsvalue.NewString(taskID)),
		jsvalue.E("file", jsvalue.NewString(item.FileID)),
	)
	_, writeErr := env.Send(ctx, remove.Method, remove.Path, body, remove.Response)
	if writeErr != nil && !isAmbiguousWrite(writeErr) {
		return abort(env.fail(base, errMessage(writeErr)), writeErr)
	}
	after, err := env.LoadDetail(ctx, maintenanceID)
	if err != nil {
		return err
	}
	afterLocation, err := activityCurrent(after, taskID, activityID)
	if err != nil {
		return err
	}
	if !contains(idsOf(afterLocation.Activity.Get("file")), item.FileID) {
		item.SetWrites(1)
		env.MarkApplied(item)
		return env.completedStep(ctx, base)
	}
	if writeErr != nil {
		return abort(env.ambiguous(base, errMessage(writeErr)), writeErr)
	}
	message := "Verificación fallida para " + operationID + ".remove: el archivo " + item.FileID + " sigue asociado."
	return abort(env.fail(base, message), plain(message))
}
