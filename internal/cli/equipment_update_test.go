package cli

import (
	"reflect"
	"strings"
	"testing"
)

func updateFile(t *testing.T, id string, set map[string]any) string {
	return jsonFile(t, []any{map[string]any{"_id": id, "set": set}})
}

var computedKeys = []string{"photos", "files", "countFiles", "father", "dateLastMaintenance", "obsum", "um", "usuario_um", "created_by", "created_at", "update_at", "__v"}

func TestUpdateSimulationShowsFieldDiff(t *testing.T) {
	f, w := authedWorld(t)
	file := updateFile(t, equipmentID, map[string]any{"brand": "Trane", "type": "chiller", "sub_type": "enfriado por aire", "refrigerant": "R22", "plate_phases": 3, "filters": []any{}})
	stdout, stderr, code := run(t, "equipment", "update", file)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	for _, want := range []string{
		"Simulación", "brand: Carrier -> Trane", "type: Expansión Directa (" + typeExpID + ") -> Chiller (" + typeChilID + ")",
		"sub_type: Mini Split (" + subMiniID + ") -> Enfriado por aire (" + subAirID + ")", "refrigerant: R-410A -> R22 (" + refR22ID + ")", "plate_phases: 1 -> 3",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("falta %q en:\n%s", want, stdout)
		}
	}
	if len(w.Log) != 0 {
		t.Fatalf("no debe escribir: %v", w.Log)
	}
	readAudit(t, f)
}

func TestUpdateConfirmSendsFullBodyAndVerifies(t *testing.T) {
	f, w := authedWorld(t)
	before := w.records[equipmentID]
	liveFilters, _ := before["filters"].([]any)
	file := updateFile(t, equipmentID, map[string]any{"brand": "Trane", "serial": "S-777", "type": "Chiller", "sub_type": "Enfriado por aire"})
	stdout, stderr, code := run(t, "equipment", "update", file, "--confirm", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s\n%s", code, stderr, stdout)
	}
	if len(w.Log) != 1 || w.Log[0].Method != "PUT" || w.Log[0].Path != "/api/equipment" {
		t.Fatalf("un solo PUT: %+v", w.Log)
	}
	body := w.Log[0].Body
	for _, key := range computedKeys {
		if _, present := body[key]; present {
			t.Errorf("el cuerpo no debe llevar el campo calculado %q", key)
		}
	}
	want := map[string]any{
		"_id": equipmentID, "subsidiary": subsidiaryID, "customer": customerID,
		"name": "Evaporadora 1", "type": typeChilID, "sub_type": subAirID, "brand": "Trane", "serial": "S-777",
		"model": "X1", "capacity": "20100 Btu/h", "refrigerant": refR410ID, "control": "PLC", "supply_zone": "Piso 2", "observations": "obs",
		"state": float64(1), "valid": false, "instalacion": float64(2019), "plate_phases": float64(1),
	}
	for k, v := range want {
		if body[k] != v {
			t.Errorf("body[%s] = %#v, quiero %#v", k, body[k], v)
		}
	}
	if !reflect.DeepEqual(body["filters"], any(liveFilters)) || body["bands"] == nil {
		t.Errorf("las listas deben viajar intactas: %v", body)
	}
	res := decodeResult(t, stdout)
	if res["status"] != "completed" {
		t.Fatalf("%v", res)
	}
	verification := itemsOf(res)[0]["verification"].(map[string]any)
	if verification["verdict"] != "applied" {
		t.Fatalf("%v", verification)
	}
	readAudit(t, f)
}

func TestUpdateAlreadyApplied(t *testing.T) {
	_, w := authedWorld(t)
	// Con el refrigerante ya guardado como _id no hay nada que reparar.
	w.records[equipmentID]["refrigerant"] = refR410ID
	file := updateFile(t, equipmentID, map[string]any{"brand": "Carrier", "plate_phases": "1", "type": "expansion directa", "serial": " S-001 "})
	stdout, stderr, code := run(t, "equipment", "update", file, "--confirm", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	items := itemsOf(decodeResult(t, stdout))
	if items[0]["status"] != "alreadyApplied" || len(w.Log) != 0 {
		t.Fatalf("%v %v", items, w.Log)
	}
}

func TestUpdateRejectsBadInputBeforeAnyRequest(t *testing.T) {
	cases := map[string]map[string]any{
		"calculado":        {"photos": []any{}},
		"calculado nuevo":  {"update_at": "2030-01-01"},
		"desconocido":      {"colorfavorito": "azul"},
		"sede":             {"subsidiary": subsidiaryID},
		"cliente":          {"customer": customerID},
		"id":               {"_id": equipmentB},
		"estado 4":         {"state": 4},
		"nombre vacio":     {"name": " "},
		"control invalido": {"control": "Palanca"},
	}
	for name, set := range cases {
		t.Run(name, func(t *testing.T) {
			f, w := authedWorld(t)
			_, _, code := run(t, "equipment", "update", updateFile(t, equipmentID, set), "--confirm")
			// El control se valida al planear, después de leer el equipo; los demás, antes de cualquier petición.
			if code != 2 || len(w.Log) != 0 || (name != "control invalido" && len(f.Requests) != 0) {
				t.Fatalf("exit %d, peticiones %v", code, f.Requests)
			}
		})
	}
	for name, content := range map[string]string{
		"sin set":       `[{"_id":"` + equipmentID + `"}]`,
		"id invalido":   `[{"_id":"xx","set":{"brand":"a"}}]`,
		"id repetido":   `[{"_id":"` + equipmentID + `","set":{"brand":"a"}},{"_id":"` + equipmentID + `","set":{"brand":"b"}}]`,
		"campo extra":   `[{"_id":"` + equipmentID + `","set":{"brand":"a"},"x":1}]`,
		"no es json":    `{`,
		"no es arreglo": `"hola"`,
	} {
		t.Run(name, func(t *testing.T) {
			f, w := authedWorld(t)
			_, _, code := run(t, "equipment", "update", writeFile(t, "u.json", content), "--confirm")
			if code != 2 || len(w.Log) != 0 || len(f.Requests) != 0 {
				t.Fatalf("exit %d, peticiones %v", code, f.Requests)
			}
		})
	}
}

func TestUpdateTypeChangeNeedsCompatibleSubType(t *testing.T) {
	_, w := authedWorld(t)
	_, stderr, code := run(t, "equipment", "update", updateFile(t, equipmentID, map[string]any{"type": "Chiller"}), "--confirm")
	if code != 2 || len(w.Log) != 0 || !strings.Contains(stderr, "subtipo actual") {
		t.Fatalf("exit %d: %s", code, stderr)
	}
}

func TestUpdateUnknownEquipmentIsUsageError(t *testing.T) {
	_, w := authedWorld(t)
	_, _, code := run(t, "equipment", "update", updateFile(t, equipmentB, map[string]any{"brand": "x"}), "--confirm")
	if code != 2 || len(w.Log) != 0 {
		t.Fatalf("exit %d", code)
	}
}

func TestUpdateRetiredEquipmentCannotChangeState(t *testing.T) {
	_, w := authedWorld(t)
	w.records[equipmentID]["state"] = float64(4)
	_, _, code := run(t, "equipment", "update", updateFile(t, equipmentID, map[string]any{"state": 1}), "--confirm")
	if code != 2 || len(w.Log) != 0 {
		t.Fatalf("exit %d", code)
	}
}

func TestUpdateVerificationFailsOnUnrequestedChange(t *testing.T) {
	f, w := authedWorld(t)
	w.fail["PUT /api/equipment"] = &failure{Side: func(rec map[string]any) { rec["model"] = "OTRO" }}
	stdout, stderr, code := run(t, "equipment", "update", updateFile(t, equipmentID, map[string]any{"brand": "Trane"}), "--confirm", "--json")
	if code != 6 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	item := itemsOf(decodeResult(t, stdout))[0]
	reason := item["verification"].(map[string]any)["reason"].(string)
	if item["status"] != "failed" || !strings.Contains(reason, "model") {
		t.Fatalf("%v", item)
	}
	readAudit(t, f)
}

func TestUpdateVerificationFailsWhenServerIgnoresWrite(t *testing.T) {
	_, w := authedWorld(t)
	w.fail["PUT /api/equipment"] = &failure{Skip: true}
	_, _, code := run(t, "equipment", "update", updateFile(t, equipmentID, map[string]any{"brand": "Trane"}), "--confirm")
	if code != 6 || len(w.Log) != 1 {
		t.Fatalf("exit %d", code)
	}
}

func TestUpdateReconcilesAmbiguousWrites(t *testing.T) {
	t.Run("5xx con efecto completa", func(t *testing.T) {
		_, w := authedWorld(t)
		w.fail["PUT /api/equipment"] = &failure{Status: 502}
		stdout, _, code := run(t, "equipment", "update", updateFile(t, equipmentID, map[string]any{"brand": "Trane"}), "--confirm", "--json")
		item := itemsOf(decodeResult(t, stdout))[0]
		if code != 0 || item["status"] != "completed" || item["reconciled"] != true || len(w.Log) != 1 {
			t.Fatalf("exit %d %v", code, item)
		}
	})
	t.Run("5xx sin efecto falla", func(t *testing.T) {
		_, w := authedWorld(t)
		w.fail["PUT /api/equipment"] = &failure{Status: 500, Skip: true}
		stdout, _, code := run(t, "equipment", "update", updateFile(t, equipmentID, map[string]any{"brand": "Trane"}), "--confirm", "--json")
		item := itemsOf(decodeResult(t, stdout))[0]
		if code != 4 || item["status"] != "failed" || len(w.Log) != 1 {
			t.Fatalf("exit %d %v", code, item)
		}
	})
	t.Run("5xx con efecto parcial es ambiguo", func(t *testing.T) {
		_, w := authedWorld(t)
		w.fail["PUT /api/equipment"] = &failure{Status: 500, Side: func(rec map[string]any) { rec["model"] = "OTRO" }}
		stdout, _, code := run(t, "equipment", "update", updateFile(t, equipmentID, map[string]any{"brand": "Trane"}), "--confirm", "--json")
		item := itemsOf(decodeResult(t, stdout))[0]
		if code != 6 || item["status"] != "ambiguous" {
			t.Fatalf("exit %d %v", code, item)
		}
	})
}

func TestUpdateRejectsLegacyRefrigerantMissingFromCatalog(t *testing.T) {
	_, w := authedWorld(t)
	w.records[equipmentID]["refrigerant"] = "R-1234ze"
	file := updateFile(t, equipmentID, map[string]any{"brand": "Trane"})
	_, stderr, code := run(t, "equipment", "update", file, "--confirm")
	if code != 2 || !strings.Contains(stderr, "R-1234ze") || len(w.Log) != 0 {
		t.Fatalf("exit %d: %s %v", code, stderr, w.Log)
	}
}
