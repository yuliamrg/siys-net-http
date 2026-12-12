package catalog

import (
	"crypto/sha256"
	"encoding/hex"
	"math"
	"strings"

	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

// Identity es lo que la caché indexa de un registro (recordIdOf, recordLabel, objectId...).
type Identity struct {
	ID         string
	Label      string
	CustomerID string // vacío si no hay
	State      string // vacío si no hay
	SearchText string
}

// IdentityOf calcula la identidad de un registro ya redactado.
func IdentityOf(module Module, record *jsvalue.Value) Identity {
	id := RecordID(module, record)
	customer := ""
	for _, key := range []string{"_customerId", "customerId", "customer_id", "customer"} {
		if customer = objectID(record.Get(key)); customer != "" {
			break
		}
	}
	return Identity{
		ID:         id,
		Label:      RecordLabel(record, id),
		CustomerID: customer,
		State:      firstString(record, "state", "status", "estado"),
		SearchText: SearchText(record),
	}
}

// SearchText es normalizeText(collectSearchValues(value).join(' ')).
func SearchText(value *jsvalue.Value) string {
	var values []string
	CollectSearchValues(value, &values)
	return NormalizeText(strings.Join(values, " "))
}

// CollectSearchValues replica collectSearchValues de src/cache.ts.
func CollectSearchValues(n *jsvalue.Value, out *[]string) {
	switch n.Kind {
	case jsvalue.String:
		if trimmed := JSTrim(n.Str); trimmed != "" {
			*out = append(*out, trimmed)
		}
	case jsvalue.Number:
		*out = append(*out, jsvalue.FormatNumber(n.Num))
	case jsvalue.Bool:
		if n.B {
			*out = append(*out, "true")
		} else {
			*out = append(*out, "false")
		}
	case jsvalue.Array:
		for _, child := range n.Arr {
			CollectSearchValues(child, out)
		}
	case jsvalue.Object:
		for _, key := range n.Keys {
			CollectSearchValues(n.Vals[key], out)
		}
	}
}

func scalarString(v *jsvalue.Value) string {
	if v == nil {
		return ""
	}
	switch v.Kind {
	case jsvalue.String:
		return JSTrim(v.Str)
	case jsvalue.Number:
		if !math.IsInf(v.Num, 0) && !math.IsNaN(v.Num) {
			return jsvalue.FormatNumber(v.Num)
		}
	}
	return ""
}

func objectID(v *jsvalue.Value) string {
	if v == nil {
		return ""
	}
	switch v.Kind {
	case jsvalue.String, jsvalue.Number:
		return scalarString(v)
	case jsvalue.Object:
		if id := scalarString(v.Get("_id")); id != "" {
			return id
		}
		return scalarString(v.Get("id"))
	}
	return ""
}

func firstString(record *jsvalue.Value, keys ...string) string {
	for _, key := range keys {
		if value := scalarString(record.Get(key)); value != "" {
			return value
		}
	}
	return ""
}

// RecordID es recordIdOf: el primer identificador conocido o, si no hay, un hash del registro.
func RecordID(module Module, record *jsvalue.Value) string {
	if id := firstString(record, "_id", "id", "orderId", "order_id", "quoteId", "quote_id", "siteId", "equipmentId", "uuid"); id != "" {
		return id
	}
	sum := sha256.Sum256([]byte(string(module) + "\n" + jsvalue.Stringify(record)))
	return hex.EncodeToString(sum[:])
}

// RecordLabel es recordLabel: el nombre legible de un registro.
func RecordLabel(record *jsvalue.Value, id string) string {
	if preferred := firstString(record, "fullName", "full_name", "displayName", "display_name", "razonSocial", "razon_social"); preferred != "" {
		return preferred
	}
	first := firstString(record, "firstName", "first_name", "nombres")
	last := firstString(record, "lastName", "last_name", "apellidos")
	var parts []string
	for _, part := range []string{first, last} {
		if part != "" {
			parts = append(parts, part)
		}
	}
	if person := strings.Join(parts, " "); person != "" {
		return person
	}
	if name := firstString(record, "name", "nombre", "title", "titulo", "orderCode", "order_code", "quoteCode", "quote_code", "code", "codigo", "number", "numero"); name != "" {
		return name
	}
	return id
}
