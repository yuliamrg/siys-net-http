package catalog

import "testing"

func TestNormalizeText(t *testing.T) {
	if got := NormalizeText("  ÁÉÍÓÚ Ñandú Çe  "); got != "aeiou nandu ce" {
		t.Fatalf("%q", got)
	}
	if got := NormalizeText("ábc"); got != "abc" {
		t.Fatalf("marcas combinantes: %q", got)
	}
}
