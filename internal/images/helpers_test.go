package images

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

// testdataRoot es la ruta absoluta de testdata: workspace() cambia de directorio de trabajo.
var testdataRoot = func() string {
	abs, err := filepath.Abs("testdata")
	if err != nil {
		panic(err)
	}
	return abs
}()

func data(name string) string { return filepath.Join(testdataRoot, name) }

var fixedNow = time.Date(2026, 7, 15, 12, 0, 0, 0, time.UTC)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func reply(status int, statusText, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Status:     strconv.Itoa(status) + " " + statusText,
		Header:     http.Header{},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

// fakeWorld sustituye el cliente HTTP: el CDN y OpenAI se atienden en memoria y cualquier otra
// URL falla la prueba. Nada sale a la red.
type fakeWorld struct {
	t      *testing.T
	mu     sync.Mutex
	CDN    func(url string) *http.Response
	OpenAI func(body string) *http.Response
	Hits   []string          // URLs pedidas, en orden de llegada
	Bodies map[string]string // cuerpos enviados a OpenAI por actividad
	Auth   []string          // cabeceras authorization recibidas por OpenAI
}

func newWorld(t *testing.T) *fakeWorld {
	t.Helper()
	w := &fakeWorld{t: t, Bodies: map[string]string{}}
	w.CDN = func(url string) *http.Response {
		if strings.HasSuffix(url, "/dup.jpg") { // mismos bytes que ev1.jpg, como en el generador de los esperados
			url = "https://siys.sfo3.cdn.digitaloceanspaces.com/orders/1/ev1.jpg"
		}
		return reply(200, "OK", "imagen:"+url)
	}
	w.OpenAI = func(string) *http.Response { return reply(500, "Internal Server Error", "sin configurar") }
	previous := http.DefaultClient
	http.DefaultClient = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		w.mu.Lock()
		defer w.mu.Unlock()
		url := r.URL.String()
		if r.URL.Host == "siys.sfo3.cdn.digitaloceanspaces.com" {
			url = "https://" + r.URL.Host + r.URL.Path // sin codificar, como la cadena que TypeScript pasa a fetch
		}
		w.Hits = append(w.Hits, url)
		switch {
		case strings.HasPrefix(url, "https://siys.sfo3.cdn.digitaloceanspaces.com/"):
			if r.Header.Get("authorization") != "" {
				t.Errorf("la descarga de fotos no debe enviar credenciales")
			}
			return w.CDN(url), nil
		case url == "https://api.openai.com/v1/responses":
			raw, _ := io.ReadAll(r.Body)
			w.Auth = append(w.Auth, r.Header.Get("authorization"))
			body := string(raw)
			if parsed, err := jsvalue.Parse(raw); err == nil {
				content := parsed.Get("input").Arr[0].Get("content").Arr[0].Get("text").Str
				start := strings.Index(content, "Actividad actual: ") + len("Actividad actual: ")
				name := content[start:strings.Index(content, ".\nGuía")]
				w.Bodies[name] = body
			}
			return w.OpenAI(body), nil
		}
		t.Errorf("URL inesperada: %s", url)
		return reply(404, "Not Found", ""), nil
	})}
	t.Cleanup(func() { http.DefaultClient = previous })
	return w
}

func (w *fakeWorld) openAIHits() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	n := 0
	for _, url := range w.Hits {
		if strings.Contains(url, "openai.com") {
			n++
		}
	}
	return n
}

// workspace copia el snapshot de prueba a un directorio temporal y entra en él (las rutas de
// salida son relativas, como en la CLI).
func workspace(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	content, err := os.ReadFile(data("snapshot.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "snapshot.json"), content, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return cwd
}

func env(values map[string]string) func(string) string {
	return func(name string) string { return values[name] }
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func wantError(t *testing.T, err error, category clierr.Category, fragment string) {
	t.Helper()
	if err == nil {
		t.Fatalf("se esperaba un error que contenga %q", fragment)
	}
	typed := clierr.As(err)
	if typed.Category != category || !strings.Contains(typed.Message, fragment) {
		t.Fatalf("error = %s/%q; se esperaba %s con %q", typed.Category, typed.Message, category, fragment)
	}
}

// slashes deja las rutas como barras normales para comparar con los esperados de TypeScript,
// que se generaron en Windows.
func slashes(text string) string { return strings.ReplaceAll(text, `\\`, "/") }

// sameText falla indicando la primera línea que difiere.
func sameText(t *testing.T, name, got, want string) {
	t.Helper()
	if got == want {
		return
	}
	g, w := strings.Split(got, "\n"), strings.Split(want, "\n")
	for i := 0; i < len(g) || i < len(w); i++ {
		var gl, wl string
		if i < len(g) {
			gl = g[i]
		}
		if i < len(w) {
			wl = w[i]
		}
		if gl != wl {
			t.Fatalf("%s difiere en la línea %d:\n  obtenido: %s\n  esperado: %s", name, i+1, gl, wl)
		}
	}
}

// anonymize reemplaza la carpeta de trabajo por <CWD>, como el generador de los esperados.
func anonymize(text, cwd string) string {
	escaped := strings.ReplaceAll(cwd, `\`, `\\`)
	text = strings.ReplaceAll(text, escaped+`\\`, "<CWD>/")
	return strings.ReplaceAll(text, cwd+"/", "<CWD>/")
}
