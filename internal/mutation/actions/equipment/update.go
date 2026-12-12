package equipment

import (
	"context"
	"strings"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
	domain "github.com/yuliamrg/siys-net-http/internal/domain/equipment"
	"github.com/yuliamrg/siys-net-http/internal/mutation"
)

// Edit aplica los `set` a equipos existentes con un PUT del objeto completo: parte de TODOS los
// campos editables de la lectura viva, cambia solo lo pedido y deja el resto intacto. Nunca
// envía campos calculados por el servidor.
func Edit(env Env, updates []Update) mutation.Operation {
	return mutation.Operation{
		Name:   "equipment-update",
		Params: map[string]any{"count": len(updates)},
		Plan: func(ctx context.Context) (mutation.Plan, error) {
			// El catálogo de refrigerantes se carga siempre: hace falta para reparar refrigerantes
			// guardados como texto, que el servidor rechaza en el PUT.
			needTypes, needRefrigerants := false, true
			for _, u := range updates {
				t, r := domain.NeedsCatalog(u.Set)
				needTypes, needRefrigerants = needTypes || t, needRefrigerants || r
			}
			catalog, err := env.catalog(ctx, needTypes, needRefrigerants)
			if err != nil {
				return mutation.Plan{}, err
			}
			plan := mutation.Plan{}
			for _, u := range updates {
				item, err := env.planUpdate(ctx, catalog, u)
				if err != nil {
					return mutation.Plan{}, withContext(err, "Equipo "+u.ID)
				}
				plan.Items = append(plan.Items, item)
			}
			return plan, nil
		},
	}
}

func (e Env) planUpdate(ctx context.Context, catalog domain.Catalog, u Update) (mutation.Item, error) {
	live, err := e.detail(ctx, u.ID)
	if err != nil {
		return mutation.Item{}, err
	}
	name := domain.Text(live, "name")
	label := "Actualizar «" + name + "» (" + u.ID + ")"
	before := domain.EditableBody(live)
	if _, wantsState := u.Set["state"]; wantsState && domain.Text(live, "state") == "4" {
		return mutation.Item{}, clierr.New(clierr.Usage, "equipment.update.retired", "El equipo está dado de baja: usa restore antes de cambiar su estado.")
	}
	currentType, _ := before["type"].(string)
	currentSub, _ := before["sub_type"].(string)
	resolved, err := catalog.Resolve(u.Set, currentType, currentSub)
	if err != nil {
		return mutation.Item{}, err
	}
	if err := repairLegacyRefrigerant(catalog, before, resolved); err != nil {
		return mutation.Item{}, err
	}
	if loc, _ := resolved.Fields["location"].(string); loc != "" {
		if err := e.checkLocation(ctx, domain.SubsidiaryID(live), loc); err != nil {
			return mutation.Item{}, err
		}
	}
	var changes []mutation.Change
	for _, field := range domain.EditableFields() {
		want, inSet := resolved.Fields[field]
		if !inSet {
			continue
		}
		if domain.SameValue(before[field], want) {
			continue
		}
		changes = append(changes, mutation.Change{
			Field:  field,
			Before: beforeDisplay(live, field),
			After:  fieldAfter(field, want, resolved.Names),
		})
	}
	item := mutation.Item{Key: u.ID, Label: label, Changes: changes, Details: map[string]any{"_id": u.ID}}
	if len(changes) == 0 {
		item.Status = mutation.StatusAlreadyApplied
		item.Notes = []string{"todos los campos ya tienen el valor pedido"}
		return item, nil
	}
	subsidiary, customer := domain.SubsidiaryID(live), domain.CustomerID(live)
	if subsidiary == "" || customer == "" {
		return mutation.Item{}, clierr.New(clierr.Network, "invalid_response", "La lectura del equipo no trae su sede o su cliente; no se puede armar el PUT completo.")
	}
	body := map[string]any{}
	for k, v := range before {
		body[k] = v
	}
	for k, v := range resolved.Fields {
		body[k] = v
	}
	body["_id"], body["subsidiary"], body["customer"] = u.ID, subsidiary, customer
	item.Write = &mutation.Write{Method: "PUT", Path: "equipment", Body: body}
	item.Verify = verifyUpdated(e, u.ID, before, resolved.Fields, changes)
	return item, nil
}

// beforeDisplay muestra el valor actual de un campo; las referencias, con su nombre.
func beforeDisplay(live map[string]any, field string) any {
	switch field {
	case "type":
		return refDisplay(domain.Ref(live["type"]), domain.IDOf(live["type"]))
	case "sub_type":
		return refDisplay(domain.SubTypeName(live), domain.IDOf(live["sub_type"]))
	case "location", "refrigerant":
		return refDisplay(domain.Ref(live[field]), domain.IDOf(live[field]))
	}
	if v, ok := live[field]; ok {
		return v
	}
	return nil
}

// verifyUpdated relee el detalle y exige que cada campo de set tenga el valor pedido y que
// ningún otro campo editable haya cambiado.
func verifyUpdated(e Env, id string, before, want map[string]any, changes []mutation.Change) func(context.Context) (mutation.Check, error) {
	changed := map[string]bool{}
	for _, c := range changes {
		changed[c.Field] = true
	}
	return func(ctx context.Context) (mutation.Check, error) {
		live, err := e.detail(ctx, id)
		if err != nil {
			return mutation.Check{}, err
		}
		after := domain.EditableBody(live)
		var wrongSet, others []string
		revertedAll := true
		for _, field := range domain.EditableFields() {
			if wanted, inSet := want[field]; inSet {
				if !domain.SameValue(after[field], wanted) {
					wrongSet = append(wrongSet, field)
				}
				if changed[field] && !domain.SameValue(after[field], before[field]) {
					revertedAll = false
				}
				continue
			}
			if !domain.SameValue(after[field], before[field]) {
				others = append(others, field)
			}
		}
		switch {
		case len(wrongSet) == 0 && len(others) == 0:
			return mutation.Check{Verdict: mutation.Applied}, nil
		case len(others) == 0 && revertedAll:
			return mutation.Check{Verdict: mutation.NotApplied, Reason: "los campos siguen con su valor anterior: " + strings.Join(wrongSet, ", ")}, nil
		}
		reason := ""
		if len(wrongSet) > 0 {
			reason = "campos que no quedaron con el valor pedido: " + strings.Join(wrongSet, ", ")
		}
		if len(others) > 0 {
			if reason != "" {
				reason += "; "
			}
			reason += "campos no pedidos que cambiaron: " + strings.Join(others, ", ")
		}
		return mutation.Check{Verdict: mutation.Unexpected, Reason: reason}, nil
	}
}

// repairLegacyRefrigerant corrige el refrigerante guardado como texto (lo deja así la
// importación masiva de la web). El modelo del servidor lo define como ObjectId, así que un PUT
// con ese texto falla con CastError. Si el texto existe en el catálogo se reemplaza por su _id;
// si no existe, se exige indicar refrigerant en set antes de escribir.
func repairLegacyRefrigerant(catalog domain.Catalog, before map[string]any, resolved domain.Resolved) error {
	if _, inSet := resolved.Fields["refrigerant"]; inSet {
		return nil
	}
	current, _ := before["refrigerant"].(string)
	if current == "" || domain.ValidateID("refrigerant", current) == nil {
		return nil
	}
	fixed, err := catalog.Resolve(map[string]any{"refrigerant": current}, "", "")
	if err != nil {
		return clierr.Newf(clierr.Usage, "equipment.update.legacy_refrigerant",
			"El refrigerante guardado «%s» es texto y no existe en el catálogo; SIYS rechaza editar el equipo así. Indica \"refrigerant\" en set con un nombre del catálogo (siys equipment types) o null.", current)
	}
	resolved.Fields["refrigerant"] = fixed.Fields["refrigerant"]
	if resolved.Names != nil {
		resolved.Names["refrigerant"] = fixed.Names["refrigerant"]
	}
	return nil
}
