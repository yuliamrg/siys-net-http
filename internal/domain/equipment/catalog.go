package equipment

import (
	"sort"
	"strings"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
)

// Catalog son los catálogos vivos que usa el formulario: tipos (con subtipos incrustados) y
// refrigerantes. Cualquiera puede estar vacío si la operación no lo necesita.
type Catalog struct {
	Types        []map[string]any
	Refrigerants []map[string]any
}

// NeedsCatalog indica qué catálogos hacen falta para resolver estos campos.
func NeedsCatalog(fields map[string]any) (types, refrigerants bool) {
	_, hasType := fields["type"]
	_, hasSub := fields["sub_type"]
	_, hasRefrigerant := fields["refrigerant"]
	return hasType || hasSub, hasRefrigerant
}

// Resolved es el resultado de resolver referencias: los valores a enviar y, para mostrar en
// el plan, el nombre legible de cada referencia resuelta.
type Resolved struct {
	Fields map[string]any    // type, sub_type y refrigerant como _id; control en su forma canónica
	Names  map[string]string // campo -> nombre del catálogo
}

// Resolve convierte los nombres de type, sub_type, refrigerant y control en _id (o en el texto
// canónico del control). Un _id debe existir en el catálogo; un nombre se compara sin
// mayúsculas, acentos ni espacios o guiones extremos y debe ser único. currentTypeID y
// currentSubTypeID son los de la lectura viva (vacíos al crear): si cambia el tipo sin indicar
// subtipo, el subtipo actual debe pertenecer al nuevo tipo. Todo fallo es un error de uso
// y ocurre antes de escribir.
func (c Catalog) Resolve(fields map[string]any, currentTypeID, currentSubTypeID string) (Resolved, error) {
	out := Resolved{Fields: make(map[string]any, len(fields)), Names: map[string]string{}}
	for k, v := range fields {
		out.Fields[k] = v
	}
	typeID := currentTypeID
	var typ map[string]any
	if raw, ok := fields["type"]; ok {
		id, record, err := resolveByName(c.Types, "tipo", "name", str(raw))
		if err != nil {
			return Resolved{}, err
		}
		typeID, typ = id, record
		out.Fields["type"] = id
		out.Names["type"] = Text(record, "name")
	} else if typeID != "" {
		typ = byID(c.Types, typeID)
	}
	if raw, ok := fields["sub_type"]; ok {
		if str(raw) == "" {
			out.Fields["sub_type"] = nil
		} else {
			if typ == nil {
				return Resolved{}, clierr.New(clierr.Usage, "equipment.sub_type.no_type", "No se puede resolver sub_type sin un tipo válido del catálogo.")
			}
			id, record, err := resolveByName(subtypesOf(typ), "subtipo de «"+Text(typ, "name")+"»", "name", str(raw))
			if err != nil {
				return Resolved{}, err
			}
			out.Fields["sub_type"] = id
			out.Names["sub_type"] = Text(record, "name")
		}
	} else if _, typeChanged := fields["type"]; typeChanged && currentSubTypeID != "" && typeID != currentTypeID {
		if byID(subtypesOf(typ), currentSubTypeID) == nil {
			return Resolved{}, clierr.New(clierr.Usage, "equipment.sub_type.mismatch",
				"El subtipo actual del equipo no pertenece al tipo «"+Text(typ, "name")+"»: indica también sub_type.")
		}
	}
	if raw, ok := fields["refrigerant"]; ok {
		if str(raw) == "" {
			out.Fields["refrigerant"] = nil
		} else {
			id, record, err := resolveByName(c.Refrigerants, "refrigerante", "nombre", str(raw))
			if err != nil {
				return Resolved{}, err
			}
			out.Fields["refrigerant"] = id
			out.Names["refrigerant"] = Text(record, "nombre")
		}
	}
	if raw, ok := fields["location"]; ok && str(raw) == "" {
		out.Fields["location"] = nil
	}
	if raw, ok := fields["control"]; ok {
		control, err := ResolveControl(str(raw))
		if err != nil {
			return Resolved{}, err
		}
		out.Fields["control"] = control
	}
	return out, nil
}

// ResolveControl valida el control contra la lista fija (vacío es válido) y devuelve su texto canónico.
func ResolveControl(input string) (string, error) {
	if input == "" {
		return "", nil
	}
	for _, c := range Controls {
		if Fold(c) == Fold(input) {
			return c, nil
		}
	}
	return "", clierr.Newf(clierr.Usage, "equipment.control.unknown", "Control %q no está en la lista fija: %s.", input, strings.Join(Controls, ", "))
}

func str(v any) string {
	s, _ := v.(string)
	return strings.TrimSpace(s)
}

func byID(list []map[string]any, id string) map[string]any {
	for _, item := range list {
		if Text(item, "_id") == id {
			return item
		}
	}
	return nil
}

func subtypesOf(typ map[string]any) []map[string]any {
	raw, _ := typ["subtypes"].([]any)
	out := make([]map[string]any, 0, len(raw))
	for _, r := range raw {
		if m, ok := r.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func resolveByName(list []map[string]any, what, nameKey, input string) (string, map[string]any, error) {
	if idPattern.MatchString(input) {
		if record := byID(list, strings.ToLower(input)); record != nil {
			return Text(record, "_id"), record, nil
		}
		if record := byID(list, input); record != nil {
			return Text(record, "_id"), record, nil
		}
		return "", nil, clierr.Newf(clierr.Usage, "equipment.catalog.unknown", "El _id %s no existe en el catálogo de %s.", input, what)
	}
	want := CatalogKey(input)
	var matches []map[string]any
	for _, item := range list {
		if CatalogKey(Text(item, nameKey)) == want {
			matches = append(matches, item)
		}
	}
	switch len(matches) {
	case 1:
		return Text(matches[0], "_id"), matches[0], nil
	case 0:
		return "", nil, clierr.Newf(clierr.Usage, "equipment.catalog.unknown", "No existe %s %q en el catálogo. Opciones: %s.", what, input, names(list, nameKey))
	}
	ids := make([]string, len(matches))
	for i, m := range matches {
		ids[i] = Text(m, "_id")
	}
	return "", nil, clierr.Newf(clierr.Usage, "equipment.catalog.ambiguous",
		"%s %q es ambiguo (%d coincidencias: %s): usa el _id.", strings.ToUpper(what[:1])+what[1:], input, len(matches), strings.Join(ids, ", "))
}

func names(list []map[string]any, key string) string {
	out := make([]string, 0, len(list))
	for _, item := range list {
		if n := Text(item, key); n != "" {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	if len(out) == 0 {
		return "(catálogo vacío)"
	}
	return strings.Join(out, ", ")
}
