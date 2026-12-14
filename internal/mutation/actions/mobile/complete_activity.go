// Package mobile declara las acciones de escritura de la API móvil para el motor de
// internal/mutation. La app móvil de técnicos no usa el campo `complete` de la API web:
// responde cada actividad con un booleano (true = Ok, false = No ejecutado) y envía el
// mantenimiento completo a POST maintenance/subir-progreso.
package mobile

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/mutation"
)

// SubmitPath es el endpoint móvil que recibe el mantenimiento completo.
const SubmitPath = "maintenance/subir-progreso"

// VerifyDelay es la espera antes de releer: el servidor procesa el progreso de forma
// asíncrona. Es una variable para que las pruebas no esperen.
var VerifyDelay = 2 * time.Second

// replyDateLayout es el formato «o» de PowerShell que el script validado enviaba.
const replyDateLayout = "2006-01-02T15:04:05.0000000Z"

// API es lo único que la acción lee de la API móvil; la escritura la hace el motor.
type API interface {
	Detail(ctx context.Context, maintenanceID string) (map[string]any, error)
}

// Env agrupa las dependencias de la acción.
type Env struct {
	API API
	Now func() time.Time
	// Sleep espera antes de releer (por defecto time.Sleep).
	Sleep func(time.Duration)
}

func (e Env) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now()
}

func (e Env) sleep(d time.Duration) {
	if e.Sleep != nil {
		e.Sleep(d)
		return
	}
	time.Sleep(d)
}

// Params identifican la actividad y la respuesta.
type Params struct {
	MaintenanceID string
	TaskID        string // opcional: si se indica, debe ser la tarea de la actividad
	ActivityID    string
	Reply         bool
	UserID        string
	UserName      string
	APIURL        string
}

type located struct {
	taskID   string
	replies  []any
	activity map[string]any
}

// locate busca la actividad en el detalle. Debe aparecer exactamente una vez.
func locate(detail map[string]any, activityID string) (*located, error) {
	tasks, _ := detail["tasks"].([]any)
	var found *located
	for _, rawTask := range tasks {
		task, _ := rawTask.(map[string]any)
		activities, _ := task["activitys"].([]any)
		for _, rawActivity := range activities {
			activity, _ := rawActivity.(map[string]any)
			if !strings.EqualFold(fmt.Sprint(activity["_id"]), activityID) || activity["_id"] == nil {
				continue
			}
			if found != nil {
				return nil, clierr.Newf(clierr.Usage, "mobile.activity.duplicate", "La actividad %s aparece más de una vez en el mantenimiento.", activityID)
			}
			replies, _ := activity["replies"].([]any)
			found = &located{taskID: stringOf(task["_id"]), replies: replies, activity: activity}
		}
	}
	if found == nil {
		return nil, clierr.Newf(clierr.Usage, "mobile.activity.not_found", "No se encontró la actividad %s en el mantenimiento.", activityID)
	}
	return found, nil
}

func stringOf(value any) string {
	if value == nil {
		return ""
	}
	return fmt.Sprint(value)
}

// buildPayload copia el mantenimiento completo y agrega la respuesta al historial de la
// actividad indicada. El detalle original no se modifica.
func buildPayload(detail map[string]any, p Params, reply map[string]any) map[string]any {
	var equipmentID any
	if equipment, ok := detail["equipment"].(map[string]any); ok {
		equipmentID = equipment["_id"]
	}
	tasks, _ := detail["tasks"].([]any)
	newTasks := make([]any, 0, len(tasks))
	for _, rawTask := range tasks {
		task, ok := rawTask.(map[string]any)
		if !ok {
			newTasks = append(newTasks, rawTask)
			continue
		}
		taskCopy := make(map[string]any, len(task))
		for k, v := range task {
			taskCopy[k] = v
		}
		if activities, ok := task["activitys"].([]any); ok {
			copies := make([]any, 0, len(activities))
			for _, rawActivity := range activities {
				activity, ok := rawActivity.(map[string]any)
				if !ok || activity["_id"] == nil || !strings.EqualFold(fmt.Sprint(activity["_id"]), p.ActivityID) {
					copies = append(copies, rawActivity)
					continue
				}
				activityCopy := make(map[string]any, len(activity)+1)
				for k, v := range activity {
					activityCopy[k] = v
				}
				history, _ := activity["replies"].([]any)
				activityCopy["replies"] = append(append([]any{}, history...), reply)
				copies = append(copies, activityCopy)
			}
			taskCopy["activitys"] = copies
		}
		newTasks = append(newTasks, taskCopy)
	}
	return map[string]any{
		"order":          detail["order"],
		"equipment":      equipmentID,
		"start":          detail["start"],
		"observations":   detail["observations"],
		"equipmentState": detail["equipmentState"],
		"tasks":          newTasks,
		"quotations":     []any{},
	}
}

// replyText es la respuesta como texto en minúsculas (true o false), como el script.
func replyText(value any) string { return strings.ToLower(fmt.Sprint(value)) }

// CompleteActivity registra la respuesta Ok/No ejecutado de una actividad: lee el
// mantenimiento, envía el mantenimiento completo con la respuesta agregada al historial
// (POST sin reintento), relee y verifica que el historial creció en una respuesta, la última,
// con el valor pedido.
func CompleteActivity(env Env, p Params) mutation.Operation {
	return mutation.Operation{
		Name: "mobile-complete-activity",
		Params: map[string]any{
			"maintenanceId": p.MaintenanceID, "taskId": p.TaskID, "activityId": p.ActivityID,
			"reply": p.Reply, "apiUrl": p.APIURL,
		},
		Plan: func(ctx context.Context) (mutation.Plan, error) {
			detail, err := env.API.Detail(ctx, p.MaintenanceID)
			if err != nil {
				return mutation.Plan{}, err
			}
			target, err := locate(detail, p.ActivityID)
			if err != nil {
				return mutation.Plan{}, err
			}
			if p.TaskID != "" && !strings.EqualFold(target.taskID, p.TaskID) {
				return mutation.Plan{}, clierr.Newf(clierr.Usage, "mobile.task.mismatch", "La actividad %s pertenece a la tarea %s, no a %s.", p.ActivityID, target.taskID, p.TaskID)
			}
			reply := map[string]any{
				"user":  map[string]any{"_id": p.UserID, "name": p.UserName},
				"reply": p.Reply,
				"date":  env.now().UTC().Format(replyDateLayout),
			}
			before := len(target.replies)
			label := "Ok"
			if !p.Reply {
				label = "No ejecutado"
			}
			return mutation.Plan{Items: []mutation.Item{{
				Key:   "activity:" + p.ActivityID,
				Label: fmt.Sprintf("Actividad %s del mantenimiento %s: %s", p.ActivityID, p.MaintenanceID, label),
				Details: map[string]any{
					"maintenanceId": p.MaintenanceID, "taskId": target.taskID, "activityId": p.ActivityID, "reply": p.Reply,
				},
				Changes: []mutation.Change{{Field: "replies", Before: before, After: before + 1}},
				Notes:   []string{"Se envía el mantenimiento completo a " + SubmitPath + "; el servidor recrea las tareas (cambia el ID de la tarea)."},
				Write: &mutation.Write{
					Method: "POST", Path: SubmitPath, Body: buildPayload(detail, p, reply),
					AuditBody: map[string]any{"maintenanceId": p.MaintenanceID, "activityId": p.ActivityID, "reply": p.Reply, "tasks": len(asList(detail["tasks"]))},
				},
				Verify: func(ctx context.Context) (mutation.Check, error) {
					env.sleep(VerifyDelay)
					return verify(ctx, env, p, before)
				},
			}}}, nil
		},
	}
}

func asList(value any) []any {
	list, _ := value.([]any)
	return list
}

// verify relee el mantenimiento y compara el historial con el de antes de escribir.
func verify(ctx context.Context, env Env, p Params, before int) (mutation.Check, error) {
	detail, err := env.API.Detail(ctx, p.MaintenanceID)
	if err != nil {
		return mutation.Check{}, err
	}
	target, err := locate(detail, p.ActivityID)
	if err != nil {
		return mutation.Check{Verdict: mutation.Unexpected, Reason: clierr.As(err).Message}, nil
	}
	details := map[string]any{"replies": len(target.replies), "taskIdAfter": target.taskID}
	if len(target.replies) == before {
		return mutation.Check{Verdict: mutation.NotApplied, Reason: fmt.Sprintf("el historial sigue con %d respuestas", before), Details: details}, nil
	}
	if len(target.replies) != before+1 {
		return mutation.Check{Verdict: mutation.Unexpected, Reason: fmt.Sprintf("el historial pasó de %d a %d respuestas (se esperaba una más)", before, len(target.replies)), Details: details}, nil
	}
	last, _ := target.replies[len(target.replies)-1].(map[string]any)
	details["lastReply"] = last["reply"]
	want := fmt.Sprint(p.Reply)
	if replyText(last["reply"]) != want {
		return mutation.Check{Verdict: mutation.Unexpected, Reason: fmt.Sprintf("la última respuesta es %v y se pidió %s", last["reply"], want), Details: details}, nil
	}
	if user, ok := last["user"].(map[string]any); ok && user["_id"] != nil && fmt.Sprint(user["_id"]) != p.UserID {
		return mutation.Check{Verdict: mutation.Unexpected, Reason: "la última respuesta es de otro usuario", Details: details}, nil
	}
	details["verified"] = true
	return mutation.Check{Verdict: mutation.Applied, Reason: "la última respuesta coincide", Details: details}, nil
}
