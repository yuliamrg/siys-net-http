package orderreview

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/siysapi"
)

// obj es un objeto JSON de las pruebas.
type obj = map[string]any

// request es una petición que llegó al doble de SIYS.
type request struct {
	Method string
	Path   string
	Body   string // texto exacto del cuerpo ("" si no hubo)
}

func (r request) json() obj {
	var out obj
	_ = json.Unmarshal([]byte(r.Body), &out)
	return out
}

// reply es lo que responde el doble: un JSON, un texto o un error de transporte.
type reply struct {
	Status int
	JSON   any
	Text   string
	Err    error
}

// fakeAPI es un SIYS en memoria. Las lecturas y escrituras pasan por handle, que cambia el
// estado del mundo simulado como lo hacían los fetch simulados de tests/order-review.spec.ts.
type fakeAPI struct {
	t        *testing.T
	handle   func(request) reply
	tokenErr error
	Calls    []request
}

func (f *fakeAPI) EnsureToken() error { return f.tokenErr }

func (f *fakeAPI) serve(method, path, body string) (siysapi.Receipt, error) {
	f.Calls = append(f.Calls, request{Method: method, Path: path, Body: body})
	r := f.handle(f.Calls[len(f.Calls)-1])
	if r.Err != nil {
		return siysapi.Receipt{}, r.Err
	}
	status := r.Status
	if status == 0 {
		status = 200
	}
	if status >= 300 {
		return siysapi.Receipt{}, httpFailure(status, method, path)
	}
	text := r.Text
	if r.JSON != nil {
		raw, _ := json.Marshal(r.JSON)
		text = string(raw)
	}
	return siysapi.Receipt{Status: status, Body: text}, nil
}

// httpFailure es el error tipado que daría internal/httpclient ante ese estado.
func httpFailure(status int, method, path string) error {
	operation := method + " " + strings.SplitN(path, "?", 2)[0]
	if method != "GET" {
		operation = method + " " + path
	}
	if status == 401 || status == 403 {
		err := clierr.Newf(clierr.Auth, "unauthorized", "SIYS rechazó la autenticación o autorización (HTTP %d).", status)
		err.HTTPStatus, err.Operation = status, operation
		return err
	}
	code := "http_error"
	if status == 429 {
		code = "rate_limited"
	}
	err := clierr.Newf(clierr.Network, code, "El servicio respondió HTTP %d %s durante %s.", status, http.StatusText(status), operation)
	err.HTTPStatus, err.Operation = status, operation
	return err
}

func (f *fakeAPI) GetRaw(_ context.Context, path string) ([]byte, error) {
	receipt, err := f.serve("GET", path, "")
	if err != nil {
		return nil, err
	}
	return []byte(receipt.Body), nil
}

func (f *fakeAPI) SendJSONText(_ context.Context, method, path string, body *string, _ time.Duration) (siysapi.Receipt, error) {
	text := ""
	if body != nil {
		text = *body
	}
	return f.serve(method, path, text)
}

// writes devuelve las peticiones que no son GET, como "MÉTODO ruta cuerpo".
func (f *fakeAPI) writes() []string {
	var out []string
	for _, call := range f.Calls {
		if call.Method != "GET" {
			out = append(out, strings.TrimSpace(call.Method+" "+call.Path+" "+call.Body))
		}
	}
	return out
}

func (f *fakeAPI) methods() []string {
	out := make([]string, len(f.Calls))
	for i, call := range f.Calls {
		out[i] = call.Method
	}
	return out
}

func newFake(t *testing.T, handle func(request) reply) *fakeAPI {
	t.Helper()
	return &fakeAPI{t: t, handle: handle}
}

// files escribe el borrador y el contrato en una carpeta temporal.
func files(t *testing.T, draft, contract any) (draftPath, contractPath string) {
	t.Helper()
	dir := t.TempDir()
	draftPath, contractPath = filepath.Join(dir, "review.json"), filepath.Join(dir, "contract.json")
	for path, value := range map[string]any{draftPath: draft, contractPath: contract} {
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return draftPath, contractPath
}

func apply(t *testing.T, api API, draft, contract any, opts Options) (*Result, error) {
	t.Helper()
	draftPath, contractPath := files(t, draft, contract)
	opts.ContractPath = contractPath
	return Apply(context.Background(), api, draftPath, opts)
}

// confirm son las opciones de una aplicación sin espera entre escrituras.
var confirm = Options{Confirm: true}

func mustApply(t *testing.T, api API, draft, contract any, opts Options) *Result {
	t.Helper()
	result, err := apply(t, api, draft, contract, opts)
	if err != nil {
		t.Fatalf("Apply falló: %v", err)
	}
	return result
}

// failsWith exige un error cuyo texto contenga fragment y que no se haya enviado ninguna petición.
func failsWith(t *testing.T, api *fakeAPI, draft, contract any, opts Options, fragment string) error {
	t.Helper()
	_, err := apply(t, api, draft, contract, opts)
	if err == nil || !strings.Contains(err.Error(), fragment) {
		t.Fatalf("se esperaba un error con %q, se obtuvo %v", fragment, err)
	}
	return err
}

func noRequests(t *testing.T, api *fakeAPI) {
	t.Helper()
	if len(api.Calls) != 0 {
		t.Fatalf("no debía haber peticiones HTTP: %v", api.Calls)
	}
}

func equalStrings(t *testing.T, got, want []string) {
	t.Helper()
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("obtenido %q\n esperado %q", got, want)
	}
}

// --- Borradores y contratos de las pruebas (los mismos de tests/order-review.spec.ts) ---

func draft10(status string) obj {
	return obj{
		"schemaVersion": "1.0", "status": status, "order": obj{"code": "007393"}, "reviews": []any{obj{
			"maintenanceId": "maintenance-1", "manualReview": false,
			"original": obj{"observations": "Texto básico", "equipmentState": 1},
			"proposed": obj{"observations": "Texto claro", "equipmentState": 1},
			"tasks":    []any{obj{"taskId": "task-1", "original": obj{"name": "General"}, "proposed": obj{"name": "Tarea general"}}},
			"activities": []any{obj{
				"taskId": "task-1", "activityId": "activity-1", "action": "edit",
				"original": obj{"name": "General", "reply": "Texto básico"}, "proposed": obj{"name": "Mantenimiento general", "reply": "Texto claro"},
			}},
		}},
	}
}

func contract10() obj {
	return obj{"schemaVersion": "1.0", "enabled": true, "operations": obj{
		"maintenance": obj{"method": "PATCH", "path": "/maintenance/{maintenanceId}", "fields": obj{
			"observations":   obj{"path": "observations"},
			"equipmentState": obj{"path": "equipmentState"},
			"end":            obj{"originalPath": "end", "verifyPath": "end", "bodyPath": "end"},
			"status":         obj{"originalPath": "status", "verifyPath": "status", "bodyPath": "status"},
			"user":           obj{"originalPath": "user._id", "verifyPath": "user._id", "bodyPath": "user"},
			"start":          obj{"originalPath": "start", "verifyPath": "start", "bodyPath": "start"},
		}},
		"task":     obj{"method": "PATCH", "path": "/maintenance/{maintenanceId}/task/{taskId}", "fields": obj{"name": obj{"path": "name"}}},
		"activity": obj{"method": "PATCH", "path": "/maintenance/{maintenanceId}/task/{taskId}/activity/{activityId}", "fields": obj{"name": obj{"path": "name"}, "reply": obj{"path": "reply"}}},
	}}
}

// withReview reemplaza campos de la primera revisión del borrador 1.0.
func withReview(draft obj, fields obj) obj {
	review := draft["reviews"].([]any)[0].(obj)
	for key, value := range fields {
		review[key] = value
	}
	return draft
}

// maintenance es el detalle vivo de un mantenimiento con una tarea y una actividad.
func maintenance(observations, taskName, activityName, reply string) obj {
	return obj{"_id": "maintenance-1", "observations": observations, "equipmentState": 1.0, "tasks": []any{obj{
		"_id": "task-1", "name": taskName, "activitys": []any{obj{"_id": "activity-1", "name": activityName, "reply": reply}},
	}}}
}

func defaultMaintenance() obj {
	return maintenance("Texto básico", "General", "General", "Texto básico")
}

func activity(state obj) obj { return state["tasks"].([]any)[0].(obj)["activitys"].([]any)[0].(obj) }
func task(state obj) obj     { return state["tasks"].([]any)[0].(obj) }

func contract11() obj {
	return obj{"schemaVersion": "1.1", "enabled": true, "operations": obj{}, "actions": obj{
		"addActivity": obj{
			"create": obj{"method": "PATCH", "path": "/maintenance/{maintenanceId}/task/{taskId}/add-activity"},
			"name":   obj{"method": "PUT", "path": "/maintenance/{maintenanceId}/task/{taskId}/activity/{activityId}?field=nameCorrected", "bodyPath": "reply", "verifyPath": "nameCorrected.reply"},
			"reply":  obj{"method": "PUT", "path": "/maintenance/{maintenanceId}/task/{taskId}/activity/{activityId}?field=replyCorrected", "bodyPath": "reply", "verifyPath": "replyCorrected.reply"},
		},
		"addImage": obj{
			"upload": obj{"method": "POST", "path": "/file", "folder": "maintenance-files", "miniatura": "1"},
			"attach": obj{"method": "PATCH", "path": "/maintenance/{maintenanceId}/task/{taskIndex}/activity/{activityIndex}/add-file/{fileId}"},
		},
		"setImageVisibility":    obj{"toggle": obj{"method": "PATCH", "path": "/maintenance/{maintenanceId}/task/{taskIndex}/activity/{activityIndex}/file/{fileId}/toggle-hidden"}},
		"setActivityVisibility": obj{"update": obj{"method": "PUT", "path": "/maintenance/{maintenanceId}/task/{taskId}/activity/{activityId}?field=visible", "bodyPath": "visible", "verifyPath": "visible"}},
	}}
}

func draft11(status string, operations ...any) obj {
	return obj{"schemaVersion": "1.1", "status": status, "order": obj{"code": "007257"}, "reviews": []any{obj{
		"maintenanceId": "maintenance-1", "original": obj{}, "proposed": obj{}, "operations": operations,
	}}}
}

// actionState es el detalle de un mantenimiento con dos tareas; la actividad destino es la segunda de la segunda.
func actionState() obj {
	return obj{"_id": "maintenance-1", "tasks": []any{
		obj{"_id": "other-task", "activitys": []any{}},
		obj{"_id": "task-1", "activitys": []any{
			obj{"_id": "other-activity", "visible": true, "file": []any{}, "hiddenFile": []any{}},
			obj{"_id": "activity-1", "visible": true, "file": []any{obj{"_id": "file-1"}}, "hiddenFile": []any{}},
		}},
	}}
}

func targetActivity(state obj) obj {
	return state["tasks"].([]any)[1].(obj)["activitys"].([]any)[1].(obj)
}

func activityVisibilityOp(id string, original, proposed bool) obj {
	return obj{"operationId": id, "action": "setActivityVisibility", "taskId": "task-1", "activityId": "activity-1", "original": obj{"visible": original}, "proposed": obj{"visible": proposed}}
}

func imageVisibilityOp(id string, original, proposed bool) obj {
	return obj{"operationId": id, "action": "setImageVisibility", "taskId": "task-1", "activityId": "activity-1", "fileId": "file-1", "original": obj{"visible": original}, "proposed": obj{"visible": proposed}}
}

// contract12 y contract13 son los contratos de 1.2 y 1.3 (CONTRACT_12 y CONTRACT_13 del spec).
func contract12() obj {
	value := contract11()
	value["schemaVersion"] = "1.2"
	actions := value["actions"].(obj)
	actions["addTaskGeneral"] = obj{"create": obj{"method": "POST", "path": "/maintenance/{maintenanceId}/add-task-general", "response": "text"}}
	actions["ensureEquipmentMaintenance"] = obj{"linkEquipment": obj{"method": "PUT", "path": "/order/{orderId}"}, "createMaintenance": obj{"method": "POST", "path": "/maintenance/empty"}}
	actions["startOrder"] = obj{"start": obj{"method": "PUT", "path": "/order/{orderId}"}}
	actions["finalizeOrder"] = obj{"update": obj{"method": "PUT", "path": "/order/{orderId}"}}
	actions["updateOrder"] = obj{"update": obj{"method": "PUT", "path": "/order/{orderId}"}}
	actions["cancelOrder"] = obj{"cancel": obj{"method": "DELETE", "path": "/order/{orderId}"}}
	actions["deleteMaintenance"] = obj{"delete": obj{"method": "DELETE", "path": "/maintenance/{maintenanceId}?orderId={orderId}"}}
	actions["deleteActivity"] = obj{"delete": obj{"method": "DELETE", "path": "/maintenance/{maintenanceId}/task/{taskId}/activity/{activityId}"}}
	actions["reopenOrder"] = obj{"update": obj{"method": "PUT", "path": "/order/{orderId}"}}
	actions["removeFile"] = obj{"remove": obj{"method": "PATCH", "path": "/maintenance/remove-file"}}
	value["operations"] = obj{"task": obj{"method": "PATCH", "path": "/maintenance/{maintenanceId}/task/{taskId}", "fields": obj{"name": obj{"path": "name"}}}}
	return value
}

func contract13() obj {
	value := contract12()
	value["schemaVersion"] = "1.3"
	value["actions"].(obj)["closeOrder"] = obj{"close": obj{"method": "PUT", "path": "/order/{orderId}"}}
	return value
}

func draft12(operations ...any) obj {
	return obj{"schemaVersion": "1.2", "status": "approved", "order": obj{"code": "007644", "orderId": "order-1"}, "reviews": []any{obj{"original": obj{}, "proposed": obj{}, "operations": operations}}}
}

// ok es una respuesta 200 con un JSON.
func ok(value any) reply { return reply{JSON: value} }

func jsonText(t *testing.T, value any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
