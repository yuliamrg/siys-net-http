package equipment

import (
	"context"

	domain "github.com/yuliamrg/siys-net-http/internal/domain/equipment"
	"github.com/yuliamrg/siys-net-http/internal/mutation"
)

const retiredState = "4"

// Retire da de baja un equipo (DELETE equipment/{id}/down, state -> 4). Es reversible con Restore.
func Retire(env Env, id string) (mutation.Operation, error) {
	return stateOperation(env, id, true)
}

// Restore reactiva un equipo dado de baja (POST equipment/{id}/up).
func Restore(env Env, id string) (mutation.Operation, error) {
	return stateOperation(env, id, false)
}

func stateOperation(env Env, id string, retire bool) (mutation.Operation, error) {
	if err := domain.ValidateID("El ID del equipo", id); err != nil {
		return mutation.Operation{}, err
	}
	name := "equipment-restore"
	if retire {
		name = "equipment-retire"
	}
	return mutation.Operation{
		Name:   name,
		Params: map[string]any{"id": id},
		Plan: func(ctx context.Context) (mutation.Plan, error) {
			live, err := env.detail(ctx, id)
			if err != nil {
				return mutation.Plan{}, err
			}
			current := domain.Text(live, "state")
			isRetired := current == retiredState
			verb := "Reactivar"
			if retire {
				verb = "Dar de baja"
			}
			item := mutation.Item{
				Key:     id,
				Label:   verb + " «" + domain.Text(live, "name") + "» (" + id + ")",
				Details: map[string]any{"_id": id},
			}
			if retire == isRetired {
				item.Status = mutation.StatusAlreadyApplied
				if retire {
					item.Notes = []string{"el equipo ya está dado de baja"}
				} else {
					item.Notes = []string{"el equipo no está dado de baja"}
				}
				return mutation.Plan{Items: []mutation.Item{item}}, nil
			}
			if retire {
				item.Changes = []mutation.Change{{Field: "state", Before: stateDisplay(current), After: stateDisplay(retiredState)}}
				item.Write = &mutation.Write{Method: "DELETE", Path: "equipment/" + id + "/down"}
				item.Notes = []string{"dar de baja es reversible con restore"}
			} else {
				item.Changes = []mutation.Change{{Field: "state", Before: stateDisplay(current), After: "el servidor decide el estado al reactivar"}}
				item.Write = &mutation.Write{Method: "POST", Path: "equipment/" + id + "/up"}
			}
			item.Verify = func(ctx context.Context) (mutation.Check, error) {
				after, err := env.detail(ctx, id)
				if err != nil {
					return mutation.Check{}, err
				}
				state := domain.Text(after, "state")
				details := map[string]any{"state": stateDisplay(state)}
				switch {
				case (state == retiredState) == retire:
					return mutation.Check{Verdict: mutation.Applied, Details: details}, nil
				case state == current:
					return mutation.Check{Verdict: mutation.NotApplied, Reason: "el estado no cambió: " + stateDisplay(state), Details: details}, nil
				}
				return mutation.Check{Verdict: mutation.Unexpected, Reason: "estado inesperado: " + stateDisplay(state), Details: details}, nil
			}
			return mutation.Plan{Items: []mutation.Item{item}}, nil
		},
	}, nil
}

func stateDisplay(state string) string {
	if state == "" {
		return "(sin estado)"
	}
	return state + " " + domain.StateLabel(state)
}
