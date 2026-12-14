package images

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

func guides(t *testing.T) string {
	t.Helper()
	abs, err := filepath.Abs(data("guides"))
	if err != nil {
		t.Fatal(err)
	}
	return abs
}

// openAIByActivity reproduce las respuestas simuladas con las que se generó el manifiesto
// esperado en TypeScript.
func openAIByActivity(w *fakeWorld) {
	respond := func(text string) *http.Response {
		return reply(200, "OK", jsvalue.Stringify(jsvalue.Build(jsvalue.E("output_text", jsvalue.NewString(text)))))
	}
	w.OpenAI = func(body string) *http.Response {
		parsed, _ := jsvalue.Parse([]byte(body))
		text := parsed.Get("input").Arr[0].Get("content").Arr[0].Get("text").Str
		name := text[strings.Index(text, "Actividad actual: ")+len("Actividad actual: ") : strings.Index(text, ".\nGuía")]
		switch name {
		case "Mantenimiento preventivo":
			return respond(`{"visible_components":["unidad interior"],"visible_actions":["filtro retirado"],"visible_conditions":[],"unverified_claims":[],"confidence":"high","proposed_facts":["Se observa filtro retirado"],"proposed_description":"Se registró el filtro retirado durante la intervención."}`)
		case "Diagnóstico":
			return respond("Resultado:\n```json\n{\"confidence\":\"high\",\"proposed_facts\":[\"Se observa tubería\"],\"proposed_description\":\"Se registró la tubería.\"}\n```")
		case "Revision":
			return reply(500, "Internal Server Error", "error interno")
		case "Cambio filtro":
			return respond(`{"confidence":"high","proposed_facts":["Se observa un filtro nuevo","Se observa la carcasa"]}`)
		case "Otra":
			return reply(200, "OK", `{"output":[{"content":[{"type":"output_text","text":"{\"confidence\":\"low\",\"proposed_facts\":[\"Se observa algo\"]}"}]}]}`)
		case "Corregida":
			return respond(`{"confidence":"high","proposed_facts":["Se observa una unidad"],"proposed_description":"Se registró la unidad."}`)
		}
		return respond("no es json {malformado")
	}
}

func newAnalyzer(values map[string]string) Analyzer {
	return Analyzer{Env: env(values), Now: func() time.Time { return fixedNow }}
}

// El manifiesto sale idéntico al de src/image-analysis.ts: mismas claves y orden, mismos
// nombres de archivo, mismas huellas SHA-256 y el mismo análisis por actividad.
func TestAnalyzeMatchesTypeScriptManifest(t *testing.T) {
	world := newWorld(t)
	openAIByActivity(world)
	cwd := workspace(t)
	report, err := newAnalyzer(map[string]string{"OPENAI_API_KEY": "test-key"}).Run(context.Background(), "snapshot.json", filepath.Join("out", "manifest.json"), Options{Analyze: true, GuidesDir: guides(t)})
	if err != nil {
		t.Fatal(err)
	}
	if report.OrderCode != "007403" || len(report.Evidence) != 11 || len(report.Analyses) != 7 {
		t.Fatalf("resumen = %s, %d fotos, %d análisis", report.OrderCode, len(report.Evidence), len(report.Analyses))
	}
	got := slashes(anonymize(readFile(t, filepath.Join("out", "manifest.json")), cwd))
	want := slashes(readFile(t, data("expected-manifest.json")))
	sameText(t, "el manifiesto", got, want)

	// Cada foto quedó en out/images con su huella.
	first := report.Evidence[0]
	content := readFile(t, first.LocalFile)
	sum := sha256.Sum256([]byte(content))
	if hex.EncodeToString(sum[:]) != first.SHA256 || filepath.ToSlash(first.LocalFile) != "out/images/a1-0.jpg" {
		t.Fatalf("foto = %s (%s)", first.LocalFile, first.SHA256)
	}

	// Las solicitudes a OpenAI son idénticas, con el mismo orden de claves.
	expected, err := jsvalue.Parse([]byte(readFile(t, data("expected-openai-requests.json"))))
	if err != nil {
		t.Fatal(err)
	}
	if len(world.Bodies) != len(expected.Keys) {
		t.Fatalf("solicitudes = %d; se esperaban %d", len(world.Bodies), len(expected.Keys))
	}
	for _, name := range expected.Keys {
		sent, err := jsvalue.Parse([]byte(world.Bodies[name]))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if jsvalue.StringifyIndent(sent, "  ") != jsvalue.StringifyIndent(expected.Get(name), "  ") {
			t.Errorf("la solicitud de %q difiere de la de TypeScript:\n%s", name, jsvalue.StringifyIndent(sent, "  "))
		}
		if world.Bodies[name] != jsvalue.Stringify(sent) {
			t.Errorf("la solicitud de %q no es JSON compacto", name)
		}
	}
	for _, auth := range world.Auth {
		if auth != "Bearer test-key" {
			t.Errorf("authorization = %q", auth)
		}
	}
}

func TestAnalyzeWithoutAnalysisLeavesPendingActivitiesAndNeverCallsOpenAI(t *testing.T) {
	world := newWorld(t)
	cwd := workspace(t)
	_, err := newAnalyzer(nil).Run(context.Background(), "snapshot.json", filepath.Join("out-pending", "manifest.json"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	got := slashes(anonymize(readFile(t, filepath.Join("out-pending", "manifest.json")), cwd))
	sameText(t, "el manifiesto pendiente", got, slashes(readFile(t, data("expected-manifest-pending.json"))))
	if world.openAIHits() != 0 {
		t.Fatal("sin --analyze no debe llamar a OpenAI")
	}
}

// Porta tests/image-analysis.spec.ts: la solicitud lleva la URL directa de SIYS (nunca base64)
// y exige salida JSON estricta.
func TestAnalyzeSendsDirectImageURLsWithStrictJSONOutput(t *testing.T) {
	world := newWorld(t)
	world.CDN = func(string) *http.Response { return reply(200, "OK", "\x01\x02\x03") }
	world.OpenAI = func(string) *http.Response {
		return reply(200, "OK", `{"output_text":"{\"visible_components\":[\"filtro\"],\"visible_actions\":[\"filtro retirado\"],\"visible_conditions\":[],\"unverified_claims\":[],\"confidence\":\"high\",\"proposed_facts\":[\"Se observa filtro retirado\"],\"proposed_description\":\"Se registró el filtro retirado durante la intervención.\"}"}`)
	}
	dir := t.TempDir()
	snapshot := filepath.Join(dir, "snapshot.json")
	output := filepath.Join(dir, "manifest.json")
	if err := os.WriteFile(snapshot, []byte(`{"code":"007403","maintenances":[{"maintenanceId":"m1","equipmentId":"e1","detail":{"equipment":{"name":"Mini Split","type":{"name":"MiniSplit"}},"tasks":[{"_id":"t1","activitys":[{"_id":"a1","name":"Mantenimiento preventivo","file":[{"path":"orders/1","name":"evidence.jpg"}]}]}]}}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	report, err := newAnalyzer(map[string]string{"OPENAI_API_KEY": "test-key"}).Run(context.Background(), snapshot, output, Options{Analyze: true, GuidesDir: filepath.Join(dir, "no-guides")})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Evidence) != 1 || len(report.Analyses) != 1 || report.Analyses[0].Status != "analyzed" {
		t.Fatalf("informe = %+v", report)
	}
	body, err := jsvalue.Parse([]byte(world.Bodies["Mantenimiento preventivo"]))
	if err != nil {
		t.Fatal(err)
	}
	content := body.Get("input").Arr[0].Get("content").Arr
	image := content[1]
	if image.Get("type").Str != "input_image" || image.Get("image_url").Str != "https://siys.sfo3.cdn.digitaloceanspaces.com/orders/1/evidence.jpg" {
		t.Fatalf("imagen = %s", jsvalue.Stringify(image))
	}
	if strings.Contains(world.Bodies["Mantenimiento preventivo"], "base64") {
		t.Fatal("no debe enviar base64")
	}
	if got := body.Get("text").Get("format").Get("type").Str; got != "json_schema" {
		t.Fatalf("formato = %q", got)
	}
	if prompt := content[0].Get("text").Str; !strings.HasSuffix(prompt, "Guía de redacción aplicable:\n(sin guía específica)") {
		t.Fatalf("sin guía el prompt debe decirlo: %q", prompt)
	}
}

func TestAnalyzeRequiresAPIKeyOnlyWhenThereArePhotos(t *testing.T) {
	world := newWorld(t)
	workspace(t)
	_, err := newAnalyzer(nil).Run(context.Background(), "snapshot.json", filepath.Join("out", "manifest.json"), Options{Analyze: true})
	wantError(t, err, clierr.Usage, "Falta OPENAI_API_KEY. Configure la clave antes de solicitar análisis visual; no se generó una revisión textual sin fotos.")
	if len(world.Hits) != 0 {
		t.Fatalf("no debe descargar nada sin clave: %v", world.Hits)
	}
	if _, statErr := os.Stat("out"); statErr == nil {
		t.Fatal("no debe crear salidas sin clave")
	}

	// Un snapshot sin fotos no necesita clave: el manifiesto queda vacío.
	if err := os.WriteFile("vacio.json", []byte(`{"code":"000001","maintenances":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	report, err := newAnalyzer(nil).Run(context.Background(), "vacio.json", filepath.Join("out", "vacio.json"), Options{Analyze: true})
	if err != nil || len(report.Evidence) != 0 || len(report.Analyses) != 0 {
		t.Fatalf("informe = %+v, %v", report, err)
	}
	if got := readFile(t, filepath.Join("out", "vacio.json")); !strings.Contains(got, `"evidence": []`) || !strings.Contains(got, `"analyses": []`) {
		t.Fatalf("manifiesto = %s", got)
	}
}

func TestAnalyzeModelPrecedence(t *testing.T) {
	cases := []struct {
		name  string
		flag  *string
		env   string
		model string
	}{
		{"por defecto", nil, "", "gpt-5.4-mini"},
		{"variable de entorno", nil, "gpt-env", "gpt-env"},
		{"opción gana", func() *string { s := "gpt-flag"; return &s }(), "gpt-env", "gpt-flag"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			world := newWorld(t)
			openAIByActivity(world)
			workspace(t)
			_, err := newAnalyzer(map[string]string{"OPENAI_API_KEY": "k", "SIYS_VISION_MODEL": c.env}).Run(context.Background(), "snapshot.json", "manifest.json", Options{Analyze: true, Model: c.flag, GuidesDir: guides(t)})
			if err != nil {
				t.Fatal(err)
			}
			for name, body := range world.Bodies {
				parsed, _ := jsvalue.Parse([]byte(body))
				if got := parsed.Get("model").Str; got != c.model {
					t.Errorf("%s: modelo = %q; se esperaba %q", name, got, c.model)
				}
			}
		})
	}
}

func TestAnalyzeSendsDistinctPhotosOnly(t *testing.T) {
	world := newWorld(t)
	world.CDN = func(url string) *http.Response {
		if strings.HasSuffix(url, "/dup.jpg") {
			url = "https://siys.sfo3.cdn.digitaloceanspaces.com/orders/1/ev1.jpg"
		}
		return reply(200, "OK", "imagen:"+url)
	}
	openAIByActivity(world)
	workspace(t)
	if _, err := newAnalyzer(map[string]string{"OPENAI_API_KEY": "k"}).Run(context.Background(), "snapshot.json", "manifest.json", Options{Analyze: true, GuidesDir: guides(t)}); err != nil {
		t.Fatal(err)
	}
	body, _ := jsvalue.Parse([]byte(world.Bodies["Mantenimiento preventivo"]))
	var urls []string
	for _, item := range body.Get("input").Arr[0].Get("content").Arr[1:] {
		urls = append(urls, strings.TrimPrefix(item.Get("image_url").Str, "https://siys.sfo3.cdn.digitaloceanspaces.com/orders/1/"))
	}
	// ev1.jpg y dup.jpg tienen la misma huella: queda una, en la posición de ev1.jpg pero con
	// los datos de dup.jpg (Map de JavaScript); ev1b.PNG y «sin extension» son distintas.
	if strings.Join(urls, ",") != "dup.jpg,ev1b.PNG,sin extension" {
		t.Fatalf("fotos enviadas = %v", urls)
	}
}

func TestAnalyzeFailuresAndInvalidSnapshots(t *testing.T) {
	t.Run("una foto que no baja detiene todo", func(t *testing.T) {
		world := newWorld(t)
		world.CDN = func(url string) *http.Response {
			if strings.HasSuffix(url, "/single.jpg") {
				return reply(404, "Not Found", "")
			}
			return reply(200, "OK", "x")
		}
		workspace(t)
		_, err := newAnalyzer(nil).Run(context.Background(), "snapshot.json", filepath.Join("out", "manifest.json"), Options{DownloadConcurrency: 1})
		wantError(t, err, clierr.Network, "El servicio respondió HTTP 404 Not Found durante descarga de evidencia visual.")
		if _, statErr := os.Stat(filepath.Join("out", "manifest.json")); statErr == nil {
			t.Fatal("no debe escribir el manifiesto si falla una descarga")
		}
	})
	t.Run("snapshot sin código", func(t *testing.T) {
		newWorld(t)
		workspace(t)
		os.WriteFile("sin-codigo.json", []byte(`{"maintenances":[]}`), 0o644)
		_, err := newAnalyzer(nil).Run(context.Background(), "sin-codigo.json", "m.json", Options{})
		wantError(t, err, clierr.Internal, "El snapshot no tiene código de orden.")
	})
	t.Run("archivos ilegibles", func(t *testing.T) {
		newWorld(t)
		workspace(t)
		_, err := newAnalyzer(nil).Run(context.Background(), "no-existe.json", "m.json", Options{})
		wantError(t, err, clierr.IO, "No fue posible leer no-existe.json.")
		os.WriteFile("bom.json", append([]byte{0xEF, 0xBB, 0xBF}, []byte(`{"code":"1"}`)...), 0o644)
		_, err = newAnalyzer(nil).Run(context.Background(), "bom.json", "m.json", Options{})
		wantError(t, err, clierr.Usage, "El snapshot no debe contener BOM; guárdalo como UTF-8 sin BOM.")
		os.WriteFile("moji.json", []byte(`{"code":"1","x":"Ã©"}`), 0o644)
		_, err = newAnalyzer(nil).Run(context.Background(), "moji.json", "m.json", Options{})
		wantError(t, err, clierr.Internal, "mojibake")
		os.WriteFile("roto.json", []byte(`{"code":`), 0o644)
		_, err = newAnalyzer(nil).Run(context.Background(), "roto.json", "m.json", Options{})
		wantError(t, err, clierr.Internal, "El snapshot no es JSON válido")
	})
}

func TestAnalysisFailureIsRecordedPerActivity(t *testing.T) {
	world := newWorld(t)
	world.OpenAI = func(body string) *http.Response {
		if strings.Contains(body, "Actividad actual: Mantenimiento preventivo") {
			return reply(200, "OK", "esto no es JSON")
		}
		return reply(401, "Unauthorized", "")
	}
	workspace(t)
	report, err := newAnalyzer(map[string]string{"OPENAI_API_KEY": "k"}).Run(context.Background(), "snapshot.json", "manifest.json", Options{Analyze: true, GuidesDir: guides(t), AnalysisConcurrency: 1})
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]Analysis{}
	for _, a := range report.Analyses {
		byID[a.ActivityID] = a
	}
	if got := byID["a1"]; got.Status != "failed" || got.Error != "El servicio devolvió JSON inválido durante análisis visual OpenAI." {
		t.Fatalf("a1 = %+v", got)
	}
	if got := byID["a2"]; got.Status != "failed" || got.Error != "SIYS rechazó la autenticación o autorización (HTTP 401)." {
		t.Fatalf("a2 = %+v", got)
	}
	if strings.Contains(readFile(t, "manifest.json"), "Bearer") {
		t.Fatal("el manifiesto no debe contener credenciales")
	}
}
