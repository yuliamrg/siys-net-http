package session

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func jwt(payload string) string {
	enc := base64.RawURLEncoding.EncodeToString
	return enc([]byte(`{"alg":"none"}`)) + "." + enc([]byte(payload)) + ".sig"
}

func TestSaveAndLoad(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nueva")
	store := &Store{Path: filepath.Join(dir, "session.json"), Env: func(string) string { return "" }}
	if _, err := store.Load(); err == nil {
		t.Fatal("sin sesión debe fallar")
	}
	if err := store.Save("tok.en.x", time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	got, err := store.Load()
	if err != nil || got != "tok.en.x" {
		t.Fatalf("Load = %q, %v", got, err)
	}
	raw, _ := os.ReadFile(store.Path)
	var f map[string]string
	if err := json.Unmarshal(raw, &f); err != nil || f["savedAt"] != "2026-01-02T03:04:05.000Z" {
		t.Fatalf("session.json = %s", raw)
	}
	if runtime.GOOS != "windows" {
		info, _ := os.Stat(store.Path)
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("permisos %v", info.Mode().Perm())
		}
	}
}

func TestEnvTokenWins(t *testing.T) {
	store := &Store{Path: filepath.Join(t.TempDir(), "session.json"), Env: func(k string) string {
		if k == "SIYS_TOKEN" {
			return "desde-env"
		}
		return ""
	}}
	if got, err := store.Load(); err != nil || got != "desde-env" {
		t.Fatalf("Load = %q, %v", got, err)
	}
}

func TestExpiration(t *testing.T) {
	exp, ok := Expiration(jwt(`{"exp":1800000000,"iat":1700000000}`))
	if !ok || exp.Unix() != 1800000000 {
		t.Fatalf("exp %v %v", exp, ok)
	}
	if iat, ok := IssuedAt(jwt(`{"iat":1700000000}`)); !ok || iat.Unix() != 1700000000 {
		t.Fatal("iat")
	}
	for _, bad := range []string{"", "a", "a.!!!.c", jwt(`{}`), jwt(`{"exp":0}`), jwt(`no-json`)} {
		if _, ok := Expiration(bad); ok {
			t.Fatalf("%q no debe tener expiración", bad)
		}
	}
}
