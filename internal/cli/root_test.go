package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/yuliamrg/siys-net-http/internal/version"
)

func TestVersionPrintsBareVersion(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := Execute([]string{"--version"}, &out, &errOut); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errOut.String())
	}
	if got := strings.TrimSpace(out.String()); got != version.Version {
		t.Fatalf("version %q, want %q", got, version.Version)
	}
}

func TestUnknownCommandIsUsageErrorWithJSONPayload(t *testing.T) {
	var out, errOut bytes.Buffer
	code := Execute([]string{"no-existe", "--json"}, &out, &errOut)
	if code != 2 {
		t.Fatalf("exit %d, want 2", code)
	}
	var payload map[string]any
	if err := json.Unmarshal(errOut.Bytes(), &payload); err != nil {
		t.Fatalf("stderr no es JSON: %q", errOut.String())
	}
	if payload["category"] != "usage" {
		t.Fatalf("category %v, want usage", payload["category"])
	}
}
