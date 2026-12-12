package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func jsonFile(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return writeFile(t, "entrada.json", string(raw))
}

func newFicha(name string) map[string]any {
	return map[string]any{
		"name": name, "type": "expansion directa", "sub_type": " MINI   split ", "refrigerant": "r410a",
		"control": "plc", "brand": "Trane", "serial": "SN-" + name, "plate_phases": 3, "instalacion": "2021",
		"filters": []any{map[string]any{"type": "Plano", "width": 20, "height": 25, "thinkness": 1, "quantity": 2}},
	}
}

func TestCreateSimulationNeverWrites(t *testing.T) {
	f, w := authedWorld(t)
	file := jsonFile(t, []any{newFicha("Split Nuevo")})
	stdout, stderr, code := run(t, "equipment", "create", file, "--subsidiary", subsidiaryID)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	for _, want := range []string{"Simulación", "no se escribió nada", "Split Nuevo", "type: (vacío) -> Expansión Directa (" + typeExpID + ")", "sub_type: (vacío) -> Mini Split (" + subMiniID + ")", "refrigerant: (vacío) -> R410A", "control: (vacío) -> PLC", "--confirm", "Auditoría:"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("falta %q en:\n%s", want, stdout)
		}
	}
	if len(w.Log) != 0 || len(w.records) != 1 {
		t.Fatalf("la simulación no debe escribir: %v", w.Log)
	}
	_, audit := readAudit(t, f)
	if audit["mode"] != "simulation" || audit["status"] != "planned" {
		t.Fatalf("auditoría %v", audit)
	}
}

func TestCreateConfirmWritesOnceAndVerifies(t *testing.T) {
	f, w := authedWorld(t)
	file := jsonFile(t, newFicha("Split Nuevo"))
	custom := filepath.Join(t.TempDir(), "sub", "auditoria.json")
	stdout, stderr, code := run(t, "equipment", "create", file, "--subsidiary", subsidiaryID, "--confirm", "--json", "--audit-output", custom)
	if code != 0 {
		t.Fatalf("exit %d: %s\n%s", code, stderr, stdout)
	}
	if len(w.Log) != 1 || w.Log[0].Method != "POST" || w.Log[0].Path != "/api/equipment" {
		t.Fatalf("una sola escritura: %+v", w.Log)
	}
	body := w.Log[0].Body
	checks := map[string]any{"name": "Split Nuevo", "type": typeExpID, "sub_type": subMiniID, "refrigerant": refR410ID, "control": "PLC", "subsidiary": subsidiaryID, "customer": customerID, "plate_phases": float64(3), "instalacion": float64(2021)}
	for k, want := range checks {
		if body[k] != want {
			t.Errorf("body[%s] = %v, quiero %v", k, body[k], want)
		}
	}
	res := decodeResult(t, stdout)
	items := itemsOf(res)
	if res["status"] != "completed" || res["mode"] != "confirmed" || len(items) != 1 || items[0]["status"] != "completed" {
		t.Fatalf("resultado %v", res)
	}
	created := items[0]["details"].(map[string]any)["_id"].(string)
	if _, ok := w.records[created]; !ok {
		t.Fatalf("el _id reportado %q no existe", created)
	}
	if res["auditPath"] != custom {
		t.Fatalf("auditPath %v", res["auditPath"])
	}
	raw, err := os.ReadFile(custom)
	if err != nil || strings.Contains(string(raw), f.Valid) {
		t.Fatalf("auditoría personalizada: %v", err)
	}
	var crud int
	for _, r := range f.Requests {
		if strings.HasPrefix(r, "GET /api/crud/findOne?c=subsidiaries&f=%7B%22_id%22%3A%22"+subsidiaryID) && strings.Contains(r, "&p=%7B%22customer%22%3A1%2C%22name%22%3A1%7D") {
			crud++
		}
	}
	if crud != 1 {
		t.Fatalf("crud/findOne con f y p codificados: %v", f.Requests)
	}
	if strings.Contains(stdout, f.Valid) || strings.Contains(stderr, f.Valid) {
		t.Fatal("el token no debe imprimirse")
	}
}

func TestCreateAlreadyExistsByNormalizedName(t *testing.T) {
	f, w := authedWorld(t)
	file := jsonFile(t, []any{newFicha("  EVAPORADORA   1-"), newFicha("Otro Nuevo")})
	stdout, stderr, code := run(t, "equipment", "create", file, "--subsidiary", subsidiaryID, "--confirm", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	items := itemsOf(decodeResult(t, stdout))
	if items[0]["status"] != "alreadyExists" || items[0]["details"].(map[string]any)["_id"] != equipmentID {
		t.Fatalf("existente: %v", items[0])
	}
	if items[1]["status"] != "completed" || len(w.Log) != 1 || w.Log[0].Body["name"] != "Otro Nuevo" {
		t.Fatalf("solo se crea el nuevo: %v %v", items[1], w.Log)
	}
	readAudit(t, f)
}

func TestCreateUsageErrorsBeforeWriting(t *testing.T) {
	cases := map[string]map[string]any{
		"tipo inexistente":  {"name": "X", "type": "Inexistente"},
		"subtipo de otro":   {"name": "X", "type": "Chiller", "sub_type": "Mini Split"},
		"refrigerante dup":  {"name": "X", "type": "Chiller", "refrigerant": "R134A"},
		"refrigerante nada": {"name": "X", "type": "Chiller", "refrigerant": "R999"},
		"control invalido":  {"name": "X", "type": "Chiller", "control": "Palanca"},
		"id de tipo ajeno":  {"name": "X", "type": "5f0000000000000000000999"},
		"campo calculado":   {"name": "X", "type": "Chiller", "photos": []any{}},
		"campo desconocido": {"name": "X", "type": "Chiller", "colorfavorito": "azul"},
		"sin nombre":        {"type": "Chiller"},
		"fases invalidas":   {"name": "X", "type": "Chiller", "plate_phases": 0},
		"estado 4":          {"name": "X", "type": "Chiller", "state": 4},
		"fila incompleta":   {"name": "X", "type": "Chiller", "bands": []any{map[string]any{"ref": "A"}}},
		"locacion ajena":    {"name": "X", "type": "Chiller", "location": "5f0000000000000000000999"},
	}
	for name, ficha := range cases {
		t.Run(name, func(t *testing.T) {
			_, w := authedWorld(t)
			_, stderr, code := run(t, "equipment", "create", jsonFile(t, ficha), "--subsidiary", subsidiaryID, "--confirm")
			if code != 2 {
				t.Fatalf("exit %d: %s", code, stderr)
			}
			if len(w.Log) != 0 {
				t.Fatalf("no debe escribir: %v", w.Log)
			}
		})
	}
	t.Run("nombres repetidos en el archivo", func(t *testing.T) {
		_, w := authedWorld(t)
		_, _, code := run(t, "equipment", "create", jsonFile(t, []any{newFicha("Igual"), newFicha(" igual ")}), "--subsidiary", subsidiaryID, "--confirm")
		if code != 2 || len(w.Log) != 0 {
			t.Fatalf("exit %d %v", code, w.Log)
		}
	})
	t.Run("sede inexistente", func(t *testing.T) {
		_, w := authedWorld(t)
		_, _, code := run(t, "equipment", "create", jsonFile(t, newFicha("X")), "--subsidiary", "5f0000000000000000000999", "--confirm")
		if code != 2 || len(w.Log) != 0 {
			t.Fatalf("exit %d %v", code, w.Log)
		}
	})
}

func TestCreateWriteFailureModes(t *testing.T) {
	type tc struct {
		name       string
		fail       *failure
		wantCode   int
		wantStatus string
		reconciled bool
	}
	for _, c := range []tc{
		{"5xx con efecto: reconciliado como completado", &failure{Status: 500}, 0, "completed", true},
		{"transporte con efecto: reconciliado como completado", &failure{Abort: true}, 0, "completed", true},
		{"5xx sin efecto: falló", &failure{Status: 503, Skip: true}, 4, "failed", true},
		{"4xx: falló sin reconciliar", &failure{Status: 422, Skip: true}, 4, "failed", false},
		{"2xx pero no se aplicó: verificación fallida", &failure{Skip: true}, 6, "failed", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, w := authedWorld(t)
			w.fail["POST /api/equipment"] = c.fail
			stdout, stderr, code := run(t, "equipment", "create", jsonFile(t, newFicha("Split Nuevo")), "--subsidiary", subsidiaryID, "--confirm", "--json")
			if code != c.wantCode {
				t.Fatalf("exit %d, quiero %d: %s", code, c.wantCode, stderr)
			}
			if len(w.Log) != 1 {
				t.Fatalf("nunca reintenta: %d escrituras", len(w.Log))
			}
			item := itemsOf(decodeResult(t, stdout))[0]
			if item["status"] != c.wantStatus {
				t.Fatalf("estado %v", item)
			}
			if got, _ := item["reconciled"].(bool); got != c.reconciled {
				t.Fatalf("reconciled = %v, quiero %v", got, c.reconciled)
			}
			readAudit(t, f)
		})
	}
}

func TestCreateAmbiguousWhenVerificationCannotRead(t *testing.T) {
	f, w := authedWorld(t)
	w.readFailsAfterWrite["/api/equipment"] = true
	stdout, stderr, code := run(t, "equipment", "create", jsonFile(t, newFicha("Split Nuevo")), "--subsidiary", subsidiaryID, "--confirm", "--json")
	if code != 6 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	res := decodeResult(t, stdout)
	if res["status"] != "ambiguous" || itemsOf(res)[0]["status"] != "ambiguous" {
		t.Fatalf("resultado %v", res)
	}
	if !strings.Contains(stderr, `"code":"mutation.ambiguous"`) || len(w.Log) != 1 {
		t.Fatalf("stderr %s", stderr)
	}
	readAudit(t, f)
}

func TestCreateStopsBatchAfterFailure(t *testing.T) {
	_, w := authedWorld(t)
	w.fail["POST /api/equipment"] = &failure{Status: 422, Skip: true}
	stdout, _, code := run(t, "equipment", "create", jsonFile(t, []any{newFicha("Uno"), newFicha("Dos")}), "--subsidiary", subsidiaryID, "--confirm", "--json")
	if code != 4 || len(w.Log) != 1 {
		t.Fatalf("exit %d, escrituras %d", code, len(w.Log))
	}
	items := itemsOf(decodeResult(t, stdout))
	if items[0]["status"] != "failed" || items[1]["status"] != "notAttempted" {
		t.Fatalf("%v", items)
	}
}

func TestCreateWithoutSessionDoesNotWrite(t *testing.T) {
	f, _, _ := newFake(t)
	w := newWorld(t)
	w.install(f)
	_, _, code := run(t, "equipment", "create", jsonFile(t, newFicha("X")), "--subsidiary", subsidiaryID, "--confirm")
	if code == 0 || len(w.Log) != 0 {
		t.Fatalf("exit %d %v", code, w.Log)
	}
}
