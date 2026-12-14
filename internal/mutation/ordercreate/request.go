package ordercreate

import (
	"fmt"

	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

var (
	rootKeys     = keySet("schemaVersion", "status", "mode", "customerId", "customerName", "subsidiaryId", "subsidiaryName", "orderTypeId", "orderTypeName", "material", "observations", "equipmentIds", "equipmentNames", "schedule", "timeZone", "allowNoEquipment")
	scheduleKeys = keySet("startLocal", "endLocal", "technicianId", "technicianName")
	// forbiddenKeys son campos derivados de planes que esta versión no admite.
	forbiddenKeys = []string{"plan", "period", "tasks", "created_by", "createdBy", "code", "state", "users", "dates"}
)

func keySet(keys ...string) map[string]bool {
	out := make(map[string]bool, len(keys))
	for _, key := range keys {
		out[key] = true
	}
	return out
}

func has(value *jsvalue.Value, key string) bool {
	_, ok := value.Vals[key]
	return ok
}

// exclusiveString replica exclusiveString(): exactamente uno de idKey o nameKey.
func exclusiveString(input *jsvalue.Value, idKey, nameKey, label string) (id, name string, err error) {
	hasID, hasName := has(input, idKey), has(input, nameKey)
	if hasID && hasName {
		return "", "", usagef("%s no puede especificarse simultaneamente con %s y %s.", label, idKey, nameKey)
	}
	if !hasID && !hasName {
		return "", "", usagef("%s requiere %s o %s.", label, idKey, nameKey)
	}
	if hasID {
		id, err = requiredString(input.Vals[idKey], idKey)
		return id, "", err
	}
	name, err = requiredString(input.Vals[nameKey], nameKey)
	return "", name, err
}

func stringArray(value *jsvalue.Value, label string) ([]string, error) {
	if value == nil || value.Kind != jsvalue.Array {
		return nil, usagef("%s debe ser una lista.", label)
	}
	out := make([]string, 0, len(value.Arr))
	for i, item := range value.Arr {
		text, err := requiredString(item, fmt.Sprintf("%s[%d]", label, i))
		if err != nil {
			return nil, err
		}
		out = append(out, text)
	}
	return out, nil
}

// exclusiveStringArray replica exclusiveStringArray(): equipmentIds o equipmentNames.
func exclusiveStringArray(input *jsvalue.Value, idsKey, namesKey, label string) (ids, names *[]string, err error) {
	hasIDs, hasNames := has(input, idsKey), has(input, namesKey)
	if hasIDs && hasNames {
		return nil, nil, usagef("%s no puede especificarse simultaneamente con %s y %s.", label, idsKey, namesKey)
	}
	if !hasIDs && !hasNames {
		return nil, nil, usagef("%s debe especificarse con %s o %s.", label, idsKey, namesKey)
	}
	if hasIDs {
		list, err := stringArray(input.Vals[idsKey], idsKey)
		if err != nil {
			return nil, nil, err
		}
		for i, value := range list {
			for _, earlier := range list[:i] {
				if earlier == value {
					return nil, nil, usagef("%s contiene el ID duplicado %s.", idsKey, value)
				}
			}
		}
		return &list, nil, nil
	}
	list, err := stringArray(input.Vals[namesKey], namesKey)
	if err != nil {
		return nil, nil, err
	}
	seen := map[string]bool{}
	for _, name := range list {
		normalized := normalizeEquipmentName(name)
		if normalized == "" {
			return nil, nil, usagef("%s contiene un nombre vacio.", namesKey)
		}
		if seen[normalized] {
			return nil, nil, usagef("%s contiene el nombre duplicado %q despues de normalizar.", namesKey, name)
		}
		seen[normalized] = true
	}
	return nil, &list, nil
}

// ParseRequest valida la solicitud como parseRequest de TypeScript. Los mensajes son los
// mismos; la categoría es siempre de uso.
func ParseRequest(root *jsvalue.Value) (Request, error) {
	input, err := record(root, "La solicitud")
	if err != nil {
		return Request{}, err
	}
	if err := exactKeys(input, rootKeys, "La solicitud"); err != nil {
		return Request{}, err
	}
	for _, key := range forbiddenKeys {
		if has(input, key) {
			return Request{}, usagef("La solicitud no admite %s; esta version solo crea ordenes manuales.", key)
		}
	}
	str := func(key string) (string, bool) {
		v := input.Vals[key]
		if v == nil || v.Kind != jsvalue.String {
			return "", false
		}
		return v.Str, true
	}
	if v, ok := str("schemaVersion"); !ok || v != schemaVersion {
		return Request{}, usagef(`schemaVersion debe ser "1.0".`)
	}
	status, ok := str("status")
	if !ok || (status != "draft" && status != "approved") {
		return Request{}, usagef(`status debe ser "draft" o "approved".`)
	}
	if v, ok := str("mode"); !ok || v != "manual" {
		return Request{}, usagef(`mode debe ser "manual"; la creacion desde planes esta excluida.`)
	}
	if v, ok := str("timeZone"); !ok || v != "America/Bogota" {
		return Request{}, usagef(`timeZone debe ser "America/Bogota" en esta version.`)
	}
	allowNoEquipment := false
	if flag, present := input.Vals["allowNoEquipment"]; present {
		if flag.Kind != jsvalue.Bool || !flag.B {
			return Request{}, usagef("allowNoEquipment solo admite true como excepcion explicita.")
		}
		allowNoEquipment = true
	}

	req := Request{SchemaVersion: schemaVersion, Status: status, Mode: "manual", TimeZone: "America/Bogota", AllowNoEquip: allowNoEquipment}
	if req.CustomerID, req.CustomerName, err = exclusiveString(input, "customerId", "customerName", "El cliente"); err != nil {
		return Request{}, err
	}
	if req.SubsidiaryID, req.SubsidiaryName, err = exclusiveString(input, "subsidiaryId", "subsidiaryName", "La sede"); err != nil {
		return Request{}, err
	}
	if req.OrderTypeID, req.OrderTypeName, err = exclusiveString(input, "orderTypeId", "orderTypeName", "El tipo de orden"); err != nil {
		return Request{}, err
	}
	if req.EquipmentIDs, req.EquipmentNames, err = exclusiveStringArray(input, "equipmentIds", "equipmentNames", "Los equipos"); err != nil {
		return Request{}, err
	}
	equipmentCount := 0
	switch {
	case req.EquipmentIDs != nil:
		equipmentCount = len(*req.EquipmentIDs)
	case req.EquipmentNames != nil:
		equipmentCount = len(*req.EquipmentNames)
	}
	if equipmentCount == 0 && !allowNoEquipment {
		return Request{}, usagef("equipmentIds o equipmentNames requiere al menos un equipo; usa allowNoEquipment: true solo para una excepcion justificada.")
	}
	if req.Schedule, err = parseSchedule(input.Vals["schedule"]); err != nil {
		return Request{}, err
	}
	if err := rejectOverlaps(req.Schedule); err != nil {
		return Request{}, err
	}
	if req.Material, err = requiredString(input.Vals["material"], "material"); err != nil {
		return Request{}, err
	}
	if req.Observations, err = requiredString(input.Vals["observations"], "observations"); err != nil {
		return Request{}, err
	}
	return req, nil
}

func parseSchedule(value *jsvalue.Value) ([]ScheduleInput, error) {
	if value == nil || value.Kind != jsvalue.Array || len(value.Arr) == 0 {
		return nil, usagef("schedule requiere al menos una asignacion.")
	}
	out := make([]ScheduleInput, 0, len(value.Arr))
	for i, item := range value.Arr {
		label := fmt.Sprintf("schedule[%d]", i)
		row, err := record(item, label)
		if err != nil {
			return nil, err
		}
		if err := exactKeys(row, scheduleKeys, label); err != nil {
			return nil, err
		}
		startText, err := requiredString(row.Vals["startLocal"], label+".startLocal")
		if err != nil {
			return nil, err
		}
		start, err := parseLocal(startText, label+".startLocal")
		if err != nil {
			return nil, err
		}
		endText, err := requiredString(row.Vals["endLocal"], label+".endLocal")
		if err != nil {
			return nil, err
		}
		end, err := parseLocal(endText, label+".endLocal")
		if err != nil {
			return nil, err
		}
		if start.UTC.After(end.UTC) {
			return nil, usagef("%s no puede terminar antes de iniciar.", label)
		}
		id, name, err := exclusiveString(row, "technicianId", "technicianName", fmt.Sprintf("El tecnico de %s", label))
		if err != nil {
			return nil, err
		}
		out = append(out, ScheduleInput{StartLocal: start.Local, EndLocal: end.Local, TechnicianID: id, TechnicianName: name})
	}
	return out, nil
}

func scheduleTechnicianKey(row ScheduleInput) string {
	if row.TechnicianID != "" {
		return "id:" + row.TechnicianID
	}
	return "name:" + normalizeName(row.TechnicianName)
}

// rejectOverlaps rechaza franjas solapadas del mismo técnico (por ID o por nombre).
func rejectOverlaps(schedule []ScheduleInput) error {
	for left := range schedule {
		a := schedule[left]
		aStart, _ := parseLocal(a.StartLocal, "")
		aEnd, _ := parseLocal(a.EndLocal, "")
		for right := left + 1; right < len(schedule); right++ {
			b := schedule[right]
			if scheduleTechnicianKey(a) != scheduleTechnicianKey(b) {
				continue
			}
			bStart, _ := parseLocal(b.StartLocal, "")
			bEnd, _ := parseLocal(b.EndLocal, "")
			if aStart.UTC.Before(bEnd.UTC) && bStart.UTC.Before(aEnd.UTC) {
				return usagef("schedule[%d] y schedule[%d] se solapan para el mismo tecnico.", left, right)
			}
		}
	}
	return nil
}
