package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

const orderRequestJSON = `{"schemaVersion":"1.0","status":"%s","mode":"manual","customerId":"customer-1","subsidiaryId":"subsidiary-1",` +
	`"orderTypeId":"type-1","material":"Herramientas manuales","observations":"Prueba de simulacion sin escritura.",` +
	`"equipmentIds":["equipment-1"],"schedule":[{"startLocal":"2026-08-03T08:00:00","endLocal":"2026-08-03T09:00:00","technicianId":"technician-1"}],` +
	`"timeZone":"America/Bogota"}`

const orderDetailJSON = `{"doc":{"_id":"created-order-1","code":9999,"customer":"customer-1","subsidiary":"subsidiary-1","type":"type-1",` +
	`"material":"%s","observations":"Prueba de simulacion sin escritura.","equipments":["equipment-1"],"users":["technician-1"],` +
	`"dates":[{"start":"2026-08-03T13:00:00.000Z","end":"2026-08-03T14:00:00.000Z","user":"technician-1"}]}}`

// orderWorld instala los catálogos de `order create` y atiende POST /api/order según post.
type orderWorld struct {
	f      *fakeSIYS
	config string
	posts  []map[string]any
}

func newOrderWorld(t *testing.T, postStatus int, material string) *orderWorld {
	t.Helper()
	f, configDir := authedSession(t)
	w := &orderWorld{f: f, config: configDir}
	f.Routes["/api/customer"] = `[{"_id":"customer-1","name":"Cliente Uno"}]`
	f.Routes["/api/subsidiary"] = `[{"_id":"subsidiary-1","name":"Sede Uno"}]`
	f.Routes["/api/order-type"] = `[{"_id":"type-1","name":"Correctivo"}]`
	f.Routes["/api/equipment"] = `[{"_id":"equipment-1","name":"Aire Uno"}]`
	f.Routes["/api/user"] = `[{"_id":"technician-1","name":"Tecnico Uno","itIsTechnical":true}]`
	f.Routes["/api/user/technician-1/itAvailable"] = `{"available":true}`
	f.Routes["/api/order/created-order-1/detail"] = strings.Replace(orderDetailJSON, "%s", material, 1)
	f.Custom = func(rw http.ResponseWriter, r *http.Request) bool {
		if r.Method != http.MethodPost || r.URL.Path != "/api/order" {
			return false
		}
		var body map[string]any
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		w.posts = append(w.posts, body)
		rw.Header().Set("content-type", "application/json")
		rw.WriteHeader(postStatus)
		if postStatus < 300 {
			_, _ = rw.Write([]byte(`{"_id":"created-order-1","code":9999}`))
		} else {
			_, _ = rw.Write([]byte(`{"error":"sintetico"}`))
		}
		return true
	}
	return w
}

func orderRequest(t *testing.T, status string) string {
	t.Helper()
	return writeFile(t, "solicitud.json", strings.Replace(orderRequestJSON, "%s", status, 1))
}

func writeContract(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"schemaVersion":"1.0","enabled":true,"operation":{"method":"POST","path":"/order"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
}

func jsonKeys(t *testing.T, raw []byte) []string {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	if _, err := dec.Token(); err != nil {
		t.Fatal(err)
	}
	var keys []string
	for dec.More() {
		key, _ := dec.Token()
		keys = append(keys, key.(string))
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			t.Fatal(err)
		}
	}
	return keys
}

func TestOrderCreateHelpExposesTheTypeScriptFlags(t *testing.T) {
	stdout, _, code := run(t, "order", "create", "--help")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	for _, flag := range []string{"--confirm", "--contract", "--timeout-ms", "--audit-output", "-o, --output", "--out-dir", "--json", "--no-auto-login"} {
		if !strings.Contains(stdout, flag) {
			t.Errorf("falta %s en:\n%s", flag, stdout)
		}
	}
}

func TestOrderCreateSimulationWritesDefaultNamedFileAndNeverPosts(t *testing.T) {
	w := newOrderWorld(t, 200, "Herramientas manuales")
	outDir := filepath.Join(t.TempDir(), "exports")
	stdout, stderr, code := run(t, "order", "create", orderRequest(t, "draft"), "--out-dir", outDir, "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	want := []string{"dryRun", "ready", "blockers", "customer", "subsidiary", "orderType", "equipments", "technicians", "schedules", "siysWritesAttempted", "output"}
	if got := jsonKeys(t, []byte(stdout)); !reflect.DeepEqual(got, want) {
		t.Fatalf("claves del resumen %v", got)
	}
	var summary map[string]any
	_ = json.Unmarshal([]byte(stdout), &summary)
	if summary["dryRun"] != true || summary["ready"] != true || summary["siysWritesAttempted"] != float64(0) || summary["equipments"] != float64(1) ||
		summary["customer"].(map[string]any)["name"] != "Cliente Uno" {
		t.Fatalf("%v", summary)
	}
	output := summary["output"].(string)
	if filepath.Dir(output) != outDir || !regexpMatch(`^order-create-simulation-\d{4}-\d{2}-\d{2}T\d{2}-\d{2}-\d{2}-\d{3}Z\.json$`, filepath.Base(output)) {
		t.Fatalf("nombre por defecto %s", output)
	}
	if _, err := os.Stat(output); err != nil {
		t.Fatal(err)
	}
	if f := w.f; f.Count("POST") != 0 || len(w.posts) != 0 {
		t.Fatalf("la simulación no escribe: %v", f.Requests)
	}
	if _, err := os.Stat(filepath.Join(w.config, "order-create-receipts")); !os.IsNotExist(err) {
		t.Fatal("la simulación no crea recibos")
	}
}

func regexpMatch(pattern, text string) bool { return regexp.MustCompile(pattern).MatchString(text) }

func TestOrderCreateSimulationHumanOutputAndExplicitOutput(t *testing.T) {
	newOrderWorld(t, 200, "Herramientas manuales")
	output := filepath.Join(t.TempDir(), "sub", "sim.json")
	stdout, stderr, code := run(t, "order", "create", orderRequest(t, "draft"), "--output", output)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if want := "Simulacion: lista, 1 equipos, 1 tecnicos, 1 horarios, 0 escritura(s) en SIYS. Archivo: " + output + "\n"; stdout != want {
		t.Fatalf("salida %q", stdout)
	}
	raw, err := os.ReadFile(output)
	if err != nil || !strings.Contains(string(raw), `"siysWritesAttempted": 0`) {
		t.Fatalf("%v %s", err, raw)
	}
}

func TestOrderCreateConfirmedWritesOnceWithContractFlag(t *testing.T) {
	w := newOrderWorld(t, 200, "Herramientas manuales")
	dir := t.TempDir()
	contract := filepath.Join(dir, "contrato.json")
	writeContract(t, contract)
	audit := filepath.Join(dir, "audit", "auditoria.json")
	stdout, stderr, code := run(t, "order", "create", orderRequest(t, "approved"), "--confirm", "--contract", contract,
		"--audit-output", audit, "--output", filepath.Join(dir, "sim.json"), "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s\n%s", code, stderr, stdout)
	}
	want := []string{"dryRun", "ready", "blockers", "customer", "subsidiary", "orderType", "equipments", "technicians", "schedules", "siysWritesAttempted", "auditStatus", "created", "audit", "verification", "output"}
	if got := jsonKeys(t, []byte(stdout)); !reflect.DeepEqual(got, want) {
		t.Fatalf("claves del resumen %v", got)
	}
	var summary map[string]any
	_ = json.Unmarshal([]byte(stdout), &summary)
	created := summary["created"].(map[string]any)
	if summary["dryRun"] != false || summary["siysWritesAttempted"] != float64(1) || summary["auditStatus"] != "verified" ||
		created["orderId"] != "created-order-1" || created["orderCode"] != "009999" || summary["audit"] != audit {
		t.Fatalf("%v", summary)
	}
	if len(w.posts) != 1 || w.posts[0]["customer"] != "customer-1" {
		t.Fatalf("POST %v", w.posts)
	}
	raw, err := os.ReadFile(audit)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{w.f.Valid, "Bearer", "authentication"} {
		if strings.Contains(string(raw), forbidden) {
			t.Fatalf("la auditoría contiene %q", forbidden)
		}
	}
	if got := jsonKeys(t, raw); !reflect.DeepEqual(got, []string{"schemaVersion", "kind", "status", "generatedAt", "updatedAt", "simulation", "contract", "attempt", "receipt", "verification"}) {
		t.Fatalf("claves de la auditoría %v", got)
	}
	if receipts, _ := filepath.Glob(filepath.Join(w.config, "order-create-receipts", "*.json")); len(receipts) != 1 {
		t.Fatalf("recibos %v", receipts)
	}
	// Repetir la misma solicitud aprobada lo impide el recibo, aunque cambie el nombre de la auditoría.
	_, stderr, code = run(t, "order", "create", orderRequest(t, "approved"), "--confirm", "--contract", contract, "--audit-output", filepath.Join(dir, "otra.json"), "--output", filepath.Join(dir, "sim2.json"))
	if code != 6 || !strings.Contains(stderr, "ya tiene un recibo de ejecución (verified, orden 009999)") || len(w.posts) != 1 {
		t.Fatalf("exit %d: %s (POST=%d)", code, stderr, len(w.posts))
	}
}

func TestOrderCreateFindsContractInConfigDirectory(t *testing.T) {
	w := newOrderWorld(t, 200, "Herramientas manuales")
	writeContract(t, filepath.Join(w.config, "contracts", "order-create-contract.json"))
	dir := t.TempDir()
	_, stderr, code := run(t, "order", "create", orderRequest(t, "approved"), "--confirm", "--out-dir", dir)
	if code != 0 || len(w.posts) != 1 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if audits, _ := filepath.Glob(filepath.Join(dir, "order-create-audit-*.json")); len(audits) != 1 {
		t.Fatalf("auditoría por defecto en --out-dir: %v", audits)
	}
	if sims, _ := filepath.Glob(filepath.Join(dir, "order-create-simulation-*.json")); len(sims) != 1 {
		t.Fatalf("simulación por defecto en --out-dir: %v", sims)
	}
}

func TestOrderCreateRefusesToWriteWithoutApprovalOrContract(t *testing.T) {
	w := newOrderWorld(t, 200, "Herramientas manuales")
	_, stderr, code := run(t, "order", "create", orderRequest(t, "draft"), "--confirm")
	if code != 6 || !strings.Contains(stderr, `status: "approved"`) {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	_, stderr, code = run(t, "order", "create", orderRequest(t, "approved"), "--confirm", "--json")
	if code != 6 || !strings.Contains(stderr, `--contract \u003carchivo\u003e`) || !strings.Contains(stderr, `"category":"safety"`) || !strings.Contains(stderr, `"code":"safety_check_failed"`) {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if len(w.posts) != 0 || w.f.Count("GET") != 0 {
		t.Fatalf("no hay lecturas ni escrituras antes de validar el contrato: %v", w.f.Requests)
	}
}

func TestOrderCreateHTTPFailuresKeepAuditAndNeverRetry(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		state  string
	}{{"400 failed", 400, "failed"}, {"500 ambiguous", 500, "ambiguous"}} {
		t.Run(tc.name, func(t *testing.T) {
			w := newOrderWorld(t, tc.status, "Herramientas manuales")
			dir := t.TempDir()
			contract := filepath.Join(dir, "contrato.json")
			writeContract(t, contract)
			audit := filepath.Join(dir, "auditoria.json")
			output := filepath.Join(dir, "sim.json")
			stdout, stderr, code := run(t, "order", "create", orderRequest(t, "approved"), "--confirm", "--contract", contract, "--audit-output", audit, "--output", output)
			if code != 6 || stdout != "" || !strings.Contains(stderr, tc.state+"; no reintentar automáticamente") || !strings.Contains(stderr, "Auditoría: "+audit) {
				t.Fatalf("exit %d: %s", code, stderr)
			}
			if len(w.posts) != 1 {
				t.Fatalf("POST=%d", len(w.posts))
			}
			raw, err := os.ReadFile(audit)
			if err != nil || !strings.Contains(string(raw), `"status": "`+tc.state+`"`) || !strings.Contains(string(raw), `"retryAllowed": false`) {
				t.Fatalf("%v\n%s", err, raw)
			}
			if _, err := os.Stat(output); !os.IsNotExist(err) {
				t.Fatal("la simulación no se escribe si el POST falla")
			}
		})
	}
}

func TestOrderCreateVerificationFailureExitsWithSafetyCode(t *testing.T) {
	w := newOrderWorld(t, 200, "Otro material")
	dir := t.TempDir()
	contract := filepath.Join(dir, "contrato.json")
	writeContract(t, contract)
	audit := filepath.Join(dir, "auditoria.json")
	_, stderr, code := run(t, "order", "create", orderRequest(t, "approved"), "--confirm", "--contract", contract, "--audit-output", audit, "--output", filepath.Join(dir, "sim.json"))
	if code != 6 || !strings.Contains(stderr, "la verificación posterior falló") || !strings.Contains(stderr, "No reintentar automáticamente. Auditoría: "+audit) {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	raw, _ := os.ReadFile(audit)
	if !strings.Contains(string(raw), `"status": "verification_failed"`) || !strings.Contains(string(raw), `"status": "mismatch"`) || len(w.posts) != 1 {
		t.Fatalf("%s", raw)
	}
}

func TestOrderCreateUsageErrors(t *testing.T) {
	newOrderWorld(t, 200, "Herramientas manuales")
	_, stderr, code := run(t, "order", "create", orderRequest(t, "draft"), "--timeout-ms", "0")
	if code != 2 || !strings.Contains(stderr, "Numero invalido: 0") {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	bad := writeFile(t, "mala.json", `{"schemaVersion":"1.0","status":"draft","users":["x"]}`)
	_, stderr, code = run(t, "order", "create", bad, "--json")
	if code != 2 || !strings.Contains(stderr, "campos no admitidos: users") || !strings.Contains(stderr, `"code":"invalid_input"`) {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	_, stderr, code = run(t, "order", "create", filepath.Join(t.TempDir(), "no-existe.json"))
	if code != 5 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	_, _, code = run(t, "order", "create")
	if code != 2 {
		t.Fatalf("exit %d", code)
	}
}
