// Package config resuelve la configuración de la CLI desde variables de entorno,
// con las mismas validaciones y mensajes que la versión TypeScript (src/config.ts).
package config

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
)

// Env lee una variable de entorno; permite inyectar el entorno en pruebas.
type Env func(string) string

// OSEnv es el entorno real del proceso.
func OSEnv() Env { return os.Getenv }

const (
	defaultBaseURL  = "https://app.siys.net"
	defaultAPIURL   = "https://api.siys.net/api"
	defaultLoginURL = "https://api.siys.net/login"

	minTimeoutMS     = 1_000
	maxTimeoutMS     = 300_000
	defaultTimeoutMS = 30_000
)

// Config agrupa los valores resueltos del entorno.
type Config struct {
	BaseURL     string
	APIURL      string
	LoginURL    string
	HTTPTimeout time.Duration
}

// Load resuelve y valida la configuración usando env.
func Load(env Env) (Config, error) {
	baseURL, apiURL, loginURL, err := ValidateSiysURLs(
		valueOr(env, "SIYS_BASE_URL", defaultBaseURL),
		valueOr(env, "SIYS_API_URL", defaultAPIURL),
		valueOr(env, "SIYS_LOGIN_URL", defaultLoginURL),
	)
	if err != nil {
		return Config{}, err
	}
	timeout, err := timeoutFromEnv(env, "SIYS_HTTP_TIMEOUT_MS", defaultTimeoutMS)
	if err != nil {
		return Config{}, err
	}
	return Config{BaseURL: baseURL, APIURL: apiURL, LoginURL: loginURL, HTTPTimeout: timeout}, nil
}

// LoadFromOS es Load con el entorno del proceso.
func LoadFromOS() (Config, error) { return Load(OSEnv()) }

// valueOr replica `process.env.X ?? fallback`: solo una variable ausente usa el default.
func valueOr(env Env, name, fallback string) string {
	if value := env(name); value != "" {
		return value
	}
	return fallback
}

func timeoutFromEnv(env Env, name string, fallbackMS int) (time.Duration, error) {
	raw := env(name)
	if raw == "" {
		return time.Duration(fallbackMS) * time.Millisecond, nil
	}
	value, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil || value != math.Trunc(value) || value < minTimeoutMS || value > maxTimeoutMS {
		return 0, clierr.Newf(clierr.Usage, "config.timeout.invalid", "%s debe ser un entero entre 1000 y 300000 milisegundos.", name)
	}
	return time.Duration(value) * time.Millisecond, nil
}

type parsedURL struct {
	href   string
	origin string
}

func parseSiysURL(name, value string) (parsedURL, error) {
	u, err := url.Parse(value)
	if err != nil || u.Scheme == "" {
		return parsedURL{}, clierr.Newf(clierr.Usage, "config.url.invalid", "%s debe ser una URL absoluta HTTPS.", name)
	}
	if strings.ToLower(u.Scheme) != "https" || u.User != nil {
		return parsedURL{}, clierr.Newf(clierr.Usage, "config.url.invalid", "%s debe ser una URL HTTPS sin credenciales embebidas.", name)
	}
	if u.Host == "" {
		return parsedURL{}, clierr.Newf(clierr.Usage, "config.url.invalid", "%s debe ser una URL absoluta HTTPS.", name)
	}
	if u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return parsedURL{}, clierr.Newf(clierr.Usage, "config.url.invalid", "%s no debe contener query ni fragmento.", name)
	}
	host := strings.TrimSuffix(strings.ToLower(u.Host), ":443")
	path := u.EscapedPath()
	if path == "" {
		path = "/"
	}
	return parsedURL{href: "https://" + host + path, origin: "https://" + host}, nil
}

// ValidateSiysURLs valida las tres URLs y devuelve base y api sin barra final.
func ValidateSiysURLs(baseValue, apiValue, loginValue string) (baseURL, apiURL, loginURL string, err error) {
	entries := [3]struct{ name, value string }{
		{"SIYS_BASE_URL", baseValue}, {"SIYS_API_URL", apiValue}, {"SIYS_LOGIN_URL", loginValue},
	}
	var parsed [3]parsedURL
	for i, entry := range entries {
		if parsed[i], err = parseSiysURL(entry.name, entry.value); err != nil {
			return "", "", "", err
		}
	}
	if parsed[1].origin != parsed[2].origin {
		return "", "", "", clierr.New(clierr.Usage, "config.url.origin_mismatch", "SIYS_API_URL y SIYS_LOGIN_URL deben usar el mismo origen HTTPS.")
	}
	return strings.TrimSuffix(parsed[0].href, "/"), strings.TrimSuffix(parsed[1].href, "/"), parsed[2].href, nil
}

var cacheProfilePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,47}$`)

func cacheProfile(env Env) (string, error) {
	profile := "default"
	if raw := env("SIYS_CACHE_PROFILE"); raw != "" {
		profile = strings.TrimSpace(raw)
	}
	if !cacheProfilePattern.MatchString(profile) {
		return "", clierr.New(clierr.Usage, "cache.profile.invalid", "SIYS_CACHE_PROFILE debe usar letras, numeros, guion o guion bajo (1 a 48 caracteres).")
	}
	return strings.ToLower(profile), nil
}

// CacheProfile devuelve el perfil de caché en minúsculas.
func CacheProfile(env Env) (string, error) { return cacheProfile(env) }

func platformCacheHome() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", clierr.New(clierr.IO, "cache.home.unavailable", "No fue posible determinar el directorio del usuario para la caché.")
	}
	if runtime.GOOS == "windows" {
		return filepath.Join(home, "AppData", "Local"), nil
	}
	return filepath.Join(home, ".cache"), nil
}

// CacheDatabasePath devuelve <raíz>/SIYS/cache/<perfil>-<sha256(apiURL)[:16]>.sqlite3.
func CacheDatabasePath(env Env, apiURL string) (string, error) {
	profile, err := cacheProfile(env)
	if err != nil {
		return "", err
	}
	var root string
	if dir := strings.TrimSpace(env("SIYS_CACHE_DIR")); dir != "" {
		if root, err = filepath.Abs(dir); err != nil {
			return "", clierr.New(clierr.IO, "cache.dir.invalid", "SIYS_CACHE_DIR no es una ruta válida.")
		}
	} else if local := strings.TrimSpace(env("LOCALAPPDATA")); local != "" {
		root = local
	} else if xdg := strings.TrimSpace(env("XDG_CACHE_HOME")); xdg != "" {
		root = xdg
	} else if root, err = platformCacheHome(); err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(apiURL))
	name := fmt.Sprintf("%s-%s.sqlite3", profile, hex.EncodeToString(sum[:])[:16])
	return filepath.Join(root, "SIYS", "cache", name), nil
}

// AuditDir devuelve la carpeta de auditorías de escritura: SIYS_AUDIT_DIR o
// <raíz local>/SIYS/audit (%LOCALAPPDATA% en Windows). No la crea.
func AuditDir(env Env) (string, error) {
	if dir := strings.TrimSpace(env("SIYS_AUDIT_DIR")); dir != "" {
		abs, err := filepath.Abs(dir)
		if err != nil {
			return "", clierr.New(clierr.IO, "audit.dir.invalid", "SIYS_AUDIT_DIR no es una ruta válida.")
		}
		return abs, nil
	}
	var root string
	var err error
	if local := strings.TrimSpace(env("LOCALAPPDATA")); local != "" {
		root = local
	} else if xdg := strings.TrimSpace(env("XDG_CACHE_HOME")); xdg != "" {
		root = xdg
	} else if root, err = platformCacheHome(); err != nil {
		return "", err
	}
	return filepath.Join(root, "SIYS", "audit"), nil
}

// OneDriveRoot devuelve OneDriveCommercial o, si falta, OneDrive.
func OneDriveRoot(env Env) (string, error) {
	for _, name := range []string{"OneDriveCommercial", "OneDrive"} {
		if value := strings.TrimSpace(env(name)); value != "" {
			return value, nil
		}
	}
	return "", clierr.New(clierr.Usage, "onedrive.missing", "No se encontró la variable OneDriveCommercial ni OneDrive; configura la carpeta de OneDrive.")
}

// OrdersLibraryDir devuelve la biblioteca de órdenes dentro de OneDrive.
func OrdersLibraryDir(env Env) (string, error) {
	root, err := OneDriveRoot(env)
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "ordenes-siys"), nil
}
