package ordercreate

import (
	"fmt"
	"net/url"
	"strings"
)

type item = map[string]any

// encodeURIComponent replica la función de JavaScript (url.QueryEscape deja de escapar ! ' ( ) *
// y codifica el espacio como +).
func encodeURIComponent(s string) string {
	escaped := strings.ReplaceAll(url.QueryEscape(s), "+", "%20")
	return strings.NewReplacer("%21", "!", "%27", "'", "%28", "(", "%29", ")", "%2A", "*").Replace(escaped)
}

// list replica list(): una lista o un objeto con docs[]; cada elemento debe ser un objeto.
func list(value any, label string) ([]item, error) {
	candidate := value
	if object, ok := value.(item); ok {
		candidate = object["docs"]
	} else if _, isList := value.([]any); !isList {
		return nil, usagef("%s debe ser un objeto JSON.", label)
	}
	rows, ok := candidate.([]any)
	if !ok {
		return nil, usagef("Respuesta invalida de %s: se esperaba una lista o docs[].", label)
	}
	out := make([]item, 0, len(rows))
	for i, row := range rows {
		object, ok := row.(item)
		if !ok {
			return nil, usagef("%s[%d] debe ser un objeto JSON.", label, i)
		}
		out = append(out, object)
	}
	return out, nil
}

func text(value any) (string, bool) {
	s, ok := value.(string)
	return s, ok
}

func idOf(value item) string {
	if s, ok := text(value["_id"]); ok && jsTrim(s) != "" {
		return jsTrim(s)
	}
	return ""
}

func nameOf(value item, fallback string) string {
	for _, key := range []string{"name", "businessName", "description", "email"} {
		if s, ok := text(value[key]); ok && jsTrim(s) != "" {
			return jsTrim(s)
		}
	}
	return fallback
}

// identifier replica identifier(): una cadena no vacía o el _id de un objeto.
func identifier(value any) string {
	switch v := value.(type) {
	case string:
		return jsTrim(v)
	case item:
		return idOf(v)
	}
	return ""
}

func findEntity(items []item, id, label string) (item, error) {
	for _, candidate := range items {
		if idOf(candidate) == id {
			return candidate, nil
		}
	}
	return nil, usagef("%s %s no existe en el catalogo autorizado.", label, id)
}

func matchingDisplayName(entity item, requested string, fields []string, fallback string) string {
	if requested != "" {
		for _, field := range fields {
			if s, ok := text(entity[field]); ok && normalizeName(s) == normalizeName(requested) {
				return jsTrim(s)
			}
		}
	}
	return nameOf(entity, fallback)
}

// findEntityByName exige exactamente una coincidencia normalizada en alguno de los campos.
func findEntityByName(items []item, requested, label string, fields []string, context string, normalizer func(string) string) (item, error) {
	wanted := normalizer(requested)
	var matches []item
	for _, candidate := range items {
		for _, field := range fields {
			if s, ok := text(candidate[field]); ok && normalizer(s) == wanted {
				matches = append(matches, candidate)
				break
			}
		}
	}
	scope := ""
	if context != "" {
		scope = " " + context
	}
	switch {
	case len(matches) == 0:
		return nil, usagef("%s con nombre exacto %q no existe%s.", label, requested, scope)
	case len(matches) > 1:
		candidates := make([]string, 0, len(matches))
		for _, match := range matches {
			var names []string
			seen := map[string]bool{}
			for _, field := range fields {
				if s, ok := text(match[field]); ok && jsTrim(s) != "" && !seen[jsTrim(s)] {
					seen[jsTrim(s)] = true
					names = append(names, jsTrim(s))
				}
			}
			display := strings.Join(names, " / ")
			if display == "" {
				display = "(sin nombre)"
			}
			id := idOf(match)
			if id == "" {
				id = "(sin _id)"
			}
			candidates = append(candidates, fmt.Sprintf("%q (ID: %s)", display, id))
		}
		return nil, safetyf("%s con nombre exacto %q es ambiguo%s. Candidatos: %s.", label, requested, scope, strings.Join(candidates, "; "))
	}
	if idOf(matches[0]) == "" {
		return nil, usagef("%s con nombre exacto %q%s no contiene un _id resoluble.", label, requested, scope)
	}
	return matches[0], nil
}

func resolvedID(entity item, label string) (string, error) {
	id := idOf(entity)
	if id == "" {
		return "", usagef("%s resuelto no contiene un _id.", label)
	}
	return id, nil
}
