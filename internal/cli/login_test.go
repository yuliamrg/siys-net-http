package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoginSavesSessionFromDotEnv(t *testing.T) {
	f, configDir, _ := newFake(t)
	if err := os.MkdirAll(configDir, 0o700); err != nil {
		t.Fatal(err)
	}
	// Las credenciales salen del .env de la carpeta de configuración.
	if err := os.WriteFile(filepath.Join(configDir, ".env"), []byte("SIYS_EMAIL=tec@example.com\nSIYS_PASSWORD=\"secreto\" # nota\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	stdout, stderr, code := run(t, "login")
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	if strings.Contains(stdout, f.Valid) || strings.Contains(stderr, f.Valid) {
		t.Fatal("la salida no debe contener el token")
	}
	if !strings.Contains(stdout, "Login HTTP directo completado.") || !strings.Contains(stdout, filepath.Join(configDir, "session.json")) {
		t.Fatalf("stdout %q", stdout)
	}
	if got := readSessionToken(t, configDir); got != f.Valid {
		t.Fatal("session.json no tiene el token")
	}
}

func TestLoginJSON(t *testing.T) {
	f, configDir, _ := newFake(t)
	t.Setenv("SIYS_EMAIL", "tec@example.com")
	t.Setenv("SIYS_PASSWORD", "secreto")
	stdout, _, code := run(t, "login", "--json")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	if strings.Contains(stdout, f.Valid) {
		t.Fatal("el JSON no debe contener el token")
	}
	var payload struct {
		OK          bool    `json:"ok"`
		ExpiresAt   *string `json:"expiresAt"`
		SessionPath string  `json:"sessionPath"`
	}
	if err := json.Unmarshal([]byte(stdout), &payload); err != nil {
		t.Fatalf("%v: %q", err, stdout)
	}
	if !payload.OK || payload.ExpiresAt == nil || *payload.ExpiresAt != "2027-01-15T08:00:00Z" || payload.SessionPath != filepath.Join(configDir, "session.json") {
		t.Fatalf("%+v", payload)
	}
}

func TestLoginMissingCredentials(t *testing.T) {
	f, configDir, _ := newFake(t)
	_, stderr, code := run(t, "login", "--json")
	if code != 2 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(stderr), &payload); err != nil || payload["code"] != "login.credentials_missing" {
		t.Fatalf("stderr %q", stderr)
	}
	if f.Count("POST") != 0 {
		t.Fatal("sin credenciales no debe haber petición")
	}
	if _, err := os.Stat(configDir); !os.IsNotExist(err) {
		t.Fatal("la carpeta de configuración solo se crea al escribir")
	}
}

func TestLoginRejectedCredentials(t *testing.T) {
	_, configDir, _ := newFake(t)
	t.Setenv("SIYS_EMAIL", "tec@example.com")
	t.Setenv("SIYS_PASSWORD", "equivocada")
	if _, _, code := run(t, "login"); code != 3 {
		t.Fatalf("exit %d, want 3", code)
	}
	if _, err := os.Stat(filepath.Join(configDir, "session.json")); !os.IsNotExist(err) {
		t.Fatal("no debe guardar sesión")
	}
}
