package equipment

import (
	"context"
	"net/url"
	"strconv"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
	domain "github.com/yuliamrg/siys-net-http/internal/domain/equipment"
	"github.com/yuliamrg/siys-net-http/internal/mutation"
)

// DeleteFlags son las confirmaciones reforzadas que exige borrar.
type DeleteFlags struct {
	Understand       bool // --i-understand-delete
	ForceWithHistory bool // --force-with-history
}

// Delete borra un equipo (DELETE equipment/{id}), a diferencia de Retire probablemente
// irreversible. Sin las banderas reforzadas, el plan queda bloqueado y solo se simula.
func Delete(env Env, id string, flags DeleteFlags) (mutation.Operation, error) {
	if err := domain.ValidateID("El ID del equipo", id); err != nil {
		return mutation.Operation{}, err
	}
	return mutation.Operation{
		Name:   "equipment-delete",
		Params: map[string]any{"id": id, "iUnderstandDelete": flags.Understand, "forceWithHistory": flags.ForceWithHistory},
		Plan: func(ctx context.Context) (mutation.Plan, error) {
			live, err := env.detail(ctx, id)
			if err != nil {
				return mutation.Plan{}, err
			}
			subsidiary := domain.SubsidiaryID(live)
			subsidiaryName := domain.Ref(live["subsidiary"])
			history, err := env.list(ctx, "maintenance/by-filter?equipment="+url.QueryEscape(id)+"&start=2000-01-01&end="+env.now().Format("2006-01-02"))
			if err != nil {
				return mutation.Plan{}, err
			}
			name := domain.Text(live, "name")
			item := mutation.Item{
				Key:   id,
				Label: "Borrar «" + name + "» (" + id + ")",
				Details: map[string]any{
					"_id": id, "name": name, "subsidiary": subsidiaryName, "maintenances": len(history),
				},
				Notes: []string{
					"nombre: " + name,
					"sede: " + subsidiaryName,
					"mantenimientos: " + strconv.Itoa(len(history)),
					"dar de baja (retire) es reversible; borrar probablemente no lo es",
				},
				Write: &mutation.Write{Method: "DELETE", Path: "equipment/" + id},
			}
			item.Verify = func(ctx context.Context) (mutation.Check, error) {
				raw, err := env.raw(ctx, "equipment/"+id+"/detail")
				if err != nil {
					if isNotFound(err) {
						return mutation.Check{Verdict: mutation.Applied, Details: map[string]any{"detail": "404"}}, nil
					}
					// SIYS responde a un equipo inexistente con HTTP 500 («Cannot read properties of
					// null»), no con 404 (observado el 2026-12-11). Ante cualquier error del detalle,
					// la lista de la sede decide.
					if subsidiary == "" {
						return mutation.Check{}, err
					}
				} else if raw == nil {
					return mutation.Check{Verdict: mutation.Applied, Details: map[string]any{"detail": "vacío"}}, nil
				}
				if subsidiary == "" {
					return mutation.Check{Verdict: mutation.Unexpected, Reason: "el detalle sigue respondiendo y no se conoce la sede para revisar su lista"}, nil
				}
				listed, err := env.bySubsidiary(ctx, subsidiary)
				if err != nil {
					return mutation.Check{}, err
				}
				if hasID(listed, id) {
					return mutation.Check{Verdict: mutation.NotApplied, Reason: "el equipo sigue existiendo y aparece en la lista de la sede"}, nil
				}
				return mutation.Check{Verdict: mutation.Applied, Details: map[string]any{"detail": "responde, pero ya no aparece en la lista de la sede"}}, nil
			}
			plan := mutation.Plan{Items: []mutation.Item{item}}
			switch {
			case !flags.Understand:
				plan.Blocked = clierr.New(clierr.Usage, "equipment.delete.confirmation_required",
					"Borrar exige --confirm y --i-understand-delete. Dar de baja (siys equipment retire) es reversible; borrar probablemente no lo es.")
			case len(history) > 0 && !flags.ForceWithHistory:
				plan.Blocked = clierr.Newf(clierr.Usage, "equipment.delete.history",
					"El equipo tiene %d mantenimientos: borrarlo exige además --force-with-history.", len(history))
			}
			return plan, nil
		},
	}, nil
}
