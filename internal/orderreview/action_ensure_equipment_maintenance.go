package orderreview

import (
	"context"

	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

// ensureEquipmentMaintenance garantiza que un equipo esté en la orden y tenga su mantenimiento
// (y produce el maintenanceId para las operaciones siguientes). Según la orden viva:
//
//	A  el equipo ya tiene mantenimiento       → 0 escrituras (alreadyApplied)
//	B  el equipo está en la orden sin él      → POST /maintenance/empty
//	C  el equipo falta en la orden            → PUT /order/{orderId} (formulario completo desde la
//	                                            lectura viva, con el equipo agregado) y luego el POST
//	D  equipo duplicado o con varios mantenimientos → bloqueado, sin escribir
//
// El PUT exige order.approved y que los campos protegidos no hayan cambiado. Una respuesta
// ambigua se concilia releyendo la orden; nunca se reintenta.
func init() {
	Register(ensureEquipment{actionInfo{name: "ensureEquipmentMaintenance", produces: ProducesMaintenance, needsOrderID: true, finalStep: "ensure", writes: 2}})
}

type ensureEquipment struct{ actionInfo }

func (e ensureEquipment) Parse(in *ParseInput) (*ReviewAction, error) {
	id := in.OperationID
	if in.MaintenanceID != "" || in.MaintenanceRef != "" || in.TaskID != "" || in.TaskRef != "" || in.ActivityID != "" || in.ActivityRef != "" {
		return nil, plainf("%s no admite referencias de mantenimiento, tarea o actividad.", id)
	}
	equipmentID := strOrEmpty(in.Item.Get("equipmentId"))
	if equipmentID == "" {
		return nil, plainf("%s requiere equipmentId.", id)
	}
	maintenance, err := record(in.Item.Get("maintenance"), id+".maintenance")
	if err != nil {
		return nil, err
	}
	user, start, end := strOrEmpty(maintenance.Get("user")), strOrEmpty(maintenance.Get("start")), strOrEmpty(maintenance.Get("end"))
	state := maintenance.Get("equipmentState")
	if user == "" || state == nil || start == "" || end == "" {
		return nil, plainf("%s.maintenance requiere user, equipmentState, start y end.", id)
	}
	observations := ""
	if raw := maintenance.Get("observations"); raw != nil {
		if observations = strOrEmpty(raw); observations == "" {
			return nil, plainf("%s.maintenance.observations debe ser texto.", id)
		}
	}
	entries := []jsvalue.Entry{
		jsvalue.E("user", jsvalue.NewString(user)), jsvalue.E("equipmentState", state),
		jsvalue.E("start", jsvalue.NewString(start)), jsvalue.E("end", jsvalue.NewString(end)),
	}
	if observations != "" {
		entries = append(entries, jsvalue.E("observations", jsvalue.NewString(observations)))
	}
	action := newAction(in, e.name)
	action.EquipmentID, action.Maintenance = equipmentID, jsvalue.Build(entries...)
	return action, nil
}

func (e ensureEquipment) Plan(ctx context.Context, env *Env, plan *Plan, item *ReviewAction) error {
	operationID := item.OperationIDValue
	orderID, err := RequireResolved(env.Review.OrderID, "orderId", operationID)
	if err != nil {
		return err
	}
	order, err := env.LiveOrder(ctx, orderID)
	if err != nil {
		return err
	}
	if err := assertOrderCode(order, env.Review.OrderCode); err != nil {
		return err
	}
	class := classifyEnsure(order, item.EquipmentID)
	switch class.status {
	case "ambiguous":
		return blocked(operationID, class.reason)
	case "alreadyApplied":
		item.SetWrites(0)
		env.Produced[operationID] = ProducedIDs{MaintenanceID: class.maintenanceID}
		plan.DoneWithStep(item, AuditStep{OperationID: operationID, Action: item.Action, Step: "ensure", Status: StepAlreadyApplied, OrderID: orderID, MaintenanceID: class.maintenanceID})
		return nil
	}
	if class.writes == 2 {
		if env.Review.OrderApproved == nil {
			return blocked(operationID, "se requiere order.approved para vincular un equipo sin sobrescribir el estado vivo")
		}
		if field := compareProtected(order, env.Review.OrderApproved); field != "" {
			return plainf("Conflicto en %s: el campo protegido %s cambió en SIYS desde la revisión.", operationID, field)
		}
	}
	item.SetWrites(class.writes)
	plan.Pend(item)
	return nil
}

func (e ensureEquipment) Apply(ctx context.Context, env *Env, item *ReviewAction) error {
	operationID := item.OperationIDValue
	orderID, err := RequireResolved(env.Review.OrderID, "orderId", operationID)
	if err != nil {
		return err
	}
	equipmentID := item.EquipmentID
	link, create := env.Contract.Actions[e.name]["linkEquipment"], env.Contract.Actions[e.name]["createMaintenance"]
	base := func(step string) AuditStep {
		return AuditStep{OperationID: operationID, Action: item.Action, Step: step, OrderID: orderID}
	}
	order, err := env.LoadOrder(ctx, orderID)
	if err != nil {
		return err
	}
	if err := assertOrderCode(order, env.Review.OrderCode); err != nil {
		return err
	}
	class := classifyEnsure(order, equipmentID)
	switch class.status {
	case "ambiguous":
		return abort(env.ambiguous(base("ensure"), class.reason), blocked(operationID, class.reason))
	case "alreadyApplied":
		env.Produced[operationID] = ProducedIDs{MaintenanceID: class.maintenanceID}
		env.MarkAlreadyApplied(item)
		step := base("ensure")
		step.Status, step.MaintenanceID = StepAlreadyApplied, class.maintenanceID
		return env.Progress(step)
	}
	if class.writes == 2 {
		fresh, err := env.LoadOrder(ctx, orderID)
		if err != nil {
			return err
		}
		if env.Review.OrderApproved == nil {
			return blocked(operationID, "se requiere order.approved para vincular un equipo nuevo")
		}
		if field := compareProtected(fresh, env.Review.OrderApproved); field != "" {
			return plainf("Conflicto en %s: el campo protegido %s cambió en SIYS antes de vincular el equipo.", operationID, field)
		}
		body, err := orderFormPutBody(fresh, equipmentID)
		if err != nil {
			return err
		}
		path, err := EndpointFor(link.Path, map[string]string{"orderId": orderID})
		if err != nil {
			return err
		}
		verify := func() (bool, error) {
			live, err := env.LoadOrder(ctx, orderID)
			if err != nil {
				return false, err
			}
			return countOf(equipmentIDsOf(live), equipmentID) == 1, nil
		}
		step := base("equipmentLink")
		step.Status = StepCompleted
		if err := env.SendVerified(ctx, path, link.Method, body, link.Response, verify, step); err != nil {
			return err
		}
	}
	if order, err = env.LoadOrder(ctx, orderID); err != nil {
		return err
	}
	linked := maintenanceIDsForEquipment(order, equipmentID)
	maintenanceID := ""
	switch {
	case len(linked) > 1:
		message := "El equipo " + equipmentID + " quedó con " + itoa(len(linked)) + " mantenimientos; no se puede atribuir."
		return abort(env.ambiguous(base("createMaintenance"), message), plain(message))
	case len(linked) == 1:
		maintenanceID = linked[0]
		step := base("createMaintenance")
		step.Status, step.MaintenanceID = StepAlreadyApplied, maintenanceID
		if err := env.Progress(step); err != nil {
			return err
		}
	default:
		var err error
		if maintenanceID, err = e.createMaintenance(ctx, env, item, orderID, create, base("createMaintenance")); err != nil {
			return err
		}
	}
	env.Produced[operationID] = ProducedIDs{MaintenanceID: maintenanceID}
	env.MarkApplied(item)
	step := base("ensure")
	step.Status, step.MaintenanceID = StepCompleted, maintenanceID
	return env.Progress(step)
}

// createMaintenance hace el POST y concilia por relectura: el equipo debe quedar con
// exactamente un mantenimiento. Un fallo definitivo (no ambiguo) sin mantenimiento es failed;
// uno ambiguo sin mantenimiento deja la auditoría ambigua.
func (e ensureEquipment) createMaintenance(ctx context.Context, env *Env, item *ReviewAction, orderID string, create Endpoint, base AuditStep) (string, error) {
	equipmentID := item.EquipmentID
	input := item.Maintenance
	entries := []jsvalue.Entry{
		jsvalue.E("equipment", jsvalue.NewString(equipmentID)), jsvalue.E("order", jsvalue.NewString(orderID)),
		jsvalue.E("preview", jsvalue.NewBool(false)),
		jsvalue.E("user", input.Get("user")), jsvalue.E("equipmentState", input.Get("equipmentState")),
		jsvalue.E("start", input.Get("start")), jsvalue.E("end", input.Get("end")),
		jsvalue.E("observations", input.Get("observations")),
	}
	path, err := EndpointFor(create.Path, map[string]string{"orderId": orderID, "equipmentId": equipmentID})
	if err != nil {
		return "", err
	}
	_, postErr := env.Send(ctx, create.Method, path, jsvalue.Build(entries...), create.Response)
	live, err := env.LoadOrder(ctx, orderID)
	if err != nil {
		return "", err
	}
	after := maintenanceIDsForEquipment(live, equipmentID)
	switch {
	case len(after) == 1:
		step := base
		step.Status, step.MaintenanceID = StepCompleted, after[0]
		if err := env.Progress(step); err != nil {
			return "", err
		}
		return after[0], nil
	case len(after) == 0:
		if postErr != nil && !isAmbiguousWrite(postErr) {
			return "", abort(env.failedStep(base, errMessage(postErr)), postErr)
		}
		message := "No se pudo confirmar el mantenimiento del equipo " + equipmentID + "."
		if postErr != nil {
			message = errMessage(postErr)
		}
		thrown := postErr
		if thrown == nil {
			thrown = plain(message)
		}
		return "", abort(env.ambiguous(base, message), thrown)
	}
	message := "El equipo " + equipmentID + " quedó con " + itoa(len(after)) + " mantenimientos; no se puede atribuir el creado."
	return "", abort(env.ambiguous(base, message), plain(message))
}
