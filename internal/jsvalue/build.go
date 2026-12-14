package jsvalue

// Entry es una propiedad de un objeto literal de JavaScript.
type Entry struct {
	Key   string
	Value *Value
}

// E crea una propiedad.
func E(key string, value *Value) Entry { return Entry{Key: key, Value: value} }

// Build crea un objeto con las propiedades en orden de inserción. Una propiedad con valor
// nil equivale a `undefined` y se omite, como JSON.stringify.
func Build(entries ...Entry) *Value {
	out := EmptyObject()
	for _, e := range entries {
		if e.Value != nil {
			out.Set(e.Key, e.Value)
		}
	}
	return out
}

// OrNull devuelve v, o null si v es nil.
func OrNull(v *Value) *Value {
	if v == nil {
		return NewNull()
	}
	return v
}

// Str crea una cadena, o null si s es nil.
func Str(s *string) *Value {
	if s == nil {
		return NewNull()
	}
	return NewString(*s)
}

// Num crea un número, o null si f es nil.
func Num(f *float64) *Value {
	if f == nil {
		return NewNull()
	}
	return NewNumber(*f)
}

// Strings crea un arreglo de cadenas.
func Strings(items []string) *Value {
	out := make([]*Value, len(items))
	for i, s := range items {
		out[i] = NewString(s)
	}
	return NewArray(out...)
}
