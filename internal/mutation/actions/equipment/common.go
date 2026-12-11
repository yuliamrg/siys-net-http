// Package equipment declara las acciones de escritura de equipos para el motor de
// internal/mutation. Cada archivo es una acción: qué lee, qué escribe y qué verifica. La verdad
// es siempre la relectura: no se depende de la forma de las respuestas de los POST, PUT y DELETE.
package equipment

import (
	"context"
	"net/url"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
	domain "github.com/yuliamrg/siys-net-http/internal/domain/equipment"
)

// API es lo único que las acciones leen de SIYS. Las escrituras no pasan por aquí: las hace el
// motor, que no reintenta.
type API interface {
	GetJSON(ctx context.Context, path string, target any) error
}

// Env agrupa las dependencias de las acciones.
type Env struct {
	API API
	Now func() time.Time
}

func (e Env) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now()
}

func (e Env) raw(ctx context.Context, path string) (any, error) {
	var out any
	if err := e.API.GetJSON(ctx, path, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (e Env) list(ctx context.Context, path string) ([]map[string]any, error) {
	raw, err := e.raw(ctx, path)
	if err != nil {
		return nil, err
	}
	items, err := domain.Items(raw)
	if err != nil {
		return nil, invalidResponse("GET /" + path)
	}
	return items, nil
}

// detail lee `equipment/{id}/detail` en vivo. Un 404 es un error de uso (el ID no existe).
func (e Env) detail(ctx context.Context, id string) (map[string]any, error) {
	raw, err := e.raw(ctx, "equipment/"+id+"/detail")
	if err != nil {
		if isNotFound(err) {
			return nil, clierr.Newf(clierr.Usage, "equipment.not_found", "No existe un equipo con ID %s.", id)
		}
		return nil, err
	}
	record, ok := raw.(map[string]any)
	if !ok {
		return nil, invalidResponse("GET /equipment/" + id + "/detail")
	}
	return record, nil
}

func (e Env) bySubsidiary(ctx context.Context, subsidiary string) ([]map[string]any, error) {
	return e.list(ctx, "equipment?subsidiary="+url.QueryEscape(subsidiary))
}

// catalog lee solo los catálogos que hacen falta.
func (e Env) catalog(ctx context.Context, types, refrigerants bool) (domain.Catalog, error) {
	var c domain.Catalog
	var err error
	if types {
		if c.Types, err = e.list(ctx, "equipment-type"); err != nil {
			return c, err
		}
	}
	if refrigerants {
		if c.Refrigerants, err = e.list(ctx, "refrigerante"); err != nil {
			return c, err
		}
	}
	return c, nil
}

// customerOf obtiene el cliente de la sede con el lector genérico de SIYS.
func (e Env) customerOf(ctx context.Context, subsidiary string) (string, error) {
	path := "crud/findOne?c=subsidiaries&f=" + url.QueryEscape(`{"_id":"`+subsidiary+`"}`) + "&p=" + url.QueryEscape(`{"customer":1,"name":1}`)
	raw, err := e.raw(ctx, path)
	if err != nil {
		return "", err
	}
	record := unwrapRecord(raw)
	if record == nil || domain.Text(record, "_id") == "" && record["customer"] == nil {
		return "", clierr.Newf(clierr.Usage, "equipment.subsidiary.not_found", "No se encontró la sede %s en SIYS.", subsidiary)
	}
	customer := domain.IDOf(record["customer"])
	if customer == "" {
		return "", clierr.Newf(clierr.Usage, "equipment.subsidiary.no_customer", "La sede %s no tiene cliente asociado.", subsidiary)
	}
	return customer, nil
}

func unwrapRecord(raw any) map[string]any {
	switch v := raw.(type) {
	case map[string]any:
		if _, hasCustomer := v["customer"]; !hasCustomer {
			if inner := unwrapRecord(v["data"]); inner != nil {
				return inner
			}
		}
		return v
	case []any:
		if len(v) == 1 {
			return unwrapRecord(v[0])
		}
	}
	return nil
}

// checkLocation exige que la locación exista en la sede (`GET location?subsidiary=`).
func (e Env) checkLocation(ctx context.Context, subsidiary, location string) error {
	raw, err := e.raw(ctx, "location?subsidiary="+url.QueryEscape(subsidiary))
	if err != nil {
		return err
	}
	if !containsID(raw, location) {
		return clierr.Newf(clierr.Usage, "equipment.location.not_found", "La locación %s no existe en la sede %s.", location, subsidiary)
	}
	return nil
}

// containsID busca un _id en cualquier nivel de la respuesta (el árbol de locaciones puede anidarse).
func containsID(v any, id string) bool {
	switch x := v.(type) {
	case map[string]any:
		if domain.Text(x, "_id") == id {
			return true
		}
		for _, child := range x {
			if containsID(child, id) {
				return true
			}
		}
	case []any:
		for _, child := range x {
			if containsID(child, id) {
				return true
			}
		}
	}
	return false
}

func isNotFound(err error) bool { return clierr.As(err).HTTPStatus == 404 }

func invalidResponse(operation string) error {
	e := clierr.Newf(clierr.Network, "invalid_response", "El servicio devolvió una respuesta inesperada durante %s.", operation)
	e.Operation = operation
	return e
}

// withContext antepone un contexto al mensaje de un error de uso conservando su código.
func withContext(err error, prefix string) error {
	typed := clierr.As(err)
	if typed.Category != clierr.Usage {
		return err
	}
	return clierr.New(clierr.Usage, typed.Code, prefix+": "+typed.Message)
}

// refDisplay muestra una referencia como «Nombre (id)».
func refDisplay(name, id string) any {
	switch {
	case id == "":
		return nil
	case name == "" || name == id:
		return id
	}
	return name + " (" + id + ")"
}

// fieldAfter es el valor «después» de un campo en el plan: nombre e id si es una referencia.
func fieldAfter(field string, value any, names map[string]string) any {
	if name, ok := names[field]; ok {
		return refDisplay(name, domain.Scalar(value))
	}
	return value
}
