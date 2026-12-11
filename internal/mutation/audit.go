package mutation

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/security"
)

func formatTime(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

var unsafeName = regexp.MustCompile(`[^a-zA-Z0-9_-]+`)

// AuditFileName es el nombre por defecto: equipment-<operación>-<timestamp>.json.
func AuditFileName(operation string, at time.Time) string {
	return fmt.Sprintf("%s-%s.json", unsafeName.ReplaceAllString(operation, "-"), at.UTC().Format("20060102T150405.000Z"))
}

// EncodeAudit serializa el resultado redactado (sin token, claves ni URLs firmadas).
func EncodeAudit(res Result) ([]byte, error) {
	safe, err := security.RedactJSON(res)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(safe); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// writeAudit guarda la auditoría en output o, si está vacío, en AuditDir con nombre único.
func (e Engine) writeAudit(res Result, output string) (string, error) {
	data, err := EncodeAudit(res)
	if err != nil {
		return "", clierr.New(clierr.Internal, "audit.encode", "No fue posible codificar la auditoría.")
	}
	fail := func(cause error) (string, error) {
		typed := clierr.New(clierr.IO, "audit.write_failed", "No fue posible escribir la auditoría de la operación.")
		typed.Err = cause
		return "", typed
	}
	if output != "" {
		abs, err := filepath.Abs(output)
		if err != nil {
			return fail(err)
		}
		if err := os.MkdirAll(filepath.Dir(abs), 0o700); err != nil {
			return fail(err)
		}
		if err := os.WriteFile(abs, data, 0o600); err != nil {
			return fail(err)
		}
		return abs, nil
	}
	if e.AuditDir == "" {
		return fail(errors.New("carpeta de auditoría no configurada"))
	}
	if err := os.MkdirAll(e.AuditDir, 0o700); err != nil {
		return fail(err)
	}
	base := AuditFileName(res.Operation, e.now())
	ext := filepath.Ext(base)
	stem := base[:len(base)-len(ext)]
	for n := 0; n < 100; n++ {
		name := base
		if n > 0 {
			name = fmt.Sprintf("%s-%d%s", stem, n+1, ext)
		}
		path := filepath.Join(e.AuditDir, name)
		file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return fail(err)
		}
		_, werr := file.Write(data)
		cerr := file.Close()
		if werr != nil || cerr != nil {
			return fail(errors.Join(werr, cerr))
		}
		return path, nil
	}
	return fail(errors.New("no hay un nombre de auditoría libre"))
}
