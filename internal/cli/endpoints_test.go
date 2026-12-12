package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEndpointsFileChangesTheScopeAndAddsEndpoints(t *testing.T) {
	c := newCatalogSIYS(t)
	dir := t.TempDir()
	c.json(t, "download", "-m", "users", "-f", "json", "--out-dir", dir)
	c.json(t, "download", "-m", "users", "-f", "json", "--out-dir", dir)
	if c.Count("GET /api/user") != 1 {
		t.Fatal("la segunda corrida usa la caché")
	}
	// Un endpoints.json cambia la revisión: el snapshot anterior ya no coincide.
	file := filepath.Join(c.configDir, "endpoints.json")
	if err := os.WriteFile(file, []byte(`[{"module":"users","method":"GET","path":"/user"},{"module":"users","method":"GET","path":"/cotizacion"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	item := results(t, c.json(t, "download", "-m", "users", "-f", "json", "--out-dir", dir))[0]
	if item["source"] != "siys" || item["records"] != 4.0 || item["pagesFetched"] != 2.0 {
		t.Fatalf("%v", item)
	}
	raw, _ := os.ReadFile(item["output"].(string))
	if !strings.Contains(string(raw), `"_endpoint": "/cotizacion"`) || !strings.Contains(string(raw), `"_endpoint": "/user"`) {
		t.Fatalf("%.200q", raw)
	}
	if err := os.WriteFile(file, []byte(`[{"module":"users","method":"POST","path":"/user"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	payload := c.fail(t, 2, "invalid_input", "download", "-m", "users", "-f", "json", "--out-dir", dir, "--refresh")
	if !strings.Contains(payload["message"].(string), "solo puede usar el método GET") {
		t.Fatalf("%v", payload)
	}
}
