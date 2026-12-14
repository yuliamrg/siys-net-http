package images

import (
	"path/filepath"
	"testing"

	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

func TestPathnameAndExtname(t *testing.T) {
	cases := []struct{ url, pathname, ext string }{
		{cdnBase + "/orders/1/evidence.jpg", "/orders/1/evidence.jpg", ".jpg"},
		{cdnBase + "/orders/1/sin extension", "/orders/1/sin%20extension", ""},
		{cdnBase + "/orders/1/foto 1.PNG", "/orders/1/foto%201.PNG", ".PNG"},
		{cdnBase + "/orders/1/a?x=1.gif", "/orders/1/a", ""},
		{cdnBase + "/orders/1/.oculto", "/orders/1/.oculto", ""},
		{cdnBase + "/orders/1/año.jpg", "/orders/1/a%C3%B1o.jpg", ".jpg"},
		{cdnBase + "/orders/1/fin.", "/orders/1/fin.", "."},
	}
	for _, c := range cases {
		if got := urlPathname(c.url); got != c.pathname {
			t.Errorf("urlPathname(%q) = %q; se esperaba %q", c.url, got, c.pathname)
		}
		if got := extname(urlPathname(c.url)); got != c.ext {
			t.Errorf("extname(%q) = %q; se esperaba %q", c.url, got, c.ext)
		}
	}
}

func TestSafeNameAndDefaultOutputs(t *testing.T) {
	if got := safeName("a b/c:é.jpg"); got != "a_b_c_.jpg" {
		t.Fatalf("safeName = %q", got)
	}
	if got := len(safeName(string(make([]byte, 0)) + "xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx")); got != 120 {
		t.Fatalf("longitud = %d", got)
	}
	analysis, review := DefaultOutputs(filepath.Join("dir", "order-007403-2026.json"))
	if analysis != filepath.Join("private", "image-analysis", "analysis-order-007403-2026.json") ||
		review != filepath.Join("private", "image-analysis", "review-order-007403-2026.json") {
		t.Fatalf("salidas = %q, %q", analysis, review)
	}
}

func TestParseAnalysis(t *testing.T) {
	cases := []struct{ name, input, want string }{
		{"json directo", ` {"a":1} `, `{"a":1}`},
		{"bloque de código", "texto\n```json\n{\"a\":2}\n```", `{"a":2}`},
		{"bloque vacío no cae a llaves", "```json\n```{\"a\":3}", `{"raw":"` + "```json\\n```{\\\"a\\\":3}" + `"}`},
		{"llaves en texto", `resultado: {"a":4} fin`, `{"a":4}`},
		{"llaves inválidas", `x {no es json} y`, `{"raw":"x {no es json} y"}`},
		{"sin json", "nada", `{"raw":"nada"}`},
		{"vacío", "", `{"raw":""}`},
	}
	for _, c := range cases {
		if got := jsvalue.Stringify(parseAnalysis(c.input)); got != c.want {
			t.Errorf("%s: %s; se esperaba %s", c.name, got, c.want)
		}
	}
}

func TestGuideNameAndResponseText(t *testing.T) {
	for _, c := range []struct{ typ, name, want string }{
		{"Chiller", "x", "chiller.md"}, {"", "Manejadora 2", "fancoil.md"}, {"Fan Coil", "", "fancoil.md"},
		{"FanCoil", "", "fancoil.md"}, {"MiniSplit", "Sala", "minisplit.md"},
	} {
		if got := guideName(c.typ, c.name); got != c.want {
			t.Errorf("guideName(%q, %q) = %q", c.typ, c.name, got)
		}
	}
	for input, want := range map[string]string{
		`{"output_text":""}`: "",
		`{"output":[{"content":[{"type":"x"},{"text":"hola"}]}]}`: "hola",
		`{"output":{"content":{"text":"uno"}}}`:                   "uno",
		`[]`:                                                      "",
		`{"output_text":3,"output":[{"content":[{"text":"segundo"}]}]}`: "segundo",
	} {
		value, _ := jsvalue.Parse([]byte(input))
		if got := responseText(value); got != want {
			t.Errorf("responseText(%s) = %q; se esperaba %q", input, got, want)
		}
	}
}
