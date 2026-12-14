package ordercreate

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/siysapi"
)

func approved(t *testing.T) string {
	t.Helper()
	return request(t, map[string]any{"status": "approved"})
}

func receiptStatus(t *testing.T, opts Options) string {
	t.Helper()
	files, err := os.ReadDir(opts.ReceiptDir)
	if err != nil || len(files) != 1 {
		t.Fatalf("recibos %v %v", files, err)
	}
	raw, _ := os.ReadFile(filepath.Join(opts.ReceiptDir, files[0].Name()))
	var receipt Receipt
	if err := json.Unmarshal(raw, &receipt); err != nil {
		t.Fatal(err)
	}
	return receipt.Status
}

func TestWriteRequiresApprovedStatusAndExactContract(t *testing.T) {
	api := newAPI(catalogs{}, nil, nil)
	opts, _ := confirmOptions(t)

	_, err := Run(context.Background(), api, request(t, nil), opts)
	if typed := wantError(t, err, `status: "approved"`); typed.Category != clierr.Safety {
		t.Fatalf("categoría %s", typed.Category)
	}

	opts.ContractPath = contractFile(t, t.TempDir(), map[string]any{"operation": map[string]any{"method": "PUT", "path": "/order"}})
	_, err = Run(context.Background(), api, approved(t), opts)
	wantError(t, err, "exactamente POST /order")

	for name, overrides := range map[string]map[string]any{
		"deshabilitado": {"enabled": false},
		"version":       {"schemaVersion": "2.0"},
		"campo extra":   {"extra": true},
		"otra ruta":     {"operation": map[string]any{"method": "POST", "path": "/order/x"}},
		"op con extra":  {"operation": map[string]any{"method": "POST", "path": "/order", "x": 1}},
	} {
		opts.ContractPath = contractFile(t, t.TempDir(), overrides)
		_, err = Run(context.Background(), api, approved(t), opts)
		if typed := clierr.As(err); err == nil || typed.Category != clierr.Safety {
			t.Fatalf("%s: %v", name, err)
		}
	}

	opts.ContractPath = ""
	opts.ContractHint = `C:\config\contracts\order-create-contract.json`
	_, err = Run(context.Background(), api, approved(t), opts)
	wantError(t, err, "--contract <archivo>", "order-create-contract.json")

	opts.ContractPath = filepath.Join(t.TempDir(), "no-existe.json")
	_, err = Run(context.Background(), api, approved(t), opts)
	if typed := clierr.As(err); typed.Category != clierr.IO {
		t.Fatalf("contrato ausente: %v", err)
	}
	if len(api.calls) != 0 {
		t.Fatalf("no hubo llamadas antes de validar el contrato: %v", api.paths())
	}
}

func TestConfirmedExecutionRepeatsPreflightAndSendsOneContractedPost(t *testing.T) {
	var posted call
	api := newAPI(catalogs{}, detailFor("created-order-1", createdDetail), func(method, path string, body any, timeout time.Duration) (siysapi.Receipt, error) {
		posted = call{Method: method, Path: path, Body: body, Timeout: timeout}
		return siysapi.Receipt{Status: 200, Body: `{"_id":"created-order-1","code":9999}`}, nil
	})
	opts, progress := confirmOptions(t)
	opts.Timeout = 7 * time.Second

	outcome, err := Run(context.Background(), api, approved(t), opts)
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Execution == nil || api.count("POST") != 1 || api.count("GET") != 7 {
		t.Fatalf("POST=%d GET=%d", api.count("POST"), api.count("GET"))
	}
	if posted.Method != "POST" || posted.Path != "/order" || posted.Timeout != 7*time.Second {
		t.Fatalf("%+v", posted)
	}
	payload := posted.Body.(Payload)
	if payload.Customer != "customer-1" || !reflect.DeepEqual(payload.Users, []string{"technician-1"}) {
		t.Fatalf("%+v", payload)
	}
	execution := outcome.Execution
	if string(execution.Response) != `{"_id":"created-order-1","code":9999}` {
		t.Fatalf("respuesta %s", execution.Response)
	}
	if execution.Contract.Method != "POST" || execution.Contract.Path != "/order" || !regexp.MustCompile(`^[a-f0-9]{64}$`).MatchString(execution.Contract.SHA256) {
		t.Fatalf("%+v", execution.Contract)
	}
	audit := execution.Audit
	if audit.Status != StatusVerified || audit.Verification.Status != VerificationVerified || audit.Verification.OrderID != "created-order-1" || audit.Verification.OrderCode != "009999" {
		t.Fatalf("%+v", audit.Verification)
	}
	if audit.Attempt.RetryAllowed || audit.Attempt.TimeoutMs != 7000 {
		t.Fatalf("%+v", audit.Attempt)
	}
	if !reflect.DeepEqual(*progress, []string{StatusInProgress, StatusSubmitted, StatusVerified}) {
		t.Fatalf("progreso %v", *progress)
	}
	if state := ExecutionState(outcome); state.DryRun || state.SiysWritesAttempted != 1 || state.AuditStatus != StatusVerified ||
		*state.Created != (Created{OrderID: "created-order-1", OrderCode: "009999"}) {
		t.Fatalf("%+v", state)
	}
	if got := receiptStatus(t, opts); got != StatusVerified {
		t.Fatalf("recibo %s", got)
	}
}

func TestPreflightBlocksAvailabilityRaceWithoutReservingOrPosting(t *testing.T) {
	var reads atomic.Int32
	overrides := map[string]any{
		"status":   "approved",
		"schedule": []map[string]any{{"startLocal": "2026-08-03T08:00:00", "endLocal": "2026-08-03T08:00:00", "technicianId": "technician-1"}},
	}
	file := request(t, overrides)
	api := newAPI(catalogs{available: func() bool { return reads.Add(1) == 1 }}, nil, okPost(`{"_id":"unexpected-order"}`))

	first, err := Run(context.Background(), api, file, Options{})
	if err != nil || !first.Simulation.Validation.Ready {
		t.Fatalf("simulación inicial: %v", err)
	}
	opts, _ := confirmOptions(t)
	_, err = Run(context.Background(), api, file, opts)
	typed := wantError(t, err, "prevalidacion bloquea la creacion", "no disponible")
	if typed.Category != clierr.Safety {
		t.Fatalf("categoría %s", typed.Category)
	}
	if reads.Load() != 2 || api.count("POST") != 0 {
		t.Fatalf("lecturas=%d POST=%d", reads.Load(), api.count("POST"))
	}
	if _, statErr := os.Stat(opts.ReceiptDir); !os.IsNotExist(statErr) {
		t.Fatal("no se reserva recibo si la prevalidación bloquea")
	}
}

func TestTimeoutIsAmbiguousAndNeverRetried(t *testing.T) {
	timeout := clierr.New(clierr.Network, "timeout", "Tiempo de espera agotado después de 5 ms durante POST /order.")
	api := newAPI(catalogs{}, nil, failPost(timeout))
	opts, progress := confirmOptions(t)
	opts.Timeout = 5 * time.Millisecond

	_, err := Run(context.Background(), api, approved(t), opts)
	typed := wantError(t, err, "ambiguous; no reintentar", "No se reintentó: verifica la orden")
	if typed.Category != clierr.Safety {
		t.Fatalf("categoría %s", typed.Category)
	}
	audit := AuditOf(err)
	if audit == nil || audit.Status != StatusAmbiguous || audit.Attempt.RetryAllowed || audit.Attempt.Error == "" {
		t.Fatalf("%+v", audit)
	}
	if !reflect.DeepEqual(*progress, []string{StatusInProgress, StatusAmbiguous}) || api.count("POST") != 1 {
		t.Fatalf("progreso %v POST %d", *progress, api.count("POST"))
	}
	if got := receiptStatus(t, opts); got != StatusAmbiguous {
		t.Fatalf("recibo %s", got)
	}
}

func TestNameRequestReResolvesCatalogsAndVerifies(t *testing.T) {
	detail := `{"doc":{"_id":"created-name-order","code":37,"customer":"customer-name-id","subsidiary":"subsidiary-name-id","type":"type-name-id",` +
		`"material":"Herramientas manuales","observations":"Prueba de simulacion sin escritura.","equipments":["equipment-name-id"],"users":["technician-name-id"],` +
		`"dates":[{"start":"2026-08-03T13:00:00.000Z","end":"2026-08-03T14:00:00.000Z","user":"technician-name-id"}]}}`
	api := newAPI(nameCatalogs(), detailFor("created-name-order", detail), okPost(`{"_id":"created-name-order","code":37}`))
	opts, _ := confirmOptions(t)
	overrides := nameOverrides()
	overrides["status"] = "approved"

	outcome, err := Run(context.Background(), api, request(t, overrides), opts)
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Execution.Simulation.Request.CustomerName != "COOPIDROGAS" || outcome.Execution.Simulation.Resolved.Customer.ID != "customer-name-id" {
		t.Fatalf("%+v", outcome.Execution.Simulation.Request)
	}
	if outcome.Execution.Audit.Status != StatusVerified {
		t.Fatalf("%s", outcome.Execution.Audit.Status)
	}
	payload := api.calls
	var posted Payload
	for _, c := range payload {
		if c.Method == "POST" {
			posted = c.Body.(Payload)
		}
	}
	if posted.Customer != "customer-name-id" || posted.Subsidiary != "subsidiary-name-id" || posted.Type != "type-name-id" ||
		posted.Equipments[0] != "equipment-name-id" || posted.Users[0] != "technician-name-id" {
		t.Fatalf("%+v", posted)
	}
	if api.count("POST") != 1 || api.count("GET") != 7 {
		t.Fatalf("POST=%d GET=%d", api.count("POST"), api.count("GET"))
	}
	for substr, want := range map[string]int{"/customer": 1, "/order-type": 1, "/user": 1 + 1 /* /user y /user/<id>/itAvailable */, "/subsidiary?": 1, "/equipment?": 1, "/itAvailable?": 1, "/detail?full=true": 1} {
		if got := api.countPath(substr); got != want {
			t.Errorf("%s: %d llamadas, quería %d", substr, got, want)
		}
	}
}

func TestHTTPFailuresAreClassifiedAndNeverRetried(t *testing.T) {
	cases := []struct {
		name     string
		err      error
		status   string
		category clierr.Category
	}{
		{"500 ambiguo", httpErr(500), StatusAmbiguous, clierr.Safety},
		{"400 rechazo", httpErr(400), StatusFailed, clierr.Safety},
		{"422 rechazo", httpErr(422), StatusFailed, clierr.Safety},
		{"401 autenticacion", func() error { e := httpErr(401); e.(*clierr.Error).Category = clierr.Auth; return e }(), StatusFailed, clierr.Auth},
		{"corte de red", clierr.New(clierr.Network, "transport_error", "No fue posible comunicarse con el servicio durante POST /order."), StatusAmbiguous, clierr.Safety},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			api := newAPI(catalogs{}, nil, failPost(tc.err))
			opts, progress := confirmOptions(t)
			_, err := Run(context.Background(), api, approved(t), opts)
			typed := wantError(t, err, tc.status+"; no reintentar automáticamente")
			if typed.Category != tc.category {
				t.Fatalf("categoría %s", typed.Category)
			}
			audit := AuditOf(err)
			if audit == nil || audit.Status != tc.status || audit.Attempt.RetryAllowed {
				t.Fatalf("%+v", audit)
			}
			if api.count("POST") != 1 || !reflect.DeepEqual(*progress, []string{StatusInProgress, tc.status}) {
				t.Fatalf("POST=%d progreso=%v", api.count("POST"), *progress)
			}
			if got := receiptStatus(t, opts); got != tc.status {
				t.Fatalf("recibo %s", got)
			}
		})
	}
}

func TestInvalidPostResponseIsAmbiguous(t *testing.T) {
	api := newAPI(catalogs{}, nil, okPost(`<html>gateway</html>`))
	opts, _ := confirmOptions(t)
	_, err := Run(context.Background(), api, approved(t), opts)
	wantError(t, err, "JSON inválido", "ambiguous; no reintentar")
	if AuditOf(err).Status != StatusAmbiguous || api.count("POST") != 1 {
		t.Fatal("una respuesta que no es JSON no confirma ni descarta la creación")
	}
}

func TestAuditAtomicWithoutSecretsAndWithTypeScriptKeys(t *testing.T) {
	api := newAPI(catalogs{}, detailFor("created-order-1", createdDetail), okPost(`{"_id":"created-order-1","token":"super-secreto"}`))
	opts, _ := confirmOptions(t)
	outcome, err := Run(context.Background(), api, approved(t), opts)
	if err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(t.TempDir(), "sub", "audit.json")
	if err := WriteAudit(output, outcome.Execution.Audit); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if !strings.Contains(text, `"status": "verified"`) || strings.Contains(text, "super-secreto") || strings.Contains(text, "header.payload.signature") ||
		regexp.MustCompile(`(?i)authentication|bearer`).MatchString(text) || !strings.Contains(text, "[REDACTED]") {
		t.Fatalf("auditoría insegura o incompleta:\n%s", text)
	}
	wantKeys := []string{"schemaVersion", "kind", "status", "generatedAt", "updatedAt", "simulation", "contract", "attempt", "receipt", "verification"}
	if got := orderedKeys(t, raw); !reflect.DeepEqual(got, wantKeys) {
		t.Fatalf("claves de la auditoría %v", got)
	}
	var attempt struct {
		Attempt json.RawMessage `json:"attempt"`
	}
	_ = json.Unmarshal(raw, &attempt)
	wantAttempt := []string{"method", "path", "timeoutMs", "startedAt", "retryAllowed", "finishedAt", "response"}
	if got := orderedKeys(t, attempt.Attempt); !reflect.DeepEqual(got, wantAttempt) {
		t.Fatalf("claves del intento %v", got)
	}
	entries, _ := os.ReadDir(filepath.Dir(output))
	if len(entries) != 1 {
		t.Fatalf("quedaron temporales: %v", entries)
	}
}

func TestVerificationFailsWhenDetailDiffersOrResponseHasNoID(t *testing.T) {
	mismatch := `{"doc":{"_id":"created-order-2","customer":"customer-1","subsidiary":"subsidiary-1","type":"type-1","material":"Otro material",` +
		`"observations":"Prueba de simulacion sin escritura.","equipments":["equipment-1"],"users":["technician-1"],"dates":[]}}`
	api := newAPI(catalogs{}, detailFor("created-order-2", mismatch), okPost(`{"_id":"created-order-2"}`))
	opts, _ := confirmOptions(t)
	_, err := Run(context.Background(), api, approved(t), opts)
	typed := wantError(t, err, "verificación posterior falló")
	audit := AuditOf(err)
	if typed.Category != clierr.Safety || typed.Code != "verification_failed" || typed.Operation != "order create" {
		t.Fatalf("%+v", typed)
	}
	if audit.Status != StatusVerificationFailed || audit.Verification.Status != VerificationMismatch {
		t.Fatalf("%+v", audit)
	}
	var failed []string
	for _, check := range audit.Verification.Checks {
		if !check.Matches {
			failed = append(failed, check.Field)
		}
	}
	if !reflect.DeepEqual(failed, []string{"material", "dates"}) {
		t.Fatalf("campos distintos %v", failed)
	}
	if got := receiptStatus(t, opts); got != StatusVerificationFailed {
		t.Fatalf("recibo %s", got)
	}

	api = newAPI(catalogs{}, nil, okPost(`{"ok":true}`))
	opts, _ = confirmOptions(t)
	_, err = Run(context.Background(), api, approved(t), opts)
	audit = AuditOf(err)
	if err == nil || audit.Status != StatusVerificationFailed || audit.Verification.Status != VerificationInconclusive || audit.Verification.Source != "create-response" {
		t.Fatalf("%v %+v", err, audit)
	}
	if api.count("GET") != 6 {
		t.Fatal("sin ID no se relee ninguna orden")
	}
}

func TestVerificationInconclusiveWhenDetailUnreadable(t *testing.T) {
	api := newAPI(catalogs{}, func(path string) (string, bool) { return "", false }, okPost(`{"_id":"created-order-3"}`))
	opts, _ := confirmOptions(t)
	_, err := Run(context.Background(), api, approved(t), opts)
	audit := AuditOf(err)
	if err == nil || audit.Verification.Status != VerificationInconclusive || audit.Verification.Source != "order-detail" || audit.Verification.Error == "" {
		t.Fatalf("%v %+v", err, audit)
	}
}

func TestExecutionStateForSimulationAndWrite(t *testing.T) {
	if state := ExecutionState(Outcome{}); !state.DryRun || state.SiysWritesAttempted != 0 || state.Created != nil {
		t.Fatalf("%+v", state)
	}
	state := ExecutionState(Outcome{Execution: &Execution{
		Response: json.RawMessage(`{"_id":"created-order-3"}`),
		Audit:    &Audit{Status: StatusVerified, Verification: &Verification{OrderID: "created-order-3", OrderCode: "000013"}},
	}})
	if state.DryRun || state.SiysWritesAttempted != 1 || state.AuditStatus != StatusVerified || *state.Created != (Created{OrderID: "created-order-3", OrderCode: "000013"}) {
		t.Fatalf("%+v", state)
	}
}

func TestReplayOfSameApprovedRequestIsBlockedByReceipt(t *testing.T) {
	detail := strings.Replace(createdDetail, "created-order-1", "created-order-replay", 1)
	detail = strings.Replace(detail, `"code":9999`, `"code":13`, 1)
	api := newAPI(catalogs{}, detailFor("created-order-replay", detail), okPost(`{"_id":"created-order-replay"}`))
	opts, _ := confirmOptions(t)
	file := approved(t)

	if _, err := Run(context.Background(), api, file, opts); err != nil {
		t.Fatal(err)
	}
	_, err := Run(context.Background(), api, file, opts)
	typed := wantError(t, err, "ya tiene un recibo", "verified, orden 000013", "No se permite repetir el POST")
	if typed.Category != clierr.Safety {
		t.Fatalf("categoría %s", typed.Category)
	}
	if api.count("POST") != 1 {
		t.Fatalf("POST=%d", api.count("POST"))
	}
	if got := receiptStatus(t, opts); got != StatusVerified {
		t.Fatalf("%s", got)
	}
	raw, _ := os.ReadFile(filepath.Join(opts.ReceiptDir, mustOne(t, opts.ReceiptDir)))
	if got := orderedKeys(t, raw); !reflect.DeepEqual(got, []string{"schemaVersion", "kind", "requestSha256", "contractSha256", "status", "reservedAt", "updatedAt", "orderId", "orderCode"}) {
		t.Fatalf("claves del recibo %v", got)
	}
}

func mustOne(t *testing.T, dir string) string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("%v %v", entries, err)
	}
	return entries[0].Name()
}

func TestPreviousAuditFailureStopsBeforePost(t *testing.T) {
	api := newAPI(catalogs{}, nil, okPost(`{"_id":"x"}`))
	opts, _ := confirmOptions(t)
	opts.OnProgress = func(*Audit) error { return errors.New("disco lleno") }
	_, err := Run(context.Background(), api, approved(t), opts)
	wantError(t, err, "No se guardó la auditoría previa; el POST no fue enviado: disco lleno", "No reintentar sin revisar el recibo local")
	if api.count("POST") != 0 || AuditOf(err).Status != StatusFailed {
		t.Fatal("no se envía el POST sin auditoría previa")
	}
	if got := receiptStatus(t, opts); got != StatusFailed {
		t.Fatalf("recibo %s", got)
	}
}

func TestSuccessfulPostButAuditSaveFailureIsReportedWithoutRetry(t *testing.T) {
	api := newAPI(catalogs{}, detailFor("created-order-1", createdDetail), okPost(`{"_id":"created-order-1"}`))
	opts, _ := confirmOptions(t)
	calls := 0
	opts.OnProgress = func(*Audit) error {
		calls++
		if calls == 2 {
			return errors.New("disco lleno")
		}
		return nil
	}
	_, err := Run(context.Background(), api, approved(t), opts)
	wantError(t, err, "SIYS aceptó el POST, pero no se pudo actualizar la auditoría local", "No reintentar")
	if api.count("POST") != 1 {
		t.Fatal("un solo POST")
	}
}

func TestEmptyPostResponseIsAnEmptyObject(t *testing.T) {
	api := newAPI(catalogs{}, nil, okPost(``))
	opts, _ := confirmOptions(t)
	_, err := Run(context.Background(), api, approved(t), opts)
	audit := AuditOf(err)
	if err == nil || string(audit.Attempt.Response) != "{}" || audit.Verification.Source != "create-response" {
		t.Fatalf("%v %+v", err, audit)
	}
}
