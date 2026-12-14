package siysapi

import (
	"context"
	"io"
	"net/http"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/session"
)

func TestSendWithTimeoutUsesItsOwnLimitAndReturnsTheBody(t *testing.T) {
	var calls atomic.Int32
	release := make(chan struct{})
	client, _ := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = io.Copy(io.Discard, r.Body)
		if r.URL.Path == "/api/slow" {
			select {
			case <-release:
			case <-r.Context().Done():
			}
			return
		}
		_, _ = w.Write([]byte(`{"_id":"abc"}`))
	})
	t.Cleanup(func() { close(release) })
	client.Config.HTTPTimeout = time.Minute
	receipt, err := client.SendWithTimeout(context.Background(), "POST", "order", map[string]any{}, time.Second)
	if err != nil || receipt.Status != 200 || receipt.Body != `{"_id":"abc"}` {
		t.Fatalf("%+v %v", receipt, err)
	}
	_, err = client.SendWithTimeout(context.Background(), "POST", "slow", map[string]any{}, 50*time.Millisecond)
	if typed := clierr.As(err); typed.Code != "timeout" || calls.Load() != 2 {
		t.Fatalf("%v, %d llamadas", err, calls.Load())
	}
}

func TestSendJSONTextSendsTheExactBodyAndKeepsTheQueryInTheErrorOperation(t *testing.T) {
	var path, body string
	failing := false
	client, rec := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		path, body = r.URL.RequestURI(), string(raw)
		if failing {
			http.Error(w, "no", http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`ok`))
	})
	text := `{"visible":false,"nota":"a<b>&c"}`
	receipt, err := client.SendJSONText(context.Background(), "PUT", "/maintenance/m?field=visible", &text, time.Second)
	if err != nil || receipt.Body != "ok" || path != "/api/maintenance/m?field=visible" || body != text {
		t.Fatalf("%+v %v %q %q", receipt, err, path, body)
	}
	if _, err = client.SendJSONText(context.Background(), "PATCH", "maintenance/m/toggle", nil, time.Second); err != nil || body != "" {
		t.Fatalf("sin cuerpo: %v %q", err, body)
	}
	failing = true
	_, err = client.SendJSONText(context.Background(), "PUT", "/maintenance/m?field=visible", &text, time.Second)
	if typed := clierr.As(err); typed.Operation != "PUT /maintenance/m?field=visible" || typed.HTTPStatus != 400 {
		t.Fatalf("%+v", typed)
	}
	if _, err = client.SendJSONText(context.Background(), "GET", "/x", nil, time.Second); clierr.As(err).Code != "send.method" {
		t.Fatalf("%v", err)
	}
	if len(rec.saved) != 0 {
		t.Fatalf("las mutaciones no se archivan: %v", rec.saved)
	}
}

func TestEnsureTokenResolvesTheSessionWithoutSendingAnything(t *testing.T) {
	var requests atomic.Int32
	client, _ := newClient(t, func(http.ResponseWriter, *http.Request) { requests.Add(1) })
	if err := client.EnsureToken(); err != nil || requests.Load() != 0 {
		t.Fatalf("%v, %d peticiones", err, requests.Load())
	}
	empty := func(string) string { return "" }
	client.Env = empty
	client.Session = &session.Store{Path: filepath.Join(t.TempDir(), "session.json"), Env: empty}
	client.token = ""
	client.NoAutoLogin = true
	if err := client.EnsureToken(); clierr.As(err).Category != clierr.Auth || requests.Load() != 0 {
		t.Fatalf("sin sesión y sin auto-login: %v", err)
	}
}
