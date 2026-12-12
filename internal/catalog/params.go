package catalog

import (
	"strings"
	"time"
)

// Param es un parámetro de consulta: un texto o, con List, un arreglo de textos
// (QueryValue = string | string[] en src/order-filters.ts).
type Param struct {
	Key    string
	Values []string
	List   bool
}

// Params son los parámetros de una consulta en orden de inserción, con la semántica de
// objeto de JavaScript: reasignar una clave conserva su posición.
type Params struct {
	items []Param
}

// Set asigna un valor de texto.
func (p *Params) Set(key, value string) { p.put(Param{Key: key, Values: []string{value}}) }

// SetList asigna un arreglo de textos.
func (p *Params) SetList(key string, values ...string) {
	p.put(Param{Key: key, Values: append([]string{}, values...), List: true})
}

func (p *Params) put(param Param) {
	for i := range p.items {
		if p.items[i].Key == param.Key {
			p.items[i] = param
			return
		}
	}
	p.items = append(p.items, param)
}

// Items devuelve los parámetros en orden.
func (p Params) Items() []Param { return p.items }

// Len es la cantidad de parámetros.
func (p Params) Len() int { return len(p.items) }

// Text devuelve el valor de texto de key (typeof params[key] === 'string').
func (p Params) Text(key string) (string, bool) {
	for _, item := range p.items {
		if item.Key == key && !item.List {
			return item.Values[0], true
		}
	}
	return "", false
}

// Merge es `{ ...p, ...other }`: other gana y las claves nuevas se agregan al final.
func (p Params) Merge(other Params) Params {
	out := Params{items: append([]Param{}, p.items...)}
	for _, item := range other.items {
		out.put(item)
	}
	return out
}

// Encode serializa como URLSearchParams.toString(): en orden, con un par por valor.
func (p Params) Encode() string {
	var b strings.Builder
	for _, item := range p.items {
		for _, value := range item.Values {
			if b.Len() > 0 {
				b.WriteByte('&')
			}
			b.WriteString(FormEncode(item.Key))
			b.WriteByte('=')
			b.WriteString(FormEncode(value))
		}
	}
	return b.String()
}

// FormEncode es el serializador application/x-www-form-urlencoded de URLSearchParams: deja
// sin escapar letras, dígitos y *-._, convierte el espacio en + y escapa el resto en UTF-8.
func FormEncode(s string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '*', c == '-', c == '.', c == '_':
			b.WriteByte(c)
		case c == ' ':
			b.WriteByte('+')
		default:
			b.WriteByte('%')
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&15])
		}
	}
	return b.String()
}

// ParseDate interpreta una fecha ISO 8601 como Date.parse (solo los formatos que la CLI
// produce y acepta: con zona, o fecha sin zona como UTC).
func ParseDate(value string) (time.Time, bool) {
	value = strings.TrimSpace(value)
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04Z07:00"} {
		if t, err := time.Parse(layout, value); err == nil {
			return t, true
		}
	}
	if t, err := time.Parse("2006-01-02", value); err == nil {
		return t, true
	}
	for _, layout := range []string{"2006-01-02T15:04:05.999999999", "2006-01-02T15:04:05", "2006-01-02T15:04"} {
		if t, err := time.ParseInLocation(layout, value, time.Local); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// FormatISO es Date.prototype.toISOString.
func FormatISO(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

// DefaultParams son los filtros por defecto de un módulo (defaultParams de src/download.ts):
// las órdenes del año en curso hasta hoy y las cotizaciones del año hasta ahora.
func DefaultParams(module Module, now time.Time) Params {
	now = now.UTC()
	var p Params
	switch module {
	case Orders:
		p.Set("start", now.Format("2006")+"-01-01")
		p.Set("end", now.Format("2006-01-02"))
	case Quotes:
		p.Set("fecha_busqueda", "1")
		p.Set("inicio", FormatISO(time.Date(now.Year(), 1, 1, 5, 0, 0, 0, time.UTC)))
		p.Set("fin", FormatISO(now))
	}
	return p
}
