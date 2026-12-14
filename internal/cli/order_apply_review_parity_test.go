package cli

import (
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/application"
)

// Los fixtures de internal/cli/testdata/apply-review se generan ejecutando el CLI TypeScript
// real (`node --import tsx src/cli.ts order apply-review ...`) con un fetch simulado y la fecha
// fija 2026-12-14T12:00:00.000Z. Cada escenario guarda el borrador, el contrato y, por cada
// ejecución: los argumentos, el código de salida, stdout, stderr, los archivos de auditoría y
// la secuencia exacta de peticiones HTTP (método, ruta y cuerpo) con su respuesta. Este test
// repite cada escenario contra el comando Go, sirve las mismas respuestas y exige que las
// peticiones, la salida y la auditoría coincidan byte a byte.

type parityExchange struct {
	Method   string  `json:"method"`
	Path     string  `json:"path"`
	Body     *string `json:"body"`
	Response struct {
		Status int    `json:"status"`
		Body   string `json:"body"`
		Text   bool   `json:"text"`
	} `json:"response"`
}

type parityRun struct {
	Args          []string          `json:"args"`
	NoContract    bool              `json:"noContract"`
	DraftName     *string           `json:"draftName"`
	UseOtherDraft bool              `json:"useOtherDraft"`
	ExitCode      int               `json:"exitCode"`
	Stdout        string            `json:"stdout"`
	Stderr        string            `json:"stderr"`
	Audits        map[string]string `json:"audits"`
	Exchanges     []parityExchange  `json:"exchanges"`
}

type parityScenario struct {
	Name string      `json:"name"`
	Runs []parityRun `json:"runs"`
}

// replayServer atiende las respuestas grabadas, en orden, y anota cualquier desviación.
type replayServer struct {
	mu        sync.Mutex
	exchanges []parityExchange
	next      int
	problems  []string
}

func (s *replayServer) load(exchanges []parityExchange) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.exchanges, s.next, s.problems = exchanges, 0, nil
}

func (s *replayServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, _ := io.ReadAll(r.Body)
	got := fmt.Sprintf("%s %s %s", r.Method, strings.TrimPrefix(r.URL.RequestURI(), "/api"), raw)
	if s.next >= len(s.exchanges) {
		s.problems = append(s.problems, "petición no esperada: "+got)
		http.Error(w, "no esperada", 599)
		return
	}
	want := s.exchanges[s.next]
	s.next++
	body := ""
	if want.Body != nil {
		body = *want.Body
	}
	if expected := fmt.Sprintf("%s %s %s", want.Method, want.Path, body); got != expected {
		s.problems = append(s.problems, fmt.Sprintf("petición %d:\n  obtenida  %s\n  esperada  %s", s.next, got, expected))
	}
	if want.Response.Text {
		w.Header().Set("content-type", "text/plain")
	} else {
		w.Header().Set("content-type", "application/json")
	}
	w.WriteHeader(want.Response.Status)
	_, _ = w.Write([]byte(want.Response.Body))
}

func parityEnvironment(t *testing.T, server *httptest.Server) {
	t.Helper()
	old := http.DefaultClient
	http.DefaultClient = server.Client()
	t.Cleanup(func() { http.DefaultClient = old })
	t.Setenv("SIYS_CONFIG_DIR", filepath.Join(t.TempDir(), "config"))
	t.Setenv("SIYS_CACHE_DIR", filepath.Join(t.TempDir(), "cache"))
	t.Setenv("SIYS_AUDIT_DIR", filepath.Join(t.TempDir(), "audit"))
	t.Setenv("SIYS_API_URL", server.URL+"/api")
	t.Setenv("SIYS_LOGIN_URL", server.URL+"/login")
	for _, name := range []string{"SIYS_EMAIL", "SIYS_PASSWORD", "SIYS_CACHE_PROFILE", "SIYS_BASE_URL", "SIYS_HTTP_TIMEOUT_MS"} {
		t.Setenv(name, "")
	}
	t.Setenv("SIYS_TOKEN", "header.payload.signature")
	fixed := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	previous := application.Clock
	application.Clock = func() time.Time { return fixed }
	t.Cleanup(func() { application.Clock = previous })
}

// normalizeDir cambia la carpeta temporal por los marcadores del fixture, en su forma JSON
// (barras escapadas) y en su forma de texto.
func normalizeDir(text, dir string) string {
	escaped, _ := json.Marshal(dir)
	return strings.ReplaceAll(strings.ReplaceAll(text, string(escaped[1:len(escaped)-1]), "{{DIRJSON}}"), dir, "{{DIR}}")
}

func collectAudits(t *testing.T, dir string, normalize func(string) string) map[string]string {
	t.Helper()
	found := map[string]string{}
	err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !strings.HasSuffix(path, ".json") {
			return err
		}
		relative, _ := filepath.Rel(dir, path)
		if !strings.ContainsRune(relative, filepath.Separator) { // draft.json, contract.json y other-draft.json
			return nil
		}
		raw, err := os.ReadFile(path)
		found[filepath.ToSlash(relative)] = normalize(string(raw))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestOrderApplyReviewMatchesTypeScriptFixtures(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("los fixtures se generaron en Windows (rutas con barra invertida)")
	}
	entries, err := os.ReadDir(filepath.Join("testdata", "apply-review"))
	if err != nil {
		t.Fatal(err)
	}
	replay := &replayServer{}
	server := httptest.NewUnstartedServer(replay)
	server.TLS = &tls.Config{}
	server.StartTLS()
	t.Cleanup(server.Close)
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		t.Run(name, func(t *testing.T) {
			parityEnvironment(t, server)
			base := filepath.Join("testdata", "apply-review", name)
			var scenario parityScenario
			raw, err := os.ReadFile(filepath.Join(base, "scenario.json"))
			if err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(raw, &scenario); err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			// Un borrador con `{{DIRJSON}}` apunta a una imagen de la carpeta de la ejecución
			// (evidence.jpg): su ruta, y por tanto su SHA-256, dependen de la carpeta temporal, así
			// que el SHA-256 del borrador se normaliza como {{REVIEWSHA}}.
			reviewSHA := ""
			for _, file := range []string{"draft.json", "contract.json", "other-draft.json", "evidence.jpg"} {
				data, err := os.ReadFile(filepath.Join(base, file))
				if err != nil {
					continue
				}
				if file == "draft.json" && strings.Contains(string(data), "{{DIRJSON}}") {
					escaped, _ := json.Marshal(dir)
					data = []byte(strings.ReplaceAll(string(data), "{{DIRJSON}}", string(escaped[1:len(escaped)-1])))
					sum := sha256.Sum256(data)
					reviewSHA = hex.EncodeToString(sum[:])
				}
				if err := os.WriteFile(filepath.Join(dir, file), data, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			normalize := func(text string) string {
				text = normalizeDir(text, dir)
				if reviewSHA != "" {
					text = strings.ReplaceAll(text, reviewSHA, "{{REVIEWSHA}}")
				}
				return text
			}
			for index, want := range scenario.Runs {
				replay.load(want.Exchanges)
				draft := "draft.json"
				if want.UseOtherDraft {
					draft = "other-draft.json"
				} else if want.DraftName != nil {
					draft = *want.DraftName
				}
				args := []string{"order", "apply-review", filepath.Join(dir, draft)}
				if !want.NoContract {
					args = append(args, "--contract", filepath.Join(dir, "contract.json"))
				}
				for _, arg := range want.Args {
					if strings.Contains(arg, "{{DIR}}") {
						arg = filepath.Clean(filepath.FromSlash(strings.ReplaceAll(arg, "{{DIR}}", filepath.ToSlash(dir))))
					}
					args = append(args, arg)
				}
				stdout, stderr, code := run(t, args...)
				label := fmt.Sprintf("ejecución %d", index+1)
				if code != want.ExitCode {
					t.Errorf("%s: código de salida %d, esperado %d\nstderr: %s", label, code, want.ExitCode, stderr)
				}
				if got := normalize(stdout); got != want.Stdout {
					t.Errorf("%s: stdout\n obtenido  %q\n esperado  %q", label, got, want.Stdout)
				}
				if got := normalize(stderr); got != want.Stderr {
					t.Errorf("%s: stderr\n obtenido  %q\n esperado  %q", label, got, want.Stderr)
				}
				if got := collectAudits(t, dir, normalize); !sameAudits(got, want.Audits) {
					t.Errorf("%s: auditorías distintas\n%s", label, describeAuditDiff(got, want.Audits))
				}
				replay.mu.Lock()
				problems, consumed := append([]string(nil), replay.problems...), replay.next
				replay.mu.Unlock()
				if len(problems) > 0 {
					t.Errorf("%s: %s", label, strings.Join(problems, "\n"))
				}
				if consumed != len(want.Exchanges) {
					t.Errorf("%s: %d peticiones HTTP, esperadas %d", label, consumed, len(want.Exchanges))
				}
			}
		})
	}
}

func sameAudits(got, want map[string]string) bool {
	if len(got) != len(want) {
		return false
	}
	for name, text := range want {
		if got[name] != text {
			return false
		}
	}
	return true
}

func describeAuditDiff(got, want map[string]string) string {
	var out []string
	names := map[string]bool{}
	for name := range got {
		names[name] = true
	}
	for name := range want {
		names[name] = true
	}
	var sorted []string
	for name := range names {
		sorted = append(sorted, name)
	}
	sort.Strings(sorted)
	for _, name := range sorted {
		g, gOK := got[name]
		w, wOK := want[name]
		switch {
		case !gOK:
			out = append(out, "falta "+name)
		case !wOK:
			out = append(out, "sobra "+name)
		case g != w:
			out = append(out, fmt.Sprintf("%s distinto:\n--- obtenido\n%s\n--- esperado\n%s", name, g, w))
		}
	}
	return strings.Join(out, "\n")
}
