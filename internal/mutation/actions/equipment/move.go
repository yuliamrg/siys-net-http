package equipment

import (
	"context"
	"strings"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
	domain "github.com/yuliamrg/siys-net-http/internal/domain/equipment"
	"github.com/yuliamrg/siys-net-http/internal/mutation"
)

// Move cambia la locación o el equipo padre dentro de la sede: PUT equipment/set-location con
// {location, equipment, father}; lo que no se indica va como null.
func Move(env Env, id, location, father string) (mutation.Operation, error) {
	if err := domain.ValidateID("El ID del equipo", id); err != nil {
		return mutation.Operation{}, err
	}
	if location == "" && father == "" {
		return mutation.Operation{}, clierr.New(clierr.Usage, "equipment.move.target", "Indica --location o --father (al menos uno).")
	}
	if location != "" {
		if err := domain.ValidateID("--location", location); err != nil {
			return mutation.Operation{}, err
		}
	}
	if father != "" {
		if err := domain.ValidateID("--father", father); err != nil {
			return mutation.Operation{}, err
		}
		if father == id {
			return mutation.Operation{}, clierr.New(clierr.Usage, "equipment.move.self", "Un equipo no puede ser su propio padre.")
		}
	}
	return mutation.Operation{
		Name:   "equipment-move",
		Params: map[string]any{"id": id, "location": nullable(location), "father": nullable(father)},
		Plan: func(ctx context.Context) (mutation.Plan, error) {
			live, err := env.detail(ctx, id)
			if err != nil {
				return mutation.Plan{}, err
			}
			subsidiary := domain.SubsidiaryID(live)
			currentLocation, currentFather := domain.IDOf(live["location"]), domain.IDOf(live["father"])
			item := mutation.Item{
				Key:     id,
				Label:   "Mover «" + domain.Text(live, "name") + "» (" + id + ")",
				Details: map[string]any{"_id": id},
			}
			if (location == "" || location == currentLocation) && (father == "" || father == currentFather) {
				item.Status = mutation.StatusAlreadyApplied
				item.Notes = []string{"la locación y el padre pedidos ya están asignados"}
				return mutation.Plan{Items: []mutation.Item{item}}, nil
			}
			if location != "" {
				if err := env.checkLocation(ctx, subsidiary, location); err != nil {
					return mutation.Plan{}, err
				}
				item.Changes = append(item.Changes, mutation.Change{Field: "location", Before: nullable(currentLocation), After: location})
			} else if currentLocation != "" {
				item.Notes = append(item.Notes, "no indicaste --location: se envía null y el servidor podría limpiar la locación actual; la verificación lo detecta")
			}
			if father != "" {
				siblings, err := env.bySubsidiary(ctx, subsidiary)
				if err != nil {
					return mutation.Plan{}, err
				}
				if !hasID(siblings, father) {
					return mutation.Plan{}, clierr.Newf(clierr.Usage, "equipment.move.father_not_found", "El equipo padre %s no existe en la sede del equipo.", father)
				}
				item.Changes = append(item.Changes, mutation.Change{Field: "father", Before: nullable(currentFather), After: father})
			} else if currentFather != "" {
				item.Notes = append(item.Notes, "no indicaste --father: se envía null y el servidor podría quitar el padre actual; la verificación lo detecta")
			}
			item.Write = &mutation.Write{Method: "PUT", Path: "equipment/set-location", Body: map[string]any{
				"location": nullable(location), "equipment": id, "father": nullable(father),
			}}
			before := domain.EditableBody(live)
			item.Verify = func(ctx context.Context) (mutation.Check, error) {
				after, err := env.detail(ctx, id)
				if err != nil {
					return mutation.Check{}, err
				}
				now := domain.EditableBody(after)
				var wrong, moved []string
				for _, field := range domain.EditableFields() {
					if field == "location" && location != "" {
						continue
					}
					if !domain.SameValue(now[field], before[field]) {
						wrong = append(wrong, field)
					}
				}
				if location != "" {
					if domain.IDOf(after["location"]) == location {
						moved = append(moved, "location")
					} else if domain.IDOf(after["location"]) != currentLocation {
						wrong = append(wrong, "location")
					}
				}
				newFather := domain.IDOf(after["father"])
				if father != "" {
					if newFather == father {
						moved = append(moved, "father")
					} else if newFather != currentFather {
						wrong = append(wrong, "father")
					}
				} else if newFather != currentFather {
					wrong = append(wrong, "father")
				}
				requested := 0
				for _, v := range []string{location, father} {
					if v != "" {
						requested++
					}
				}
				switch {
				case len(wrong) == 0 && len(moved) == requested:
					return mutation.Check{Verdict: mutation.Applied}, nil
				case len(wrong) == 0 && len(moved) == 0:
					return mutation.Check{Verdict: mutation.NotApplied, Reason: "la locación y el padre siguen igual que antes"}, nil
				}
				return mutation.Check{Verdict: mutation.Unexpected, Reason: "la relectura no coincide con lo pedido; campos distintos a lo esperado: " + strings.Join(wrong, ", ")}, nil
			}
			return mutation.Plan{Items: []mutation.Item{item}}, nil
		},
	}, nil
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func hasID(items []map[string]any, id string) bool {
	for _, it := range items {
		if domain.Text(it, "_id") == id {
			return true
		}
	}
	return false
}
