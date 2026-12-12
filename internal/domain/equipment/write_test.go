package equipment

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
)

func parse(t *testing.T, raw string) map[string]any {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	var out map[string]any
	if err := dec.Decode(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestFold(t *testing.T) {
	for in, want := range map[string]string{
		"  Expansión   DIRECTA ": "expansion directa",
		"-Ñandú_":                "nandu",
		"R410A":                  "r410a",
		"R-410A":                 "r-410a", // los guiones internos se conservan
		"CAÑÓN\tÜber":            "canon uber",
		"":                       "",
	} {
		if got := Fold(in); got != want {
			t.Errorf("Fold(%q) = %q, quiero %q", in, got, want)
		}
	}
}

func TestCoerceFieldsAcceptsAFullFicha(t *testing.T) {
	raw := parse(t, `{"name":" Split ","type":"Chiller","sub_type":"x","instalacion":"2021","state":2,"qr":"q","location":"5f0000000000000000000001","supply_zone":"Z","valid":true,
	"model":1234,"brand":"B","serial":"S","refrigerant":"R22","control":"plc","plate_voltage":"220","plate_phases":3,"plate_amperage":9,"capacity":"1 Btu/h","observations":"o",
	"filters":[{"type":"Plano","width":"20","height":25,"thinkness":1,"quantity":2}],"bands":[{"ref":"A","qty":1}],"capacitors":[{"uf":35,"voltage":440}],"materials":[{"name":"n","ref":"r","qty":1}]}`)
	got, err := CoerceFields(raw, ModeCreate)
	if err != nil {
		t.Fatal(err)
	}
	if got["name"] != "Split" || got["instalacion"] != json.Number("2021") || got["model"] != "1234" || got["plate_amperage"] != "9" || got["plate_phases"] != json.Number("3") {
		t.Fatalf("%#v", got)
	}
	rows := got["filters"].([]any)
	if rows[0].(map[string]any)["width"] != json.Number("20") {
		t.Fatalf("%#v", rows)
	}
	if mats := got["materials"].([]any); mats[0].(map[string]any)["obs"] != "" {
		t.Fatalf("obs es opcional y queda vacío: %#v", mats)
	}
}

func TestCoerceFieldsRejections(t *testing.T) {
	for name, tc := range map[string]struct {
		raw  string
		mode Mode
	}{
		"calculado":           {`{"name":"a","type":"t","photos":[]}`, ModeCreate},
		"calculado en update": {`{"obsum":"x"}`, ModeUpdate},
		"desconocido":         {`{"name":"a","type":"t","x":1}`, ModeCreate},
		"sede":                {`{"name":"a","type":"t","subsidiary":"s"}`, ModeCreate},
		"cliente":             {`{"customer":"c"}`, ModeUpdate},
		"id":                  {`{"_id":"5f0000000000000000000001"}`, ModeUpdate},
		"sin nombre":          {`{"type":"t"}`, ModeCreate},
		"sin tipo":            {`{"name":"a"}`, ModeImport},
		"nombre vacío":        {`{"name":" "}`, ModeUpdate},
		"tipo no texto":       {`{"name":"a","type":5}`, ModeCreate},
		"estado 0":            {`{"state":0}`, ModeUpdate},
		"estado 4":            {`{"state":4}`, ModeUpdate},
		"estado texto":        {`{"state":"x"}`, ModeUpdate},
		"fases 0":             {`{"plate_phases":0}`, ModeUpdate},
		"fases decimal":       {`{"plate_phases":1.5}`, ModeUpdate},
		"valid texto":         {`{"valid":"si"}`, ModeUpdate},
		"locación no hex":     {`{"location":"abc"}`, ModeUpdate},
		"lista no lista":      {`{"bands":{}}`, ModeUpdate},
		"fila no objeto":      {`{"bands":[1]}`, ModeUpdate},
		"fila incompleta":     {`{"capacitors":[{"uf":1}]}`, ModeUpdate},
		"fila campo extra":    {`{"bands":[{"ref":"a","qty":1,"x":1}]}`, ModeUpdate},
		"fila número malo":    {`{"bands":[{"ref":"a","qty":"muchos"}]}`, ModeUpdate},
		"import: estado":      {`{"name":"a","type":"t","state":1}`, ModeImport},
		"import: lista":       {`{"name":"a","type":"t","filters":[]}`, ModeImport},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := CoerceFields(parse(t, tc.raw), tc.mode)
			if err == nil || clierr.As(err).Category != clierr.Usage {
				t.Fatalf("debía ser un error de uso: %v", err)
			}
		})
	}
}

func TestCoerceFieldsClearingValues(t *testing.T) {
	got, err := CoerceFields(parse(t, `{"serial":"","location":null,"instalacion":"","filters":null}`), ModeUpdate)
	if err != nil {
		t.Fatal(err)
	}
	if got["serial"] != "" || got["location"] != "" || got["instalacion"] != nil || len(got["filters"].([]any)) != 0 {
		t.Fatalf("%#v", got)
	}
}

func TestEditableAndComputedAreDisjoint(t *testing.T) {
	for _, name := range EditableFields() {
		if IsComputed(name) {
			t.Errorf("%s no puede ser editable y calculado", name)
		}
	}
	if !IsComputed("__v") || !IsComputed("created_at") || !IsComputed("father") || IsComputed("name") || !IsEditable("name") || IsEditable("photos") {
		t.Fatal("clasificación")
	}
}

func catalog(t *testing.T) Catalog {
	t.Helper()
	var c Catalog
	if err := json.Unmarshal([]byte(`[{"_id":"5f0000000000000000000a01","name":"Expansión Directa","subtypes":[{"_id":"5f0000000000000000000b01","name":"Mini Split"},{"_id":"5f0000000000000000000b02","name":"Cassette"}]},
	{"_id":"5f0000000000000000000a02","name":"Chiller","subtypes":[{"_id":"5f0000000000000000000b03","name":"Enfriado por aire"},{"_id":"5f0000000000000000000b04","name":"Mini Split"}]},
	{"_id":"5f0000000000000000000a03","name":"chiller"}]`), &c.Types); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`[{"_id":"5f0000000000000000000d01","nombre":"R410A"},{"_id":"5f0000000000000000000d02","nombre":"R134A"},{"_id":"5f0000000000000000000d03","nombre":"r134a "}]`), &c.Refrigerants); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestResolveByNameAndID(t *testing.T) {
	c := catalog(t)
	got, err := c.Resolve(map[string]any{"type": " expansion DIRECTA", "sub_type": "mini split", "refrigerant": "r410a", "control": "termostato ANALOGO", "brand": "x"}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	f := got.Fields
	if f["type"] != "5f0000000000000000000a01" || f["sub_type"] != "5f0000000000000000000b01" || f["refrigerant"] != "5f0000000000000000000d01" || f["control"] != "Termostato análogo" || f["brand"] != "x" {
		t.Fatalf("%#v", f)
	}
	if got.Names["type"] != "Expansión Directa" || got.Names["sub_type"] != "Mini Split" || got.Names["refrigerant"] != "R410A" {
		t.Fatalf("%#v", got.Names)
	}
	byID, err := c.Resolve(map[string]any{"type": "5f0000000000000000000a02", "sub_type": "5f0000000000000000000b03"}, "", "")
	if err != nil || byID.Fields["sub_type"] != "5f0000000000000000000b03" {
		t.Fatalf("%v %#v", err, byID)
	}
}

func TestResolveErrors(t *testing.T) {
	c := catalog(t)
	for name, fields := range map[string]map[string]any{
		"tipo inexistente":       {"type": "Torre"},
		"tipo ambiguo":           {"type": "CHILLER"},
		"id de tipo ajeno":       {"type": "5f0000000000000000000999"},
		"subtipo de otro tipo":   {"type": "Expansión Directa", "sub_type": "Enfriado por aire"},
		"subtipo sin tipo":       {"sub_type": "Mini Split"},
		"refrigerante ambiguo":   {"refrigerant": "R134A"},
		"refrigerante ausente":   {"refrigerant": "R32"},
		"control fuera de lista": {"control": "Palanca"},
	} {
		if _, err := c.Resolve(fields, "", ""); err == nil || clierr.As(err).Category != clierr.Usage {
			t.Errorf("%s: debía ser un error de uso: %v", name, err)
		}
	}
}

func TestResolveUsesCurrentTypeAndChecksSubTypeCompatibility(t *testing.T) {
	c := catalog(t)
	// Solo sub_type: se resuelve dentro del tipo actual.
	got, err := c.Resolve(map[string]any{"sub_type": "cassette"}, "5f0000000000000000000a01", "5f0000000000000000000b01")
	if err != nil || got.Fields["sub_type"] != "5f0000000000000000000b02" {
		t.Fatalf("%v %#v", err, got)
	}
	// Cambiar el tipo con el subtipo actual incompatible exige indicar sub_type.
	if _, err := c.Resolve(map[string]any{"type": "5f0000000000000000000a02"}, "5f0000000000000000000a01", "5f0000000000000000000b01"); err == nil {
		t.Fatal("el subtipo actual no pertenece al nuevo tipo")
	}
	// Cambiar el tipo con subtipo compatible o con subtipo nuevo es válido.
	if _, err := c.Resolve(map[string]any{"type": "5f0000000000000000000a02", "sub_type": "Mini Split"}, "5f0000000000000000000a01", "5f0000000000000000000b01"); err != nil {
		t.Fatal(err)
	}
	// Vaciar referencias opcionales las deja en null.
	cleared, err := c.Resolve(map[string]any{"sub_type": "", "refrigerant": "", "location": ""}, "5f0000000000000000000a01", "")
	if err != nil || cleared.Fields["sub_type"] != nil || cleared.Fields["refrigerant"] != nil || cleared.Fields["location"] != nil {
		t.Fatalf("%v %#v", err, cleared)
	}
}

func TestEditableBodyConvertsReferencesAndDropsComputed(t *testing.T) {
	live := parse(t, `{"_id":"x","name":"N","type":{"_id":"T","name":"Tipo","subtypes":[]},"sub_type":{"_id":"S","name":"Sub"},"location":null,"refrigerant":{"_id":"R","nombre":"R22"},
	"state":1,"brand":"B","filters":[{"type":"a"}],"photos":["p"],"files":[],"countFiles":0,"father":{"_id":"F"},"dateLastMaintenance":"d","obsum":"o","um":"u","usuario_um":"v","created_by":"c","created_at":"t","update_at":"t","__v":1,
	"subsidiary":{"_id":"SUB","customer":{"_id":"CUS"}}}`)
	body := EditableBody(live)
	if body["type"] != "T" || body["sub_type"] != "S" || body["refrigerant"] != "R" || body["brand"] != "B" || body["state"] != json.Number("1") {
		t.Fatalf("%#v", body)
	}
	if v, ok := body["location"]; !ok || v != nil {
		t.Fatalf("location null se conserva: %#v", body)
	}
	for _, key := range append([]string{"_id", "subsidiary", "customer"}, computedFields...) {
		if _, present := body[key]; present {
			t.Errorf("no debe incluir %s", key)
		}
	}
	if SubsidiaryID(live) != "SUB" || CustomerID(live) != "CUS" {
		t.Fatal("sede y cliente se resuelven de la lectura poblada")
	}
	if CustomerID(parse(t, `{"customer":"C2","subsidiary":"S"}`)) != "C2" {
		t.Fatal("cliente como id")
	}
}

func TestSameValue(t *testing.T) {
	same := [][2]any{
		{nil, ""}, {"", []any{}}, {json.Number("20"), "20"}, {json.Number("20.0"), json.Number("20")}, {float64(3), json.Number("3")},
		{[]any{json.Number("1")}, []any{float64(1)}}, {true, true},
		{map[string]any{"a": "x"}, map[string]any{"a": "x", "b": ""}},
	}
	for _, p := range same {
		if !SameValue(p[0], p[1]) || !SameValue(p[1], p[0]) {
			t.Errorf("deberían ser iguales: %#v %#v", p[0], p[1])
		}
	}
	different := [][2]any{
		{"a", "b"}, {json.Number("1"), json.Number("2")}, {true, false}, {true, "true"}, {[]any{"a"}, []any{"a", "b"}},
		{map[string]any{"a": "x"}, map[string]any{"a": "y"}}, {"x", nil}, {"1", []any{"1"}},
	}
	for _, p := range different {
		if SameValue(p[0], p[1]) || SameValue(p[1], p[0]) {
			t.Errorf("deberían diferir: %#v %#v", p[0], p[1])
		}
	}
}
