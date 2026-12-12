package equipment

import (
	"encoding/json"
	"testing"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
)

func TestValidateID(t *testing.T) {
	if err := ValidateID("ID", "5f0000000000000000000001"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "abc", "5f000000000000000000000g", "5f00000000000000000000011"} {
		err := ValidateID("ID", bad)
		if typed := clierr.As(err); typed.Category != clierr.Usage {
			t.Fatalf("%q: %v", bad, err)
		}
	}
}

func TestSubTypeNameResolvesFromType(t *testing.T) {
	item := map[string]any{
		"sub_type": "s2",
		"type":     map[string]any{"subtypes": []any{map[string]any{"_id": "s1", "name": "Uno"}, map[string]any{"_id": "s2", "name": "Dos"}}},
	}
	if got := SubTypeName(item); got != "Dos" {
		t.Fatalf("got %q", got)
	}
	if got := SubTypeName(map[string]any{"sub_type": map[string]any{"_id": "x", "name": "Poblado"}}); got != "Poblado" {
		t.Fatalf("got %q", got)
	}
}

func TestScalarAndLabels(t *testing.T) {
	if Scalar(json.Number("12")) != "12" || Scalar(nil) != "" || Scalar(map[string]any{}) != "" {
		t.Fatal("Scalar")
	}
	if StateLabel("4") != "Dado de baja" || StateLabel("9") != "9" {
		t.Fatal("StateLabel")
	}
}
