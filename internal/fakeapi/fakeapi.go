// Package fakeapi es un lector de SIYS en memoria para las pruebas: sirve cuerpos JSON por ruta
// (incluida la consulta) y registra las lecturas. Nunca toca la red.
package fakeapi

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
)

// API implementa siysapi.Reader con respuestas fijas.
type API struct {
	mu     sync.Mutex
	routes map[string][]byte
	calls  []string
}

// New crea un lector sin rutas.
func New() *API { return &API{routes: map[string][]byte{}} }

// FromDir carga dir/routes.json: un objeto ruta → nombre de archivo del mismo directorio.
func FromDir(t *testing.T, dir string) *API {
	t.Helper()
	index, err := os.ReadFile(filepath.Join(dir, "routes.json"))
	if err != nil {
		t.Fatal(err)
	}
	var routes map[string]string
	if err := json.Unmarshal(index, &routes); err != nil {
		t.Fatal(err)
	}
	api := New()
	for path, file := range routes {
		body, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil {
			t.Fatal(err)
		}
		api.routes[path] = body
	}
	return api
}

// Set define la respuesta de una ruta.
func (a *API) Set(path, body string) *API {
	a.routes[path] = []byte(body)
	return a
}

// GetRaw sirve la ruta o responde 404 como lo haría SIYS.
func (a *API) GetRaw(_ context.Context, path string) ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.calls = append(a.calls, path)
	body, ok := a.routes[path]
	if !ok {
		e := clierr.Newf(clierr.Network, "http_error", "El servicio respondió HTTP 404 Not Found durante GET %s.", path)
		e.HTTPStatus = 404
		return nil, e
	}
	return body, nil
}

// Calls devuelve las rutas leídas, en orden de llegada.
func (a *API) Calls() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.calls...)
}
