package equipment

import (
	"context"
	"strings"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
	domain "github.com/yuliamrg/siys-net-http/internal/domain/equipment"
	"github.com/yuliamrg/siys-net-http/internal/mutation"
)

// AddRefrigerant agrega una entrada al catálogo de refrigerantes de SIYS (POST refrigerante con
// {nombre}), el mismo que usa la pantalla Configuración → Refrigerantes. Es idempotente: si ya
// existe un refrigerante equivalente (comparando sin mayúsculas, espacios ni guiones), no escribe.
func AddRefrigerant(env Env, name string) (mutation.Operation, error) {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 40 {
		return mutation.Operation{}, clierr.New(clierr.Usage, "refrigerant.name", "Indica el nombre del refrigerante (1 a 40 caracteres).")
	}
	return mutation.Operation{
		Name:   "refrigerant-add",
		Params: map[string]any{"nombre": name},
		Plan: func(ctx context.Context) (mutation.Plan, error) {
			current, err := env.list(ctx, "refrigerante")
			if err != nil {
				return mutation.Plan{}, err
			}
			item := mutation.Item{Key: name, Label: "Agregar refrigerante «" + name + "» al catálogo"}
			if match := findRefrigerant(current, name); match != nil {
				item.Status = mutation.StatusAlreadyExists
				item.Details = map[string]any{"_id": domain.Text(match, "_id"), "nombre": domain.Text(match, "nombre")}
				item.Notes = []string{"ya existe como «" + domain.Text(match, "nombre") + "»"}
				return mutation.Plan{Items: []mutation.Item{item}}, nil
			}
			item.Changes = []mutation.Change{{Field: "nombre", After: name}}
			item.Write = &mutation.Write{Method: "POST", Path: "refrigerante", Body: map[string]any{"nombre": name}}
			item.Verify = func(ctx context.Context) (mutation.Check, error) {
				after, err := env.list(ctx, "refrigerante")
				if err != nil {
					return mutation.Check{}, err
				}
				var found []map[string]any
				for _, r := range after {
					if domain.CatalogKey(domain.Text(r, "nombre")) == domain.CatalogKey(name) {
						found = append(found, r)
					}
				}
				switch len(found) {
				case 0:
					return mutation.Check{Verdict: mutation.NotApplied, Reason: "el refrigerante no aparece en el catálogo"}, nil
				case 1:
					return mutation.Check{Verdict: mutation.Applied, Details: map[string]any{"_id": domain.Text(found[0], "_id")}}, nil
				}
				return mutation.Check{Verdict: mutation.Unexpected, Reason: "el refrigerante aparece repetido en el catálogo"}, nil
			}
			return mutation.Plan{Items: []mutation.Item{item}}, nil
		},
	}, nil
}

func findRefrigerant(list []map[string]any, name string) map[string]any {
	for _, r := range list {
		if domain.CatalogKey(domain.Text(r, "nombre")) == domain.CatalogKey(name) {
			return r
		}
	}
	return nil
}
