package siysapi

import (
	"context"
	"io"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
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
