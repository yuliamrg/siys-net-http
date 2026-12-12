package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// catalogSIYS simula los endpoints de lectura de los seis módulos.
type catalogSIYS struct {
	*fakeSIYS
	configDir string
	orders    int
	customers int
	forbidden map[string]bool // ruta que responde 403 una sola vez
}

func newCatalogSIYS(t *testing.T) *catalogSIYS {
	t.Helper()
	f, configDir, _ := newFake(t)
	writeSession(t, configDir, f.Valid)
	c := &catalogSIYS{fakeSIYS: f, configDir: configDir, orders: 250, customers: 7, forbidden: map[string]bool{}}
	f.Custom = c.handle
	return c
}

func reply(w http.ResponseWriter, body any) bool {
	w.Header().Set("content-type", "application/json")
	_ = json.NewEncoder(w).Encode(body)
	return true
}

func (c *catalogSIYS) handle(w http.ResponseWriter, r *http.Request) bool {
	if c.forbidden[r.URL.Path] {
		delete(c.forbidden, r.URL.Path)
		http.Error(w, "prohibido", http.StatusForbidden)
		return true
	}
	query := r.URL.Query()
	switch r.URL.Path {
	case "/api/order/v2":
		page, _ := strconv.Atoi(query.Get("page"))
		limit, _ := strconv.Atoi(query.Get("limit"))
		var docs []map[string]any
		for n := (page-1)*limit + 1; n <= min(page*limit, c.orders); n++ {
			docs = append(docs, map[string]any{"_id": fmt.Sprintf("o%03d", n), "code": n, "password": "hunter2", "file": "https://f.example/x?sig=abc"})
		}
		return reply(w, map[string]any{"docs": docs, "total": c.orders})
	case "/api/customer":
		var list []map[string]any
		for n := 1; n <= c.customers; n++ {
			list = append(list, map[string]any{"_id": fmt.Sprintf("c%d", n), "name": fmt.Sprintf("Cliente %d", n)})
		}
		return reply(w, list)
	case "/api/equipment":
		return reply(w, []map[string]any{{"_id": "e-" + query.Get("customer"), "name": "Chiller de " + query.Get("customer")}})
	case "/api/subsidiary":
		return reply(w, []map[string]any{{"_id": "s-" + query.Get("customer"), "name": "Sede de " + query.Get("customer")}})
	case "/api/user":
		return reply(w, []map[string]any{{"_id": "u1", "fullName": "Ana Pérez"}, {"_id": "u2", "fullName": "Ana Gómez"}, {"_id": "u3", "fullName": "Luis Ramos", "token": "t"}})
	case "/api/cotizacion":
		return reply(w, []map[string]any{{"_id": "q1", "code": "C1"}})
	}
	return false
}

func (c *catalogSIYS) json(t *testing.T, args ...string) map[string]any {
	t.Helper()
	stdout, stderr, code := run(t, append(args, "--json")...)
	if code != 0 {
		t.Fatalf("%v: exit %d, stderr %q", args, code, stderr)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(stdout), &out); err != nil {
		t.Fatalf("%v: %v: %q", args, err, stdout)
	}
	return out
}

func (c *catalogSIYS) fail(t *testing.T, wantExit int, wantCode string, args ...string) map[string]any {
	t.Helper()
	stdout, stderr, code := run(t, append(args, "--json")...)
	if code != wantExit || stdout != "" {
		t.Fatalf("%v: exit %d (quiero %d), stdout %q, stderr %q", args, code, wantExit, stdout, stderr)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(stderr), &payload); err != nil || payload["code"] != wantCode {
		t.Fatalf("%v: stderr %q, quiero código %s", args, stderr, wantCode)
	}
	return payload
}

func results(t *testing.T, out map[string]any) []map[string]any {
	t.Helper()
	var list []map[string]any
	for _, item := range out["results"].([]any) {
		list = append(list, item.(map[string]any))
	}
	return list
}

func TestDownloadOrdersPaginatesRedactsAndReusesTheSnapshot(t *testing.T) {
	c := newCatalogSIYS(t)
	dir := t.TempDir()
	stdout, _, code := run(t, "download", "-m", "orders", "-f", "json", "-f", "csv", "--out-dir", dir, "--json")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	// Claves de salida en el orden de TypeScript.
	order := []string{`"module"`, `"format"`, `"records"`, `"output"`, `"pagesFetched"`, `"totalAvailable"`, `"truncated"`, `"source"`, `"fetchedAt"`}
	cursor := 0
	for _, key := range order {
		next := strings.Index(stdout[cursor:], key)
		if next < 0 {
			t.Fatalf("falta %s en orden:\n%s", key, stdout)
		}
		cursor += next
	}
	var out map[string]any
	_ = json.Unmarshal([]byte(stdout), &out)
	items := results(t, out)
	if len(items) != 2 || items[0]["format"] != "json" || items[1]["format"] != "csv" {
		t.Fatalf("%v", items)
	}
	first := items[0]
	if first["records"] != 250.0 || first["pagesFetched"] != 3.0 || first["totalAvailable"] != 250.0 || first["truncated"] != false || first["source"] != "siys" {
		t.Fatalf("%v", first)
	}
	if !strings.HasPrefix(filepath.Base(first["output"].(string)), "orders-") || filepath.Dir(first["output"].(string)) != dir {
		t.Fatalf("salida %v", first["output"])
	}

	if c.Count("GET /api/order/v2") != 3 {
		t.Fatalf("páginas pedidas: %v", c.Requests)
	}
	for page := 1; page <= 3; page++ {
		found := false
		for _, request := range c.Requests {
			if strings.HasPrefix(request, "GET /api/order/v2?") && strings.Contains(request, fmt.Sprintf("&page=%d&limit=100", page)) && strings.Contains(request, "start=") && strings.Contains(request, "end=") {
				found = true
			}
		}
		if !found {
			t.Fatalf("falta la página %d: %v", page, c.Requests)
		}
	}

	raw, _ := os.ReadFile(first["output"].(string))
	var rows []map[string]any
	if err := json.Unmarshal(raw, &rows); err != nil || len(rows) != 250 {
		t.Fatalf("%v, %d filas", err, len(rows))
	}
	if !strings.HasPrefix(string(raw), "[\n  {\n    \"_endpoint\": \"/order/v2\",\n    \"_id\": \"o001\",") {
		t.Fatalf("`_endpoint` va primero y el JSON se indenta como TypeScript: %.120q", raw)
	}
	if rows[0]["password"] != "[REDACTED]" || rows[0]["file"] != "[REDACTED]" || strings.Contains(string(raw), "hunter2") {
		t.Fatalf("los secretos deben salir redactados: %v", rows[0])
	}
	csv, _ := os.ReadFile(items[1]["output"].(string))
	if !bytes.HasPrefix(csv, append([]byte{0xEF, 0xBB, 0xBF}, "_endpoint,_id,"...)) || !bytes.Contains(csv, []byte{13, 10}) {
		t.Fatalf("csv %.80q", csv)
	}

	// Segunda corrida: snapshot completo y vigente, sin red.
	again := c.json(t, "download", "-m", "orders", "-f", "json", "--out-dir", dir)
	cached := results(t, again)[0]
	if cached["source"] != "cache" || c.Count("GET /api/order/v2") != 3 || cached["pagesFetched"] != 3.0 {
		t.Fatalf("%v, %d páginas", cached, c.Count("GET /api/order/v2"))
	}
	// --refresh fuerza SIYS.
	refreshed := c.json(t, "download", "-m", "orders", "-f", "json", "--out-dir", dir, "--refresh")
	if results(t, refreshed)[0]["source"] != "siys" || c.Count("GET /api/order/v2") != 6 {
		t.Fatalf("%v", refreshed)
	}
	// Otros filtros son otro alcance.
	c.json(t, "download", "-m", "orders", "-f", "json", "--out-dir", dir, "--start", "2026-02-01", "--end", "2026-02-28", "--state", "Finalizada")
	last := c.Requests[len(c.Requests)-1]
	for _, want := range []string{"state=3", "start=2026-02-01", "end=2026-02-28", "range%5B%5D=%222026-02-01T05%3A00%3A00.000Z%22", "range%5B%5D=%222026-03-01T04%3A59%3A59.999Z%22", "code=&causa=&raiz=&"} {
		if !strings.Contains(strings.Join(c.Requests, "\n"), want) {
			t.Fatalf("falta %q en %s", want, last)
		}
	}
	status := c.json(t, "cache", "status")["cache"].(map[string]any)
	ordersStatus := status["modules"].([]any)[0].(map[string]any)
	if ordersStatus["records"] != 250.0 || ordersStatus["completeScopes"] != 2.0 || ordersStatus["latestSnapshotFresh"] != true || ordersStatus["ttlMs"] != 900000.0 {
		t.Fatalf("%v", ordersStatus)
	}
}

func TestTruncatedDownloadsAreRejectedUnlessPartialIsAllowed(t *testing.T) {
	c := newCatalogSIYS(t)
	dir := t.TempDir()
	payload := c.fail(t, 1, "internal_error", "download", "-m", "orders", "-f", "json", "--out-dir", dir, "--max-pages", "1")
	if !strings.Contains(payload["message"].(string), "truncada por --max-pages") {
		t.Fatalf("%v", payload)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatal("no debe exportar nada")
	}
	partial := results(t, c.json(t, "download", "-m", "orders", "-f", "json", "--out-dir", dir, "--max-pages", "1", "--allow-partial"))[0]
	if partial["truncated"] != true || partial["records"] != 100.0 || partial["totalAvailable"] != 250.0 {
		t.Fatalf("%v", partial)
	}
	// Una consulta parcial no se sirve como snapshot completo vigente.
	before := c.Count("GET /api/order/v2")
	c.fail(t, 1, "internal_error", "download", "-m", "orders", "-f", "json", "--out-dir", dir, "--max-pages", "1")
	if c.Count("GET /api/order/v2") != before+1 {
		t.Fatal("debe volver a SIYS")
	}
	modules := c.json(t, "cache", "status")["cache"].(map[string]any)["modules"].([]any)
	orders := modules[0].(map[string]any)
	if orders["partialScopes"] != 1.0 || orders["completeScopes"] != 0.0 || orders["latestSnapshotFresh"] != false {
		t.Fatalf("%v", orders)
	}
}

func TestEquipmentFansOutByCustomerInBatches(t *testing.T) {
	c := newCatalogSIYS(t)
	dir := t.TempDir()
	item := results(t, c.json(t, "download", "-m", "equipment", "-f", "json", "--out-dir", dir))[0]
	if c.Count("GET /api/customer") != 1 || c.Count("GET /api/equipment?customer=") != 7 {
		t.Fatalf("%v", c.Requests)
	}
	if item["records"] != 7.0 || item["pagesFetched"] != 8.0 {
		t.Fatalf("%v", item)
	}
	if _, ok := item["totalAvailable"]; ok {
		t.Fatal("sin totalPath no hay totalAvailable")
	}
	raw, _ := os.ReadFile(item["output"].(string))
	if !strings.HasPrefix(string(raw), "[\n  {\n    \"_customerId\": \"c1\",\n    \"_id\": \"e-c1\",") || !strings.Contains(string(raw), `"_customerId": "c7"`) {
		t.Fatalf("%.150q", raw)
	}
	// Con --param customer no hay fan-out.
	c.json(t, "download", "-m", "sites", "-f", "json", "--out-dir", dir, "-p", "customer=c2")
	if c.Count("GET /api/subsidiary") != 1 || c.Count("GET /api/customer") != 1 {
		t.Fatalf("%v", c.Requests)
	}
}

func TestCacheSearchResolveAndCreatedByName(t *testing.T) {
	c := newCatalogSIYS(t)
	refresh := results(t, c.json(t, "cache", "refresh", "-m", "users"))[0]
	if refresh["module"] != "users" || refresh["records"] != 3.0 || refresh["truncated"] != false {
		t.Fatalf("%v", refresh)
	}
	search := c.json(t, "cache", "search", "users", "--text", "ana")
	if search["cacheOnly"] != true || len(results(t, search)) != 2 {
		t.Fatalf("%v", search)
	}
	if first := results(t, search)[0]; first["id"] != "u2" || first["label"] != "Ana Gómez" || first["stale"] != false {
		t.Fatalf("ordenado por nombre: %v", first)
	}
	if byID := c.json(t, "cache", "search", "users", "--id", "u3"); len(results(t, byID)) != 1 {
		t.Fatalf("%v", byID)
	}
	resolved := c.json(t, "cache", "resolve", "users", "perez ANA")
	if resolved["id"] != "u1" || resolved["query"] != "perez ANA" || resolved["module"] != "users" || resolved["label"] != "Ana Pérez" {
		t.Fatalf("%v", resolved)
	}
	stdout, _, _ := run(t, "cache", "resolve", "users", "Ana Pérez")
	if !strings.HasPrefix(stdout, "Ana Pérez: u1 (catálogo actualizado 20") {
		t.Fatalf("%q", stdout)
	}
	ambiguous := c.fail(t, 6, "cache.resolve.ambiguous", "cache", "resolve", "users", "ana")
	if !strings.Contains(ambiguous["message"].(string), "ambiguo y coincide con 2 registros de users") || !strings.Contains(ambiguous["message"].(string), "Ana Gómez (u2); Ana Pérez (u1)") && !strings.Contains(ambiguous["message"].(string), "Ana Pérez (u1); Ana Gómez (u2)") {
		t.Fatalf("%v", ambiguous)
	}
	c.fail(t, 2, "cache.resolve.not_found", "cache", "resolve", "users", "inexistente")
	c.fail(t, 2, "cache.resolve.stale", "cache", "resolve", "clients", "algo")
	c.fail(t, 2, "cache.search.query_required", "cache", "search", "users")
	c.fail(t, 2, "cache.search.query_conflict", "cache", "search", "users", "--text", "a", "--id", "b")
	c.fail(t, 2, "invalid_input", "cache", "search", "nada", "--text", "a")

	c.json(t, "download", "-m", "orders", "-f", "json", "--out-dir", t.TempDir(), "--created-by-name", "Luis Ramos", "--max-pages", "3")
	if request := strings.Join(c.Requests, "\n"); !strings.Contains(request, "created_by=u3") {
		t.Fatalf("created_by debe ser el ID resuelto: %s", request)
	}
	c.fail(t, 2, "cache.resolve.not_found", "download", "-m", "orders", "-f", "json", "--created-by-name", "Nadie", "--out-dir", t.TempDir(), "--refresh")
}

func TestCacheSearchReadsAndRead(t *testing.T) {
	c := newCatalogSIYS(t)
	c.json(t, "download", "-m", "clients", "-f", "json", "--out-dir", t.TempDir())
	reads := c.json(t, "cache", "search", "reads", "--text", "cliente 3")
	if reads["historical"] != true || reads["cacheOnly"] != true || reads["module"] != "reads" || len(results(t, reads)) != 1 {
		t.Fatalf("%v", reads)
	}
	read := results(t, reads)[0]
	if read["endpoint"] != "/api/customer" || read["snapshotId"] != 1.0 {
		t.Fatalf("%v", read)
	}
	stdout, _, code := run(t, "cache", "read", "1")
	if code != 0 || !strings.HasPrefix(stdout, "{\n  \"endpoint\": \"/api/customer\",\n  \"params\": {},\n  \"fetchedAt\": \"20") || !strings.Contains(stdout, "\"response\": [\n    {\n      \"_id\": \"c1\"") {
		t.Fatalf("%d: %s", code, stdout)
	}
	text, _, _ := run(t, "cache", "search", "reads", "--text", "cliente 3")
	if !strings.HasPrefix(text, "Coincidencias en respuestas JSON GET archivadas; son copias de referencia y la búsqueda no consultó SIYS:\n- snapshot 1 | GET /api/customer; descargado 20") {
		t.Fatalf("%q", text)
	}
	none, _, _ := run(t, "cache", "search", "reads", "--text", "zzz")
	if none != "No hay coincidencias en las respuestas JSON GET archivadas. La búsqueda no consultó SIYS.\n" {
		t.Fatalf("%q", none)
	}
	// `cache read` no tiene --json: el error sale como texto, igual que en TypeScript.
	for id, message := range map[string]string{"99": "No existe una respuesta GET archivada con ID 99.", "0": "Numero invalido: 0"} {
		_, stderr, code := run(t, "cache", "read", id)
		if code != 2 || stderr != "Error: "+message+"\n" {
			t.Errorf("read %s: exit %d, stderr %q", id, code, stderr)
		}
	}
	c.fail(t, 1, "internal_error", "cache", "search", "reads")
}

func TestDownloadUsageErrors(t *testing.T) {
	c := newCatalogSIYS(t)
	out := filepath.Join(t.TempDir(), "x.json")
	for _, tc := range []struct {
		exit    int
		code    string
		message string
		args    []string
	}{
		{2, "invalid_input", "Modulo invalido: invalid. Usa all, orders, quotes, clients, users, sites, equipment.", []string{"download", "--module", "invalid"}},
		{2, "invalid_input", "Formato invalido: parquet. Usa json, csv, xlsx.", []string{"download", "-m", "users", "-f", "parquet"}},
		{2, "invalid_input", "--output solo se puede usar con exactamente un modulo y un formato.", []string{"download", "-m", "orders,quotes", "-f", "json", "-o", out}},
		{2, "invalid_input", "--param solo se puede usar con un modulo a la vez.", []string{"download", "-p", "a=1"}},
		{2, "invalid_input", "Parametro invalido: sinvalor. Usa clave=valor.", []string{"download", "-m", "users", "-p", "sinvalor"}},
		{2, "invalid_input", "Los filtros de órdenes requieren --module orders.", []string{"download", "-m", "users", "--state", "Abierta"}},
		{2, "invalid_input", "Estado de orden invalido: rara.", []string{"download", "-m", "orders", "--state", "rara"}},
		{2, "invalid_input", "--start debe tener formato YYYY-MM-DD.", []string{"download", "-m", "orders", "--start", "2026-02-30"}},
		{2, "invalid_input", "Numero invalido: 0", []string{"download", "-m", "users", "--max-pages", "0"}},
		{1, "internal_error", "Usa --created-by o --created-by-name, no ambos.", []string{"download", "-m", "orders", "--created-by", "a", "--created-by-name", "b"}},
		{1, "internal_error", "--invoiced acepta si o no.", []string{"download", "-m", "orders", "--invoiced", "tal vez"}},
		{1, "internal_error", "--start no puede ser posterior a --end.", []string{"download", "-m", "orders", "--start", "2026-03-02", "--end", "2026-03-01"}},
	} {
		payload := c.fail(t, tc.exit, tc.code, tc.args...)
		if payload["message"] != tc.message {
			t.Errorf("%v: mensaje %q, quiero %q", tc.args, payload["message"], tc.message)
		}
	}
	if len(c.Requests) != 0 {
		t.Fatalf("los errores de uso no deben tocar la red: %v", c.Requests)
	}
}

func TestExportAliasAndFormats(t *testing.T) {
	c := newCatalogSIYS(t)
	dir := t.TempDir()
	out := filepath.Join(dir, "nested", "usuarios.xlsx")
	stdout, _, code := run(t, "export", "-m", "users", "-o", out)
	if code != 0 || !strings.HasPrefix(stdout, "Exportados 3 registros de users desde SIYS a "+out) {
		t.Fatalf("%d %q", code, stdout)
	}
	if info, err := os.Stat(out); err != nil || info.Size() == 0 {
		t.Fatalf("xlsx: %v", err)
	}
	stdout, _, _ = run(t, "download", "-m", "users", "-f", "csv", "-o", filepath.Join(dir, "u.csv"))
	if !strings.Contains(stdout, "desde cache local (20") || c.Count("GET /api/user") != 1 {
		t.Fatalf("%q", stdout)
	}
}

func TestAutoLoginAndForbiddenRetry(t *testing.T) {
	c := newCatalogSIYS(t)
	if err := os.Remove(filepath.Join(c.configDir, "session.json")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SIYS_EMAIL", "tec@example.com")
	t.Setenv("SIYS_PASSWORD", "secreto")
	c.fail(t, 3, "session.missing", "download", "-m", "users", "-f", "json", "--out-dir", t.TempDir(), "--no-auto-login")
	if c.Logins != 0 {
		t.Fatal("--no-auto-login no debe intentar login")
	}
	c.json(t, "download", "-m", "users", "-f", "json", "--out-dir", t.TempDir())
	if c.Logins != 1 || readSessionToken(t, c.configDir) != c.Valid {
		t.Fatalf("login automático: %d", c.Logins)
	}
	// Un 403 también dispara un login y un reintento.
	c.forbidden["/api/cotizacion"] = true
	c.json(t, "download", "-m", "quotes", "-f", "json", "--out-dir", t.TempDir())
	if c.Logins != 2 || c.Count("GET /api/cotizacion") != 2 {
		t.Fatalf("logins %d, peticiones %v", c.Logins, c.Requests)
	}
	// Con --no-auto-login el 403 se propaga.
	c.forbidden["/api/cotizacion"] = true
	c.fail(t, 3, "forbidden", "download", "-m", "quotes", "-f", "json", "--out-dir", t.TempDir(), "--refresh", "--no-auto-login")
	if c.Logins != 2 {
		t.Fatal("sin login")
	}
}

func TestSharedCacheHasNoCredentials(t *testing.T) {
	c := newCatalogSIYS(t)
	c.json(t, "download", "-m", "users", "-f", "json", "--out-dir", t.TempDir())
	reads := archivedReads(t, c.fakeSIYS)
	if len(reads) == 0 {
		t.Fatal("la lectura debe archivarse")
	}
	for _, read := range reads {
		if strings.Contains(read.ResponseJSON, `"token":"t"`) {
			t.Fatalf("token sin redactar: %s", read.ResponseJSON)
		}
	}
}
