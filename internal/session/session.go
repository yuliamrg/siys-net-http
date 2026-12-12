// Package session guarda y lee el token de SIYS. El token nunca se imprime ni se registra.
package session

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
)

// Store administra session.json dentro de la carpeta de configuración.
type Store struct {
	// Path es la ruta de session.json.
	Path string
	// Env lee SIYS_TOKEN (que tiene prioridad sobre el archivo).
	Env func(string) string
}

type file struct {
	Token   string `json:"token"`
	SavedAt string `json:"savedAt"`
}

// Load devuelve SIYS_TOKEN o, si falta, el token de session.json.
func (s *Store) Load() (string, error) {
	if token := s.Env("SIYS_TOKEN"); token != "" {
		return token, nil
	}
	raw, err := os.ReadFile(s.Path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", clierr.New(clierr.IO, "session.unreadable", "No fue posible leer la sesión local.")
	}
	if err == nil {
		var f file
		if jsonErr := json.Unmarshal(raw, &f); jsonErr != nil {
			return "", clierr.New(clierr.IO, "session.invalid", "La sesión local no es JSON válido; ejecuta siys login.")
		}
		if f.Token != "" {
			return f.Token, nil
		}
	}
	return "", clierr.New(clierr.Auth, "session.missing", "No se encontro un token. Ejecuta siys login, define SIYS_TOKEN o configura SIYS_EMAIL y SIYS_PASSWORD.")
}

// Save escribe session.json con permisos restringidos (0600), creando la carpeta si falta.
func (s *Store) Save(token string, now time.Time) error {
	payload, err := json.MarshalIndent(file{Token: token, SavedAt: now.UTC().Format("2006-01-02T15:04:05.000Z")}, "", "  ")
	if err != nil {
		return clierr.New(clierr.Internal, "session.encode", "No fue posible codificar la sesión.")
	}
	dir := filepath.Dir(s.Path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return clierr.New(clierr.IO, "session.write", "No fue posible crear la carpeta de configuración.")
	}
	tmp, err := os.CreateTemp(dir, "session-*.tmp")
	if err != nil {
		return clierr.New(clierr.IO, "session.write", "No fue posible escribir la sesión local.")
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil && !errors.Is(err, fs.ErrPermission) {
		tmp.Close()
		return clierr.New(clierr.IO, "session.write", "No fue posible restringir los permisos de la sesión.")
	}
	if _, err := tmp.Write(append(payload, '\n')); err != nil {
		tmp.Close()
		return clierr.New(clierr.IO, "session.write", "No fue posible escribir la sesión local.")
	}
	if err := tmp.Close(); err != nil {
		return clierr.New(clierr.IO, "session.write", "No fue posible escribir la sesión local.")
	}
	if err := os.Rename(tmpName, s.Path); err != nil {
		return clierr.New(clierr.IO, "session.write", "No fue posible guardar la sesión local.")
	}
	return nil
}

// Expiration lee `exp` del JWT (tokenExpiration de src/auth.ts).
func Expiration(token string) (time.Time, bool) { return claimTime(token, "exp") }

// IssuedAt lee `iat` del JWT (tokenIssuedAt de src/auth.ts).
func IssuedAt(token string) (time.Time, bool) { return claimTime(token, "iat") }

func claimTime(token, claim string) (time.Time, bool) {
	parts := strings.Split(token, ".")
	if len(parts) < 2 {
		return time.Time{}, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return time.Time{}, false
	}
	var payload map[string]any
	if json.Unmarshal(raw, &payload) != nil {
		return time.Time{}, false
	}
	seconds, ok := payload[claim].(float64)
	if !ok || seconds == 0 || math.IsNaN(seconds) || math.IsInf(seconds, 0) {
		return time.Time{}, false
	}
	return time.UnixMilli(int64(seconds * 1000)).UTC(), true
}
