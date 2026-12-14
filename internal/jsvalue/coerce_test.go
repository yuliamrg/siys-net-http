package jsvalue

import (
	"math"
	"testing"
)

func TestParseNumberMatchesJavaScript(t *testing.T) {
	// Valores obtenidos con Number(texto) en Node.
	cases := map[string]float64{
		"12": 12, " 12 ": 12, "1.5e1": 15, "-3": -3, "+4": 4, ".5": 0.5, "5.": 5, "0x10": 16, "0b11": 3, "0o17": 15,
		"": 0, "   ": 0, "Infinity": math.Inf(1), "-Infinity": math.Inf(-1),
	}
	for input, want := range cases {
		if got, ok := ParseNumber(input); !ok || got != want {
			t.Errorf("ParseNumber(%q) = %v, %v; se esperaba %v", input, got, ok, want)
		}
	}
	for _, input := range []string{"abc", "1,5", "1_000", "0x", "-0x10", "1e", "NaN", "inf", "1 2", "0xG"} {
		if got, ok := ParseNumber(input); ok {
			t.Errorf("ParseNumber(%q) = %v; debe ser NaN", input, got)
		}
	}
}

func TestToStringAndTruthy(t *testing.T) {
	parse := func(s string) *Value {
		v, err := Parse([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for input, want := range map[string]string{
		`7393`: "7393", `1e21`: "1e+21", `"x"`: "x", `null`: "null", `true`: "true", `[1,[2,3],null]`: "1,2,3,", `{}`: "[object Object]",
	} {
		if got := parse(input).ToString(); got != want {
			t.Errorf("String(%s) = %q; se esperaba %q", input, got, want)
		}
	}
	if (*Value)(nil).ToString() != "undefined" {
		t.Error("String(undefined)")
	}
	for input, want := range map[string]bool{`0`: false, `""`: false, `null`: false, `false`: false, `1`: true, `"0"`: true, `[]`: true, `{}`: true} {
		if got := parse(input).Truthy(); got != want {
			t.Errorf("Truthy(%s) = %v", input, got)
		}
	}
}

func TestBuildOmitsUndefinedAndOrdersIndexKeys(t *testing.T) {
	v := Build(E("b", NewNumber(1)), E("skip", nil), E("2", NewNumber(2)), E("a", NewNull()))
	if got := Stringify(v); got != `{"2":2,"b":1,"a":null}` {
		t.Fatalf("Build = %s", got)
	}
	if TrimSpace(string(rune(0xa0))+" x"+string(rune(0xfeff))) != "x" {
		t.Fatal("TrimSpace debe recortar como String.prototype.trim")
	}
}
