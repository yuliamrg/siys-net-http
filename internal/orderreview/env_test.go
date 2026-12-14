package orderreview

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

func TestAChangeThatBecameAppliedBetweenPlanAndApplyIsNotWrittenAgain(t *testing.T) {
	reads := 0
	api := newFake(t, func(r request) reply {
		if r.Method != "GET" {
			return reply{Err: errors.New("no debe escribirse")}
		}
		reads++
		if reads == 1 { // la planificación ve el texto original
			return ok(defaultMaintenance())
		}
		return ok(maintenance("Texto claro", "General", "General", "Texto básico"))
	})
	draft := withReview(draft10("approved"), obj{"tasks": []any{}, "activities": []any{}, "original": obj{"observations": "Texto básico"}, "proposed": obj{"observations": "Texto claro"}})
	result := mustApply(t, api, draft, contract10(), confirm)
	if len(result.Planned) != 1 || len(result.Applied) != 0 || len(result.AlreadyApplied) != 1 || len(api.writes()) != 0 {
		t.Fatalf("planificados %d, aplicados %d, ya aplicados %d", len(result.Planned), len(result.Applied), len(result.AlreadyApplied))
	}
	last := result.Steps[len(result.Steps)-1]
	if last.Status != StepAlreadyApplied || last.Step != "write" {
		t.Fatalf("%+v", last)
	}
	// Un cambio que ya estaba aplicado al planificar no deja pasos ni escrituras.
	api = newFake(t, func(request) reply { return ok(maintenance("Texto claro", "General", "General", "Texto básico")) })
	result = mustApply(t, api, draft, contract10(), confirm)
	if len(result.Planned) != 0 || len(result.AlreadyApplied) != 1 || len(result.Steps) != 0 || result.PlannedWrites != 1 {
		t.Fatalf("%+v", result)
	}
}

func TestStateNumberAcceptsNumbersAndNumericStrings(t *testing.T) {
	for text, want := range map[string]float64{`2`: 2, `"3"`: 3, `" 6 "`: 6, `0`: 0, `1.5`: 1.5} {
		got, ok := stateNumber(parsed(t, text))
		if !ok || got != want {
			t.Errorf("%s: %v %v", text, got, ok)
		}
	}
	for _, text := range []string{`"x"`, `""`, `"  "`, `null`, `true`, `[]`, `{}`} {
		if _, ok := stateNumber(parsed(t, text)); ok {
			t.Errorf("%s no es un estado", text)
		}
	}
	if _, ok := stateNumber(nil); ok {
		t.Error("undefined no es un estado")
	}
}

func TestLoadOrderAcceptsTheDocWrapperAndCachesLivereads(t *testing.T) {
	api := newFake(t, func(r request) reply {
		if r.Path == "/order/o%2F1/detail?full=true" {
			return ok(obj{"doc": obj{"_id": "o/1", "state": 2}})
		}
		return ok(obj{"_id": "plana"})
	})
	env := &Env{API: api, orders: map[string]*jsvalue.Value{}}
	order, err := env.LoadOrder(context.Background(), "o/1")
	if err != nil || order.Get("_id").Str != "o/1" {
		t.Fatalf("%v", err)
	}
	if _, err := env.LiveOrder(context.Background(), "o/1"); err != nil {
		t.Fatal(err)
	}
	if _, err := env.LiveOrder(context.Background(), "o/1"); err != nil || len(api.Calls) != 2 {
		t.Fatalf("la lectura de planificación se comparte: %d peticiones", len(api.Calls))
	}
	if flat, err := env.LoadOrder(context.Background(), "otra"); err != nil || flat.Get("_id").Str != "plana" {
		t.Fatalf("sin doc se usa la respuesta completa: %v", err)
	}
	api.handle = func(request) reply { return ok(obj{"doc": "texto"}) }
	if _, err := env.LoadOrder(context.Background(), "x"); err == nil || err.Error() != "doc de orden inválido." {
		t.Fatalf("%v", err)
	}
	api.handle = func(request) reply { return ok([]any{}) }
	if _, err := env.LoadOrder(context.Background(), "x"); err == nil || err.Error() != "detalle de orden inválido." {
		t.Fatalf("%v", err)
	}
}

func TestReadJSONReportsAnInvalidBodyAsATypedInvalidResponse(t *testing.T) {
	env := &Env{API: newFake(t, func(request) reply { return reply{Text: "{no es json"} })}
	_, err := env.ReadJSON(context.Background(), "/maintenance/x/detail?full=1")
	typed := clierr.As(err)
	if err == nil || typed.Code != "invalid_response" || typed.Operation != "GET /maintenance/x/detail" || typed.Message != "El servicio devolvió JSON inválido durante GET /maintenance/x/detail." {
		t.Fatalf("%+v", typed)
	}
}

func TestDelayWaitsAndStopsWhenTheRunIsCancelled(t *testing.T) {
	env := &Env{Opts: Options{Delay: 5 * time.Millisecond}}
	start := time.Now()
	if err := env.Delay(context.Background()); err != nil || time.Since(start) < 5*time.Millisecond {
		t.Fatalf("%v", err)
	}
	if err := (&Env{}).Delay(context.Background()); err != nil {
		t.Fatal(err)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	env.Opts.Delay = time.Hour
	if err := env.Delay(cancelled); clierr.As(err).Category != clierr.Cancelled {
		t.Fatalf("%v", err)
	}
}

func TestUnreadableOrNonObjectFilesFailLikeTypeScript(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "no-existe.json")
	api := newFake(t, nil)
	_, err := Apply(context.Background(), api, missing, Options{ContractPath: missing})
	want := "No se pudo leer borrador " + missing + ": ENOENT: no such file or directory, open '" + missing + "'"
	if err == nil || err.Error() != want {
		t.Fatalf("%v", err)
	}
	for name, content := range map[string]string{"array": `[]`, "bom": "\xEF\xBB\xBF{}", "mojibake": `{"a":"clarÃ³"}`, "reemplazo": "{\"a\":\"\xEF\xBF\xBD\"}", "roto": `{`} {
		path := filepath.Join(dir, name+".json")
		if werr := os.WriteFile(path, []byte(content), 0o600); werr != nil {
			t.Fatal(werr)
		}
		if _, err := Apply(context.Background(), api, path, Options{ContractPath: path}); err == nil || !startsWith(err.Error(), "No se pudo leer borrador "+path+": ") {
			t.Fatalf("%s: %v", name, err)
		}
	}
	noRequests(t, api)
	// El contrato también se lee como objeto, con su propia etiqueta.
	draftPath, _ := files(t, draft10("draft"), contract10())
	if _, err := Apply(context.Background(), api, draftPath, Options{ContractPath: missing}); err == nil || !startsWith(err.Error(), "No se pudo leer contrato de escritura "+missing+": ") {
		t.Fatalf("%v", err)
	}
	if _, err := sha256File(missing); clierr.As(err).Category != clierr.IO {
		t.Fatalf("%v", err)
	}
}

func startsWith(text, prefix string) bool {
	return len(text) >= len(prefix) && text[:len(prefix)] == prefix
}

func TestResumeAuditMustBeAnObjectWithMatchingHashesAndSteps(t *testing.T) {
	draftPath, contractPath := files(t, draft10("draft"), contract10())
	dir := filepath.Dir(draftPath)
	api := newFake(t, func(request) reply { return ok(defaultMaintenance()) })
	cases := map[string]string{
		"sin hashes":      `{"steps":[]}`,
		"hash ajeno":      `{"audit":{"reviewSha256":"x","contractSha256":"y"},"steps":[]}`,
		"no es objeto":    `[]`,
		"no existe steps": "",
	}
	for name, content := range cases {
		path := filepath.Join(dir, name+".json")
		if content != "" {
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := Apply(context.Background(), api, draftPath, Options{ContractPath: contractPath, ResumeAuditPath: path}); err == nil {
			t.Fatalf("%s: se esperaba un error", name)
		}
	}
	noRequests(t, api)
	// Con los hashes correctos pero sin lista de pasos, falla cerrado.
	reviewSHA, contractSHA := fileHash(t, draftPath), fileHash(t, contractPath)
	path := filepath.Join(dir, "sin-pasos.json")
	if err := os.WriteFile(path, []byte(`{"audit":{"reviewSha256":"`+reviewSHA+`","contractSha256":"`+contractSHA+`"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(context.Background(), api, draftPath, Options{ContractPath: contractPath, ResumeAuditPath: path}); err == nil || err.Error() != "La auditoría de reanudación no contiene steps." {
		t.Fatalf("%v", err)
	}
}

func fileHash(t *testing.T, path string) string {
	t.Helper()
	sum, err := sha256File(path)
	if err != nil {
		t.Fatal(err)
	}
	return sum
}

func TestParseStringListRequiresAListOfNonBlankIDs(t *testing.T) {
	if ids, err := parseStringList(parsed(t, `["a","b"]`), "x"); err != nil || len(ids) != 2 {
		t.Fatalf("%v %v", ids, err)
	}
	for _, text := range []string{`"a"`, `["a",""]`, `["a",1]`, `{}`} {
		if _, err := parseStringList(parsed(t, text), "x.lista"); err == nil || err.Error() != "x.lista debe ser una lista de IDs." {
			t.Fatalf("%s: %v", text, err)
		}
	}
	if _, err := parseStringList(nil, "x"); err == nil {
		t.Fatal("undefined no es una lista")
	}
}

func TestWriteAuditReportsDiskFailuresAsIOErrorsAndLeavesNoTemporaries(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "archivo")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	result := &Result{OrderCode: "007393"}
	if err := WriteAudit(filepath.Join(blocker, "audit.json"), result); clierr.As(err).Category != clierr.IO {
		t.Fatalf("la carpeta destino es un archivo: %v", err)
	}
	if err := WriteAudit(dir, result); clierr.As(err).Category != clierr.IO {
		t.Fatalf("el destino es una carpeta: %v", err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Fatalf("no deben quedar temporales: %v", entries)
	}
}

func TestPlanHelpersTrackDoneItemsAndTheirAuditSteps(t *testing.T) {
	plan := &Plan{}
	a, b, c := &Change{Field: "a"}, &Change{Field: "b"}, &Change{Field: "c"}
	plan.Pend(a)
	plan.MarkDone(b)
	plan.DoneWithStep(c, AuditStep{OperationID: "x", Step: "ensure", Status: StepAlreadyApplied})
	if len(plan.Pending) != 1 || len(plan.Done) != 2 || len(plan.ProducerSteps) != 1 {
		t.Fatalf("%+v", plan)
	}
	env := &Env{Result: &Result{Steps: []AuditStep{{OperationID: "x", Step: "create", Status: StepCompleted}}}}
	if env.PriorStep("x", "create", StepCompleted) == nil || env.PriorStep("x", "create", StepFailed) != nil || env.PriorStep("y", "create", StepCompleted) != nil {
		t.Fatal("PriorStep busca por operación, paso y estado")
	}
	if _, err := RequireResolved("", "taskId", "op-1"); err == nil || err.Error() != "No se pudo resolver taskId de op-1." {
		t.Fatalf("%v", err)
	}
}
