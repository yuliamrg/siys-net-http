package httpclient

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
)

func serve(t *testing.T, h http.HandlerFunc) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	return s
}

func TestDoSuccessAndRequestID(t *testing.T) {
	s := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.Header.Get("X-Test") != "1" {
			t.Errorf("petición inesperada: %s %v", r.Method, r.Header)
		}
		w.Header().Set("Request-Id", "c")
		w.Header().Set("X-Correlation-Id", "b")
		w.Header().Set("X-Request-Id", "a")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	resp, err := Do(context.Background(), Request{Method: "POST", URL: s.URL, Headers: map[string]string{"X-Test": "1"}, Body: "x", Timeout: time.Second, Operation: "op"})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status != 200 || resp.RequestID != "a" || resp.Text != `{"ok":true}` {
		t.Fatalf("%+v", resp)
	}
	var out struct{ OK bool }
	if err := ParseJSON(resp, "op", &out); err != nil || !out.OK {
		t.Fatalf("%v %+v", err, out)
	}
}

func TestRequestIDFallbackOrder(t *testing.T) {
	for _, tc := range []struct{ header, want string }{{"X-Correlation-Id", "corr"}, {"Request-Id", "rid"}} {
		s := serve(t, func(w http.ResponseWriter, r *http.Request) { w.Header().Set(tc.header, tc.want) })
		resp, err := Do(context.Background(), Request{URL: s.URL, Operation: "op"})
		if err != nil || resp.RequestID != tc.want {
			t.Fatalf("%s: %v %+v", tc.header, err, resp)
		}
	}
}

func TestBinaryResponse(t *testing.T) {
	s := serve(t, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte{1, 2, 3}) })
	resp, err := Do(context.Background(), Request{URL: s.URL, Operation: "op", Binary: true})
	if err != nil || resp.Text != "" || len(resp.Bytes) != 3 {
		t.Fatalf("%v %+v", err, resp)
	}
}

func TestStatusClassification(t *testing.T) {
	cases := []struct {
		status    int
		category  clierr.Category
		code      string
		retryable bool
	}{
		{401, clierr.Auth, "unauthorized", false},
		{403, clierr.Auth, "forbidden", false},
		{429, clierr.Network, "rate_limited", true},
		{500, clierr.Network, "http_error", true},
		{503, clierr.Network, "http_error", true},
		{404, clierr.Network, "http_error", false},
		{400, clierr.Network, "http_error", false},
	}
	for _, tc := range cases {
		s := serve(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Request-Id", "req-1")
			w.WriteHeader(tc.status)
		})
		_, err := Do(context.Background(), Request{URL: s.URL, Operation: "leer"})
		e, ok := err.(*clierr.Error)
		if !ok {
			t.Fatalf("%d: %v", tc.status, err)
		}
		if e.Category != tc.category || e.Code != tc.code || e.Retryable != tc.retryable || e.HTTPStatus != tc.status || e.RequestID != "req-1" || e.Operation != "leer" {
			t.Errorf("%d: %#v", tc.status, e)
		}
	}
}

func TestHTTPErrorMessages(t *testing.T) {
	s := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Request-Id", "r9")
		w.WriteHeader(404)
	})
	_, err := Do(context.Background(), Request{URL: s.URL, Operation: "leer"})
	if want := "El servicio respondió HTTP 404 Not Found durante leer. Solicitud: r9."; err.Error() != want {
		t.Fatalf("%q", err.Error())
	}
	s401 := serve(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(401) })
	_, err = Do(context.Background(), Request{URL: s401.URL, Operation: "leer"})
	if want := "SIYS rechazó la autenticación o autorización (HTTP 401)."; err.Error() != want {
		t.Fatalf("%q", err.Error())
	}
}

func TestTimeout(t *testing.T) {
	release := make(chan struct{})
	s := serve(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	})
	defer close(release)
	_, err := Do(context.Background(), Request{URL: s.URL, Timeout: 50 * time.Millisecond, Operation: "lento"})
	e, ok := err.(*clierr.Error)
	if !ok || e.Category != clierr.Network || e.Code != "timeout" || !e.Retryable {
		t.Fatalf("%#v", err)
	}
	if want := "Tiempo de espera agotado después de 50 ms durante lento."; e.Message != want {
		t.Fatalf("%q", e.Message)
	}
}

func TestParentCancellation(t *testing.T) {
	s := serve(t, func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)
	_, err := Do(ctx, Request{URL: s.URL, Timeout: 5 * time.Second, Operation: "op"})
	e, ok := err.(*clierr.Error)
	if !ok || e.Category != clierr.Cancelled || e.Code != "cancelled" || e.Retryable {
		t.Fatalf("%#v", err)
	}
}

func TestTransportError(t *testing.T) {
	s := httptest.NewServer(http.NotFoundHandler())
	url := s.URL
	s.Close()
	_, err := Do(context.Background(), Request{URL: url, Timeout: time.Second, Operation: "op"})
	e, ok := err.(*clierr.Error)
	if !ok || e.Category != clierr.Network || e.Code != "transport_error" || !e.Retryable || e.Err == nil {
		t.Fatalf("%#v", err)
	}
}

func TestParseJSONInvalid(t *testing.T) {
	err := ParseJSON(&Response{Text: "no json", RequestID: "r"}, "op", &struct{}{})
	e, ok := err.(*clierr.Error)
	if !ok || e.Category != clierr.Network || e.Code != "invalid_response" || e.Retryable || e.RequestID != "r" {
		t.Fatalf("%#v", err)
	}
}
