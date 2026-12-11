package mutation

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
)

type harness struct {
	t       *testing.T
	sends   []Write
	sendErr error
	engine  Engine
}

func newHarness(t *testing.T) *harness {
	h := &harness{t: t}
	h.engine = Engine{
		AuditDir: filepath.Join(t.TempDir(), "audit"),
		Now:      func() time.Time { return time.Date(2026, 12, 11, 10, 30, 0, 123_000_000, time.UTC) },
		Send: func(_ context.Context, w Write) (Receipt, error) {
			h.sends = append(h.sends, w)
			return Receipt{Status: 200, RequestID: "req-1"}, h.sendErr
		},
	}
	return h
}

func (h *harness) op(items ...Item) Operation {
	return Operation{
		Name:   "equipment-test",
		Params: map[string]any{"token": "no-debe-salir", "scope": "x"},
		Plan:   func(context.Context) (Plan, error) { return Plan{Items: items}, nil },
	}
}

func item(label string, verify func(context.Context) (Check, error)) Item {
	return Item{Key: label, Label: label, Write: &Write{Method: "POST", Path: "equipment", Body: map[string]any{"name": label, "password": "secreto"}}, Verify: verify}
}

func applied(context.Context) (Check, error) {
	return Check{Verdict: Applied, Details: map[string]any{"_id": "abc"}}, nil
}

func (h *harness) audits() []string {
	files, _ := filepath.Glob(filepath.Join(h.engine.AuditDir, "*.json"))
	return files
}

func TestSimulationNeverSendsAndStillAudits(t *testing.T) {
	h := newHarness(t)
	verified := false
	res, err := h.engine.Run(context.Background(), h.op(item("a", func(context.Context) (Check, error) { verified = true; return Check{}, nil })), RunOptions{})
	if err != nil || res.Mode != ModeSimulation || res.Status != StatusPlanned || res.Items[0].Status != StatusPlanned {
		t.Fatalf("%+v %v", res, err)
	}
	if len(h.sends) != 0 || verified {
		t.Fatal("la simulación no escribe ni verifica")
	}
	files := h.audits()
	if len(files) != 1 || filepath.Base(files[0]) != "equipment-test-20261211T103000.123Z.json" {
		t.Fatalf("auditorías %v", files)
	}
	raw, _ := os.ReadFile(files[0])
	if strings.Contains(string(raw), "no-debe-salir") || strings.Contains(string(raw), "secreto") || !strings.Contains(string(raw), "[REDACTED]") {
		t.Fatalf("auditoría sin redactar: %s", raw)
	}
	var back map[string]any
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
}

func TestConfirmWritesOnceVerifiesAndMergesDetails(t *testing.T) {
	h := newHarness(t)
	res, err := h.engine.Run(context.Background(), h.op(item("a", applied)), RunOptions{Confirm: true})
	if err != nil || res.Status != StatusCompleted || len(h.sends) != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	ir := res.Items[0]
	if ir.Status != StatusCompleted || ir.Details["_id"] != "abc" || ir.Write.HTTP != 200 || ir.Write.RequestID != "req-1" || ir.Reconciled {
		t.Fatalf("%+v", ir)
	}
}

func TestAuditOutputOverridesDirectory(t *testing.T) {
	h := newHarness(t)
	out := filepath.Join(t.TempDir(), "x", "mi-auditoria.json")
	res, err := h.engine.Run(context.Background(), h.op(item("a", applied)), RunOptions{AuditOutput: out})
	if err != nil || res.AuditPath != out {
		t.Fatalf("%v %v", res.AuditPath, err)
	}
	if _, err := os.Stat(out); err != nil || len(h.audits()) != 0 {
		t.Fatalf("la auditoría va a --audit-output: %v %v", err, h.audits())
	}
}

func TestAuditNameCollisionGetsSuffix(t *testing.T) {
	h := newHarness(t)
	for i := 0; i < 3; i++ {
		if _, err := h.engine.Run(context.Background(), h.op(item("a", applied)), RunOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	if len(h.audits()) != 3 {
		t.Fatalf("%v", h.audits())
	}
}

func TestWriteErrors(t *testing.T) {
	type tc struct {
		name       string
		err        error
		verify     func(context.Context) (Check, error)
		wantStatus string
		wantExit   int
		reconciled bool
		verified   bool
	}
	http := func(status int) error {
		e := clierr.New(clierr.Network, "http_error", "boom")
		e.HTTPStatus = status
		return e
	}
	notApplied := func(context.Context) (Check, error) {
		return Check{Verdict: NotApplied, Reason: "igual que antes"}, nil
	}
	unexpected := func(context.Context) (Check, error) { return Check{Verdict: Unexpected, Reason: "parcial"}, nil }
	unreadable := func(context.Context) (Check, error) { return Check{}, clierr.New(clierr.Network, "timeout", "no lee") }
	for _, c := range []tc{
		{"4xx no reconcilia", http(422), applied, StatusFailed, 4, false, false},
		{"401 no reconcilia ni reintenta", clierr.New(clierr.Auth, "unauthorized", "no"), applied, StatusFailed, 3, false, false},
		{"5xx aplicado: completado", http(500), applied, StatusCompleted, 0, true, true},
		{"timeout aplicado: completado", clierr.New(clierr.Network, "timeout", "t"), applied, StatusCompleted, 0, true, true},
		{"transporte aplicado: completado", clierr.New(clierr.Network, "transport_error", "t"), applied, StatusCompleted, 0, true, true},
		{"invalid_response aplicado: completado", clierr.New(clierr.Network, "invalid_response", "t"), applied, StatusCompleted, 0, true, true},
		{"5xx no aplicado: falló con el error original", http(502), notApplied, StatusFailed, 4, true, true},
		{"5xx a medias: ambiguo", http(500), unexpected, StatusAmbiguous, 6, true, true},
		{"5xx sin poder releer: ambiguo", http(500), unreadable, StatusAmbiguous, 6, true, true},
		{"2xx no aplicado: verificación fallida", nil, notApplied, StatusFailed, 6, false, true},
		{"2xx inesperado: verificación fallida", nil, unexpected, StatusFailed, 6, false, true},
		{"2xx sin poder releer: ambiguo", nil, unreadable, StatusAmbiguous, 6, false, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t)
			h.sendErr = c.err
			verified := false
			verify := func(ctx context.Context) (Check, error) { verified = true; return c.verify(ctx) }
			res, err := h.engine.Run(context.Background(), h.op(item("a", verify)), RunOptions{Confirm: true})
			if len(h.sends) != 1 {
				t.Fatalf("una sola escritura, hubo %d", len(h.sends))
			}
			if got := res.Items[0].Status; got != c.wantStatus {
				t.Fatalf("estado %s, quiero %s (%+v)", got, c.wantStatus, res.Items[0])
			}
			exit := 0
			if err != nil {
				exit = clierr.As(err).ExitCode()
			}
			if exit != c.wantExit {
				t.Fatalf("exit %d, quiero %d (%v)", exit, c.wantExit, err)
			}
			if res.Items[0].Reconciled != c.reconciled || verified != c.verified {
				t.Fatalf("reconciled %v verified %v", res.Items[0].Reconciled, verified)
			}
			if (err == nil) != (res.Error == nil) {
				t.Fatalf("Result.Error debe reflejar el error: %v %v", err, res.Error)
			}
			if len(h.audits()) != 1 {
				t.Fatalf("siempre audita: %v", h.audits())
			}
		})
	}
}

func TestFirstFailureStopsTheRest(t *testing.T) {
	h := newHarness(t)
	h.sendErr = clierr.New(clierr.Network, "http_error", "x")
	preset := Item{Key: "p", Label: "p", Status: StatusAlreadyExists}
	res, err := h.engine.Run(context.Background(), h.op(preset, item("a", applied), item("b", applied)), RunOptions{Confirm: true})
	if err == nil || len(h.sends) != 1 {
		t.Fatalf("%v %d", err, len(h.sends))
	}
	got := []string{res.Items[0].Status, res.Items[1].Status, res.Items[2].Status}
	if got[0] != StatusAlreadyExists || got[1] != StatusFailed || got[2] != StatusNotAttempted || res.Status != StatusFailed {
		t.Fatalf("%v %s", got, res.Status)
	}
}

func TestPresetItemsAreNotWritten(t *testing.T) {
	h := newHarness(t)
	items := []Item{
		{Key: "a", Label: "a", Status: StatusAlreadyApplied},
		{Key: "b", Label: "b", Status: StatusAlreadyExists, Write: &Write{Method: "POST", Path: "x"}},
	}
	res, err := h.engine.Run(context.Background(), h.op(items...), RunOptions{Confirm: true})
	if err != nil || res.Status != StatusCompleted || len(h.sends) != 0 {
		t.Fatalf("%+v %v %d", res, err, len(h.sends))
	}
}

func TestPlanFailureIsAuditedAndReturned(t *testing.T) {
	h := newHarness(t)
	op := Operation{Name: "equipment-test", Plan: func(context.Context) (Plan, error) {
		return Plan{}, clierr.New(clierr.Usage, "equipment.catalog.unknown", "no existe")
	}}
	res, err := h.engine.Run(context.Background(), op, RunOptions{Confirm: true})
	if clierr.As(err).ExitCode() != 2 || res.Status != StatusFailed || res.Error == nil || len(h.sends) != 0 || len(h.audits()) != 1 {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestBlockedPlanOnlySimulates(t *testing.T) {
	blocked := clierr.New(clierr.Usage, "equipment.delete.confirmation_required", "falta la bandera")
	plan := func(context.Context) (Plan, error) {
		return Plan{Items: []Item{item("a", applied)}, Blocked: blocked}, nil
	}
	op := Operation{Name: "equipment-test", Plan: plan}
	t.Run("con --confirm falla y no escribe", func(t *testing.T) {
		h := newHarness(t)
		res, err := h.engine.Run(context.Background(), op, RunOptions{Confirm: true})
		if clierr.As(err).Code != blocked.Code || len(h.sends) != 0 || res.Status != StatusBlocked || res.Mode != ModeConfirmed {
			t.Fatalf("%+v %v", res, err)
		}
		if len(res.Notices) != 1 || res.Notices[0] != "falta la bandera" {
			t.Fatalf("avisos %v", res.Notices)
		}
	})
	t.Run("sin --confirm solo informa", func(t *testing.T) {
		h := newHarness(t)
		res, err := h.engine.Run(context.Background(), op, RunOptions{})
		if err != nil || res.Status != StatusPlanned || len(res.Notices) != 1 {
			t.Fatalf("%+v %v", res, err)
		}
	})
}

func TestAuditFailureIsReportedButResultIsKept(t *testing.T) {
	h := newHarness(t)
	file := filepath.Join(t.TempDir(), "es-un-archivo")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	h.engine.AuditDir = filepath.Join(file, "sub") // no se puede crear dentro de un archivo
	res, err := h.engine.Run(context.Background(), h.op(item("a", applied)), RunOptions{Confirm: true})
	var typed *clierr.Error
	if !errors.As(err, &typed) || typed.Code != "audit.write_failed" || typed.ExitCode() != 5 {
		t.Fatalf("%v", err)
	}
	if res.Status != StatusCompleted || res.AuditPath != "" || len(h.sends) != 1 {
		t.Fatalf("el resultado de la escritura se conserva: %+v", res)
	}
}

func TestIsAmbiguousWrite(t *testing.T) {
	mk := func(code string, status int) error {
		e := clierr.New(clierr.Network, code, "x")
		e.HTTPStatus = status
		return e
	}
	for err, want := range map[error]bool{
		mk("timeout", 0): true, mk("transport_error", 0): true, mk("invalid_response", 0): true,
		mk("http_error", 500): true, mk("http_error", 599): true, mk("http_error", 499): false, mk("http_error", 404): false,
		mk("rate_limited", 429): false, mk("unauthorized", 401): false, errors.New("plano"): false,
	} {
		if got := IsAmbiguousWrite(err); got != want {
			t.Errorf("%v: %v", err, got)
		}
	}
}
