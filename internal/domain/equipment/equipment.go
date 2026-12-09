// Package equipment reúne las reglas puras del dominio de equipos: identificadores,
// estados, lista fija de controles y lectura tolerante de los campos de las respuestas.
package equipment

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
)

var idPattern = regexp.MustCompile(`^[0-9a-fA-F]{24}$`)

// ValidateID exige un _id de MongoDB: 24 caracteres hexadecimales.
func ValidateID(label, id string) error {
	if !idPattern.MatchString(id) {
		return clierr.Newf(clierr.Usage, "equipment.id.invalid", "%s debe ser un ID hexadecimal de 24 caracteres.", label)
	}
	return nil
}

// Controls es la lista fija de controles que ofrece la UI de SIYS.
var Controls = []string{
	"Termostato programable",
	"Termostato no programable",
	"Termostato análogo",
	"Centralizado",
	"Tablero",
	"PLC",
	"Control remoto",
}

var stateLabels = map[string]string{
	"1": "Funcionando correctamente",
	"2": "Con novedad",
	"3": "Fuera de funcionamiento",
	"4": "Dado de baja",
}

// StateLabel traduce el estado numérico del equipo; un valor desconocido se devuelve tal cual.
func StateLabel(state string) string {
	if label, ok := stateLabels[state]; ok {
		return label
	}
	return state
}

// MaintenanceStateLabel traduce equipmentState, que es del mantenimiento y no del equipo.
func MaintenanceStateLabel(state string) string {
	switch state {
	case "1":
		return "Operando"
	case "2":
		return "Con novedad"
	case "3":
		return "Fuera de funcionamiento"
	}
	return state
}

// Scalar devuelve el texto de un valor escalar JSON; nulos, objetos y arreglos dan "".
func Scalar(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case json.Number:
		return x.String()
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	}
	return ""
}

// Text lee un campo escalar de un objeto.
func Text(m map[string]any, key string) string { return Scalar(m[key]) }

// Ref devuelve el nombre de una referencia poblada ({_id, name}) o, si viene como
// identificador, el propio texto.
func Ref(v any) string {
	if m, ok := v.(map[string]any); ok {
		for _, key := range []string{"name", "nombre"} {
			if s := Text(m, key); s != "" {
				return s
			}
		}
		return Text(m, "_id")
	}
	return Scalar(v)
}

// SubTypeName resuelve el nombre del subtipo: puede venir poblado o como _id que se busca en
// los subtipos del tipo (el detalle puebla `type` con sus `subtypes`).
func SubTypeName(item map[string]any) string {
	sub := item["sub_type"]
	if m, ok := sub.(map[string]any); ok {
		return Ref(m)
	}
	id := Scalar(sub)
	if id == "" {
		return ""
	}
	if typ, ok := item["type"].(map[string]any); ok {
		if subtypes, ok := typ["subtypes"].([]any); ok {
			for _, raw := range subtypes {
				if st, ok := raw.(map[string]any); ok && Text(st, "_id") == id {
					return Ref(st)
				}
			}
		}
	}
	return id
}

// Items devuelve los elementos objeto de una lista; acepta un arreglo o {data: [...]}.
func Items(v any) ([]map[string]any, error) {
	list, ok := v.([]any)
	if !ok {
		if m, isMap := v.(map[string]any); isMap {
			list, ok = m["data"].([]any)
		}
	}
	if !ok {
		return nil, fmt.Errorf("la respuesta no es una lista")
	}
	out := make([]map[string]any, 0, len(list))
	for _, raw := range list {
		if m, isMap := raw.(map[string]any); isMap {
			out = append(out, m)
		}
	}
	return out, nil
}

// Count cuenta los elementos de un campo arreglo; cualquier otra cosa cuenta 0.
func Count(m map[string]any, key string) int {
	list, _ := m[key].([]any)
	return len(list)
}
