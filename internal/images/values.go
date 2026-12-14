// Package images contiene los casos de uso de evidencia fotográfica de una orden: descargar
// las fotos visibles de un snapshot (`order analyze-images`), analizarlas con un modelo de
// visión y convertir los hechos visibles en un borrador de revisión
// (`order build-vision-review` y `order review-images`). Replica src/image-analysis.ts y
// src/vision-review.ts.
package images

import "github.com/yuliamrg/siys-net-http/internal/jsvalue"

// rec es record/rec: el objeto, o un objeto vacío si el valor no lo es.
func rec(value *jsvalue.Value) *jsvalue.Value {
	if value != nil && value.Kind == jsvalue.Object {
		return value
	}
	return jsvalue.EmptyObject()
}

// text es text/str: la cadena recortada, o vacía si el valor no es una cadena.
func text(value *jsvalue.Value) string {
	if value != nil && value.Kind == jsvalue.String {
		return jsvalue.TrimSpace(value.Str)
	}
	return ""
}

// entries es entries/rows: los elementos de un arreglo como objetos, el valor veraz como único
// elemento, o nada.
func entries(value *jsvalue.Value) []*jsvalue.Value {
	switch {
	case value == nil:
		return nil
	case value.Kind == jsvalue.Array:
		out := make([]*jsvalue.Value, len(value.Arr))
		for i, child := range value.Arr {
			out[i] = rec(child)
		}
		return out
	case value.Truthy():
		return []*jsvalue.Value{rec(value)}
	}
	return nil
}

// nonEmptyStrings es strings de vision-review: las cadenas no vacías, recortadas.
func nonEmptyStrings(value *jsvalue.Value) []string {
	if value == nil || value.Kind != jsvalue.Array {
		return nil
	}
	var out []string
	for _, child := range value.Arr {
		if child.Kind == jsvalue.String && jsvalue.TrimSpace(child.Str) != "" {
			out = append(out, jsvalue.TrimSpace(child.Str))
		}
	}
	return out
}
