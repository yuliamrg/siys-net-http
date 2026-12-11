package equipment

import (
	"context"
	"strconv"

	domain "github.com/yuliamrg/siys-net-http/internal/domain/equipment"
	"github.com/yuliamrg/siys-net-http/internal/mutation"
)

// Import crea varias fichas con una sola llamada `POST equipment/import`. Las que ya existen
// por nombre se omiten (alreadyExists). La verificación relee la lista de la sede.
func Import(env Env, subsidiary string, fichas []map[string]any) mutation.Operation {
	return mutation.Operation{
		Name:   "equipment-import",
		Params: map[string]any{"subsidiary": subsidiary, "count": len(fichas)},
		Plan: func(ctx context.Context) (mutation.Plan, error) {
			rows, err := env.prepare(ctx, subsidiary, fichas, true)
			if err != nil {
				return mutation.Plan{}, err
			}
			customer, err := env.customerOf(ctx, subsidiary)
			if err != nil {
				return mutation.Plan{}, err
			}
			current, err := env.bySubsidiary(ctx, subsidiary)
			if err != nil {
				return mutation.Plan{}, err
			}
			index := indexByName(current)
			plan := mutation.Plan{}
			var pending []prepared
			var data []any
			var changes []mutation.Change
			for _, row := range rows {
				if existing := index[domain.Fold(row.Name)]; len(existing) > 0 {
					plan.Items = append(plan.Items, mutation.Item{
						Key: row.Name, Label: "Importar «" + row.Name + "»", Status: mutation.StatusAlreadyExists,
						Details: map[string]any{"_id": domain.Text(existing[0], "_id")},
						Notes:   existsNote(existing),
					})
					continue
				}
				entry := map[string]any{}
				for k, v := range row.Fields {
					entry[k] = v
				}
				entry["subsidiary"], entry["customer"] = subsidiary, customer
				data = append(data, entry)
				pending = append(pending, row)
				summary := map[string]any{}
				for _, c := range createChanges(row) {
					summary[c.Field] = c.After
				}
				changes = append(changes, mutation.Change{Field: row.Name, After: summary})
			}
			if len(pending) == 0 {
				return plan, nil
			}
			plan.Items = append(plan.Items, mutation.Item{
				Key:     "import",
				Label:   "Importar " + strconv.Itoa(len(pending)) + " equipos en una sola llamada",
				Changes: changes,
				Write:   &mutation.Write{Method: "POST", Path: "equipment/import", Body: map[string]any{"data": data}},
				Verify:  verifyImported(env, subsidiary, pending),
			})
			return plan, nil
		},
	}
}

func verifyImported(env Env, subsidiary string, pending []prepared) func(context.Context) (mutation.Check, error) {
	return func(ctx context.Context) (mutation.Check, error) {
		current, err := env.bySubsidiary(ctx, subsidiary)
		if err != nil {
			return mutation.Check{}, err
		}
		index := indexByName(current)
		created := make([]any, 0, len(pending))
		found, duplicated := 0, 0
		for _, row := range pending {
			matches := index[domain.Fold(row.Name)]
			switch len(matches) {
			case 0:
			case 1:
				found++
				created = append(created, map[string]any{"name": row.Name, "_id": domain.Text(matches[0], "_id")})
			default:
				duplicated++
			}
		}
		details := map[string]any{"created": created, "found": found, "expected": len(pending)}
		switch {
		case duplicated > 0:
			return mutation.Check{Verdict: mutation.Unexpected, Reason: strconv.Itoa(duplicated) + " nombres aparecen repetidos tras importar", Details: details}, nil
		case found == len(pending):
			return mutation.Check{Verdict: mutation.Applied, Details: details}, nil
		case found == 0:
			return mutation.Check{Verdict: mutation.NotApplied, Reason: "ninguno de los equipos aparece en la lista de la sede", Details: details}, nil
		}
		return mutation.Check{Verdict: mutation.Unexpected, Reason: "solo " + strconv.Itoa(found) + " de " + strconv.Itoa(len(pending)) + " equipos aparecen en la lista de la sede", Details: details}, nil
	}
}
