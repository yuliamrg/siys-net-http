// Package jsvalue es un árbol JSON que conserva el orden de claves de JavaScript. Reproduce
// JSON.parse y JSON.stringify lo bastante bien para que lo que escribe Go (caché SQLite,
// exportaciones JSON y CSV) sea idéntico, byte a byte, a lo que escribe la versión
// TypeScript: orden de claves (índices de arreglo primero y ascendentes, luego orden de
// inserción), formato de números y escapes de cadenas.
package jsvalue

// Kind es el tipo de un Value.
type Kind int

// Tipos JSON.
const (
	Null Kind = iota
	Bool
	Number
	String
	Array
	Object
)

// Value es un nodo JSON. Solo los campos del tipo correspondiente son significativos.
type Value struct {
	Kind Kind
	B    bool
	Num  float64
	Str  string
	Arr  []*Value
	Keys []string // orden JS (Object.keys)
	Vals map[string]*Value
}

// NewNull crea null.
func NewNull() *Value { return &Value{Kind: Null} }

// NewBool crea un booleano.
func NewBool(b bool) *Value { return &Value{Kind: Bool, B: b} }

// NewNumber crea un número.
func NewNumber(f float64) *Value { return &Value{Kind: Number, Num: f} }

// NewString crea una cadena.
func NewString(s string) *Value { return &Value{Kind: String, Str: s} }

// NewArray crea un arreglo (nunca nil).
func NewArray(items ...*Value) *Value {
	if items == nil {
		items = []*Value{}
	}
	return &Value{Kind: Array, Arr: items}
}

// NewObject crea un objeto con las claves en el orden JS que corresponde.
func NewObject(keys []string, vals map[string]*Value) *Value {
	return &Value{Kind: Object, Keys: KeyOrder(keys), Vals: vals}
}

// EmptyObject crea {}.
func EmptyObject() *Value { return &Value{Kind: Object, Vals: map[string]*Value{}} }

// IsObject indica si v es un objeto (no arreglo).
func (v *Value) IsObject() bool { return v != nil && v.Kind == Object }

// Get devuelve la propiedad key de un objeto, o nil si no existe o v no es objeto.
func (v *Value) Get(key string) *Value {
	if v == nil || v.Kind != Object {
		return nil
	}
	return v.Vals[key]
}

// Set asigna una propiedad como `object[key] = value`: una clave existente conserva su
// posición y una nueva se agrega según el orden JS.
func (v *Value) Set(key string, value *Value) {
	if _, ok := v.Vals[key]; !ok {
		v.Keys = append(v.Keys, key)
		if _, index := arrayIndex(key); index {
			v.Keys = KeyOrder(v.Keys)
		}
	}
	v.Vals[key] = value
}

// Spread copia en into las propiedades de v como `{ ...v }`: las de un objeto y los
// índices ("0", "1", ...) de un arreglo. Otros tipos no aportan propiedades.
func (v *Value) Spread(into *Value) {
	switch v.Kind {
	case Object:
		for _, key := range v.Keys {
			into.Set(key, v.Vals[key])
		}
	case Array:
		for i, child := range v.Arr {
			into.Set(FormatNumber(float64(i)), child)
		}
	}
}

// Walk devuelve la propiedad de ruta punteada, como getByPath de src/utils.ts: solo
// atraviesa objetos y arreglos; una ruta vacía devuelve v.
func (v *Value) Walk(dotted string) *Value {
	if dotted == "" {
		return v
	}
	current := v
	start := 0
	for i := 0; i <= len(dotted); i++ {
		if i < len(dotted) && dotted[i] != '.' {
			continue
		}
		key := dotted[start:i]
		start = i + 1
		if current == nil {
			return nil
		}
		switch current.Kind {
		case Object:
			current = current.Vals[key]
		case Array:
			index, ok := arrayIndex(key)
			if !ok || index >= uint64(len(current.Arr)) {
				return nil
			}
			current = current.Arr[index]
		default:
			return nil
		}
	}
	return current
}
