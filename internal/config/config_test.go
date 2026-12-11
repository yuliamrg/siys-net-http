package config

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
)

func env(m map[string]string) Env { return func(k string) string { return m[k] } }

func wantUsage(t *testing.T, err error, code, msg string) {
	t.Helper()
	e, ok := err.(*clierr.Error)
	if !ok || e.Category != clierr.Usage || (code != "" && e.Code != code) || (msg != "" && e.Message != msg) {
		t.Fatalf("error inesperado: %#v", err)
	}
}

func TestLoadDefaults(t *testing.T) {
	c, err := Load(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if c.BaseURL != "https://app.siys.net" || c.APIURL != "https://api.siys.net/api" || c.LoginURL != "https://api.siys.net/login" || c.HTTPTimeout != 30*time.Second {
		t.Fatalf("%+v", c)
	}
}

func TestLoadNormalizesTrailingSlash(t *testing.T) {
	c, err := Load(env(map[string]string{"SIYS_BASE_URL": "https://app.siys.net/", "SIYS_API_URL": "https://API.siys.net/api/", "SIYS_LOGIN_URL": "https://api.siys.net:443/login"}))
	if err != nil {
		t.Fatal(err)
	}
	if c.BaseURL != "https://app.siys.net" || c.APIURL != "https://api.siys.net/api" || c.LoginURL != "https://api.siys.net/login" {
		t.Fatalf("%+v", c)
	}
}

func TestURLValidation(t *testing.T) {
	cases := []struct{ name, value, msg string }{
		{"SIYS_BASE_URL", "no-es-url", "SIYS_BASE_URL debe ser una URL absoluta HTTPS."},
		{"SIYS_BASE_URL", "http://app.siys.net", "SIYS_BASE_URL debe ser una URL HTTPS sin credenciales embebidas."},
		{"SIYS_API_URL", "https://u:p@api.siys.net/api", "SIYS_API_URL debe ser una URL HTTPS sin credenciales embebidas."},
		{"SIYS_LOGIN_URL", "https://api.siys.net/login?x=1", "SIYS_LOGIN_URL no debe contener query ni fragmento."},
		{"SIYS_API_URL", "https://api.siys.net/api#f", "SIYS_API_URL no debe contener query ni fragmento."},
		{"SIYS_API_URL", "https://otro.siys.net/api", "SIYS_API_URL y SIYS_LOGIN_URL deben usar el mismo origen HTTPS."},
	}
	for _, tc := range cases {
		_, err := Load(env(map[string]string{tc.name: tc.value}))
		wantUsage(t, err, "", tc.msg)
	}
}

func TestTimeout(t *testing.T) {
	c, err := Load(env(map[string]string{"SIYS_HTTP_TIMEOUT_MS": "1000"}))
	if err != nil || c.HTTPTimeout != time.Second {
		t.Fatalf("%v %+v", err, c)
	}
	for _, bad := range []string{"999", "300001", "abc", "1500.5"} {
		_, err := Load(env(map[string]string{"SIYS_HTTP_TIMEOUT_MS": bad}))
		wantUsage(t, err, "", "SIYS_HTTP_TIMEOUT_MS debe ser un entero entre 1000 y 300000 milisegundos.")
	}
}

func TestCacheDatabasePathPinned(t *testing.T) {
	root := t.TempDir()
	got, err := CacheDatabasePath(env(map[string]string{"SIYS_CACHE_DIR": root}), "https://api.siys.net/api")
	if err != nil {
		t.Fatal(err)
	}
	// sha256("https://api.siys.net/api")[:16], fijado para detectar derivas respecto de TypeScript.
	want := filepath.Join(root, "SIYS", "cache", "default-"+pinnedHash+".sqlite3")
	if got != want {
		t.Fatalf("got %s want %s", got, want)
	}
}

const pinnedHash = "86f4175d359f0caf"

func TestCacheDatabasePathRootsAndProfile(t *testing.T) {
	local, xdg := t.TempDir(), t.TempDir()
	api := "https://api.siys.net/api"
	p, _ := CacheDatabasePath(env(map[string]string{"LOCALAPPDATA": local, "XDG_CACHE_HOME": xdg, "SIYS_CACHE_PROFILE": " Prueba_1 "}), api)
	if !strings.HasPrefix(p, filepath.Join(local, "SIYS", "cache", "prueba_1-")) {
		t.Fatal(p)
	}
	p, _ = CacheDatabasePath(env(map[string]string{"XDG_CACHE_HOME": xdg}), api)
	if !strings.HasPrefix(p, filepath.Join(xdg, "SIYS", "cache", "default-")) {
		t.Fatal(p)
	}
	rel, _ := CacheDatabasePath(env(map[string]string{"SIYS_CACHE_DIR": "rel"}), api)
	if !filepath.IsAbs(rel) {
		t.Fatal(rel)
	}
	other, _ := CacheDatabasePath(env(map[string]string{"SIYS_CACHE_DIR": local}), "https://otro.example/api")
	same, _ := CacheDatabasePath(env(map[string]string{"SIYS_CACHE_DIR": local}), api)
	if other == same {
		t.Fatal("el hash debe depender de la URL de la API")
	}
	home, err := CacheDatabasePath(env(nil), api)
	if err != nil || !strings.Contains(home, filepath.Join("SIYS", "cache")) {
		t.Fatalf("%v %s", err, home)
	}
}

func TestCacheProfileInvalid(t *testing.T) {
	for _, bad := range []string{"-x", "a b", "a/b", strings.Repeat("a", 49)} {
		_, err := CacheDatabasePath(env(map[string]string{"SIYS_CACHE_DIR": t.TempDir(), "SIYS_CACHE_PROFILE": bad}), "https://api.siys.net/api")
		wantUsage(t, err, "cache.profile.invalid", "")
	}
	if _, err := CacheProfile(env(map[string]string{"SIYS_CACHE_PROFILE": strings.Repeat("a", 48)})); err != nil {
		t.Fatal(err)
	}
}

func TestOneDrive(t *testing.T) {
	_, err := OneDriveRoot(env(nil))
	wantUsage(t, err, "onedrive.missing", "")
	r, err := OneDriveRoot(env(map[string]string{"OneDrive": "/p", "OneDriveCommercial": "/c"}))
	if err != nil || r != "/c" {
		t.Fatalf("%v %s", err, r)
	}
	dir, err := OrdersLibraryDir(env(map[string]string{"OneDrive": "/p"}))
	if err != nil || dir != filepath.Join("/p", "ordenes-siys") {
		t.Fatalf("%v %s", err, dir)
	}
}

func TestAuditDir(t *testing.T) {
	override := filepath.Join(t.TempDir(), "auditorias")
	got, err := AuditDir(env(map[string]string{"SIYS_AUDIT_DIR": override, "LOCALAPPDATA": "C:/ignorado"}))
	if err != nil || got != override {
		t.Fatalf("%q %v", got, err)
	}
	local := filepath.Join(t.TempDir(), "Local")
	got, err = AuditDir(env(map[string]string{"LOCALAPPDATA": local}))
	if err != nil || got != filepath.Join(local, "SIYS", "audit") {
		t.Fatalf("%q %v", got, err)
	}
	xdg := filepath.Join(t.TempDir(), "xdg")
	got, err = AuditDir(env(map[string]string{"XDG_CACHE_HOME": xdg}))
	if err != nil || got != filepath.Join(xdg, "SIYS", "audit") {
		t.Fatalf("%q %v", got, err)
	}
}
