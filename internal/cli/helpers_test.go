package cli

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/yuliamrg/siys-net-http/internal/cache"
	"github.com/yuliamrg/siys-net-http/internal/config"
)

const (
	subsidiaryID = "5f0000000000000000000001"
	equipmentID  = "5f00000000000000000000aa"
)

// fakeSIYS es un servidor TLS de pruebas; nunca se habla con SIYS real.
type fakeSIYS struct {
	*httptest.Server
	mu       sync.Mutex
	Requests []string // "METHOD ruta?query"
	Logins   int
	Valid    string // token aceptado en la cabecera authentication
	DenyAll  bool   // rechaza todo GET con 401
	Routes   map[string]string
	AuditDir string // SIYS_AUDIT_DIR de la prueba
	// Custom atiende rutas con estado (escrituras); devuelve true si respondió. Se llama con el
	// token ya validado y con el candado tomado.
	Custom func(w http.ResponseWriter, r *http.Request) bool
}

func testJWT(exp int64) string {
	enc := base64.RawURLEncoding.EncodeToString
	payload, _ := json.Marshal(map[string]int64{"iat": exp - 3600, "exp": exp})
	return enc([]byte(`{"alg":"none"}`)) + "." + enc(payload) + ".firma"
}

// newFake levanta el servidor y apunta CLI, configuración y caché a temporales.
func newFake(t *testing.T) (*fakeSIYS, string, string) {
	t.Helper()
	f := &fakeSIYS{Valid: testJWT(1_800_000_000), Routes: map[string]string{}}
	f.Server = httptest.NewTLSServer(http.HandlerFunc(f.handle))
	t.Cleanup(f.Close)
	old := http.DefaultClient
	http.DefaultClient = f.Client()
	t.Cleanup(func() { http.DefaultClient = old })

	configDir := filepath.Join(t.TempDir(), "config")
	cacheDir := filepath.Join(t.TempDir(), "cache")
	t.Setenv("SIYS_CONFIG_DIR", configDir)
	t.Setenv("SIYS_CACHE_DIR", cacheDir)
	f.AuditDir = filepath.Join(t.TempDir(), "audit")
	t.Setenv("SIYS_AUDIT_DIR", f.AuditDir)
	t.Setenv("SIYS_API_URL", f.URL+"/api")
	t.Setenv("SIYS_LOGIN_URL", f.URL+"/login")
	for _, name := range []string{"SIYS_TOKEN", "SIYS_EMAIL", "SIYS_PASSWORD", "SIYS_CACHE_PROFILE", "SIYS_BASE_URL", "SIYS_HTTP_TIMEOUT_MS"} {
		t.Setenv(name, "")
	}
	return f, configDir, cacheDir
}

func (f *fakeSIYS) handle(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Requests = append(f.Requests, r.Method+" "+r.URL.RequestURI())
	if r.URL.Path == "/login" {
		var body struct{ Email, Password string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		if r.Method != http.MethodPost || body.Email != "tec@example.com" || body.Password != "secreto" {
			http.Error(w, "bad", http.StatusUnauthorized)
			return
		}
		f.Logins++
		_ = json.NewEncoder(w).Encode(map[string]string{"token": f.Valid})
		return
	}
	if f.DenyAll || r.Header.Get("authentication") != "Bearer "+f.Valid || r.Header.Get("accept") != "application/json" {
		http.Error(w, "no autorizado", http.StatusUnauthorized)
		return
	}
	if f.Custom != nil && f.Custom(w, r) {
		return
	}
	body, ok := f.Routes[r.URL.Path]
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("content-type", "application/json")
	_, _ = w.Write([]byte(body))
}

func (f *fakeSIYS) Count(prefix string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, r := range f.Requests {
		if strings.HasPrefix(r, prefix) {
			n++
		}
	}
	return n
}

func run(t *testing.T, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = Execute(args, &out, &errOut)
	return out.String(), errOut.String(), code
}

func writeSession(t *testing.T, dir, token string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(map[string]string{"token": token, "savedAt": "2026-01-01T00:00:00.000Z"})
	if err := os.WriteFile(filepath.Join(dir, "session.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func readSessionToken(t *testing.T, dir string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "session.json"))
	if err != nil {
		t.Fatal(err)
	}
	var f struct{ Token string }
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	return f.Token
}

// archivedReads abre la caché que usó el comando y devuelve sus lecturas archivadas.
func archivedReads(t *testing.T, f *fakeSIYS) []cache.APIRead {
	t.Helper()
	apiURL := f.URL + "/api"
	path, err := config.CacheDatabasePath(config.OSEnv(), apiURL)
	if err != nil {
		t.Fatal(err)
	}
	store, err := cache.Open(path, apiURL)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	reads, err := store.ListAPIReads()
	if err != nil {
		t.Fatal(err)
	}
	return reads
}
