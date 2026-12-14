package ordercreate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/security"
	"github.com/yuliamrg/siys-net-http/internal/siysapi"
)

func encode(t *testing.T, value any) []byte {
	t.Helper()
	data, err := security.RedactedJSON(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// orderedKeys devuelve las claves de primer nivel de un objeto JSON en el orden del texto.
func orderedKeys(t *testing.T, data []byte) []string {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(data))
	if _, err := dec.Token(); err != nil {
		t.Fatal(err)
	}
	var keys []string
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			t.Fatal(err)
		}
		keys = append(keys, key.(string))
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			t.Fatal(err)
		}
	}
	return keys
}

// call es una petición que recibió el fake.
type call struct {
	Method, Path string
	Body         any
	Timeout      time.Duration
}

// fakeAPI sustituye a SIYS: get responde JSON por ruta y send atiende el POST.
type fakeAPI struct {
	mu    sync.Mutex
	calls []call
	get   func(path string) (string, error)
	send  func(method, path string, body any, timeout time.Duration) (siysapi.Receipt, error)
}

func (f *fakeAPI) GetJSON(_ context.Context, path string, target any) error {
	f.mu.Lock()
	f.calls = append(f.calls, call{Method: "GET", Path: path})
	f.mu.Unlock()
	text, err := f.get(path)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	return dec.Decode(target)
}

func (f *fakeAPI) SendWithTimeout(_ context.Context, method, path string, body any, timeout time.Duration) (siysapi.Receipt, error) {
	f.mu.Lock()
	f.calls = append(f.calls, call{Method: method, Path: path, Body: body, Timeout: timeout})
	f.mu.Unlock()
	if f.send == nil {
		return siysapi.Receipt{}, errors.New("POST inesperado")
	}
	return f.send(method, path, body, timeout)
}

func (f *fakeAPI) count(method string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if c.Method == method {
			n++
		}
	}
	return n
}

func (f *fakeAPI) countPath(substr string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if strings.Contains(c.Path, substr) {
			n++
		}
	}
	return n
}

func (f *fakeAPI) paths() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, len(f.calls))
	for i, c := range f.calls {
		out[i] = c.Path
	}
	return out
}

// catalogs son las respuestas JSON de cada catálogo; un valor vacío usa el de por defecto.
type catalogs struct {
	customer, subsidiary, orderType, equipment, user string
	available                                        func() bool
}

func (c catalogs) handler(detail func(path string) (string, bool)) func(string) (string, error) {
	pick := func(value, fallback string) string {
		if value != "" {
			return value
		}
		return fallback
	}
	return func(path string) (string, error) {
		switch {
		case path == "/customer":
			return pick(c.customer, `[{"_id":"customer-1","name":"Cliente Uno"}]`), nil
		case strings.HasPrefix(path, "/subsidiary?"):
			return pick(c.subsidiary, `[{"_id":"subsidiary-1","name":"Sede Uno"}]`), nil
		case path == "/order-type":
			return pick(c.orderType, `[{"_id":"type-1","name":"Correctivo"}]`), nil
		case strings.HasPrefix(path, "/equipment?"):
			return pick(c.equipment, `[{"_id":"equipment-1","name":"Aire Uno"}]`), nil
		case path == "/user":
			return pick(c.user, `[{"_id":"technician-1","name":"Tecnico Uno","itIsTechnical":true}]`), nil
		case strings.Contains(path, "/itAvailable?"):
			if c.available != nil && !c.available() {
				return `{"available":false}`, nil
			}
			return `{"available":true}`, nil
		}
		if detail != nil {
			if body, ok := detail(path); ok {
				return body, nil
			}
		}
		return "", errors.New("Ruta inesperada: " + path)
	}
}

const createdDetail = `{"doc":{"_id":"created-order-1","code":9999,"customer":"customer-1","subsidiary":"subsidiary-1","type":"type-1",` +
	`"material":"Herramientas manuales","observations":"Prueba de simulacion sin escritura.","equipments":["equipment-1"],"users":["technician-1"],` +
	`"dates":[{"start":"2026-08-03T13:00:00.000Z","end":"2026-08-03T14:00:00.000Z","user":"technician-1"}]}}`

func detailFor(id, body string) func(string) (string, bool) {
	return func(path string) (string, bool) {
		if path == "/order/"+id+"/detail?full=true" {
			return body, true
		}
		return "", false
	}
}

// newAPI arma un fake con los catálogos por defecto y, opcionalmente, un detalle de orden y
// un manejador del POST.
func newAPI(c catalogs, detail func(string) (string, bool), send func(string, string, any, time.Duration) (siysapi.Receipt, error)) *fakeAPI {
	return &fakeAPI{get: c.handler(detail), send: send}
}

func okPost(body string) func(string, string, any, time.Duration) (siysapi.Receipt, error) {
	return func(string, string, any, time.Duration) (siysapi.Receipt, error) {
		return siysapi.Receipt{Status: 200, Body: body}, nil
	}
}

func failPost(err error) func(string, string, any, time.Duration) (siysapi.Receipt, error) {
	return func(string, string, any, time.Duration) (siysapi.Receipt, error) { return siysapi.Receipt{}, err }
}

func httpErr(status int) error {
	e := clierr.Newf(clierr.Network, "http_error", "El servicio respondió HTTP %d durante POST /order.", status)
	e.HTTPStatus = status
	e.Operation = "POST /order"
	return e
}

// request escribe la solicitud base con los cambios indicados (nil quita el campo).
func request(t *testing.T, overrides map[string]any) string {
	t.Helper()
	value := map[string]any{
		"schemaVersion": "1.0", "status": "draft", "mode": "manual", "customerId": "customer-1", "subsidiaryId": "subsidiary-1",
		"orderTypeId": "type-1", "material": "Herramientas manuales", "observations": "Prueba de simulacion sin escritura.",
		"equipmentIds": []string{"equipment-1"},
		"schedule":     []map[string]any{{"startLocal": "2026-08-03T08:00:00", "endLocal": "2026-08-03T09:00:00", "technicianId": "technician-1"}},
		"timeZone":     "America/Bogota",
	}
	for key, override := range overrides {
		if override == nil {
			delete(value, key)
		} else {
			value[key] = override
		}
	}
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "request.json")
	if err := os.WriteFile(file, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

func nameOverrides() map[string]any {
	return map[string]any{
		"customerId": nil, "customerName": "COOPIDROGAS",
		"subsidiaryId": nil, "subsidiaryName": "cali",
		"orderTypeId": nil, "orderTypeName": "LLAMADA DE EMERGENCIA",
		"equipmentIds": nil, "equipmentNames": []string{"uma 3"},
		"schedule": []map[string]any{{"startLocal": "2026-08-03T08:00:00", "endLocal": "2026-08-03T09:00:00", "technicianName": "heiner sebastian"}},
	}
}

func nameCatalogs() catalogs {
	return catalogs{
		customer:   `{"docs":[{"_id":"customer-name-id","name":"Coopidrogás"}]}`,
		subsidiary: `[{"_id":"subsidiary-name-id","name":"CÁLI"}]`,
		orderType:  `[{"_id":"type-name-id","description":"Llamada de emergencia"}]`,
		equipment:  `[{"_id":"equipment-name-id","name":"UMA-3"}]`,
		user: `[{"_id":"nontechnical-name-id","name":"Heiner Sebastian","itIsTechnical":false},` +
			`{"_id":"technician-name-id","name":"Heíner   Sebastián","itIsTechnical":true}]`,
	}
}

func contractFile(t *testing.T, dir string, overrides map[string]any) string {
	t.Helper()
	value := map[string]any{"schemaVersion": "1.0", "enabled": true, "operation": map[string]any{"method": "POST", "path": "/order"}}
	for key, override := range overrides {
		value[key] = override
	}
	raw, _ := json.Marshal(value)
	file := filepath.Join(dir, "contract.json")
	if err := os.WriteFile(file, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

var fixedNow = time.Date(2026, 8, 2, 12, 0, 0, 0, time.UTC)

// confirmOptions arma Options de una ejecución confirmada en un temporal.
func confirmOptions(t *testing.T) (Options, *[]string) {
	t.Helper()
	dir := t.TempDir()
	progress := &[]string{}
	return Options{
		Confirm: true, ContractPath: contractFile(t, dir, nil), ReceiptDir: filepath.Join(dir, "receipts"),
		Now: func() time.Time { return fixedNow },
		OnProgress: func(a *Audit) error {
			*progress = append(*progress, a.Status)
			return nil
		},
	}, progress
}

func mustSimulate(t *testing.T, api API, file string) Simulation {
	t.Helper()
	outcome, err := Run(context.Background(), api, file, Options{Now: func() time.Time { return fixedNow }})
	if err != nil {
		t.Fatalf("la simulación falló: %v", err)
	}
	return *outcome.Simulation
}

func wantError(t *testing.T, err error, substrings ...string) *clierr.Error {
	t.Helper()
	if err == nil {
		t.Fatalf("se esperaba un error con %q", substrings)
	}
	typed := clierr.As(err)
	lower := strings.ToLower(typed.Message)
	for _, want := range substrings {
		if !strings.Contains(lower, strings.ToLower(want)) {
			t.Fatalf("el error %q no contiene %q", typed.Message, want)
		}
	}
	return typed
}
