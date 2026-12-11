package equipment

import "testing"

func TestCatalogKeyIgnoresInternalSeparators(t *testing.T) {
	cases := [][2]string{{"R-410A", "R410A"}, {"Mini Split", "MiniSplit"}, {"Expansión Directa", "expansion directa"}}
	for _, c := range cases {
		if CatalogKey(c[0]) != CatalogKey(c[1]) {
			t.Errorf("%q y %q deberían coincidir en catálogo", c[0], c[1])
		}
	}
	if Fold("Mini-Split") == Fold("Mini Split") {
		t.Error("Fold debe seguir siendo estricto para nombres de equipos")
	}
}
