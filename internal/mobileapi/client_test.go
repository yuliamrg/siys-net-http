package mobileapi

import (
	"encoding/base64"
	"testing"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
)

func TestBaseURL(t *testing.T) {
	cases := []struct {
		raw      string
		allow    bool
		base     string
		insecure bool
		code     string
		category clierr.Category
	}{
		{"https://movil.example.com/api/", false, "https://movil.example.com/api", false, "", ""},
		{"HTTP://143.198.236.253:3200/api", true, "HTTP://143.198.236.253:3200/api", true, "", ""},
		{"http://143.198.236.253:3200/api", false, "", true, "mobile.insecure_transport", clierr.Safety},
		{"ftp://x/api", true, "", false, "mobile.url.invalid", clierr.Usage},
		{"http://user:pass@x/api", true, "", false, "mobile.url.invalid", clierr.Usage},
		{"http:///api", true, "", false, "mobile.url.invalid", clierr.Usage},
	}
	for _, tc := range cases {
		base, insecure, err := BaseURL(tc.raw, tc.allow)
		if tc.code == "" {
			if err != nil || base != tc.base || insecure != tc.insecure {
				t.Errorf("%s: %q %v %v", tc.raw, base, insecure, err)
			}
			continue
		}
		typed := clierr.As(err)
		if err == nil || typed.Code != tc.code || typed.Category != tc.category {
			t.Errorf("%s: %v", tc.raw, err)
		}
	}
}

func TestTokenAndUserParsing(t *testing.T) {
	enc := base64.RawURLEncoding.EncodeToString
	token := enc([]byte(`{}`)) + "." + enc([]byte(`{"_id":"u1","name":"Ana"}`)) + ".sig"
	for _, body := range []string{`"` + token + `"`, token, `{"token":"` + token + `"}`, `{"data":"` + token + `"}`, "  " + token + "\n"} {
		if got := tokenFromResponse(body); got != token {
			t.Errorf("%q -> %q", body, got)
		}
	}
	if tokenFromResponse(`{"x":1}`) != "" || tokenFromResponse(`null`) != "" {
		t.Error("sin token")
	}
	user, ok := userFromToken(token)
	if !ok || user != (User{ID: "u1", Name: "Ana"}) {
		t.Errorf("%+v %v", user, ok)
	}
	for _, bad := range []string{"", "una-sola-parte", "a.%%%.c", "a." + enc([]byte(`{"name":"x"}`)) + ".c"} {
		if _, ok := userFromToken(bad); ok {
			t.Errorf("%q no debe resolver usuario", bad)
		}
	}
}
