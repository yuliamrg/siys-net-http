package orderreview

import (
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

// Este archivo reúne las funciones de src/order-review.ts que leen y arman la orden (no el
// mantenimiento): código, estado, equipos, mantenimientos asociados y el cuerpo del PUT de la
// orden. Las usan varias acciones (ensureEquipmentMaintenance, updateOrder, las transiciones
// de estado, cancelOrder, deleteMaintenance...).

var digitsOnly = regexp.MustCompile(`^\d+$`)

// textOr replica `String(value ?? fallback)`: null y undefined usan el texto de respaldo.
func textOr(value *jsvalue.Value, fallback string) string {
	if value == nil || value.Kind == jsvalue.Null {
		return fallback
	}
	return value.ToString()
}

// isTrue replica `value === true`.
func isTrue(value *jsvalue.Value) bool { return value != nil && value.Kind == jsvalue.Bool && value.B }

// normalizeCode replica normalizeCode(): solo un entero no negativo o una cadena de dígitos;
// el resultado no lleva ceros a la izquierda.
func normalizeCode(value *jsvalue.Value) (string, bool) {
	text := ""
	if value != nil {
		switch value.Kind {
		case jsvalue.Number:
			if !math.IsNaN(value.Num) && !math.IsInf(value.Num, 0) && value.Num == math.Trunc(value.Num) && value.Num >= 0 {
				text = jsvalue.FormatNumber(value.Num)
			}
		case jsvalue.String:
			if digitsOnly.MatchString(value.Str) {
				text = value.Str
			}
		}
	}
	if text == "" || !digitsOnly.MatchString(text) {
		return "", false
	}
	trimmed := strings.TrimLeft(text, "0")
	if trimmed == "" {
		trimmed = "0"
	}
	return trimmed, true
}

// assertOrderCode replica assertOrderCode(): el ID de orden debe corresponder al código del borrador.
func assertOrderCode(order *jsvalue.Value, code string) error {
	actual, okActual := normalizeCode(order.Get("code"))
	expected, okExpected := normalizeCode(jsvalue.NewString(code))
	if !okActual || !okExpected || actual != expected {
		return plainf("Conflicto: el ID de orden corresponde a %s, no a %s.", textOr(order.Get("code"), "(sin código)"), code)
	}
	return nil
}

func equipmentIDsOf(order *jsvalue.Value) []string { return idsOf(order.Get("equipments")) }

func countOf(list []string, value string) int {
	n := 0
	for _, item := range list {
		if item == value {
			n++
		}
	}
	return n
}

// maintenanceLink es una entrada de order.maintenances con su mantenimiento y su equipo.
type maintenanceLink struct{ maintenanceID, equipmentID string }

// maintenanceLinksOf replica maintenanceLinksOf().
func maintenanceLinksOf(order *jsvalue.Value) []maintenanceLink {
	var out []maintenanceLink
	links := order.Get("maintenances")
	if links == nil || links.Kind != jsvalue.Array {
		return out
	}
	for _, raw := range links.Arr {
		if raw == nil || raw.Kind != jsvalue.Object {
			continue
		}
		maintenanceID := idOf(raw.Get("maintenance"))
		if maintenanceID == "" {
			maintenanceID = idOf(raw.Get("maintenanceId"))
		}
		if maintenanceID != "" {
			out = append(out, maintenanceLink{maintenanceID: maintenanceID, equipmentID: idOf(raw.Get("equipment"))})
		}
	}
	return out
}

func isLinked(order *jsvalue.Value, maintenanceID string) bool {
	for _, link := range maintenanceLinksOf(order) {
		if link.maintenanceID == maintenanceID {
			return true
		}
	}
	return false
}

// maintenanceIDsForEquipment replica maintenanceIdsForEquipment(): los mantenimientos distintos del equipo.
func maintenanceIDsForEquipment(order *jsvalue.Value, equipmentID string) []string {
	var out []string
	for _, link := range maintenanceLinksOf(order) {
		if link.equipmentID == equipmentID && !contains(out, link.maintenanceID) {
			out = append(out, link.maintenanceID)
		}
	}
	return out
}

// ensureClass es el resultado de classifyEnsure().
type ensureClass struct {
	status        string // alreadyApplied, pending o ambiguous
	maintenanceID string
	writes        int
	reason        string
}

func classifyEnsure(order *jsvalue.Value, equipmentID string) ensureClass {
	listed := countOf(equipmentIDsOf(order), equipmentID)
	maintenanceIDs := maintenanceIDsForEquipment(order, equipmentID)
	switch {
	case listed > 1:
		return ensureClass{status: "ambiguous", reason: "el equipo " + equipmentID + " aparece " + strconv.Itoa(listed) + " veces en la orden"}
	case len(maintenanceIDs) > 1:
		return ensureClass{status: "ambiguous", reason: "el equipo " + equipmentID + " tiene " + strconv.Itoa(len(maintenanceIDs)) + " mantenimientos asociados"}
	case listed >= 1 && len(maintenanceIDs) == 1, listed == 0 && len(maintenanceIDs) == 1:
		return ensureClass{status: "alreadyApplied", maintenanceID: maintenanceIDs[0]}
	case listed >= 1:
		return ensureClass{status: "pending", writes: 1}
	}
	return ensureClass{status: "pending", writes: 2}
}

// protectedOrderFields son los campos de la orden que ensureEquipmentMaintenance no puede
// sobrescribir al vincular un equipo, en el orden de comparación de TypeScript.
var protectedOrderFields = []string{"customer", "subsidiary", "type", "material", "observations", "users", "dates", "equipments"}

// compareProtected replica compareProtected(): el primer campo aprobado que difiere del vivo.
func compareProtected(order, approved *jsvalue.Value) string {
	for _, field := range protectedOrderFields {
		value := approved.Get(field)
		if value == nil {
			continue
		}
		if !equalFieldValue(order.Get(field), value) {
			return field
		}
	}
	return ""
}

// --- Cuerpo del PUT de la orden ---

func requiredOrderID(value *jsvalue.Value, field string) (string, error) {
	id := idOf(value)
	if id == "" {
		return "", plainf("No se puede preparar el PUT de la orden: %s no contiene un ID inequívoco en la lectura viva.", field)
	}
	return id, nil
}

func requiredOrderIDs(value *jsvalue.Value, field string) ([]string, error) {
	if value == nil || value.Kind != jsvalue.Array {
		return nil, plainf("No se puede preparar el PUT de la orden: %s no es una lista en la lectura viva.", field)
	}
	out := make([]string, 0, len(value.Arr))
	for index, item := range value.Arr {
		id, err := requiredOrderID(item, field+"["+strconv.Itoa(index)+"]")
		if err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, nil
}

// orderUserIDs replica orderUserIds(): los usuarios son una lista de IDs o un único ID.
func orderUserIDs(order *jsvalue.Value) ([]string, error) {
	value := order.Get("users")
	if value != nil && value.Kind == jsvalue.Array {
		return requiredOrderIDs(value, "users")
	}
	if id := idOf(value); id != "" {
		return []string{id}, nil
	}
	return []string{}, nil
}

func requiredLiveOrderField(order *jsvalue.Value, field string) (*jsvalue.Value, error) {
	value := order.Get(field)
	if value == nil {
		return nil, plainf("No se puede preparar el PUT de la orden: falta %s en la lectura viva.", field)
	}
	return value, nil
}

// normalizeSchedule replica el cuerpo de liveOrderDatesForPut y normalizedProposedDates: copia
// superficial del objeto con `user` y `users` reducidos a IDs.
func normalizeSchedule(schedule *jsvalue.Value, index int) (*jsvalue.Value, error) {
	normalized := jsvalue.EmptyObject()
	schedule.Spread(normalized)
	label := "dates[" + strconv.Itoa(index) + "]"
	if user := schedule.Get("user"); user != nil {
		id, err := requiredOrderID(user, label+".user")
		if err != nil {
			return nil, err
		}
		normalized.Set("user", jsvalue.NewString(id))
	}
	if users := schedule.Get("users"); users != nil {
		ids, err := requiredOrderIDs(users, label+".users")
		if err != nil {
			return nil, err
		}
		normalized.Set("users", jsvalue.Strings(ids))
	}
	return normalized, nil
}

// liveOrderDatesForPut replica liveOrderDatesForPut(): las fechas vivas listas para el PUT.
func liveOrderDatesForPut(value *jsvalue.Value) (*jsvalue.Value, error) {
	if value == nil || value.Kind != jsvalue.Array {
		return nil, plain("No se puede preparar el PUT de la orden: dates no es una lista en la lectura viva.")
	}
	out := make([]*jsvalue.Value, len(value.Arr))
	for index, entry := range value.Arr {
		if entry == nil || entry.Kind != jsvalue.Object {
			out[index] = entry
			continue
		}
		normalized, err := normalizeSchedule(entry, index)
		if err != nil {
			return nil, err
		}
		out[index] = normalized
	}
	return jsvalue.NewArray(out...), nil
}

// normalizedProposedDates replica normalizedProposedDates(): las fechas propuestas, que deben ser objetos.
func normalizedProposedDates(value *jsvalue.Value) (*jsvalue.Value, error) {
	if value == nil || value.Kind != jsvalue.Array {
		return nil, plain("No se puede preparar el PUT de la orden: dates propuesto no es una lista.")
	}
	out := make([]*jsvalue.Value, len(value.Arr))
	for index, entry := range value.Arr {
		if entry == nil || entry.Kind != jsvalue.Object {
			return nil, plainf("No se puede preparar el PUT de la orden: dates[%d] no es un objeto.", index)
		}
		normalized, err := normalizeSchedule(entry, index)
		if err != nil {
			return nil, err
		}
		out[index] = normalized
	}
	return jsvalue.NewArray(out...), nil
}

// orderFormPutBody replica orderFormPutBody(): el formulario completo de la orden desde la
// lectura viva, con el equipo agregado una sola vez.
func orderFormPutBody(order *jsvalue.Value, equipmentID string) (*jsvalue.Value, error) {
	equipments, err := requiredOrderIDs(order.Get("equipments"), "equipments")
	if err != nil {
		return nil, err
	}
	existing := countOf(equipments, equipmentID)
	if existing > 1 {
		return nil, plainf("No se puede preparar el PUT de la orden: equipmentId %s aparece más de una vez en la lectura viva.", equipmentID)
	}
	if existing == 0 {
		equipments = append(equipments, equipmentID)
	}
	return orderFormBody(order, nil, equipments)
}

// orderFormBody arma el cuerpo en el orden de TypeScript (type, customer, subsidiary, material,
// observations, users, dates, equipments); cada campo evalúa en ese orden, así que el primer
// error es el mismo. Los campos de proposed (si hay) reemplazan a los vivos.
func orderFormBody(order, proposed *jsvalue.Value, equipments []string) (*jsvalue.Value, error) {
	typeID, err := requiredOrderID(order.Get("type"), "type")
	if err != nil {
		return nil, err
	}
	customer, err := requiredOrderID(order.Get("customer"), "customer")
	if err != nil {
		return nil, err
	}
	subsidiary, err := requiredOrderID(order.Get("subsidiary"), "subsidiary")
	if err != nil {
		return nil, err
	}
	text := func(field string) (*jsvalue.Value, error) {
		if proposed != nil {
			if value := proposed.Get(field); value != nil {
				return jsvalue.NewString(value.ToString()), nil
			}
		}
		return requiredLiveOrderField(order, field)
	}
	material, err := text("material")
	if err != nil {
		return nil, err
	}
	observations, err := text("observations")
	if err != nil {
		return nil, err
	}
	var users *jsvalue.Value
	if proposed != nil && proposed.Get("users") != nil {
		list, err := parseStringList(proposed.Get("users"), "proposed.users")
		if err != nil {
			return nil, err
		}
		users = jsvalue.Strings(list)
	} else {
		list, err := orderUserIDs(order)
		if err != nil {
			return nil, err
		}
		users = jsvalue.Strings(list)
	}
	var dates *jsvalue.Value
	if proposed != nil && proposed.Get("dates") != nil {
		dates, err = normalizedProposedDates(proposed.Get("dates"))
	} else {
		dates, err = liveOrderDatesForPut(order.Get("dates"))
	}
	if err != nil {
		return nil, err
	}
	return jsvalue.Build(
		jsvalue.E("type", jsvalue.NewString(typeID)),
		jsvalue.E("customer", jsvalue.NewString(customer)),
		jsvalue.E("subsidiary", jsvalue.NewString(subsidiary)),
		jsvalue.E("material", material),
		jsvalue.E("observations", observations),
		jsvalue.E("users", users),
		jsvalue.E("dates", dates),
		jsvalue.E("equipments", jsvalue.Strings(equipments)),
	), nil
}

// orderFormPutBodyForUpdate replica orderFormPutBodyForUpdate(): el formulario de updateOrder.
// No agrega equipos (para eso está ensureEquipmentMaintenance) ni quita uno con mantenimiento.
func orderFormPutBodyForUpdate(order, proposed *jsvalue.Value) (*jsvalue.Value, error) {
	current, err := requiredOrderIDs(order.Get("equipments"), "equipments")
	if err != nil {
		return nil, err
	}
	equipments := current
	if list := proposed.Get("equipments"); list != nil {
		next, err := parseStringList(list, "proposed.equipments")
		if err != nil {
			return nil, err
		}
		for _, id := range next {
			if !contains(current, id) {
				return nil, plainf("updateOrder no agrega equipos (%s); usar ensureEquipmentMaintenance.", id)
			}
		}
		for _, id := range current {
			if !contains(next, id) && len(maintenanceIDsForEquipment(order, id)) > 0 {
				return nil, plainf("No se puede quitar el equipo %s: tiene mantenimiento asociado.", id)
			}
		}
		equipments = next
	}
	return orderFormBody(order, proposed, equipments)
}

// orderFieldValue replica orderFieldValue(): el valor vivo de un campo de la orden en la forma
// que el PUT usa (IDs, no objetos).
func orderFieldValue(order *jsvalue.Value, field string) (*jsvalue.Value, error) {
	switch field {
	case "equipments":
		return jsvalue.Strings(equipmentIDsOf(order)), nil
	case "users":
		ids, err := orderUserIDs(order)
		if err != nil {
			return nil, err
		}
		return jsvalue.Strings(ids), nil
	case "dates":
		return liveOrderDatesForPut(order.Get("dates"))
	case "material", "observations":
		return requiredLiveOrderField(order, field)
	}
	return order.Get(field), nil
}

// proposedOrderFieldValue replica proposedOrderFieldValue().
func proposedOrderFieldValue(field string, value *jsvalue.Value) (*jsvalue.Value, error) {
	switch field {
	case "equipments", "users":
		list, err := parseStringList(value, "proposed."+field)
		if err != nil {
			return nil, err
		}
		return jsvalue.Strings(list), nil
	case "dates":
		return normalizedProposedDates(value)
	}
	return value, nil
}

// orderMatchesProposed replica orderMatchesProposed(): la orden viva ya refleja cada campo propuesto.
func orderMatchesProposed(order, proposed *jsvalue.Value) (bool, error) {
	for _, field := range proposed.Keys {
		expected, err := proposedOrderFieldValue(field, proposed.Vals[field])
		if err != nil {
			return false, err
		}
		live, err := orderFieldValue(order, field)
		if err != nil {
			return false, err
		}
		if !equalFieldValue(live, expected) {
			return false, nil
		}
	}
	return true, nil
}

// orderOriginalMismatch replica orderOriginalMismatch(): el primer campo del original que cambió ("" si ninguno).
func orderOriginalMismatch(order, original *jsvalue.Value) (string, error) {
	for _, field := range original.Keys {
		expected, err := proposedOrderFieldValue(field, original.Vals[field])
		if err != nil {
			return "", err
		}
		live, err := orderFieldValue(order, field)
		if err != nil {
			return "", err
		}
		if !equalFieldValue(live, expected) {
			return field, nil
		}
	}
	return "", nil
}
