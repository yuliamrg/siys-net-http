// Package jsonfile lee y escribe archivos JSON locales con las mismas reglas que
// src/json-file.ts y src/utils.ts: UTF-8 sin BOM, sin caracteres de reemplazo ni mojibake, y
// salida con sangría de dos espacios y salto de línea final. Los fallos de disco son de
// categoría io.
package jsonfile

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

var mojibake = regexp.MustCompile("Ã[\u0080-¿]|Â[\u0080-¿]|â€|ðŸ")

// Read lee y valida un archivo JSON. label nombra el archivo en los mensajes («El snapshot»).
func Read(path, label string) (*jsvalue.Value, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, clierr.Newf(clierr.IO, "local_io", "No fue posible leer %s.", path)
	}
	return Parse(raw, label)
}

// Parse es parseJsonBytes: valida la codificación y decodifica el documento.
func Parse(raw []byte, label string) (*jsvalue.Value, error) {
	if len(raw) >= 3 && raw[0] == 0xEF && raw[1] == 0xBB && raw[2] == 0xBF {
		return nil, clierr.FromMessage(label + " no debe contener BOM; guárdalo como UTF-8 sin BOM.")
	}
	if !utf8.Valid(raw) || strings.ContainsRune(string(raw), '�') {
		return nil, clierr.FromMessage(label + " contiene caracteres de reemplazo; revisa su codificación UTF-8.")
	}
	if mojibake.Match(raw) {
		return nil, clierr.FromMessage(label + " parece contener texto mal decodificado (mojibake); corrige el archivo antes de continuar.")
	}
	value, err := jsvalue.Parse(raw)
	if err != nil {
		return nil, clierr.FromMessage(fmt.Sprintf("%s no es JSON válido: %v", label, err))
	}
	return value, nil
}

// Encode es JSON.stringify(value, null, 2) más un salto de línea.
func Encode(value *jsvalue.Value) []byte {
	return []byte(jsvalue.StringifyIndent(value, "  ") + "\n")
}

// Write crea la carpeta destino y escribe el documento.
func Write(path string, value *jsvalue.Value) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return clierr.Newf(clierr.IO, "local_io", "No fue posible crear la carpeta de %s.", path)
	}
	if err := os.WriteFile(path, Encode(value), 0o644); err != nil {
		return clierr.Newf(clierr.IO, "local_io", "No fue posible escribir %s.", path)
	}
	return nil
}

// WriteAtomic escribe en un temporal junto al destino y lo renombra, para que un lector
// nunca vea un archivo a medias.
func WriteAtomic(path string, value *jsvalue.Value) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return clierr.Newf(clierr.IO, "local_io", "No fue posible crear la carpeta de %s.", path)
	}
	temporary := fmt.Sprintf("%s.%d.%d.tmp", path, os.Getpid(), time.Now().UnixMilli())
	if err := os.WriteFile(temporary, Encode(value), 0o644); err != nil {
		os.Remove(temporary)
		return clierr.Newf(clierr.IO, "local_io", "No fue posible escribir %s.", path)
	}
	if err := os.Rename(temporary, path); err != nil {
		os.Remove(temporary)
		return clierr.Newf(clierr.IO, "local_io", "No fue posible escribir %s.", path)
	}
	return nil
}
