package orderreview

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
)

// Ayudas de las pruebas de las acciones estructurales (esquemas 1.2 y 1.3): las mismas
// funciones auxiliares de tests/order-review.spec.ts (baseOrder, formReadyOrder, link...).

// orderDoc es la lectura de una orden: SIYS la entrega dentro de `doc`.
func orderDoc(order obj) reply { return ok(obj{"doc": order}) }

func merged(base, overrides obj) obj {
	for key, value := range overrides {
		base[key] = value
	}
	return base
}

func baseOrder(overrides obj) obj {
	return merged(obj{"_id": "order-1", "code": "007644", "material": "M", "equipments": []any{}, "maintenances": []any{}}, overrides)
}

func link(maintenanceID, equipmentID string) obj {
	return obj{"_id": "link-" + maintenanceID + "-" + equipmentID, "maintenance": obj{"_id": maintenanceID}, "equipment": obj{"_id": equipmentID}}
}

func formReadyOrder(overrides obj) obj {
	return baseOrder(merged(obj{
		"type": obj{"_id": "type-live"}, "customer": obj{"_id": "customer-live"}, "subsidiary": obj{"_id": "subsidiary-live"},
		"observations": "Observación viva", "users": []any{obj{"_id": "user-live"}},
		"dates": []any{obj{"_id": "date-live", "date": "2026-01-01", "start": "08:00", "end": "10:00", "users": []any{obj{"_id": "tech-live"}}}},
	}, overrides))
}

// ensureDraft es un borrador 1.2 aprobado con las operaciones indicadas (ensureDraft, task12Draft y similares del spec).
func ensureDraft(order obj, operations ...any) obj {
	return obj{"schemaVersion": "1.2", "status": "approved", "order": order, "reviews": []any{obj{"original": obj{}, "proposed": obj{}, "operations": operations}}}
}

func orderRef() obj { return obj{"code": "007644", "orderId": "order-1"} }

func taskOp(id string, extra obj) obj {
	return merged(obj{"operationId": id, "action": "addTaskGeneral", "maintenanceId": "maintenance-1"}, extra)
}

func visibilityViaTaskRef(taskOperation string) obj {
	return obj{"operationId": "op-vis-1", "action": "setActivityVisibility", "maintenanceId": "maintenance-1", "taskRef": taskOperation, "activityId": "activity-1", "original": obj{"visible": true}, "proposed": obj{"visible": false}}
}

func isOrderRead(r request) bool {
	return r.Method == "GET" && strings.HasPrefix(r.Path, "/order/order-1/detail")
}

func stepList(steps []AuditStep) []string {
	out := make([]string, len(steps))
	for i, step := range steps {
		out[i] = step.Step + ":" + step.Status
	}
	return out
}

// onlyReads exige que ninguna petición haya sido una escritura.
func onlyReads(t *testing.T, api *fakeAPI) {
	t.Helper()
	if writes := api.writes(); len(writes) != 0 {
		t.Fatalf("no debía escribir: %v", writes)
	}
}

func lastStep(t *testing.T, result *Result) AuditStep {
	t.Helper()
	if len(result.Steps) == 0 {
		t.Fatal("la auditoría no tiene pasos")
	}
	return result.Steps[len(result.Steps)-1]
}

func float(v *float64) float64 {
	if v == nil {
		return -1
	}
	return *v
}

// applyFails ejecuta Apply y exige un error con la auditoría parcial.
func applyFails(t *testing.T, api API, draft, contract obj, opts Options) (error, *Result) {
	t.Helper()
	_, err := apply(t, api, draft, contract, opts)
	if err == nil {
		t.Fatal("se esperaba un error")
	}
	return err, PartialResult(err)
}

// timeoutFailure es una escritura que no llegó a confirmarse (ambigua).
func timeoutFailure() reply {
	return reply{Err: &clierr.Error{Category: clierr.Network, Code: "timeout", Message: "Tiempo de espera agotado", Retryable: true}}
}

// imageFile escribe una imagen en una carpeta temporal y devuelve su ruta y su SHA-256.
func imageFile(t *testing.T, name string, content []byte) (string, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	return path, sha256Hex(content)
}

func sha256Hex(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}
