// Package appdir resuelve la carpeta de configuración por usuario (D-12) y carga su
// `.env`. Ahí viven `.env`, `session.json` y `contracts\`. La carpeta solo se crea al escribir.
package appdir

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
)

// Env lee una variable de entorno (compatible con config.Env).
type Env = func(string) string

const (
	// EnvFileName es el archivo de variables dentro de la carpeta de configuración.
	EnvFileName = ".env"
	// EndpointsFileName es la definición opcional de endpoints (endpoints.json de TypeScript).
	EndpointsFileName = "endpoints.json"
	// SessionFileName es el archivo de sesión.
	SessionFileName = "session.json"
	// ContractsDirName es la carpeta de contratos de escritura.
	ContractsDirName = "contracts"
)

// Dir devuelve SIYS_CONFIG_DIR si existe; si no, %APPDATA%\SIYS (Windows) o
// os.UserConfigDir()/SIYS. No crea la carpeta.
func Dir(env Env) (string, error) {
	if configured := strings.TrimSpace(env("SIYS_CONFIG_DIR")); configured != "" {
		abs, err := filepath.Abs(configured)
		if err != nil {
			return "", clierr.New(clierr.IO, "config.dir.invalid", "SIYS_CONFIG_DIR no es una ruta válida.")
		}
		return abs, nil
	}
	if runtime.GOOS == "windows" {
		if appData := strings.TrimSpace(env("APPDATA")); appData != "" {
			return filepath.Join(appData, "SIYS"), nil
		}
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", clierr.New(clierr.IO, "config.dir.unavailable", "No fue posible determinar la carpeta de configuración del usuario; define SIYS_CONFIG_DIR.")
	}
	return filepath.Join(base, "SIYS"), nil
}

// EnvFilePath es la ruta del `.env` dentro de dir.
func EnvFilePath(dir string) string { return filepath.Join(dir, EnvFileName) }

// EndpointsPath es la ruta de endpoints.json dentro de dir.
func EndpointsPath(dir string) string { return filepath.Join(dir, EndpointsFileName) }

// SessionPath es la ruta de session.json dentro de dir.
func SessionPath(dir string) string { return filepath.Join(dir, SessionFileName) }

// Layer devuelve un Env donde las variables reales del proceso (no vacías) tienen
// prioridad sobre las del `.env`.
func Layer(base Env, dotenv map[string]string) Env {
	return func(name string) string {
		if value := base(name); value != "" {
			return value
		}
		return dotenv[name]
	}
}
