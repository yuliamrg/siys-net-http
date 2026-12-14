package jsonfile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

func TestParseRejectsBadEncodings(t *testing.T) {
	cases := []struct {
		name     string
		raw      []byte
		category clierr.Category
		fragment string
	}{
		{"BOM", append([]byte{0xEF, 0xBB, 0xBF}, '{', '}'), clierr.Usage, "no debe contener BOM"},
		{"UTF-8 inválido", []byte{'"', 0xFF, '"'}, clierr.Internal, "caracteres de reemplazo"},
		{"mojibake", []byte(`{"x":"Ã©"}`), clierr.Internal, "mojibake"},
		{"JSON roto", []byte(`{"x":`), clierr.Internal, "El archivo no es JSON válido"},
	}
	for _, c := range cases {
		_, err := Parse(c.raw, "El archivo")
		typed := clierr.As(err)
		if err == nil || typed.Category != c.category || !strings.Contains(typed.Message, c.fragment) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	if v, err := Parse([]byte(`{"ñ":"café"}`), "El archivo"); err != nil || v.Get("ñ").Str != "café" {
		t.Fatalf("UTF-8 válido: %v", err)
	}
}

func TestWriteAndReadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	value := jsvalue.Build(jsvalue.E("b", jsvalue.NewNumber(1.5)), jsvalue.E("a", jsvalue.NewArray()))
	for name, write := range map[string]func(string, *jsvalue.Value) error{"plain": Write, "atomic": WriteAtomic} {
		path := filepath.Join(dir, name, "nested", "out.json")
		if err := write(path, value); err != nil {
			t.Fatal(err)
		}
		raw, _ := os.ReadFile(path)
		if string(raw) != "{\n  \"b\": 1.5,\n  \"a\": []\n}\n" {
			t.Fatalf("%s: contenido %q", name, raw)
		}
		if _, err := Read(path, "El archivo"); err != nil {
			t.Fatal(err)
		}
	}
	_, err := Read(filepath.Join(dir, "falta.json"), "El archivo")
	if clierr.As(err).Category != clierr.IO {
		t.Fatalf("un archivo ausente es de categoría io: %v", err)
	}
	// Un archivo en lugar de carpeta destino es un error de disco, no un pánico.
	if err := Write(filepath.Join(dir, "plain", "nested", "out.json", "x.json"), value); clierr.As(err).Category != clierr.IO {
		t.Fatalf("err = %v", err)
	}
}
