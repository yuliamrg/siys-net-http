package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// readsWorld prepara el servidor simulado con sesión y entra en un directorio de trabajo
// temporal (las salidas por defecto son relativas).
func readsWorld(t *testing.T) *fakeSIYS {
	t.Helper()
	f, configDir, _ := newFake(t)
	writeSession(t, configDir, f.Valid)
	t.Chdir(t.TempDir())
	return f
}

func orderRoutes(f *fakeSIYS) {
	f.Routes["/api/order/v2"] = `{"docs":[{"_id":"order-id","code":"007393"}],"total":1,"page":1}`
	f.Routes["/api/order/order-id/detail"] = `{"doc":{"_id":"order-id","code":7393,"maintenances":[{"_id":"l1","maintenance":{"_id":"m1"},"equipment":{"_id":"e1"}}],"deliverOrder":"d1"}}`
	f.Routes["/api/maintenance/m1/detail"] = `{"_id":"m1","tasks":[]}`
	f.Routes["/api/deliver-order/d1"] = `{"show":true}`
}

func decode(t *testing.T, text string) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("salida no es JSON: %v\n%s", err, text)
	}
	return out
}

func TestOrderInspectWritesSnapshotAndArchivesReads(t *testing.T) {
	f := readsWorld(t)
	orderRoutes(f)
	stdout, stderr, code := run(t, "order", "inspect", "7393", "--json")
	if code != 0 {
		t.Fatalf("código %d: %s", code, stderr)
	}
	summary := decode(t, stdout)
	output, _ := summary["output"].(string)
	if summary["code"] != "007393" || summary["maintenances"] != float64(1) ||
		filepath.Dir(output) != "exports" || !strings.HasPrefix(filepath.Base(output), "order-007393-") {
		t.Fatalf("resumen = %v", summary)
	}
	content, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := decode(t, string(content))
	if snapshot["schemaVersion"] != "1.0" || snapshot["code"] != "007393" || snapshot["delivery"].(map[string]any)["show"] != true {
		t.Fatalf("snapshot = %s", content)
	}
	endpoints := map[string]bool{}
	for _, read := range archivedReads(t, f) {
		endpoints[read.Endpoint] = true
	}
	for _, want := range []string{"/api/order/v2", "/api/order/order-id/detail", "/api/maintenance/m1/detail", "/api/deliver-order/d1"} {
		if !endpoints[want] {
			t.Errorf("la lectura %s no se archivó en la caché (%v)", want, endpoints)
		}
	}
	for _, request := range f.Requests {
		if !strings.HasPrefix(request, "GET ") {
			t.Errorf("order inspect solo lee: %s", request)
		}
	}
}

func TestOrderInspectTextOutputAndExplicitFiles(t *testing.T) {
	f := readsWorld(t)
	orderRoutes(f)
	target := filepath.Join(t.TempDir(), "sub", "snapshot.json")
	stdout, stderr, code := run(t, "order", "inspect", "7393", "-o", target)
	if code != 0 {
		t.Fatalf("código %d: %s", code, stderr)
	}
	if want := "Inspeccionada la orden 007393: 1 mantenimientos en " + target + "\n"; stdout != want {
		t.Fatalf("salida = %q", stdout)
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if _, _, code := run(t, "order", "inspect", "7393", "--out-dir", dir, "--json"); code != 0 {
		t.Fatal("--out-dir debe funcionar")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Fatalf("archivos en --out-dir: %v", entries)
	}
	if _, err := os.Stat("exports"); err == nil {
		t.Fatal("con --out-dir no debe crear exports")
	}
}

func TestOrderInspectExactIDAndErrors(t *testing.T) {
	f := readsWorld(t)
	orderRoutes(f)
	before := f.Count("GET /api/order/v2")
	if _, _, code := run(t, "order", "inspect", "7393", "--order-id", "order-id", "--json"); code != 0 {
		t.Fatal("--order-id debe funcionar")
	}
	if f.Count("GET /api/order/v2") != before {
		t.Fatal("--order-id no debe consultar el listado")
	}
	for _, c := range []struct {
		args    []string
		code    int
		message string
	}{
		{[]string{"order", "inspect", "abc"}, 2, "Codigo de orden invalido: abc. Usa solo numeros."},
		{[]string{"order", "inspect", "9999"}, 1, "No se encontro la orden 009999."},
		{[]string{"order", "inspect", "7393", "--order-id", " "}, 1, "El ID de orden no puede estar vacío."},
		{[]string{"order", "inspect"}, 2, "accepts 1 arg"},
	} {
		_, stderr, code := run(t, c.args...)
		if code != c.code || !strings.Contains(stderr, c.message) {
			t.Errorf("%v: código %d, stderr %q", c.args, code, stderr)
		}
	}
	f.Routes["/api/order/v2"] = `{"docs":[],"total":0}`
	_, stderr, code := run(t, "order", "inspect", "7393", "--json")
	var payload map[string]any
	if code != 1 || json.Unmarshal([]byte(stderr), &payload) != nil || payload["code"] != "internal_error" {
		t.Fatalf("no encontrada: código %d, stderr %q", code, stderr)
	}
}

func TestReadCommandsWithoutSessionAndNoAutoLogin(t *testing.T) {
	f, _, _ := newFake(t) // sin sesión guardada
	t.Chdir(t.TempDir())
	orderRoutes(f)
	for _, args := range [][]string{
		{"order", "inspect", "7393", "--no-auto-login"},
		{"quote", "inspect", "C1", "--no-auto-login"},
	} {
		_, stderr, code := run(t, args...)
		if code != 3 || !strings.Contains(stderr, "No se encontro un token") {
			t.Errorf("%v: código %d, stderr %q", args, code, stderr)
		}
	}
	if f.Logins != 0 || len(f.Requests) != 0 {
		t.Fatalf("no debe intentar login ni leer: %d logins, %v", f.Logins, f.Requests)
	}
}

func TestQuoteInspect(t *testing.T) {
	f := readsWorld(t)
	f.Routes["/api/cotizacion"] = `[{"_id":"q1","fullCode":"C20260734"}]`
	f.Routes["/api/cotizacion/q1"] = `{"_id":"q1","fullCode":"C20260734","iva":19,"descuento":2,"articulos":[{"tipo":1,"unidad":"UND","cantidad":2,"factorVenta":50,"materiales":{"valor":100},"contratista":{"valor":50}}],"creadoPor":{"_id":"u","name":"N","password":"x"}}`
	stdout, stderr, code := run(t, "quote", "inspect", "c20260734", "--json")
	if code != 0 {
		t.Fatalf("código %d: %s", code, stderr)
	}
	summary := decode(t, stdout)
	output, _ := summary["output"].(string)
	if summary["code"] != "C20260734" || summary["quoteId"] != "q1" || summary["items"] != float64(1) ||
		summary["billableItems"] != float64(1) || summary["subtotal"] != float64(600) || summary["total"] != 699.72 ||
		summary["warnings"] != float64(0) || !strings.HasPrefix(filepath.Base(output), "quote-C20260734-") {
		t.Fatalf("resumen = %v", summary)
	}
	if content, _ := os.ReadFile(output); strings.Contains(string(content), `"password": "x"`) {
		t.Fatal("el snapshot no debe contener secretos")
	}
	stdout, _, code = run(t, "quote", "inspect", "C20260734", "--quote-id", "q1", "-o", filepath.Join(t.TempDir(), "q.json"))
	if code != 0 || !strings.HasPrefix(stdout, "Inspeccionada la cotizacion C20260734: 1 lineas cobrables, subtotal 600, total 699.72. Archivo: ") {
		t.Fatalf("salida = %q", stdout)
	}
	reads := map[string]bool{}
	for _, read := range archivedReads(t, f) {
		reads[read.Endpoint] = true
	}
	if !reads["/api/cotizacion"] || !reads["/api/cotizacion/q1"] {
		t.Fatalf("lecturas archivadas = %v", reads)
	}
	f.Routes["/api/cotizacion"] = `[{"_id":"a","fullCode":"C1"},{"_id":"b","fullCode":"C1"}]`
	_, stderr, code = run(t, "quote", "inspect", "C1")
	if code != 1 || !strings.Contains(stderr, "usa --quote-id <id>") {
		t.Fatalf("repetida: código %d, stderr %q", code, stderr)
	}
	if _, stderr, code = run(t, "quote", "inspect", "xx"); code != 2 {
		t.Fatalf("código inválido: %d %s", code, stderr)
	}
}

// useCDN atiende el CDN de fotos y OpenAI en memoria y deja el resto en el servidor simulado.
func useCDN(t *testing.T, openAI func(body string) string) *[]string {
	t.Helper()
	previous := http.DefaultClient
	var hits []string
	http.DefaultClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Host {
		case "siys.sfo3.cdn.digitaloceanspaces.com":
			hits = append(hits, r.URL.Path)
			return &http.Response{StatusCode: 200, Status: "200 OK", Header: http.Header{}, Body: io.NopCloser(strings.NewReader("foto:" + r.URL.Path))}, nil
		case "api.openai.com":
			raw, _ := io.ReadAll(r.Body)
			hits = append(hits, "openai")
			return &http.Response{StatusCode: 200, Status: "200 OK", Header: http.Header{}, Body: io.NopCloser(strings.NewReader(openAI(string(raw))))}, nil
		}
		return previous.Transport.RoundTrip(r)
	})}
	t.Cleanup(func() { http.DefaultClient = previous })
	return &hits
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

const cliSnapshot = `{"code":"007403","order":{"_id":"o1"},"maintenances":[{"maintenanceId":"m1","equipmentId":"e1","detail":{"equipment":{"name":"Mini","type":{"name":"MiniSplit"}},"tasks":[{"_id":"t1","activitys":[{"_id":"a1","name":"Mantenimiento preventivo","reply":"Mantenimiento preventivo","file":[{"path":"orders/1","name":"a.jpg"}]}]}]}}]}`

func TestAnalyzeImagesBuildVisionReviewAndReviewImages(t *testing.T) {
	f := readsWorld(t)
	_ = f
	hits := useCDN(t, func(string) string {
		return `{"output_text":"{\"confidence\":\"high\",\"proposed_facts\":[\"Se observa el filtro\"],\"proposed_description\":\"Se registró el filtro.\"}"}`
	})
	t.Setenv("OPENAI_API_KEY", "clave-secreta")
	if err := os.WriteFile("snapshot.json", []byte(cliSnapshot), 0o644); err != nil {
		t.Fatal(err)
	}

	stdout, stderr, code := run(t, "order", "analyze-images", "snapshot.json")
	if code != 0 {
		t.Fatalf("código %d: %s", code, stderr)
	}
	summary := decode(t, stdout)
	manifest := filepath.Join("private", "image-analysis", "analysis-snapshot.json")
	if summary["orderCode"] != "007403" || summary["evidence"] != float64(1) || summary["analyses"] != float64(1) || summary["output"] != manifest {
		t.Fatalf("resumen = %v", summary)
	}
	if _, err := os.Stat(filepath.Join("private", "image-analysis", "images", "a1-0.jpg")); err != nil {
		t.Fatal(err)
	}
	if content, _ := os.ReadFile(manifest); !strings.Contains(string(content), `"status": "pending"`) || strings.Contains(string(content), "clave-secreta") {
		t.Fatalf("manifiesto = %s", content)
	}

	// review-images: descarga, analiza y genera el borrador; la clave nunca sale en pantalla.
	stdout, stderr, code = run(t, "order", "review-images", "snapshot.json", "--analysis-output", "an.json", "-o", "rev.json", "--model", "otro-modelo")
	if code != 0 || strings.Contains(stdout+stderr, "clave-secreta") {
		t.Fatalf("código %d: %s %s", code, stdout, stderr)
	}
	summary = decode(t, stdout)
	if summary["proposals"] != float64(1) || summary["manual"] != float64(0) || summary["analysisOutput"] != "an.json" || summary["output"] != "rev.json" {
		t.Fatalf("resumen = %v", summary)
	}

	// build-vision-review desde el manifiesto analizado.
	stdout, stderr, code = run(t, "order", "build-vision-review", "snapshot.json", "an.json")
	if code != 0 {
		t.Fatalf("código %d: %s", code, stderr)
	}
	summary = decode(t, stdout)
	if summary["proposals"] != float64(1) || summary["output"] != filepath.Join("private", "image-analysis", "review-snapshot.json") {
		t.Fatalf("resumen = %v", summary)
	}
	if len(*hits) == 0 {
		t.Fatal("debía descargar fotos")
	}

	// Sin clave, --analyze falla antes de descargar nada.
	t.Setenv("OPENAI_API_KEY", "")
	before := len(*hits)
	_, stderr, code = run(t, "order", "analyze-images", "snapshot.json", "--analyze", "-o", "x.json")
	if code != 2 || !strings.Contains(stderr, "Falta OPENAI_API_KEY") || len(*hits) != before {
		t.Fatalf("sin clave: código %d, stderr %q", code, stderr)
	}
	if _, _, code = run(t, "order", "analyze-images", "snapshot.json", "--download-concurrency", "0"); code != 2 {
		t.Fatalf("concurrencia inválida: %d", code)
	}
}

// Cada comando portado expone los mismos flags que la versión TypeScript (src/cli.ts).
func TestPortedCommandsExposeTheSameFlags(t *testing.T) {
	cases := map[string][]string{
		"order inspect":             {"--order-id", "--output", "--out-dir", "--json", "--no-auto-login"},
		"order analyze-images":      {"--output", "--analyze", "--model", "--guides-dir", "--download-concurrency", "--analysis-concurrency"},
		"order build-vision-review": {"--output"},
		"order review-images":       {"--output", "--analysis-output", "--model", "--guides-dir", "--download-concurrency", "--analysis-concurrency"},
		"quote inspect":             {"--quote-id", "--output", "--out-dir", "--json", "--no-auto-login"},
	}
	for command, flags := range cases {
		stdout, stderr, code := run(t, append(strings.Fields(command), "--help")...)
		if code != 0 {
			t.Fatalf("%s --help: %d %s", command, code, stderr)
		}
		for _, flag := range flags {
			if !strings.Contains(stdout, flag) {
				t.Errorf("%s no expone %s", command, flag)
			}
		}
	}
}
