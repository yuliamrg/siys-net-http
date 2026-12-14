package ordercreate

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"
)

// decodeAny decodifica JSON conservando los números como json.Number.
func decodeAny(raw []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var out any
	err := dec.Decode(&out)
	return out, err
}

// responseOrderID replica responseOrderId: el _id de la respuesta o el de su campo doc.
func responseOrderID(raw json.RawMessage) string {
	value, err := decodeAny(raw)
	if err != nil {
		return ""
	}
	response, ok := value.(item)
	if !ok {
		return ""
	}
	if id := idOf(response); id != "" {
		return id
	}
	if doc, present := response["doc"]; present && truthy(doc) {
		return identifier(doc)
	}
	return ""
}

// truthy replica la verdad de JavaScript para los valores que puede traer un JSON.
func truthy(value any) bool {
	switch v := value.(type) {
	case nil:
		return false
	case bool:
		return v
	case string:
		return v != ""
	case json.Number:
		f, err := v.Float64()
		return err != nil || f != 0
	}
	return true
}

func ids(value any) []string {
	rows, ok := value.([]any)
	if !ok {
		return []string{}
	}
	out := []string{}
	for _, row := range rows {
		if id := identifier(row); id != "" {
			out = append(out, id)
		}
	}
	return out
}

func sorted(values []string) []string {
	out := slices.Clone(values)
	slices.Sort(out)
	return out
}

func unwrapOrder(value any) (item, error) {
	response, ok := value.(item)
	if !ok {
		return nil, usagef("detalle de la orden creada debe ser un objeto JSON.")
	}
	doc, present := response["doc"]
	if !present {
		return response, nil
	}
	order, ok := doc.(item)
	if !ok {
		return nil, usagef("doc de la orden creada debe ser un objeto JSON.")
	}
	return order, nil
}

type dateRow struct {
	Start string `json:"start,omitempty"`
	End   string `json:"end,omitempty"`
	User  string `json:"user,omitempty"`
}

// jsString replica String(value) para el código de la orden.
func jsString(value any) string {
	switch v := value.(type) {
	case nil:
		return "null"
	case string:
		return v
	case json.Number:
		return v.String()
	case bool:
		return fmt.Sprint(v)
	case []any:
		parts := make([]string, len(v))
		for i, part := range v {
			if part != nil {
				parts[i] = jsString(part)
			}
		}
		return strings.Join(parts, ",")
	}
	return "[object Object]"
}

func padCode(code string) string {
	for len([]rune(code)) < 6 {
		code = "0" + code
	}
	return code
}

// verificationOf compara el detalle releído con el payload enviado, campo por campo.
func verificationOf(value any, payload Payload, orderID string, now time.Time) (Verification, error) {
	order, err := unwrapOrder(value)
	if err != nil {
		return Verification{}, err
	}
	maintenanceEquipment := []string{}
	if maintenances, ok := order["maintenances"].([]any); ok {
		for _, entry := range maintenances {
			if object, ok := entry.(item); ok {
				if id := identifier(object["equipment"]); id != "" {
					maintenanceEquipment = append(maintenanceEquipment, id)
				}
			}
		}
	}
	actualEquipment := ids(order["equipments"])
	if len(actualEquipment) == 0 {
		actualEquipment = maintenanceEquipment
	}
	actualType := identifier(order["type"])
	if actualType == "" {
		actualType = identifier(order["orderType"])
	}
	actualDates := []dateRow{}
	if rows, ok := order["dates"].([]any); ok {
		for _, entry := range rows {
			object, _ := entry.(item)
			row := dateRow{User: identifier(object["user"])}
			row.Start, _ = object["start"].(string)
			row.End, _ = object["end"].(string)
			actualDates = append(actualDates, row)
		}
	}
	expectedDates := make([]dateRow, len(payload.Dates))
	for i, date := range payload.Dates {
		expectedDates[i] = dateRow{Start: date.Start, End: date.End, User: date.User}
	}
	str := func(s string) any {
		if s == "" {
			return nil
		}
		return s
	}
	field := func(key string) (any, bool) {
		v, ok := order[key]
		return v, ok
	}
	material, _ := field("material")
	observations, _ := field("observations")
	checks := []Check{
		{Field: "customer", Expected: payload.Customer, Actual: str(identifier(order["customer"])), Matches: identifier(order["customer"]) == payload.Customer},
		{Field: "subsidiary", Expected: payload.Subsidiary, Actual: str(identifier(order["subsidiary"])), Matches: identifier(order["subsidiary"]) == payload.Subsidiary},
		{Field: "type", Expected: payload.Type, Actual: str(actualType), Matches: actualType == payload.Type},
		{Field: "material", Expected: payload.Material, Actual: material, Matches: material == any(payload.Material)},
		{Field: "observations", Expected: payload.Observations, Actual: observations, Matches: observations == any(payload.Observations)},
		{Field: "equipments", Expected: sorted(payload.Equipments), Actual: sorted(actualEquipment), Matches: slices.Equal(sorted(actualEquipment), sorted(payload.Equipments))},
		{Field: "users", Expected: sorted(payload.Users), Actual: sorted(ids(order["users"])), Matches: slices.Equal(sorted(ids(order["users"])), sorted(payload.Users))},
		{Field: "dates", Expected: expectedDates, Actual: actualDates, Matches: reflect.DeepEqual(actualDates, expectedDates)},
	}
	status := VerificationVerified
	for _, check := range checks {
		if !check.Matches {
			status = VerificationMismatch
		}
	}
	verification := Verification{Status: status, CheckedAt: formatISO(now), Source: "order-detail", OrderID: orderID, Checks: checks}
	if code, present := order["code"]; present {
		verification.OrderCode = padCode(jsString(code))
	}
	return verification, nil
}

// verifyCreated relee GET /order/{id}/detail?full=true y compara con el payload. Sin ID
// inequívoco en la respuesta no se infiere el éxito.
func verifyCreated(ctx context.Context, api API, response json.RawMessage, payload Payload, now func() time.Time) Verification {
	orderID := responseOrderID(response)
	if orderID == "" {
		return Verification{
			Status: VerificationInconclusive, CheckedAt: formatISO(now()), Source: "create-response", Checks: []Check{},
			Error: "La respuesta de creación no contiene un ID inequívoco; no se infiere éxito ni se reintenta.",
		}
	}
	detail, err := get(ctx, api, "/order/"+encodeURIComponent(orderID)+"/detail?full=true")
	if err == nil {
		var verification Verification
		if verification, err = verificationOf(detail, payload, orderID, now()); err == nil {
			return verification
		}
	}
	return Verification{Status: VerificationInconclusive, CheckedAt: formatISO(now()), Source: "order-detail", Checks: []Check{}, Error: err.Error()}
}
