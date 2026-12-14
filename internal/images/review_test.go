package images

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

// review corre BuildVisionReview con un snapshot y un manifiesto escritos en un temporal y
// devuelve el borrador decodificado.
func review(t *testing.T, snapshot, manifest string) (*ReviewResult, *jsvalue.Value) {
	t.Helper()
	dir := t.TempDir()
	for name, content := range map[string]string{"snapshot.json": snapshot, "manifest.json": manifest} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	output := filepath.Join(dir, "out", "draft.json")
	result, err := BuildVisionReview(filepath.Join(dir, "snapshot.json"), filepath.Join(dir, "manifest.json"), output, fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	draft, err := jsvalue.Parse([]byte(readFile(t, output)))
	if err != nil {
		t.Fatal(err)
	}
	return result, draft
}

// El borrador sale idéntico, byte a byte, al de src/vision-review.ts a partir del manifiesto
// que generó el TypeScript.
func TestBuildVisionReviewMatchesTypeScriptDraft(t *testing.T) {
	cwd := workspace(t)
	if err := os.MkdirAll("out", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join("out", "manifest.json"), []byte(readFile(t, data("expected-manifest.json"))), 0o644); err != nil {
		t.Fatal(err)
	}
	result, err := BuildVisionReview("snapshot.json", filepath.Join("out", "manifest.json"), filepath.Join("out", "review.json"), fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	if *result != (ReviewResult{OrderCode: "007403", Proposals: 2, Manual: 3}) {
		t.Fatalf("resultado = %+v", *result)
	}
	got := anonymize(readFile(t, filepath.Join("out", "review.json")), cwd)
	sameText(t, "el borrador", got, readFile(t, data("expected-review.json")))
}

// Porta tests/vision-review.spec.ts.
func TestBuildVisionReviewProposesOnlyForGenericActivitiesWithHighConfidence(t *testing.T) {
	result, draft := review(t,
		`{"code":"007403","maintenances":[{"maintenanceId":"m1","detail":{"tasks":[{"_id":"t1","activitys":[
{"_id":"a1","name":"Mantenimiento preventivo","reply":"Mantenimiento preventivo"},
{"_id":"a2","name":"Diagnóstico","reply":"Se identificó fuga en la tubería."}]}]}}]}`,
		`{"orderCode":"007403","analyses":[
{"activityId":"a1","status":"analyzed","result":{"confidence":"high","proposed_facts":["Se observa la unidad interior con tapa retirada","Se observan filtros retirados"],"proposed_description":"Se registró la unidad interior con tapa y filtros retirados durante la intervención."}},
{"activityId":"a2","status":"analyzed","result":{"confidence":"high","proposed_facts":["Se observa la unidad exterior"]}}],
"evidence":[{"activityId":"a1","imageUrl":"https://example.test/a.jpg","sha256":"abc"}]}`)
	if *result != (ReviewResult{OrderCode: "007403", Proposals: 1, Manual: 1}) {
		t.Fatalf("resultado = %+v", *result)
	}
	reviews := draft.Get("reviews").Arr[0]
	activity := reviews.Get("activities").Arr[0]
	if activity.Get("activityId").Str != "a1" ||
		activity.Get("proposed").Get("reply").Str != "Se registró la unidad interior con tapa y filtros retirados durante la intervención." ||
		activity.Get("evidence").Arr[0].Str != "https://example.test/a.jpg#sha256=abc" {
		t.Fatalf("propuesta = %s", jsvalue.Stringify(activity))
	}
	if got := reviews.Get("validations").Arr[0].Str; !strings.Contains(got, "ya tiene descripción técnica") {
		t.Fatalf("validación = %q", got)
	}
	if !reviews.Get("manualReview").B {
		t.Fatal("el mantenimiento con validaciones requiere revisión manual")
	}
}

func TestBuildVisionReviewRejectsManifestFromAnotherOrder(t *testing.T) {
	dir := t.TempDir()
	writeAll(t, dir, `{"code":"007403","maintenances":[]}`, `{"orderCode":"007404","analyses":[],"evidence":[]}`)
	_, err := BuildVisionReview(filepath.Join(dir, "snapshot.json"), filepath.Join(dir, "manifest.json"), filepath.Join(dir, "out.json"), fixedNow)
	wantError(t, err, clierr.Internal, "El snapshot y el manifiesto visual no pertenecen a la misma orden.")
	if _, statErr := os.Stat(filepath.Join(dir, "out.json")); statErr == nil {
		t.Fatal("no debe escribir un borrador para otra orden")
	}
}

func TestBuildVisionReviewUsesRepliesOnlyAsContext(t *testing.T) {
	result, draft := review(t,
		`{"code":"000461","maintenances":[{"maintenanceId":"m1","detail":{"tasks":[{"_id":"t1","activitys":[{"_id":"a1","name":"Emergencia","replies":[{"reply":"Llamado"}]}]}]}}]}`,
		`{"orderCode":"000461","analyses":[{"activityId":"a1","status":"analyzed","result":{"confidence":"high","proposed_facts":["Se observa una unidad interior"]}}],"evidence":[{"activityId":"a1","imageUrl":"https://example.test/a.jpg","sha256":"abc"}]}`)
	if *result != (ReviewResult{OrderCode: "000461", Proposals: 1, Manual: 0}) {
		t.Fatalf("resultado = %+v", *result)
	}
	activity := draft.Get("reviews").Arr[0].Get("activities").Arr[0]
	if activity.Get("original").Get("reply").Kind != jsvalue.Null {
		t.Fatal("el valor original se toma del campo editable, no del historial")
	}
	if got := activity.Get("proposed").Get("reply").Str; got != "Evidencia fotográfica de la actividad: Se observa una unidad interior." {
		t.Fatalf("respuesta = %q", got)
	}
	if got := activity.Get("reason").Str; !strings.HasPrefix(got, "El historial de respuestas aporta contexto, pero el valor original se toma del campo editable. ") {
		t.Fatalf("motivo = %q", got)
	}
}

func TestBuildVisionReviewMarksCorrectedReplyForManualReview(t *testing.T) {
	result, draft := review(t,
		`{"code":"000461","maintenances":[{"maintenanceId":"m1","detail":{"tasks":[{"_id":"t1","activitys":[{"_id":"a1","name":"Emergencia","replyCorrected":{"reply":"Texto ya corregido."}}]}]}}]}`,
		`{"orderCode":"000461","analyses":[{"activityId":"a1","status":"analyzed","result":{"confidence":"high","proposed_facts":["Se observa una unidad interior"]}}],"evidence":[{"activityId":"a1","imageUrl":"https://example.test/a.jpg","sha256":"abc"}]}`)
	if *result != (ReviewResult{OrderCode: "000461", Proposals: 0, Manual: 1}) {
		t.Fatalf("resultado = %+v", *result)
	}
	if got := draft.Get("reviews").Arr[0].Get("validations").Arr[0].Str; !strings.Contains(got, "ya tiene una corrección") {
		t.Fatalf("validación = %q", got)
	}
}

func TestBuildVisionReviewSkipsLowConfidenceAndEmptyFacts(t *testing.T) {
	result, draft := review(t,
		`{"code":"1","order":{"_id":"o1","type":{"name":"Correctivo"}},"maintenances":[{"maintenanceId":"m1","equipmentId":"","detail":{"equipment":{"_id":"e9","name":"Eq"},"tasks":[{"_id":"t1","activitys":[
{"_id":"a1","name":"Uno","reply":"Llamado"},{"_id":"a2","name":"Dos","reply":"Realizado general"},{"_id":"a3","name":"Tres"}]}]}}]}`,
		`{"orderCode":"1","analyses":[
{"activityId":"a1","status":"analyzed","result":{"confidence":"medium","proposed_facts":["x"]}},
{"activityId":"a2","status":"failed","error":"e"},
{"activityId":"a3","status":"analyzed","result":{"proposed_facts":[]}}],"evidence":[]}`)
	if *result != (ReviewResult{OrderCode: "1", Proposals: 0, Manual: 1}) {
		t.Fatalf("resultado = %+v", *result)
	}
	review := draft.Get("reviews").Arr[0]
	if review.Get("equipmentId").Str != "e9" || review.Get("validations").Arr[0].Str != "Actividad a1: confianza visual medium; requiere revisión humana." {
		t.Fatalf("revisión = %s", jsvalue.Stringify(review))
	}
	if order := draft.Get("order"); order.Get("id").Str != "o1" || order.Get("serviceType").Str != "Correctivo" {
		t.Fatalf("orden = %s", jsvalue.Stringify(order))
	}
	if draft.Get("summary").Get("policy").Str == "" || draft.Get("status").Str != "draft" {
		t.Fatal("falta la política o el estado del borrador")
	}
}

func writeAll(t *testing.T, dir, snapshot, manifest string) {
	t.Helper()
	for name, content := range map[string]string{"snapshot.json": snapshot, "manifest.json": manifest} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
