package equipment

import (
	"context"
	"strconv"

	domain "github.com/yuliamrg/siys-net-http/internal/domain/equipment"
	"github.com/yuliamrg/siys-net-http/internal/mutation"
)

// prepared es una ficha con sus referencias resueltas contra los catálogos vivos.
type prepared struct {
	Name   string
	Fields map[string]any    // listos para enviar (sin valores vacíos)
	Names  map[string]string // nombres legibles de las referencias resueltas
}

// prepare resuelve las fichas contra el catálogo vivo y valida las locaciones. Todo fallo es
// un error de uso antes de escribir nada.
func (e Env) prepare(ctx context.Context, subsidiary string, fichas []map[string]any, forImport bool) ([]prepared, error) {
	needTypes, needRefrigerants := false, false
	for _, f := range fichas {
		t, r := domain.NeedsCatalog(f)
		needTypes, needRefrigerants = needTypes || t, needRefrigerants || r
	}
	catalog, err := e.catalog(ctx, needTypes, needRefrigerants)
	if err != nil {
		return nil, err
	}
	locationChecked := map[string]bool{}
	out := make([]prepared, 0, len(fichas))
	for i, ficha := range fichas {
		label := "Ficha " + strconv.Itoa(i+1) + " («" + ficha["name"].(string) + "»)"
		resolved, err := catalog.Resolve(ficha, "", "")
		if err != nil {
			return nil, withContext(err, label)
		}
		fields := map[string]any{}
		for k, v := range resolved.Fields {
			if !domain.IsEmpty(v) {
				fields[k] = v
			}
		}
		// La UI manda el refrigerante como texto en la importación masiva, pero el modelo del
		// servidor lo define como ObjectId: el texto queda guardado y luego hace fallar todo PUT
		// del equipo (CastError observado el 2026-12-11). Por eso se envía siempre el _id.
		_ = forImport
		if loc, _ := fields["location"].(string); loc != "" && !locationChecked[loc] {
			if err := e.checkLocation(ctx, subsidiary, loc); err != nil {
				return nil, withContext(err, label)
			}
			locationChecked[loc] = true
		}
		out = append(out, prepared{Name: ficha["name"].(string), Fields: fields, Names: resolved.Names})
	}
	return out, nil
}

// indexByName agrupa los equipos de la sede por nombre normalizado.
func indexByName(items []map[string]any) map[string][]map[string]any {
	index := map[string][]map[string]any{}
	for _, item := range items {
		key := domain.Fold(domain.Text(item, "name"))
		index[key] = append(index[key], item)
	}
	return index
}

func existsNote(existing []map[string]any) []string {
	var notes []string
	if domain.Text(existing[0], "state") == "4" {
		notes = append(notes, "el equipo existente está dado de baja; usa restore si quieres reactivarlo")
	}
	if len(existing) > 1 {
		notes = append(notes, "hay "+strconv.Itoa(len(existing))+" equipos con ese nombre en la sede; se informa el primero")
	}
	return notes
}

func createChanges(p prepared) []mutation.Change {
	changes := make([]mutation.Change, 0, len(p.Fields))
	for _, name := range domain.EditableFields() {
		if v, ok := p.Fields[name]; ok {
			changes = append(changes, mutation.Change{Field: name, After: fieldAfter(name, v, p.Names)})
		}
	}
	return changes
}

// Create crea las fichas en la sede: POST equipment por ficha, con idempotencia por nombre.
func Create(env Env, subsidiary string, fichas []map[string]any) mutation.Operation {
	return mutation.Operation{
		Name:   "equipment-create",
		Params: map[string]any{"subsidiary": subsidiary, "count": len(fichas)},
		Plan: func(ctx context.Context) (mutation.Plan, error) {
			rows, err := env.prepare(ctx, subsidiary, fichas, false)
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
			for _, row := range rows {
				if existing := index[domain.Fold(row.Name)]; len(existing) > 0 {
					plan.Items = append(plan.Items, mutation.Item{
						Key: row.Name, Label: "Crear «" + row.Name + "»", Status: mutation.StatusAlreadyExists,
						Details: map[string]any{"_id": domain.Text(existing[0], "_id")},
						Notes:   existsNote(existing),
					})
					continue
				}
				body := map[string]any{}
				for k, v := range row.Fields {
					body[k] = v
				}
				body["subsidiary"], body["customer"] = subsidiary, customer
				row := row
				plan.Items = append(plan.Items, mutation.Item{
					Key:     row.Name,
					Label:   "Crear «" + row.Name + "»",
					Changes: createChanges(row),
					Write:   &mutation.Write{Method: "POST", Path: "equipment", Body: body},
					Verify:  verifyCreated(env, subsidiary, row),
				})
			}
			return plan, nil
		},
	}
}

// verifyCreated relee la lista de la sede y localiza el equipo por nombre.
func verifyCreated(env Env, subsidiary string, row prepared) func(context.Context) (mutation.Check, error) {
	return func(ctx context.Context) (mutation.Check, error) {
		current, err := env.bySubsidiary(ctx, subsidiary)
		if err != nil {
			return mutation.Check{}, err
		}
		matches := indexByName(current)[domain.Fold(row.Name)]
		switch len(matches) {
		case 0:
			return mutation.Check{Verdict: mutation.NotApplied, Reason: "el equipo no aparece en la lista de la sede"}, nil
		case 1:
			if want, _ := row.Fields["type"].(string); want != "" && domain.IDOf(matches[0]["type"]) != want {
				return mutation.Check{Verdict: mutation.Unexpected, Reason: "el equipo existe pero su tipo no coincide con el pedido"}, nil
			}
			return mutation.Check{Verdict: mutation.Applied, Details: map[string]any{"_id": domain.Text(matches[0], "_id")}}, nil
		}
		return mutation.Check{Verdict: mutation.Unexpected, Reason: strconv.Itoa(len(matches)) + " equipos con ese nombre en la sede tras crear"}, nil
	}
}
