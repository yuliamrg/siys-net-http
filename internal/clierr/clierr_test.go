package clierr

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"
)

func TestExitCodesMatchTypeScriptContract(t *testing.T) {
	cases := map[Category]int{Internal: 1, Usage: 2, Auth: 3, Network: 4, IO: 5, Safety: 6, Cancelled: 130}
	for category, want := range cases {
		if got := New(category, "x", "x").ExitCode(); got != want {
			t.Errorf("%s: exit code %d, want %d", category, got, want)
		}
	}
}

func TestAsKeepsTypedErrorThroughWrapping(t *testing.T) {
	base := &Error{Category: Network, Code: "timeout", HTTPStatus: 0, Retryable: true}
	wrapped := fmt.Errorf("contexto: %w", base)
	if got := As(wrapped); got != base {
		t.Fatalf("As perdió el error tipado: %#v", got)
	}
	if got := As(errors.New("plano")); got.Category != Internal || got.Code != "internal_error" {
		t.Fatalf("error plano mal clasificado: %#v", got)
	}
}

func TestPayloadUsesNullForMissingContext(t *testing.T) {
	raw, err := json.Marshal(New(Usage, "invalid_input", "mal").ToPayload())
	if err != nil {
		t.Fatal(err)
	}
	want := `{"code":"invalid_input","category":"usage","message":"mal","operation":null,"requestId":null,"retryable":false}`
	if string(raw) != want {
		t.Fatalf("payload %s, want %s", raw, want)
	}
}
