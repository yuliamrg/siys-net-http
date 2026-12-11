package equipment

import (
	"strconv"
)

// IDOf devuelve el _id de una referencia: el propio texto o el campo _id de un objeto poblado.
func IDOf(v any) string {
	if m, ok := v.(map[string]any); ok {
		return Text(m, "_id")
	}
	return Scalar(v)
}

// refFields son los campos editables que el servidor puede devolver poblados ({_id, ...}).
var refFields = map[string]bool{"type": true, "sub_type": true, "location": true, "refrigerant": true}

// EditableBody toma de la lectura viva todos los campos editables que trae y los deja en la
// forma que acepta el PUT: las referencias pobladas pasan a su _id y las listas se copian
// intactas. Nunca incluye campos calculados ni _id, subsidiary o customer.
func EditableBody(live map[string]any) map[string]any {
	body := make(map[string]any, len(fieldSpecs))
	for _, spec := range fieldSpecs {
		value, ok := live[spec.name]
		if !ok {
			continue
		}
		if refFields[spec.name] {
			if m, isMap := value.(map[string]any); isMap {
				value = Text(m, "_id")
			}
		}
		body[spec.name] = value
	}
	return body
}

// SubsidiaryID devuelve el _id de la sede de la lectura viva (poblada o no).
func SubsidiaryID(live map[string]any) string { return IDOf(live["subsidiary"]) }

// CustomerID devuelve el _id del cliente: el del equipo o, si falta, el de su sede poblada.
func CustomerID(live map[string]any) string {
	if id := IDOf(live["customer"]); id != "" {
		return id
	}
	if sub, ok := live["subsidiary"].(map[string]any); ok {
		return IDOf(sub["customer"])
	}
	return ""
}

// IsEmpty es true para null, texto vacío, listas vacías y objetos vacíos.
func IsEmpty(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return x == ""
	case []any:
		return len(x) == 0
	case map[string]any:
		return len(x) == 0
	}
	return false
}

// SameValue compara dos valores JSON de forma tolerante: los vacíos son iguales entre sí, un
// número y su texto son iguales («20» y 20) y los números se comparan por valor.
func SameValue(a, b any) bool {
	if IsEmpty(a) || IsEmpty(b) {
		return IsEmpty(a) && IsEmpty(b)
	}
	switch x := a.(type) {
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !SameValue(x[i], y[i]) {
				return false
			}
		}
		return true
	case map[string]any:
		y, ok := b.(map[string]any)
		if !ok {
			return false
		}
		// SIYS agrega un _id a cada elemento de las listas (filters, bands, capacitors,
		// materials); si solo un lado lo trae, no es una diferencia de contenido.
		for k, v := range x {
			if _, ok := y[k]; !ok && k == "_id" {
				continue
			}
			if !SameValue(v, y[k]) {
				return false
			}
		}
		for k, v := range y {
			if _, ok := x[k]; !ok && k != "_id" && !IsEmpty(v) {
				return false
			}
		}
		return true
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	}
	if _, isMap := b.(map[string]any); isMap {
		return false
	}
	if _, isList := b.([]any); isList {
		return false
	}
	if _, isBool := b.(bool); isBool {
		return false
	}
	sa, sb := Scalar(a), Scalar(b)
	if sa == sb {
		return true
	}
	fa, errA := strconv.ParseFloat(sa, 64)
	fb, errB := strconv.ParseFloat(sb, 64)
	return errA == nil && errB == nil && fa == fb
}
