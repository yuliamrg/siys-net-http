package siysapi

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/config"
	"github.com/yuliamrg/siys-net-http/internal/session"
)

type recorder struct{ saved []string }

func (r *recorder) SaveAPIRead(path string, _ []byte) error {
	r.saved = append(r.saved, path)
	return nil
}

func newClient(t *testing.T, handler http.HandlerFunc) (*Client, *recorder) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	rec := &recorder{}
	env := func(name string) string {
		if name == "SIYS_TOKEN" {
			return "token-de-prueba"
		}
		return ""
	}
	return &Client{
		Config:  config.Config{APIURL: server.URL + "/api", HTTPTimeout: 2 * time.Second},
		Env:     env,
		Session: &session.Store{Path: filepath.Join(t.TempDir(), "session.json"), Env: env},
		Archive: rec,
	}, rec
}

func TestSendSendsBearerAndJSONBodyWithoutArchiving(t *testing.T) {
	var method, path, auth, ctype, body string
	client, rec := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, auth, ctype = r.Method, r.URL.RequestURI(), r.Header.Get("authentication"), r.Header.Get("content-type")
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("no es json"))
	})
	receipt, err := client.Send(context.Background(), "PUT", "equipment/set-location", map[string]any{"location": nil, "equipment": "a<b>&c"})
	if err != nil {
		t.Fatal(err)
	}
	if receipt.Status != 201 || method != "PUT" || path != "/api/equipment/set-location" || auth != "Bearer token-de-prueba" || ctype != "application/json" {
		t.Fatalf("%d %s %s %s %s", receipt.Status, method, path, auth, ctype)
	}
	if body != `{"equipment":"a<b>&c","location":null}` {
		t.Fatalf("cuerpo %q", body)
	}
	if len(rec.saved) != 0 {
		t.Fatalf("las mutaciones no se archivan: %v", rec.saved)
	}
}

func TestSendWithoutBodyAndMethods(t *testing.T) {
	var got string
	client, _ := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		got = r.Method + " " + string(raw)
	})
	if _, err := client.Send(context.Background(), "DELETE", "/equipment/abc/down", nil); err != nil || got != "DELETE " {
		t.Fatalf("%q %v", got, err)
	}
	for _, method := range []string{"GET", "HEAD", "post", ""} {
		if _, err := client.Send(context.Background(), method, "x", nil); clierr.As(err).Code != "send.method" {
			t.Errorf("%q debe rechazarse: %v", method, err)
		}
	}
}

func TestSendNeverRetries(t *testing.T) {
	for _, status := range []int{401, 500, 503} {
		var calls atomic.Int32
		client, _ := newClient(t, func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			http.Error(w, "x", status)
		})
		// Con credenciales, una lectura reintentaría tras 401; una mutación jamás.
		client.Env = func(name string) string {
			return map[string]string{"SIYS_TOKEN": "t", "SIYS_EMAIL": "a@example.com", "SIYS_PASSWORD": "p"}[name]
		}
		_, err := client.Send(context.Background(), "POST", "equipment", map[string]any{"name": "x"})
		if err == nil || calls.Load() != 1 {
			t.Fatalf("status %d: %d llamadas, %v", status, calls.Load(), err)
		}
	}
}

func TestSendTimeoutIsTypedAndNotRetried(t *testing.T) {
	var calls atomic.Int32
	release := make(chan struct{})
	client, _ := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		select {
		case <-release:
		case <-r.Context().Done():
		}
	})
	t.Cleanup(func() { close(release) })
	client.Config.HTTPTimeout = 100 * time.Millisecond
	_, err := client.Send(context.Background(), "POST", "equipment", map[string]any{})
	if typed := clierr.As(err); typed.Code != "timeout" || calls.Load() != 1 {
		t.Fatalf("%v, %d llamadas", err, calls.Load())
	}
}

func TestSendDoesNotLeakTokenInErrors(t *testing.T) {
	client, _ := newClient(t, func(w http.ResponseWriter, r *http.Request) { http.Error(w, "token-de-prueba", 500) })
	_, err := client.Send(context.Background(), "POST", "equipment", map[string]any{})
	if err == nil || strings.Contains(err.Error(), "token-de-prueba") {
		t.Fatalf("%v", err)
	}
}
