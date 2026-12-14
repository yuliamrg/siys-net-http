package images

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/httpclient"
)

// imageTimeout es IMAGE_TIMEOUT_MS de src/config.ts.
const imageTimeout = 60 * time.Second

// download baja una foto sin credenciales (el CDN es público), la guarda en target y devuelve
// su huella SHA-256 en hexadecimal.
func download(ctx context.Context, url, target string) (string, error) {
	response, err := httpclient.Do(ctx, httpclient.Request{
		Method:    "GET",
		URL:       url,
		Timeout:   imageTimeout,
		Operation: "descarga de evidencia visual",
		Binary:    true,
	})
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return "", clierr.Newf(clierr.IO, "local_io", "No fue posible crear la carpeta de %s.", target)
	}
	if err := os.WriteFile(target, response.Bytes, 0o644); err != nil {
		return "", clierr.Newf(clierr.IO, "local_io", "No fue posible escribir %s.", target)
	}
	sum := sha256.Sum256(response.Bytes)
	return hex.EncodeToString(sum[:]), nil
}
