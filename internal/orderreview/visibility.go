package orderreview

import (
	"context"
	"strconv"

	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

// visibility es la lógica común de setImageVisibility y setActivityVisibility: el borrador
// siempre expresa el estado deseado (`visible: true|false`) y la acción solo escribe si el
// estado vivo difiere. Cada acción tiene su archivo (action_set_*_visibility.go) y solo
// declara su nombre y si apunta a una imagen o a la actividad completa.
type visibility struct {
	name  string
	image bool // true: una imagen de la actividad (exige fileId); false: la actividad completa
}

func (v visibility) Name() string                      { return v.name }
func (v visibility) Produces() ProducedType            { return ProducesNothing }
func (v visibility) NeedsOrderID() bool                { return false }
func (v visibility) NeedsMaintenance() bool            { return true }
func (v visibility) FinalStep() string                 { return "visibility" }
func (v visibility) EstimatedWrites(*ReviewAction) int { return 1 }

// CheckContract no exige nada más: parseContract ya obliga a declarar todos los pasos de la acción.
func (v visibility) CheckContract(ActionContract) error { return nil }

func (v visibility) Parse(in *ParseInput) (*ReviewAction, error) {
	if in.ActivityID == "" && in.ActivityRef == "" {
		return nil, plainf("%s requiere activityId o activityRef.", in.OperationID)
	}
	original, err := record(in.Item.Get("original"), "original de "+in.OperationID)
	if err != nil {
		return nil, err
	}
	proposed, err := record(in.Item.Get("proposed"), "proposed de "+in.OperationID)
	if err != nil {
		return nil, err
	}
	if _, err := boolean(original.Get("visible"), in.OperationID+".original.visible"); err != nil {
		return nil, err
	}
	if _, err := boolean(proposed.Get("visible"), in.OperationID+".proposed.visible"); err != nil {
		return nil, err
	}
	fileID := strOrEmpty(in.Item.Get("fileId"))
	if v.image && fileID == "" {
		return nil, plainf("%s requiere fileId.", in.OperationID)
	}
	return &ReviewAction{
		OperationIDValue: in.OperationID, Action: v.name,
		MaintenanceID: in.BaseMaintenanceID, MaintenanceRef: in.MaintenanceRef,
		TaskID: in.TaskID, TaskRef: in.TaskRef, ActivityID: in.ActivityID, ActivityRef: in.ActivityRef,
		FileID: fileID, Original: original, Proposed: proposed,
	}, nil
}

// current es la visibilidad viva: la de la imagen (que debe pertenecer a la actividad) o la
// de la actividad (visible salvo que sea explícitamente false).
func (v visibility) current(activity *jsvalue.Value, item *ReviewAction) (bool, error) {
	if v.image {
		return imageVisible(activity, item.FileID)
	}
	visible := activity.Get("visible")
	return !(visible != nil && visible.Kind == jsvalue.Bool && !visible.B), nil
}

func (v visibility) Plan(ctx context.Context, env *Env, plan *Plan, item *ReviewAction) error {
	item.SetWrites(v.EstimatedWrites(item))
	targets := env.Targets(item)
	if targets.Unresolved {
		plan.Pend(item)
		return nil
	}
	maintenanceID, err := RequireResolved(targets.MaintenanceID, "maintenanceId", item.OperationIDValue)
	if err != nil {
		return err
	}
	taskID, err := RequireResolved(targets.TaskID, "taskId", item.OperationIDValue)
	if err != nil {
		return err
	}
	activityID, err := RequireResolved(targets.ActivityID, "activityId", item.OperationIDValue)
	if err != nil {
		return err
	}
	detail, err := env.LiveDetail(ctx, maintenanceID)
	if err != nil {
		return err
	}
	location, err := activityCurrent(detail, taskID, activityID)
	if err != nil {
		return err
	}
	desired, err := boolean(item.Proposed.Get("visible"), item.OperationIDValue+".proposed.visible")
	if err != nil {
		return err
	}
	current, err := v.current(location.Activity, item)
	if err != nil {
		return err
	}
	if current == desired {
		plan.MarkDone(item)
		return nil
	}
	original, err := boolean(item.Original.Get("visible"), item.OperationIDValue+".original.visible")
	if err != nil {
		return err
	}
	if current != original {
		return plainf("Conflicto en %s: cambió la visibilidad.", item.OperationIDValue)
	}
	plan.Pend(item)
	return nil
}

// Apply escribe una vez. La imagen usa el endpoint toggle de SIYS (el estado deseado nunca
// se expresa como «alternar»): los índices de tarea y actividad se resuelven por ID justo
// antes de escribir. La actividad completa usa un PUT con cuerpo booleano.
func (v visibility) Apply(ctx context.Context, env *Env, item *ReviewAction) error {
	targets := env.Targets(item)
	maintenanceID, err := RequireResolved(targets.MaintenanceID, "maintenanceId", item.OperationIDValue)
	if err != nil {
		return err
	}
	taskID, err := RequireResolved(targets.TaskID, "taskId", item.OperationIDValue)
	if err != nil {
		return err
	}
	activityID, err := RequireResolved(targets.ActivityID, "activityId", item.OperationIDValue)
	if err != nil {
		return err
	}
	detail, err := env.LoadDetail(ctx, maintenanceID)
	if err != nil {
		return err
	}
	located, err := activityCurrent(detail, taskID, activityID)
	if err != nil {
		return err
	}
	desired, err := boolean(item.Proposed.Get("visible"), item.OperationIDValue+".proposed.visible")
	if err != nil {
		return err
	}
	contract := env.Contract.Actions[v.name]
	verify := func() (bool, error) {
		fresh, err := env.LoadDetail(ctx, maintenanceID)
		if err != nil {
			return false, err
		}
		location, err := activityCurrent(fresh, taskID, activityID)
		if err != nil {
			return false, err
		}
		current, err := v.current(location.Activity, item)
		return current == desired, err
	}
	step := AuditStep{OperationID: item.OperationIDValue, Action: item.Action, Step: "visibility", Status: StepCompleted, MaintenanceID: maintenanceID, TaskID: taskID, ActivityID: activityID}
	if v.image {
		toggle := contract["toggle"]
		taskIndex, activityIndex := located.TaskIndex, located.ActivityIndex
		endpoint, err := EndpointFor(toggle.Path, map[string]string{
			"maintenanceId": maintenanceID, "taskId": taskID, "activityId": activityID, "fileId": item.FileID,
			"taskIndex": strconv.Itoa(taskIndex), "activityIndex": strconv.Itoa(activityIndex),
		})
		if err != nil {
			return err
		}
		step.FileID, step.TaskIndex, step.ActivityIndex = item.FileID, &taskIndex, &activityIndex
		if err := env.SendVerified(ctx, endpoint, toggle.Method, nil, toggle.Response, verify, step); err != nil {
			return err
		}
	} else {
		update := contract["update"]
		bodyPath := update.BodyPath
		if bodyPath == "" {
			bodyPath = "visible"
		}
		body := jsvalue.EmptyObject()
		setPath(body, bodyPath, jsvalue.NewBool(desired))
		endpoint, err := EndpointFor(update.Path, map[string]string{"maintenanceId": maintenanceID, "taskId": taskID, "activityId": activityID})
		if err != nil {
			return err
		}
		if err := env.SendVerified(ctx, endpoint, update.Method, body, update.Response, verify, step); err != nil {
			return err
		}
	}
	env.MarkApplied(item)
	return nil
}
