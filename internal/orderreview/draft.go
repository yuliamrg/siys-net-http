package orderreview

import (
	"regexp"

	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

// Review es el borrador aprobado ya validado: la orden y los ítems del lote en el orden del archivo.
type Review struct {
	SchemaVersion string
	OrderCode     string
	OrderID       string
	// OrderApproved es order.approved (nil si el borrador no lo declara).
	OrderApproved *jsvalue.Value
	Items         []WorkItem
}

var (
	orderCodePattern   = regexp.MustCompile(`^\d+$`)
	operationIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{2,79}$`)
)

// parseReview replica parseReview(): valida el borrador completo antes de cualquier lectura remota.
func parseReview(value *jsvalue.Value, requireApproved bool) (*Review, error) {
	version := ""
	if v := value.Get("schemaVersion"); v != nil && v.Kind == jsvalue.String {
		version = v.Str
	}
	if !isSupportedSchema(version) {
		return nil, plain(`El borrador debe usar schemaVersion "1.0", "1.1", "1.2" o "1.3".`)
	}
	status := value.Get("status")
	if requireApproved && !(status != nil && status.Kind == jsvalue.String && status.Str == "approved") {
		return nil, plain(`Para escribir, el JSON debe tener status "approved" tras la revisión del coordinador.`)
	}
	if s := status.ToString(); s != "draft" && s != "approved" {
		return nil, plain("El estado del borrador debe ser draft o approved.")
	}
	order, err := record(value.Get("order"), "order del borrador")
	if err != nil {
		return nil, err
	}
	orderCode, ok := str(order.Get("code"))
	if !ok || !orderCodePattern.MatchString(orderCode) {
		return nil, plain("El borrador no tiene un código de orden válido.")
	}
	review := &Review{SchemaVersion: version, OrderCode: orderCode, OrderID: strOrEmpty(order.Get("orderId"))}
	if approved := order.Get("approved"); approved != nil {
		if review.OrderApproved, err = record(approved, "order.approved"); err != nil {
			return nil, err
		}
	}
	reviews := value.Get("reviews")
	if reviews == nil || reviews.Kind != jsvalue.Array || len(reviews.Arr) == 0 {
		return nil, plain("El borrador no contiene revisiones.")
	}
	ids := map[string]bool{}
	produced := map[string]ProducedType{}
	needsOrderID := false
	for _, raw := range reviews.Arr {
		item, err := record(raw, "revisión")
		if err != nil {
			return nil, err
		}
		maintenanceID := strOrEmpty(item.Get("maintenanceId"))
		if maintenanceID == "" && !supportsRefs(version) {
			return nil, plain("Una revisión no tiene maintenanceId.")
		}
		changes, err := changesFromReview(item, maintenanceID, version)
		if err != nil {
			return nil, err
		}
		for _, change := range changes {
			review.Items = append(review.Items, change)
		}
		operations := item.Get("operations")
		if version == Schema10 && operations != nil {
			return nil, plain(`reviews[].operations requiere schemaVersion "1.1".`)
		}
		if operations == nil || operations.Kind != jsvalue.Array {
			continue
		}
		for _, operation := range operations.Arr {
			parsed, action, err := parseOperation(operation, maintenanceID, version, produced)
			if err != nil {
				return nil, err
			}
			if ids[parsed.OperationIDValue] {
				return nil, plainf("operationId duplicado: %s.", parsed.OperationIDValue)
			}
			ids[parsed.OperationIDValue] = true
			if action.NeedsOrderID() {
				needsOrderID = true
			}
			if produces := action.Produces(); produces != ProducesNothing {
				produced[parsed.OperationIDValue] = produces
			}
			review.Items = append(review.Items, parsed)
		}
	}
	if err := validateBatch(review.Items); err != nil {
		return nil, err
	}
	if needsOrderID && review.OrderID == "" {
		return nil, plain("Las acciones de orden (ensureEquipmentMaintenance, startOrder, finalizeOrder, closeOrder, updateOrder, cancelOrder, reopenOrder) exigen order.orderId inequívoco; no se selecciona una orden solo por code.")
	}
	return review, nil
}

// parseOperation replica la parte común de actionFromValue(): identidad, versión, IDs y
// referencias hacia atrás. La forma específica la valida la acción registrada.
func parseOperation(raw *jsvalue.Value, reviewMaintenanceID, schemaVersion string, produced map[string]ProducedType) (*ReviewAction, Action, error) {
	item, err := record(raw, "operación propuesta")
	if err != nil {
		return nil, nil, err
	}
	operationID := strOrEmpty(item.Get("operationId"))
	actionName := strOrEmpty(item.Get("action"))
	if operationID == "" || !operationIDPattern.MatchString(operationID) {
		return nil, nil, plain("Cada operación requiere operationId único (3-80 caracteres).")
	}
	spec, known := specOf(actionName)
	if actionName == "" || !known {
		return nil, nil, plainf("Operación %s inválida.", operationID)
	}
	refs := supportsRefs(schemaVersion)
	if !refs && spec.Since == Schema12 {
		return nil, nil, plainf(`La acción %s requiere schemaVersion "1.2"; no se reinterpreta un borrador anterior.`, actionName)
	}
	if actionName == "closeOrder" && schemaVersion != Schema13 {
		return nil, nil, plainf(`La acción %s requiere schemaVersion "1.3"; no se reinterpreta un borrador anterior.`, actionName)
	}
	action, implemented := actions[actionName]
	if !implemented {
		// Acción del catálogo que esta CLI todavía no porta: falla cerrado, antes de cualquier
		// HTTP y con el mismo error que TypeScript da a una acción desconocida.
		return nil, nil, plainf("Operación %s inválida.", operationID)
	}
	in := &ParseInput{Item: item, OperationID: operationID, SchemaVersion: schemaVersion}
	if in.MaintenanceRef, err = refValue(item, "maintenanceRef", operationID); err != nil {
		return nil, nil, err
	}
	if in.TaskRef, err = refValue(item, "taskRef", operationID); err != nil {
		return nil, nil, err
	}
	if in.ActivityRef, err = refValue(item, "activityRef", operationID); err != nil {
		return nil, nil, err
	}
	in.MaintenanceID = strOrEmpty(item.Get("maintenanceId"))
	in.TaskID = strOrEmpty(item.Get("taskId"))
	in.ActivityID = strOrEmpty(item.Get("activityId"))
	if !refs && (in.MaintenanceRef != "" || in.TaskRef != "" || in.ActivityRef != "") {
		return nil, nil, plainf(`La operación %s usa referencias operationId, que requieren schemaVersion "1.2".`, operationID)
	}
	for _, pair := range [][3]string{{"maintenance", in.MaintenanceID, in.MaintenanceRef}, {"task", in.TaskID, in.TaskRef}, {"activity", in.ActivityID, in.ActivityRef}} {
		if pair[1] != "" && pair[2] != "" {
			return nil, nil, plainf("La operación %s no puede declarar %sId y %sRef a la vez.", operationID, pair[0], pair[0])
		}
	}
	for _, ref := range []struct {
		name string
		kind ProducedType
	}{{in.MaintenanceRef, ProducesMaintenance}, {in.TaskRef, ProducesTask}, {in.ActivityRef, ProducesActivity}} {
		if ref.name == "" {
			continue
		}
		target, found := produced[ref.name]
		if !found {
			return nil, nil, plainf("La operación %s referencia %s, que no aparece antes en el archivo.", operationID, ref.name)
		}
		if target != ref.kind {
			return nil, nil, plainf("La operación %s usa %sRef hacia una operación que produce %s.", operationID, ref.kind, target)
		}
	}
	in.BaseMaintenanceID = in.MaintenanceID
	if in.MaintenanceID == "" && in.MaintenanceRef == "" && action.NeedsMaintenance() {
		if refs {
			return nil, nil, plainf("La operación %s debe declarar maintenanceId o maintenanceRef.", operationID)
		}
		in.BaseMaintenanceID = reviewMaintenanceID
	}
	parsed, err := action.Parse(in)
	if err != nil {
		return nil, nil, err
	}
	return parsed, action, nil
}

// refValue replica refValue(): un operationId no vacío, o ausente.
func refValue(item *jsvalue.Value, key, operationID string) (string, error) {
	value := item.Get(key)
	if value == nil {
		return "", nil
	}
	s, ok := str(value)
	if !ok {
		return "", plainf("%s.%s debe ser un operationId no vacío.", operationID, key)
	}
	return s, nil
}

// parseStringList replica parseStringList(): una lista de IDs no vacíos.
func parseStringList(value *jsvalue.Value, label string) ([]string, error) {
	if value == nil || value.Kind != jsvalue.Array {
		return nil, plainf("%s debe ser una lista de IDs.", label)
	}
	out := make([]string, 0, len(value.Arr))
	for _, item := range value.Arr {
		s, ok := str(item)
		if !ok {
			return nil, plainf("%s debe ser una lista de IDs.", label)
		}
		out = append(out, s)
	}
	return out, nil
}
