package equipment

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
)

type kind int

const (
	kindText kind = iota
	kindInt
	kindBool
	kindState
	kindRef     // type, sub_type, location, refrigerant: _id o nombre (se resuelven aparte)
	kindControl // texto de la lista fija
	kindList
)

type fieldSpec struct {
	name string
	kind kind
}

// fieldSpecs son los campos editables de la ficha (docs/equipment-research.md), en el orden
// en que se muestran.
var fieldSpecs = []fieldSpec{
	{"name", kindText}, {"type", kindRef}, {"sub_type", kindRef}, {"instalacion", kindInt},
	{"state", kindState}, {"qr", kindText}, {"location", kindRef}, {"supply_zone", kindText},
	{"valid", kindBool}, {"model", kindText}, {"model_condenser", kindText}, {"brand", kindText},
	{"serial", kindText}, {"refrigerant", kindRef}, {"control", kindControl}, {"plate_voltage", kindText},
	{"plate_phases", kindInt}, {"plate_amperage", kindText}, {"capacity", kindText}, {"observations", kindText},
	{"filters", kindList}, {"bands", kindList}, {"capacitors", kindList}, {"materials", kindList},
}

// computedFields los calcula el servidor: nunca se envían ni se aceptan como entrada.
var computedFields = []string{
	"photos", "files", "countFiles", "father", "dateLastMaintenance", "obsum", "um", "usuario_um",
	"created_by", "created_at", "update_at", "__v",
}

// importColumns son las columnas que acepta `POST equipment/import` (las 16 de la UI).
var importColumns = map[string]bool{
	"location": true, "name": true, "supply_zone": true, "type": true, "sub_type": true,
	"model": true, "model_condenser": true, "brand": true, "serial": true, "refrigerant": true,
	"control": true, "plate_voltage": true, "plate_phases": true, "plate_amperage": true,
	"capacity": true, "observations": true,
}

type column struct {
	name     string
	numeric  bool
	optional bool
}

var listColumns = map[string][]column{
	"filters":    {{name: "type"}, {name: "width", numeric: true}, {name: "height", numeric: true}, {name: "thinkness", numeric: true}, {name: "quantity", numeric: true}},
	"bands":      {{name: "ref"}, {name: "qty", numeric: true}},
	"capacitors": {{name: "uf", numeric: true}, {name: "voltage", numeric: true}},
	"materials":  {{name: "name"}, {name: "ref"}, {name: "qty", numeric: true}, {name: "obs", optional: true}},
}

// EditableFields devuelve los nombres de los campos editables, en orden.
func EditableFields() []string {
	out := make([]string, len(fieldSpecs))
	for i, f := range fieldSpecs {
		out[i] = f.name
	}
	return out
}

// IsEditable indica si name es un campo de la ficha que se puede escribir.
func IsEditable(name string) bool { return specOf(name) != nil }

// IsComputed indica si name lo calcula el servidor.
func IsComputed(name string) bool {
	for _, c := range computedFields {
		if c == name {
			return true
		}
	}
	return false
}

func specOf(name string) *fieldSpec {
	for i := range fieldSpecs {
		if fieldSpecs[i].name == name {
			return &fieldSpecs[i]
		}
	}
	return nil
}

// Mode distingue qué campos y qué obligatoriedad aplican al validar una ficha.
type Mode int

const (
	ModeCreate Mode = iota // POST equipment: todos los editables; name y type obligatorios
	ModeImport             // POST equipment/import: solo las 16 columnas de la UI
	ModeUpdate             // set de update: cualquier editable, ninguno obligatorio
)

func fieldError(name, format string, args ...any) *clierr.Error {
	return clierr.Newf(clierr.Usage, "equipment.field.invalid", "Campo %q: %s", name, fmt.Sprintf(format, args...))
}

// CoerceFields valida los campos de raw según el modo y devuelve una copia con los valores en
// su forma canónica (texto recortado, enteros como json.Number, listas validadas). Los campos
// de referencia (type, sub_type, refrigerant, control) quedan como texto: se resuelven con
// Catalog.Resolve. Cualquier campo desconocido, calculado o no permitido es un error de uso.
func CoerceFields(raw map[string]any, mode Mode) (map[string]any, error) {
	keys := make([]string, 0, len(raw))
	for k := range raw {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make(map[string]any, len(raw))
	for _, name := range keys {
		switch {
		case IsComputed(name):
			return nil, fieldError(name, "lo calcula el servidor y no se puede escribir.")
		case name == "subsidiary" || name == "customer":
			return nil, fieldError(name, "no se acepta: el cliente y la sede los fija el comando (no hay traslado entre sedes).")
		case name == "_id":
			return nil, fieldError(name, "no se puede escribir.")
		case specOf(name) == nil:
			return nil, fieldError(name, "no es un campo editable de la ficha. Editables: %s.", strings.Join(EditableFields(), ", "))
		case mode == ModeImport && !importColumns[name]:
			return nil, fieldError(name, "no lo admite la importación masiva; usa create para este campo.")
		}
		value, err := coerce(*specOf(name), raw[name])
		if err != nil {
			return nil, err
		}
		out[name] = value
	}
	if mode == ModeCreate || mode == ModeImport {
		for _, required := range []string{"name", "type"} {
			if s, _ := out[required].(string); s == "" {
				return nil, fieldError(required, "es obligatorio.")
			}
		}
	}
	if mode == ModeUpdate {
		for _, required := range []string{"name", "type"} {
			if v, ok := out[required]; ok && v == "" {
				return nil, fieldError(required, "no puede quedar vacío.")
			}
		}
	}
	return out, nil
}

func coerce(spec fieldSpec, raw any) (any, error) {
	name := spec.name
	switch spec.kind {
	case kindText, kindControl:
		switch v := raw.(type) {
		case nil:
			return "", nil
		case string:
			return strings.TrimSpace(v), nil
		case json.Number:
			return v.String(), nil
		case float64:
			return strconv.FormatFloat(v, 'f', -1, 64), nil
		}
		return nil, fieldError(name, "debe ser texto.")
	case kindRef:
		switch v := raw.(type) {
		case nil:
			return "", nil
		case string:
			v = strings.TrimSpace(v)
			if name == "location" && v != "" {
				if err := ValidateID(`Campo "location"`, v); err != nil {
					return nil, err
				}
			}
			return v, nil
		}
		return nil, fieldError(name, "debe ser un _id o un nombre (texto).")
	case kindInt:
		n, empty, err := integer(raw)
		if err != nil {
			return nil, fieldError(name, "%v", err)
		}
		if empty {
			return nil, nil
		}
		if n < 1 {
			return nil, fieldError(name, "debe ser un entero mayor o igual a 1.")
		}
		return json.Number(strconv.FormatInt(n, 10)), nil
	case kindState:
		n, empty, err := integer(raw)
		if err != nil || empty {
			return nil, fieldError(name, "debe ser 1, 2 o 3 (el estado 4 se maneja con retire y restore).")
		}
		if n < 1 || n > 3 {
			return nil, fieldError(name, "debe ser 1, 2 o 3 (el estado 4 se maneja con retire y restore).")
		}
		return json.Number(strconv.FormatInt(n, 10)), nil
	case kindBool:
		b, ok := raw.(bool)
		if !ok {
			return nil, fieldError(name, "debe ser true o false.")
		}
		return b, nil
	case kindList:
		return coerceList(name, raw)
	}
	return nil, fieldError(name, "tipo de campo no soportado.")
}

// integer lee un entero de un número JSON o de un texto numérico; empty es true para null o "".
func integer(raw any) (n int64, empty bool, err error) {
	switch v := raw.(type) {
	case nil:
		return 0, true, nil
	case json.Number:
		return parseInteger(v.String())
	case float64:
		if v != math.Trunc(v) {
			return 0, false, fmt.Errorf("debe ser un entero.")
		}
		return int64(v), false, nil
	case int:
		return int64(v), false, nil
	case int64:
		return v, false, nil
	case string:
		if strings.TrimSpace(v) == "" {
			return 0, true, nil
		}
		return parseInteger(strings.TrimSpace(v))
	}
	return 0, false, fmt.Errorf("debe ser un entero.")
}

func parseInteger(text string) (int64, bool, error) {
	n, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return 0, false, fmt.Errorf("debe ser un entero.")
	}
	return n, false, nil
}

func coerceList(name string, raw any) (any, error) {
	if raw == nil {
		return []any{}, nil
	}
	rows, ok := raw.([]any)
	if !ok {
		return nil, fieldError(name, "debe ser una lista de filas.")
	}
	columns := listColumns[name]
	out := make([]any, 0, len(rows))
	for i, rawRow := range rows {
		row, ok := rawRow.(map[string]any)
		if !ok {
			return nil, fieldError(name, "la fila %d debe ser un objeto.", i+1)
		}
		clean := map[string]any{}
		for key, value := range row {
			if key == "_id" {
				clean[key] = value
				continue
			}
			known := false
			for _, c := range columns {
				known = known || c.name == key
			}
			if !known {
				return nil, fieldError(name, "la fila %d tiene un campo desconocido %q.", i+1, key)
			}
		}
		for _, c := range columns {
			value, present := row[c.name]
			if !present || value == nil {
				if c.optional {
					clean[c.name] = ""
					continue
				}
				return nil, fieldError(name, "a la fila %d le falta %q (todos los campos son obligatorios).", i+1, c.name)
			}
			if c.numeric {
				n, empty, err := numeric(value)
				if err != nil || empty {
					return nil, fieldError(name, "la fila %d: %q debe ser un número.", i+1, c.name)
				}
				clean[c.name] = n
				continue
			}
			text, ok := value.(string)
			if !ok {
				if num, isNum := value.(json.Number); isNum {
					text, ok = num.String(), true
				}
			}
			text = strings.TrimSpace(text)
			if !ok || (text == "" && !c.optional) {
				return nil, fieldError(name, "la fila %d: %q debe ser texto no vacío.", i+1, c.name)
			}
			clean[c.name] = text
		}
		out = append(out, clean)
	}
	return out, nil
}

func numeric(raw any) (json.Number, bool, error) {
	switch v := raw.(type) {
	case json.Number:
		if _, err := v.Float64(); err != nil {
			return "", false, err
		}
		return v, false, nil
	case float64:
		return json.Number(strconv.FormatFloat(v, 'f', -1, 64)), false, nil
	case int:
		return json.Number(strconv.Itoa(v)), false, nil
	case string:
		text := strings.TrimSpace(v)
		if text == "" {
			return "", true, nil
		}
		if _, err := strconv.ParseFloat(text, 64); err != nil {
			return "", false, err
		}
		return json.Number(text), false, nil
	}
	return "", false, fmt.Errorf("no es un número")
}
