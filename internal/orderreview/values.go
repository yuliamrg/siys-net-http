package orderreview

import (
	"math"
	"strings"
	"unicode"

	"github.com/yuliamrg/siys-net-http/internal/catalog"
	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

// Este archivo reúne las pequeñas funciones de src/order-review.ts que operan sobre JSON
// con la semántica de JavaScript (undefined es nil, null es jsvalue.Null).

// record replica record(): el valor debe ser un objeto JSON (no null ni arreglo).
func record(value *jsvalue.Value, label string) (*jsvalue.Value, error) {
	if value == nil || value.Kind != jsvalue.Object {
		return nil, plainf("%s inválido.", label)
	}
	return value, nil
}

// str replica string(): una cadena con algo más que espacios (se devuelve sin recortar).
func str(value *jsvalue.Value) (string, bool) {
	if value == nil || value.Kind != jsvalue.String || jsvalue.TrimSpace(value.Str) == "" {
		return "", false
	}
	return value.Str, true
}

// strOrEmpty es string(value) ?? undefined con "" como ausencia (una cadena válida nunca es vacía).
func strOrEmpty(value *jsvalue.Value) string {
	s, _ := str(value)
	return s
}

// boolean replica bool(): exige un booleano.
func boolean(value *jsvalue.Value, label string) (bool, error) {
	if value == nil || value.Kind != jsvalue.Bool {
		return false, plainf("%s debe ser booleano.", label)
	}
	return value.B, nil
}

// equal replica JSON.stringify(a) === JSON.stringify(b); undefined (nil) solo es igual a undefined.
func equal(a, b *jsvalue.Value) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return jsvalue.Stringify(a) == jsvalue.Stringify(b)
}

// equalFieldValue trata null y ausente como el mismo valor vacío.
func equalFieldValue(a, b *jsvalue.Value) bool {
	isNull := func(v *jsvalue.Value) bool { return v != nil && v.Kind == jsvalue.Null }
	return (isNull(a) && b == nil) || (a == nil && isNull(b)) || equal(a, b)
}

// idOf replica idOf(): una cadena válida o el _id de un objeto.
func idOf(value *jsvalue.Value) string {
	if s, ok := str(value); ok {
		return s
	}
	if value != nil && value.Kind == jsvalue.Object {
		return strOrEmpty(value.Get("_id"))
	}
	return ""
}

// idsOf replica idsOf(): los IDs de una lista, descartando los que no tienen.
func idsOf(value *jsvalue.Value) []string {
	out := []string{}
	if value == nil || value.Kind != jsvalue.Array {
		return out
	}
	for _, item := range value.Arr {
		if id := idOf(item); id != "" {
			out = append(out, id)
		}
	}
	return out
}

// idList compara una lista de IDs contra el arreglo JSON que trae la revisión.
func idList(ids []string) *jsvalue.Value { return jsvalue.Strings(ids) }

// getPath replica getPath(): recorre una ruta punteada por objetos y arreglos.
func getPath(value *jsvalue.Value, fieldPath string) *jsvalue.Value {
	if value == nil {
		return nil
	}
	return value.Walk(fieldPath)
}

// setPath replica setPath(): asigna en target una ruta punteada creando los objetos intermedios.
func setPath(target *jsvalue.Value, fieldPath string, value *jsvalue.Value) {
	parts := strings.Split(fieldPath, ".")
	cursor := target
	for _, part := range parts[:len(parts)-1] {
		next := cursor.Get(part)
		if next == nil || next.Kind != jsvalue.Object {
			next = jsvalue.EmptyObject()
			cursor.Set(part, next)
		}
		cursor = next
	}
	cursor.Set(parts[len(parts)-1], value)
}

// normalizeName replica normalizeName(): sin acentos, minúsculas, recortado y con los
// separadores (-, _, /) y los espacios colapsados en uno solo.
func normalizeName(value string) string {
	lowered := catalog.NormalizeText(value)
	var b strings.Builder
	pendingSpace := false
	for _, r := range lowered {
		if r == '-' || r == '_' || r == '/' || isJSSpace(r) {
			pendingSpace = true
			continue
		}
		if pendingSpace {
			b.WriteByte(' ')
			pendingSpace = false
		}
		b.WriteRune(r)
	}
	if pendingSpace {
		b.WriteByte(' ')
	}
	return b.String()
}

// isJSSpace es \s de JavaScript.
func isJSSpace(r rune) bool {
	return r == 0xFEFF || r == 0x2028 || r == 0x2029 || (r != 0x85 && unicode.IsSpace(r)) || unicode.Is(unicode.Zs, r)
}

// jsNumber replica Number(value) para un valor JSON: NaN se devuelve como math.NaN().
func jsNumber(value *jsvalue.Value) float64 {
	if value == nil {
		return math.NaN()
	}
	switch value.Kind {
	case jsvalue.Null:
		return 0
	case jsvalue.Bool:
		if value.B {
			return 1
		}
		return 0
	case jsvalue.Number:
		return value.Num
	case jsvalue.String:
		n, ok := jsvalue.ParseNumber(value.Str)
		if !ok {
			return math.NaN()
		}
		return n
	case jsvalue.Array:
		n, ok := jsvalue.ParseNumber(value.ToString())
		if !ok {
			return math.NaN()
		}
		return n
	}
	return math.NaN()
}

// stateNumber replica stateNumber(): un número finito, o una cadena numérica no vacía.
func stateNumber(value *jsvalue.Value) (int, bool) {
	if value == nil {
		return 0, false
	}
	switch value.Kind {
	case jsvalue.Number:
		if !math.IsNaN(value.Num) && !math.IsInf(value.Num, 0) {
			return int(value.Num), true
		}
	case jsvalue.String:
		if jsvalue.TrimSpace(value.Str) != "" {
			if n, ok := jsvalue.ParseNumber(value.Str); ok && !math.IsInf(n, 0) {
				return int(n), true
			}
		}
	}
	return 0, false
}

// tasksOf replica tasksOf(): las tareas del detalle del mantenimiento.
func tasksOf(detail *jsvalue.Value) ([]*jsvalue.Value, error) {
	tasks := detail.Get("tasks")
	switch {
	case tasks != nil && tasks.Kind == jsvalue.Array:
		out := make([]*jsvalue.Value, 0, len(tasks.Arr))
		for _, item := range tasks.Arr {
			task, err := record(item, "tarea actual")
			if err != nil {
				return nil, err
			}
			out = append(out, task)
		}
		return out, nil
	case tasks != nil && tasks.Kind == jsvalue.Object:
		return []*jsvalue.Value{tasks}, nil
	}
	return nil, nil
}

// activitiesOf replica activitiesOf(): las actividades de una tarea.
func activitiesOf(task *jsvalue.Value) ([]*jsvalue.Value, error) {
	list := task.Get("activitys")
	if list == nil || list.Kind != jsvalue.Array {
		return nil, nil
	}
	out := make([]*jsvalue.Value, 0, len(list.Arr))
	for _, item := range list.Arr {
		activity, err := record(item, "actividad actual")
		if err != nil {
			return nil, err
		}
		out = append(out, activity)
	}
	return out, nil
}

// taskCurrent replica taskCurrent().
func taskCurrent(detail *jsvalue.Value, taskID string) (task *jsvalue.Value, index int, err error) {
	tasks, err := tasksOf(detail)
	if err != nil {
		return nil, 0, err
	}
	for i, candidate := range tasks {
		if idOf(candidate.Get("_id")) == taskID {
			return candidate, i, nil
		}
	}
	return nil, 0, plainf("Conflicto: no existe la tarea %s.", taskID)
}

// activityLocation es una actividad con la posición de su tarea y de ella misma.
type activityLocation struct {
	Task, Activity           *jsvalue.Value
	TaskIndex, ActivityIndex int
}

// activityCurrent replica activityCurrent().
func activityCurrent(detail *jsvalue.Value, taskID, activityID string) (activityLocation, error) {
	task, taskIndex, err := taskCurrent(detail, taskID)
	if err != nil {
		return activityLocation{}, err
	}
	activities, err := activitiesOf(task)
	if err != nil {
		return activityLocation{}, err
	}
	for i, candidate := range activities {
		if idOf(candidate.Get("_id")) == activityID {
			return activityLocation{Task: task, Activity: candidate, TaskIndex: taskIndex, ActivityIndex: i}, nil
		}
	}
	return activityLocation{}, plainf("Conflicto: no existe la actividad %s.", activityID)
}

// imageVisible replica imageVisible(): el archivo debe pertenecer a la actividad.
func imageVisible(activity *jsvalue.Value, fileID string) (bool, error) {
	for _, id := range idsOf(activity.Get("file")) {
		if id == fileID {
			return !contains(idsOf(activity.Get("hiddenFile")), fileID), nil
		}
	}
	return false, plainf("Conflicto: el archivo %s no pertenece a la actividad.", fileID)
}

func contains(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}
