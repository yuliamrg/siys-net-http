package jsvalue

import "testing"

func TestFormatNumber(t *testing.T) {
	cases := map[float64]string{0: "0", 1: "1", -1.5: "-1.5", 1e21: "1e+21", 1e-7: "1e-7", 0.000001: "0.000001", 123456789012345680000: "123456789012345680000", 1.5e300: "1.5e+300", 100: "100", 0.1: "0.1", 12345678901234567890: "12345678901234567000"}
	for in, want := range cases {
		if got := FormatNumber(in); got != want {
			t.Errorf("FormatNumber(%v) = %s, want %s", in, got, want)
		}
	}
}

func TestStringifyIndentMatchesJavaScript(t *testing.T) {
	// JSON.stringify(JSON.parse(input), null, 2) en Node produce exactamente `want`.
	input := `{"b":1,"2":[],"a":{"x":[1,{"y":null}],"e":{}},"1":"é\n","t":true}`
	want := "{\n  \"1\": \"é\\n\",\n  \"2\": [],\n  \"b\": 1,\n  \"a\": {\n    \"x\": [\n      1,\n      {\n        \"y\": null\n      }\n    ],\n    \"e\": {}\n  },\n  \"t\": true\n}"
	v, err := Parse([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	if got := StringifyIndent(v, "  "); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	if got := Stringify(v); got != `{"1":"é\n","2":[],"b":1,"a":{"x":[1,{"y":null}],"e":{}},"t":true}` {
		t.Fatalf("compacto: %s", got)
	}
}

func TestSetAndSpreadKeepJavaScriptOrder(t *testing.T) {
	row, _ := Parse([]byte(`{"b":1,"7":2,"a":3}`))
	out := EmptyObject()
	out.Set("_id", NewString("x"))
	row.Spread(out)
	out.Set("b", NewNumber(9)) // conserva su posición
	if got := Stringify(out); got != `{"7":2,"_id":"x","b":9,"a":3}` {
		t.Fatal(got)
	}
}

func TestWalk(t *testing.T) {
	v, _ := Parse([]byte(`{"data":{"list":[{"n":1},{"n":2}]},"total":5}`))
	if got := v.Walk("data.list.1.n"); got == nil || got.Num != 2 {
		t.Fatalf("%v", got)
	}
	if v.Walk("data.x.y") != nil || v.Walk("total.x") != nil {
		t.Fatal("rutas inexistentes deben dar nil")
	}
	if v.Walk("") != v {
		t.Fatal("ruta vacía devuelve el valor")
	}
}
