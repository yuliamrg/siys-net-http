// Package quote contiene el caso de uso de lectura de cotizaciones: `quote inspect`
// (src/quote-inspect.ts). Normaliza artículos y desgloses, calcula totales y sanea el detalle.
package quote

import (
	"math"
	"strings"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

func fail(message string) error { return clierr.FromMessage(message) }

func asRecord(value *jsvalue.Value, label string) (*jsvalue.Value, error) {
	if value == nil || value.Kind != jsvalue.Object {
		return nil, fail("Respuesta invalida de " + label + ".")
	}
	return value, nil
}

// asString devuelve el texto original de una cadena no vacía tras recortar, o nil.
func asString(value *jsvalue.Value) *string {
	if value != nil && value.Kind == jsvalue.String && jsvalue.TrimSpace(value.Str) != "" {
		return &value.Str
	}
	return nil
}

// asNumber acepta un número finito o una cadena numérica no vacía, o devuelve nil.
func asNumber(value *jsvalue.Value) *float64 {
	if value == nil {
		return nil
	}
	switch value.Kind {
	case jsvalue.Number:
		if !math.IsInf(value.Num, 0) && !math.IsNaN(value.Num) {
			return &value.Num
		}
	case jsvalue.String:
		if jsvalue.TrimSpace(value.Str) == "" {
			return nil
		}
		if f, ok := jsvalue.ParseNumber(value.Str); ok && !math.IsInf(f, 0) {
			return &f
		}
	}
	return nil
}

// asObject devuelve el valor si es un objeto, o nil.
func asObject(value *jsvalue.Value) *jsvalue.Value {
	if value != nil && value.Kind == jsvalue.Object {
		return value
	}
	return nil
}

// coalesce es `a ?? b`: a salvo que sea undefined o null.
func coalesce(a, b *jsvalue.Value) *jsvalue.Value {
	if a == nil || a.Kind == jsvalue.Null {
		return b
	}
	return a
}

// roundMoney es Math.round((value + Number.EPSILON) * 100) / 100.
func roundMoney(value float64) float64 {
	epsilon := math.Nextafter(1, 2) - 1
	scaled := (value + epsilon) * 100
	rounded := math.Floor(scaled)
	if scaled-rounded >= 0.5 {
		rounded++
	}
	return rounded / 100
}

func ptr(f float64) *float64 { return &f }

func upper(s string) string { return strings.ToUpper(s) }
