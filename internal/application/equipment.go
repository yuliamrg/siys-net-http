package application

import (
	"context"
	"net/url"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/domain/equipment"
)

// Reader es lo único que los casos de uso de equipos necesitan de SIYS.
type Reader interface {
	GetJSON(ctx context.Context, path string, target any) error
}

// EquipmentService agrupa las lecturas de equipos.
type EquipmentService struct {
	API Reader
	Now func() time.Time
}

// ListQuery filtra la lista de equipos; exactamente uno de Customer o Subsidiary.
type ListQuery struct {
	Customer   string
	Subsidiary string
	Active     bool
}

// List lee `equipment?customer=` o `equipment?subsidiary=` (+ `&active=1`).
func (s EquipmentService) List(ctx context.Context, q ListQuery) ([]map[string]any, error) {
	if (q.Customer == "") == (q.Subsidiary == "") {
		return nil, clierr.New(clierr.Usage, "equipment.list.scope", "Indica --customer o --subsidiary (solo uno).")
	}
	var path string
	if q.Customer != "" {
		if err := equipment.ValidateID("--customer", q.Customer); err != nil {
			return nil, err
		}
		path = "equipment?customer=" + url.QueryEscape(q.Customer)
	} else {
		if err := equipment.ValidateID("--subsidiary", q.Subsidiary); err != nil {
			return nil, err
		}
		path = "equipment?subsidiary=" + url.QueryEscape(q.Subsidiary)
	}
	if q.Active {
		path += "&active=1"
	}
	return s.items(ctx, path)
}

// Detail es la ficha de un equipo con sus archivos.
type Detail struct {
	Equipment map[string]any
	Files     []map[string]any
}

// Show lee `equipment/{id}/detail` y `equipment/{id}/files`.
func (s EquipmentService) Show(ctx context.Context, id string) (Detail, error) {
	if err := equipment.ValidateID("El ID del equipo", id); err != nil {
		return Detail{}, err
	}
	var detail any
	if err := s.API.GetJSON(ctx, "equipment/"+id+"/detail", &detail); err != nil {
		return Detail{}, err
	}
	record, ok := detail.(map[string]any)
	if !ok {
		return Detail{}, invalidResponse("GET /equipment/" + id + "/detail")
	}
	files, err := s.items(ctx, "equipment/"+id+"/files")
	if err != nil {
		return Detail{}, err
	}
	return Detail{Equipment: record, Files: files}, nil
}

// History lee los mantenimientos del equipo entre start y end (YYYY-MM-DD). Por defecto,
// desde un año atrás hasta hoy.
func (s EquipmentService) History(ctx context.Context, id, start, end string) ([]map[string]any, error) {
	if err := equipment.ValidateID("El ID del equipo", id); err != nil {
		return nil, err
	}
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	endDate, err := parseDate("--end", end, now())
	if err != nil {
		return nil, err
	}
	startDate, err := parseDate("--start", start, endDate.AddDate(-1, 0, 0))
	if err != nil {
		return nil, err
	}
	if startDate.After(endDate) {
		return nil, clierr.New(clierr.Usage, "equipment.history.range", "--start no puede ser posterior a --end.")
	}
	path := "maintenance/by-filter?equipment=" + id + "&start=" + startDate.Format(dateLayout) + "&end=" + endDate.Format(dateLayout)
	return s.items(ctx, path)
}

// Types es el catálogo que usa el formulario de equipos.
type Types struct {
	Types        []map[string]any
	Refrigerants []map[string]any
	Controls     []string
}

// Types lee `equipment-type` y `refrigerante` y añade la lista fija de controles.
func (s EquipmentService) Types(ctx context.Context) (Types, error) {
	types, err := s.items(ctx, "equipment-type")
	if err != nil {
		return Types{}, err
	}
	refrigerants, err := s.items(ctx, "refrigerante")
	if err != nil {
		return Types{}, err
	}
	return Types{Types: types, Refrigerants: refrigerants, Controls: equipment.Controls}, nil
}

const dateLayout = "2006-01-02"

func parseDate(flag, value string, fallback time.Time) (time.Time, error) {
	if value == "" {
		return time.Date(fallback.Year(), fallback.Month(), fallback.Day(), 0, 0, 0, 0, time.UTC), nil
	}
	parsed, err := time.Parse(dateLayout, value)
	if err != nil {
		return time.Time{}, clierr.Newf(clierr.Usage, "equipment.date.invalid", "%s debe tener el formato YYYY-MM-DD.", flag)
	}
	return parsed, nil
}

func (s EquipmentService) items(ctx context.Context, path string) ([]map[string]any, error) {
	var raw any
	if err := s.API.GetJSON(ctx, path, &raw); err != nil {
		return nil, err
	}
	items, err := equipment.Items(raw)
	if err != nil {
		return nil, invalidResponse("GET /" + path)
	}
	return items, nil
}

func invalidResponse(operation string) error {
	e := clierr.Newf(clierr.Network, "invalid_response", "El servicio devolvió una respuesta inesperada durante %s.", operation)
	e.Operation = operation
	return e
}
