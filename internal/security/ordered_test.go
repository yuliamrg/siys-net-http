package security

import (
	"strings"
	"testing"
)

func TestRedactedJSONKeepsFieldOrderRedactsAndIndents(t *testing.T) {
	type inner struct {
		Zeta  string `json:"zeta"`
		Alpha string `json:"alpha"`
	}
	value := struct {
		Second   string   `json:"second"`
		First    inner    `json:"first"`
		Password string   `json:"password"`
		List     []string `json:"list"`
		Empty    []string `json:"empty"`
		HTML     string   `json:"html"`
	}{"2", inner{"z", "a"}, "secreto", []string{"x"}, []string{}, "a<b>&c"}
	data, err := RedactedJSON(value)
	if err != nil {
		t.Fatal(err)
	}
	want := "{\n  \"second\": \"2\",\n  \"first\": {\n    \"zeta\": \"z\",\n    \"alpha\": \"a\"\n  },\n  \"password\": \"[REDACTED]\",\n  \"list\": [\n    \"x\"\n  ],\n  \"empty\": [],\n  \"html\": \"a<b>&c\"\n}\n"
	if string(data) != want {
		t.Fatalf("%q", data)
	}
	if strings.Contains(string(data), "secreto") {
		t.Fatal("secreto")
	}
}
