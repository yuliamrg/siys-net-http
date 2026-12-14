package cli

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/application"
)

const applyReviewDraft = `{"schemaVersion":"1.0","status":"approved","order":{"code":"007393"},"reviews":[{"maintenanceId":"maintenance-1",` +
	`"original":{"observations":"Texto básico"},"proposed":{"observations":"Texto claro"}}]}`

const applyReviewContract = `{"schemaVersion":"1.0","enabled":true,"operations":{"maintenance":{"method":"PATCH","path":"/maintenance/{maintenanceId}",` +
	`"fields":{"observations":{"path":"observations"}}}}}`

// reviewWorld es un mantenimiento simulado con la observación pendiente de corregir.
type reviewWorld struct {
	f            *fakeSIYS
	dir          string
	draft        string
	contract     string
	observations atomic.Value
	patches      atomic.Int32
}

func newReviewWorld(t *testing.T) *reviewWorld {
	t.Helper()
	f, configDir := authedSession(t)
	w := &reviewWorld{f: f, dir: t.TempDir()}
	w.observations.Store("Texto básico")
	w.draft = filepath.Join(w.dir, "revision.json")
	w.contract = filepath.Join(w.dir, "contrato.json")
	for path, content := range map[string]string{w.draft: applyReviewDraft, w.contract: applyReviewContract} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	f.Custom = func(rw http.ResponseWriter, r *http.Request) bool {
		rw.Header().Set("content-type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/maintenance/maintenance-1/detail":
			_ = json.NewEncoder(rw).Encode(map[string]any{"_id": "maintenance-1", "observations": w.observations.Load()})
		case r.Method == http.MethodPatch && r.URL.Path == "/api/maintenance/maintenance-1":
			w.patches.Add(1)
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			w.observations.Store(body["observations"])
			_, _ = rw.Write([]byte(`{"ok":true}`))
		default:
			return false
		}
		return true
	}
	_ = configDir
	return w
}

func (w *reviewWorld) apply(t *testing.T, extra ...string) (string, string, int) {
	t.Helper()
	args := append([]string{"order", "apply-review", w.draft, "--contract", w.contract, "--out-dir", filepath.Join(w.dir, "exports"), "--json"}, extra...)
	return run(t, args...)
}

func TestOrderApplyReviewHelpExposesTheTypeScriptFlags(t *testing.T) {
	stdout, _, code := run(t, "order", "apply-review", "--help")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	for _, flag := range []string{"--contract", "--confirm", "--out-dir", "--audit-output", "--resume-audit", "--delay-ms", "--timeout-ms", "--max-changes", "--json", "--no-auto-login"} {
		if !strings.Contains(stdout, flag) {
			t.Errorf("falta %s en:\n%s", flag, stdout)
		}
	}
	for _, def := range []string{`"350"`, `"15000"`, `"20"`, `"exports"`} {
		if !strings.Contains(stdout, def) {
			t.Errorf("falta el valor por omisión %s en:\n%s", def, stdout)
		}
	}
	if !strings.Contains(stdout, "apply-review [flags] <file>") && !strings.Contains(stdout, "apply-review <file>") {
		t.Errorf("la ayuda no declara el argumento <file>:\n%s", stdout)
	}
}

func TestOrderApplyReviewIsRegisteredInTheExistingOrderGroup(t *testing.T) {
	stdout, _, code := run(t, "order", "--help")
	if code != 0 || !strings.Contains(stdout, "apply-review") || !strings.Contains(stdout, "inspect") || !strings.Contains(stdout, "create") {
		t.Fatalf("exit %d:\n%s", code, stdout)
	}
}

func TestOrderApplyReviewSimulatesByDefaultAndConfirmAppliesOnce(t *testing.T) {
	w := newReviewWorld(t)
	stdout, stderr, code := w.apply(t)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	var summary map[string]any
	if err := json.Unmarshal([]byte(stdout), &summary); err != nil {
		t.Fatal(err)
	}
	if summary["dryRun"] != true || summary["planned"] != float64(1) || summary["plannedWrites"] != float64(1) || summary["applied"] != float64(0) || w.patches.Load() != 0 {
		t.Fatalf("%v", summary)
	}
	audit := summary["audit"].(string)
	if filepath.Dir(audit) != filepath.Join(w.dir, "exports") || !regexpMatch(`^order-apply-007393-\d{4}-\d{2}-\d{2}T\d{2}-\d{2}-\d{2}-\d{3}Z\.json$`, filepath.Base(audit)) {
		t.Fatalf("nombre por defecto %s", audit)
	}
	stdout, stderr, code = w.apply(t, "--confirm", "--delay-ms", "0")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	_ = json.Unmarshal([]byte(stdout), &summary)
	if summary["dryRun"] != false || summary["applied"] != float64(1) || w.patches.Load() != 1 {
		t.Fatalf("%v", summary)
	}
	// Repetirlo no escribe otra vez: el cambio ya está aplicado.
	stdout, _, code = w.apply(t, "--confirm", "--delay-ms", "0")
	_ = json.Unmarshal([]byte(stdout), &summary)
	if code != 0 || summary["alreadyApplied"] != float64(1) || summary["applied"] != float64(0) || w.patches.Load() != 1 {
		t.Fatalf("%d %v", code, summary)
	}
}

func TestOrderApplyReviewTextOutputIsTheTypeScriptSummaryLine(t *testing.T) {
	w := newReviewWorld(t)
	out := filepath.Join(w.dir, "auditoria.json")
	stdout, stderr, code := run(t, "order", "apply-review", w.draft, "--contract", w.contract, "--audit-output", out)
	if code != 0 || stdout != "Simulación de orden 007393: 0/1 cambios; 0 ya aplicados. Auditoría: "+out+"\n" {
		t.Fatalf("exit %d: %q %s", code, stdout, stderr)
	}
}

func TestOrderApplyReviewRequiresAContractAndValidNumbersBeforeDoingAnything(t *testing.T) {
	w := newReviewWorld(t)
	_, stderr, code := run(t, "order", "apply-review", w.draft, "--json")
	if code != 2 || !strings.Contains(stderr, `"code":"commander.missingMandatoryOptionValue"`) || !strings.Contains(stderr, `required option '--contract <file>' not specified`) {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	_, stderr, code = run(t, "order", "apply-review", w.draft, "--contract", "", "--json")
	// TypeScript clasifica este mensaje por su texto («contrato» es de seguridad): código 6.
	if code != 6 || !strings.Contains(stderr, "Indica --contract <archivo>") {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	for _, flag := range [][]string{{"--delay-ms", "-1"}, {"--delay-ms", "x"}, {"--timeout-ms", "0"}, {"--max-changes", "0"}, {"--max-changes", "abc"}} {
		_, stderr, code = run(t, append([]string{"order", "apply-review", w.draft, "--contract", w.contract, "--json"}, flag...)...)
		if code != 2 || !strings.Contains(stderr, "Numero invalido: "+flag[1]) {
			t.Fatalf("%v: exit %d: %s", flag, code, stderr)
		}
	}
	if w.f.Count("GET") != 0 {
		t.Fatalf("no hay lecturas antes de validar los argumentos: %v", w.f.Requests)
	}
}

func TestOrderApplyReviewMaxChangesGuardsTheBatchBeforeReading(t *testing.T) {
	w := newReviewWorld(t)
	draft := strings.Replace(applyReviewDraft, `"proposed":{"observations":"Texto claro"}`, `"proposed":{"observations":"Texto claro","equipmentState":2,"status":1}`, 1)
	if err := os.WriteFile(w.draft, []byte(draft), 0o600); err != nil {
		t.Fatal(err)
	}
	contract := strings.Replace(applyReviewContract, `"observations":{"path":"observations"}`, `"observations":{"path":"observations"},"equipmentState":{"path":"equipmentState"},"status":{"path":"status"}`, 1)
	if err := os.WriteFile(w.contract, []byte(contract), 0o600); err != nil {
		t.Fatal(err)
	}
	_, stderr, code := w.apply(t, "--max-changes", "2")
	if code != 1 || !strings.Contains(stderr, "La revisión contiene 3 escrituras y supera el límite de seguridad de 2.") || w.f.Count("GET") != 0 {
		t.Fatalf("exit %d: %s %v", code, stderr, w.f.Requests)
	}
}

func TestOrderApplyReviewReloginsOnceAfter401AndUsesTheRefreshedToken(t *testing.T) {
	w := newReviewWorld(t)
	// La sesión guarda un token vencido: la primera lectura recibe 401, hace login y reintenta.
	writeSession(t, os.Getenv("SIYS_CONFIG_DIR"), testJWT(1_000))
	t.Setenv("SIYS_EMAIL", "tec@example.com")
	t.Setenv("SIYS_PASSWORD", "secreto")
	stdout, stderr, code := w.apply(t, "--confirm", "--delay-ms", "0")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if w.f.Logins != 1 || w.patches.Load() != 1 || !strings.Contains(stdout, `"applied": 1`) {
		t.Fatalf("logins %d, escrituras %d: %s", w.f.Logins, w.patches.Load(), stdout)
	}
	if got := readSessionToken(t, os.Getenv("SIYS_CONFIG_DIR")); got != w.f.Valid {
		t.Fatalf("el token renovado se guarda en la sesión")
	}
}

func TestOrderApplyReviewNoAutoLoginReportsTheAuthenticationFailure(t *testing.T) {
	w := newReviewWorld(t)
	writeSession(t, os.Getenv("SIYS_CONFIG_DIR"), testJWT(1_000))
	t.Setenv("SIYS_EMAIL", "tec@example.com")
	t.Setenv("SIYS_PASSWORD", "secreto")
	_, stderr, code := w.apply(t, "--no-auto-login")
	if code != 3 || w.f.Logins != 0 || !strings.Contains(stderr, `"category":"auth"`) {
		t.Fatalf("exit %d, logins %d: %s", code, w.f.Logins, stderr)
	}
	// Sin credenciales tampoco hay login: el 401 se informa tal cual.
	t.Setenv("SIYS_EMAIL", "")
	t.Setenv("SIYS_PASSWORD", "")
	if _, _, code = w.apply(t); code != 3 || w.f.Logins != 0 {
		t.Fatalf("exit %d, logins %d", code, w.f.Logins)
	}
}

func TestOrderApplyReviewNeverRetriesAWriteRejectedWith401(t *testing.T) {
	w := newReviewWorld(t)
	var attempts atomic.Int32
	inner := w.f.Custom
	w.f.Custom = func(rw http.ResponseWriter, r *http.Request) bool {
		if r.Method == http.MethodPatch {
			attempts.Add(1)
			http.Error(rw, "no", http.StatusUnauthorized)
			return true
		}
		return inner(rw, r)
	}
	t.Setenv("SIYS_EMAIL", "tec@example.com")
	t.Setenv("SIYS_PASSWORD", "secreto")
	out := filepath.Join(w.dir, "parcial.json")
	_, stderr, code := w.apply(t, "--confirm", "--delay-ms", "0", "--audit-output", out)
	if attempts.Load() != 1 || w.f.Logins != 0 {
		t.Fatalf("la escritura no se reintenta ni dispara un login: %d intentos, %d logins", attempts.Load(), w.f.Logins)
	}
	// TypeScript relanza el error con «Auditoría parcial» y lo clasifica por su texto: HTTP 401 es de autenticación.
	if code != 3 || !strings.Contains(stderr, "Auditoría parcial: ") {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	raw, err := os.ReadFile(out)
	if err != nil || !strings.Contains(string(raw), `"status": "failed"`) || !strings.Contains(string(raw), `"step": "operation"`) {
		t.Fatalf("%v\n%s", err, raw)
	}
}

func TestOrderApplyReviewWritesOneAuditPerStampWhenNoAuditOutputIsGiven(t *testing.T) {
	w := newReviewWorld(t)
	fixed := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	previous := application.Clock
	application.Clock = func() time.Time { return fixed }
	t.Cleanup(func() { application.Clock = previous })
	if _, stderr, code := w.apply(t, "--confirm", "--delay-ms", "0"); code != 0 {
		t.Fatalf("%s", stderr)
	}
	files, _ := filepath.Glob(filepath.Join(w.dir, "exports", "*.json"))
	if len(files) != 1 || filepath.Base(files[0]) != "order-apply-007393-2026-12-14T12-00-00-000Z.json" {
		t.Fatalf("%v", files)
	}
}
