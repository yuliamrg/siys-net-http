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

func TestSameValueIgnoresServerSubdocumentIDsAndNumericText(t *testing.T) {
	sent := []any{map[string]any{"width": 20.0, "height": 20.0, "thinkness": 1.0, "quantity": 2.0, "type": "Plisado"}}
	stored := []any{map[string]any{"_id": "6b1c1969b02db19c44856a60", "width": "20", "height": "20", "thinkness": "1", "quantity": 2.0, "type": "Plisado"}}
	if !SameValue(sent, stored) {
		t.Fatal("la lista guardada por SIYS (con _id y números como texto) debe considerarse igual")
	}
	changed := []any{map[string]any{"_id": "x", "width": "24", "height": "20", "thinkness": "1", "quantity": 2.0, "type": "Plisado"}}
	if SameValue(sent, changed) {
		t.Fatal("un cambio real de medida sí es diferencia")
	}
}
