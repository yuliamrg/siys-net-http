package security

import (
	"reflect"
	"testing"
)

func TestRedactSecretsRecursively(t *testing.T) {
	got := Redact(map[string]any{"email": "a@example.com", "password": "secret", "nested": map[string]any{"token": "jwt"}})
	want := map[string]any{"email": "a@example.com", "password": "[REDACTED]", "nested": map[string]any{"token": "[REDACTED]"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v", got)
	}
}

func TestRedactSignedURLStrings(t *testing.T) {
	if got := Redact("https://api.siys.net/api/file?name=test&X-Amz-Signature=signed-secret"); got != "[REDACTED]" {
		t.Fatalf("got %v", got)
	}
	plain := "https://api.siys.net/api/file?name=test"
	if got := Redact(plain); got != plain {
		t.Fatalf("got %v", got)
	}
}

func TestRedactNestedSlicesAndKeys(t *testing.T) {
	in := map[string]any{
		"items": []any{
			map[string]any{"apiKey": "k", "api_key": "k", "Authorization": "Bearer x", "ok": 1},
			"https://h/f?token=abc",
			[]any{map[string]any{"clave": "x", "sasToken": "y", "n": nil}},
		},
		"count": 3, "flag": true,
	}
	want := map[string]any{
		"items": []any{
			map[string]any{"apiKey": "[REDACTED]", "api_key": "[REDACTED]", "Authorization": "[REDACTED]", "ok": 1},
			"[REDACTED]",
			[]any{map[string]any{"clave": "[REDACTED]", "sasToken": "[REDACTED]", "n": nil}},
		},
		"count": 3, "flag": true,
	}
	if got := Redact(in); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v", got)
	}
	if in["items"].([]any)[1] != "https://h/f?token=abc" {
		t.Fatal("la entrada no debe mutarse")
	}
}

func TestRedactScalarsAndNil(t *testing.T) {
	if Redact(nil) != nil || Redact(7) != 7 {
		t.Fatal("escalares deben pasar intactos")
	}
}

func TestRedactJSONRedactsTypedValues(t *testing.T) {
	type row struct {
		Name  string `json:"name"`
		Token string `json:"token"`
		URL   string `json:"url"`
	}
	got, err := RedactJSON(map[string]any{"rows": []row{{Name: "a <b> & c", Token: "jwt", URL: "https://h/f?sig=1"}}})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"rows": []any{map[string]any{"name": "a <b> & c", "token": "[REDACTED]", "url": "[REDACTED]"}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v", got)
	}
}
