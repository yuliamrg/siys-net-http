package cli

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	mobileactions "github.com/yuliamrg/siys-net-http/internal/mutation/actions/mobile"
)

// mobileSIYS es una API móvil simulada por HTTP plano, con el estado del mantenimiento.
type mobileSIYS struct {
	*httptest.Server
	mu        sync.Mutex
	Token     string
	Requests  []string
	Posted    map[string]any
	PostedRaw string
	Store     bool // si el POST se guarda (false simula un servidor que lo ignora)
	PostCode  int
	Detail    map[string]any
	LoginAuth string
}

func mobileToken() string {
	enc := base64.RawURLEncoding.EncodeToString
	return enc([]byte(`{"alg":"none"}`)) + "." + enc([]byte(`{"_id":"user-1","name":"Tecnico Uno"}`)) + ".firma-secreta"
}

func newMobileSIYS(t *testing.T) *mobileSIYS {
	t.Helper()
	m := &mobileSIYS{Token: mobileToken(), Store: true, PostCode: 200}
	m.Detail = map[string]any{
		"order": "order-1", "equipment": map[string]any{"_id": "equipment-1", "name": "UMA 1"}, "start": "2026-12-12T10:00:00.000Z",
		"observations": "Sin novedad", "equipmentState": json.Number("2"), "campoDesconocido": "se conserva",
		"tasks": []any{
			map[string]any{"_id": "task-1", "name": "Tarea 1", "cantidad": json.Number("12345678901234567890"), "activitys": []any{
				map[string]any{"_id": "activity-1", "name": "Revisar filtros", "control": 3, "replies": []any{
					map[string]any{"user": map[string]any{"_id": "user-0", "name": "Otro"}, "reply": false, "date": "2026-12-01T00:00:00.000Z"},
				}},
				map[string]any{"_id": "activity-2", "name": "Limpiar", "replies": []any{}},
			}},
		},
	}
	m.Server = httptest.NewServer(http.HandlerFunc(m.handle))
	t.Cleanup(m.Close)
	previousDelay := mobileactions.VerifyDelay
	mobileactions.VerifyDelay = 0
	t.Cleanup(func() { mobileactions.VerifyDelay = previousDelay })

	t.Setenv("SIYS_CONFIG_DIR", filepath.Join(t.TempDir(), "config"))
	t.Setenv("SIYS_CACHE_DIR", filepath.Join(t.TempDir(), "cache"))
	t.Setenv("SIYS_AUDIT_DIR", filepath.Join(t.TempDir(), "audit"))
	for _, name := range []string{"SIYS_TOKEN", "SIYS_EMAIL", "SIYS_PASSWORD", "SIYS_MOBILE_EMAIL", "SIYS_MOBILE_PASSWORD", "SIYS_API_URL", "SIYS_LOGIN_URL", "SIYS_BASE_URL"} {
		t.Setenv(name, "")
	}
	t.Setenv("SIYS_MOBILE_API_URL", m.URL+"/api")
	t.Setenv("SIYS_MOBILE_EMAIL", "tec@example.com")
	t.Setenv("SIYS_MOBILE_PASSWORD", "clave-movil")
	return m
}

func (m *mobileSIYS) handle(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Requests = append(m.Requests, r.Method+" "+r.URL.Path)
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/api/login":
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		m.LoginAuth = body["email"] + "/" + body["password"]
		_ = json.NewEncoder(w).Encode(m.Token)
	case r.Header.Get("authentication") != "Bearer "+m.Token:
		http.Error(w, "no autorizado", http.StatusUnauthorized)
	case r.Method == http.MethodGet && r.URL.Path == "/api/maintenance/maint-1/detail":
		_ = json.NewEncoder(w).Encode(m.Detail)
	case r.Method == http.MethodPost && r.URL.Path == "/api/maintenance/subir-progreso":
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &m.Posted)
		m.PostedRaw = string(raw)
		if m.Store {
			m.applyPost(raw)
		}
		w.WriteHeader(m.PostCode)
		_, _ = w.Write([]byte(`"success"`))
	default:
		http.NotFound(w, r)
	}
}

// applyPost reemplaza el mantenimiento por lo enviado, como hace el servidor al recrear las tareas.
func (m *mobileSIYS) applyPost(raw []byte) {
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber()
	var posted map[string]any
	_ = dec.Decode(&posted)
	m.Detail["tasks"] = posted["tasks"]
}

func (m *mobileSIYS) count(prefix string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, r := range m.Requests {
		if strings.HasPrefix(r, prefix) {
			n++
		}
	}
	return n
}

func mobileArgs(extra ...string) []string {
	return append([]string{"mobile", "complete-activity", "--maintenance", "maint-1", "--activity", "activity-1", "--reply", "true"}, extra...)
}

func repliesOf(t *testing.T, tasks any, activity string) []any {
	t.Helper()
	for _, task := range tasks.([]any) {
		for _, a := range task.(map[string]any)["activitys"].([]any) {
			if a.(map[string]any)["_id"] == activity {
				return a.(map[string]any)["replies"].([]any)
			}
		}
	}
	t.Fatalf("no está la actividad %s", activity)
	return nil
}

func TestMobileHTTPWithoutAllowHTTPIsASecurityError(t *testing.T) {
	m := newMobileSIYS(t)
	stdout, stderr, code := run(t, mobileArgs()...)
	if code != 6 || stdout != "" || !strings.Contains(stderr, "La API móvil no es HTTPS") || !strings.Contains(stderr, "--allow-http") {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if len(m.Requests) != 0 {
		t.Fatalf("no se envían credenciales por HTTP sin autorización: %v", m.Requests)
	}
}

func TestMobileSimulationLogsInReadsAndNeverPosts(t *testing.T) {
	m := newMobileSIYS(t)
	stdout, stderr, code := run(t, mobileArgs("--allow-http", "--json")...)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if !strings.Contains(stderr, "HTTP sin cifrar") || !strings.Contains(stderr, "viajan en claro") {
		t.Fatalf("falta el aviso de transporte: %q", stderr)
	}
	if m.LoginAuth != "tec@example.com/clave-movil" || m.count("POST /api/login") != 1 || m.count("GET /api/maintenance/maint-1/detail") != 1 || m.count("POST /api/maintenance/subir-progreso") != 0 {
		t.Fatalf("%v", m.Requests)
	}
	res := decodeResult(t, stdout)
	items := itemsOf(res)
	if res["mode"] != "simulation" || res["status"] != "planned" || items[0]["status"] != "planned" {
		t.Fatalf("%v", res)
	}
	details := items[0]["details"].(map[string]any)
	if details["taskId"] != "task-1" || details["activityId"] != "activity-1" || details["reply"] != true {
		t.Fatalf("%v", details)
	}
	for _, secret := range []string{m.Token, "clave-movil", "firma-secreta"} {
		if strings.Contains(stdout, secret) || strings.Contains(stderr, secret) {
			t.Fatalf("se imprimió un secreto %q", secret)
		}
	}
	auditFile, _ := filepath.Glob(filepath.Join(os.Getenv("SIYS_AUDIT_DIR"), "mobile-complete-activity-*.json"))
	if len(auditFile) != 1 {
		t.Fatalf("auditoría de la simulación: %v", auditFile)
	}
}

func TestMobileConfirmedWritePreservesHistoryAndVerifies(t *testing.T) {
	m := newMobileSIYS(t)
	t.Setenv("SIYS_MOBILE_EMAIL", "")
	t.Setenv("SIYS_MOBILE_PASSWORD", "")
	t.Setenv("SIYS_EMAIL", "respaldo@example.com")
	t.Setenv("SIYS_PASSWORD", "clave-respaldo")
	audit := filepath.Join(t.TempDir(), "auditoria.json")
	stdout, stderr, code := run(t, mobileArgs("--task", "task-1", "--allow-http", "--confirm", "--json", "--audit-output", audit)...)
	if code != 0 {
		t.Fatalf("exit %d: %s\n%s", code, stderr, stdout)
	}
	if m.LoginAuth != "respaldo@example.com/clave-respaldo" {
		t.Fatalf("debe usar SIYS_EMAIL y SIYS_PASSWORD de respaldo: %s", m.LoginAuth)
	}
	if m.count("POST /api/maintenance/subir-progreso") != 1 {
		t.Fatalf("un solo POST: %v", m.Requests)
	}
	// Se envía el mantenimiento completo con las demás actividades y campos intactos.
	posted := m.Posted
	if posted["order"] != "order-1" || posted["equipment"] != "equipment-1" || posted["start"] != "2026-12-12T10:00:00.000Z" ||
		posted["observations"] != "Sin novedad" || len(posted["quotations"].([]any)) != 0 {
		t.Fatalf("payload %v", posted)
	}
	history := repliesOf(t, posted["tasks"], "activity-1")
	if len(history) != 2 || history[0].(map[string]any)["user"].(map[string]any)["_id"] != "user-0" {
		t.Fatalf("se conserva el historial y se agrega una respuesta: %v", history)
	}
	added := history[1].(map[string]any)
	if added["reply"] != true || added["user"].(map[string]any)["_id"] != "user-1" || added["user"].(map[string]any)["name"] != "Tecnico Uno" ||
		!strings.HasSuffix(added["date"].(string), "Z") {
		t.Fatalf("respuesta nueva %v", added)
	}
	if len(repliesOf(t, posted["tasks"], "activity-2")) != 0 {
		t.Fatal("la otra actividad no cambia")
	}
	if !strings.Contains(m.PostedRaw, "12345678901234567890") {
		t.Fatalf("los números grandes se conservan: %s", m.PostedRaw)
	}

	res := decodeResult(t, stdout)
	items := itemsOf(res)
	details := items[0]["details"].(map[string]any)
	if res["status"] != "completed" || items[0]["status"] != "completed" || details["verified"] != true || details["lastReply"] != true || details["replies"] != float64(2) {
		t.Fatalf("%v", res)
	}
	if res["auditPath"] != audit {
		t.Fatalf("auditPath %v", res["auditPath"])
	}
	saved, err := os.ReadFile(audit)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{m.Token, "clave-respaldo", "firma-secreta", "Revisar filtros"} {
		if strings.Contains(string(saved), secret) || strings.Contains(stdout, m.Token) {
			t.Fatalf("la auditoría no debe contener %q", secret)
		}
	}
}

func TestMobileVerificationFailureWhenServerIgnoresTheWrite(t *testing.T) {
	m := newMobileSIYS(t)
	m.Store = false
	stdout, stderr, code := run(t, mobileArgs("--allow-http", "--confirm", "--json")...)
	if code != 6 || !strings.Contains(stderr, "La verificación posterior a la escritura") {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	res := decodeResult(t, stdout)
	item := itemsOf(res)[0]
	if res["status"] != "failed" || item["status"] != "failed" || item["verification"].(map[string]any)["verdict"] != "notApplied" {
		t.Fatalf("%v", res)
	}
	if m.count("POST /api/maintenance/subir-progreso") != 1 {
		t.Fatal("no se reintenta")
	}
}

func TestMobileAmbiguousWriteIsReconciledByRereading(t *testing.T) {
	m := newMobileSIYS(t)
	m.PostCode = 500
	stdout, stderr, code := run(t, mobileArgs("--allow-http", "--confirm", "--json")...)
	if code != 0 {
		t.Fatalf("la escritura se aplicó pese al 500: exit %d: %s", code, stderr)
	}
	item := itemsOf(decodeResult(t, stdout))[0]
	if item["status"] != "completed" || item["reconciled"] != true || m.count("POST /api/maintenance/subir-progreso") != 1 {
		t.Fatalf("%v", item)
	}

	m2 := newMobileSIYS(t)
	m2.PostCode, m2.Store = 500, false
	_, _, code = run(t, mobileArgs("--allow-http", "--confirm", "--json")...)
	if code != 4 || m2.count("POST /api/maintenance/subir-progreso") != 1 {
		t.Fatalf("un 500 sin efecto es un error de red: exit %d", code)
	}
}

func TestMobileUsageErrors(t *testing.T) {
	m := newMobileSIYS(t)
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"reply invalido", mobileArgs("--allow-http", "--reply", "tal vez"), "--reply debe ser true"},
		{"actividad inexistente", []string{"mobile", "complete-activity", "--maintenance", "maint-1", "--activity", "nada", "--reply", "false", "--allow-http"}, "No se encontró la actividad nada"},
		{"tarea ajena", mobileArgs("--allow-http", "--task", "task-9"), "pertenece a la tarea task-1, no a task-9"},
		{"falta flag", []string{"mobile", "complete-activity", "--maintenance", "maint-1", "--allow-http"}, "required flag"},
	}
	for _, tc := range cases {
		_, stderr, code := run(t, tc.args...)
		if code != 2 || !strings.Contains(stderr, tc.want) {
			t.Errorf("%s: exit %d: %s", tc.name, code, stderr)
		}
	}
	if m.count("POST /api/maintenance/subir-progreso") != 0 {
		t.Fatal("ningún caso escribe")
	}

	t.Setenv("SIYS_MOBILE_EMAIL", "")
	_, stderr, code := run(t, mobileArgs("--allow-http")...)
	if code != 2 || !strings.Contains(stderr, "SIYS_MOBILE_EMAIL/SIYS_MOBILE_PASSWORD o SIYS_EMAIL/SIYS_PASSWORD") {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	t.Setenv("SIYS_MOBILE_API_URL", "")
	_, stderr, code = run(t, mobileArgs("--allow-http")...)
	if code != 2 || !strings.Contains(stderr, "SIYS_MOBILE_API_URL") {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	t.Setenv("SIYS_MOBILE_EMAIL", "tec@example.com")
	t.Setenv("SIYS_MOBILE_API_URL", "ftp://127.0.0.1/api")
	_, stderr, code = run(t, mobileArgs("--allow-http")...)
	if code != 2 || !strings.Contains(stderr, "debe ser una URL http(s)") {
		t.Fatalf("exit %d: %s", code, stderr)
	}
}
