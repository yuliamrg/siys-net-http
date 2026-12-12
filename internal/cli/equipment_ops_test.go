package cli

import (
	"os"
	"strings"
	"testing"
)

func TestMoveSimulationAndConfirm(t *testing.T) {
	f, w := authedWorld(t)
	stdout, stderr, code := run(t, "equipment", "move", equipmentID, "--location", locationID)
	if code != 0 || len(w.Log) != 0 || !strings.Contains(stdout, "location: (vacío) -> "+locationID) {
		t.Fatalf("exit %d: %s\n%s", code, stderr, stdout)
	}
	// Mover solo la locación deja el padre en null; el equipo no tenía padre, así que no hay riesgo.
	stdout, stderr, code = run(t, "equipment", "move", equipmentID, "--location", locationID, "--confirm", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s\n%s", code, stderr, stdout)
	}
	if len(w.Log) != 1 || w.Log[0].Method != "PUT" || w.Log[0].Path != "/api/equipment/set-location" {
		t.Fatalf("%+v", w.Log)
	}
	body := w.Log[0].Body
	if body["location"] != locationID || body["equipment"] != equipmentID {
		t.Fatalf("body %v", body)
	}
	if v, present := body["father"]; !present || v != nil {
		t.Fatalf("father debe ir null: %v", body)
	}
	if status := decodeResult(t, stdout)["status"]; status != "completed" {
		t.Fatalf("status %v", status)
	}
	// Repetir es idempotente.
	stdout, _, code = run(t, "equipment", "move", equipmentID, "--location", locationID, "--confirm", "--json")
	if code != 0 || itemsOf(decodeResult(t, stdout))[0]["status"] != "alreadyApplied" || len(w.Log) != 1 {
		t.Fatalf("exit %d %s", code, stdout)
	}
	if n := len(f.Requests); n == 0 {
		t.Fatal("sin peticiones")
	}
}

func TestMoveLocationAndValidation(t *testing.T) {
	_, w := authedWorld(t)
	w.add(t, `{"_id":"`+equipmentB+`","name":"Chiller A","type":{"_id":"`+typeChilID+`","name":"Chiller"},"state":1,"subsidiary":{"_id":"`+subsidiaryID+`","customer":"`+customerID+`"}}`)
	for name, args := range map[string][]string{
		"sin destino":        {"equipment", "move", equipmentID, "--confirm"},
		"locación ajena":     {"equipment", "move", equipmentID, "--location", "5f0000000000000000000999", "--confirm"},
		"--father retirado":  {"equipment", "move", equipmentID, "--father", equipmentB, "--confirm"},
		"id inválido":        {"equipment", "move", "xx", "--location", locationID, "--confirm"},
		"locación inválida":  {"equipment", "move", equipmentID, "--location", "zz", "--confirm"},
		"equipo inexistente": {"equipment", "move", "5f0000000000000000000999", "--location", locationID, "--confirm"},
	} {
		if _, _, code := run(t, args...); code != 2 {
			t.Errorf("%s: exit %d", name, code)
		}
	}
	if len(w.Log) != 0 {
		t.Fatalf("no debe escribir: %v", w.Log)
	}
	_, stderr, code := run(t, "equipment", "move", equipmentID, "--location", locationID, "--confirm")
	if code != 0 || len(w.Log) != 1 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if w.Log[0].Body["location"] != locationID || w.Log[0].Body["father"] != nil {
		t.Fatalf("body %v", w.Log[0].Body)
	}
}

func TestMoveVerificationDetectsServerIgnoringOrClearing(t *testing.T) {
	t.Run("el servidor ignora la escritura", func(t *testing.T) {
		_, w := authedWorld(t)
		w.fail["PUT /api/equipment/set-location"] = &failure{Skip: true}
		_, _, code := run(t, "equipment", "move", equipmentID, "--location", locationID, "--confirm")
		if code != 6 || len(w.Log) != 1 {
			t.Fatalf("exit %d", code)
		}
	})
	t.Run("el servidor limpia el padre no indicado", func(t *testing.T) {
		_, w := authedWorld(t)
		w.records[equipmentID]["father"] = map[string]any{"_id": equipmentB}
		w.fail["PUT /api/equipment/set-location"] = &failure{Side: func(rec map[string]any) { rec["father"] = nil }}
		stdout, _, code := run(t, "equipment", "move", equipmentID, "--location", locationID, "--confirm")
		if code != 6 || !strings.Contains(stdout, "padre") {
			t.Fatalf("exit %d\n%s", code, stdout)
		}
	})
}

func TestRetireAndRestore(t *testing.T) {
	f, w := authedWorld(t)
	stdout, _, code := run(t, "equipment", "retire", equipmentID)
	if code != 0 || len(w.Log) != 0 || !strings.Contains(stdout, "state: 1 Funcionando correctamente -> 4 Dado de baja") {
		t.Fatalf("exit %d\n%s", code, stdout)
	}
	stdout, stderr, code := run(t, "equipment", "retire", equipmentID, "--confirm", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if len(w.Log) != 1 || w.Log[0].Method != "DELETE" || w.Log[0].Path != "/api/equipment/"+equipmentID+"/down" || w.Log[0].Raw != "" {
		t.Fatalf("%+v", w.Log)
	}
	if itemsOf(decodeResult(t, stdout))[0]["status"] != "completed" || w.records[equipmentID]["state"] != float64(4) {
		t.Fatalf("%s", stdout)
	}
	// Idempotente.
	stdout, _, code = run(t, "equipment", "retire", equipmentID, "--confirm", "--json")
	if code != 0 || itemsOf(decodeResult(t, stdout))[0]["status"] != "alreadyApplied" || len(w.Log) != 1 {
		t.Fatalf("exit %d %s", code, stdout)
	}
	// Restaurar.
	stdout, _, code = run(t, "equipment", "restore", equipmentID, "--confirm", "--json")
	if code != 0 || len(w.Log) != 2 || w.Log[1].Method != "POST" || w.Log[1].Path != "/api/equipment/"+equipmentID+"/up" {
		t.Fatalf("exit %d %+v", code, w.Log)
	}
	if itemsOf(decodeResult(t, stdout))[0]["status"] != "completed" || w.records[equipmentID]["state"] == float64(4) {
		t.Fatalf("%s", stdout)
	}
	stdout, _, code = run(t, "equipment", "restore", equipmentID, "--confirm", "--json")
	if code != 0 || itemsOf(decodeResult(t, stdout))[0]["status"] != "alreadyApplied" || len(w.Log) != 2 {
		t.Fatalf("exit %d %s", code, stdout)
	}
	_ = f
}

func TestRetireFailureModes(t *testing.T) {
	t.Run("5xx con efecto se reconcilia", func(t *testing.T) {
		_, w := authedWorld(t)
		w.fail["DELETE /api/equipment/"+equipmentID+"/down"] = &failure{Status: 500}
		stdout, _, code := run(t, "equipment", "retire", equipmentID, "--confirm", "--json")
		item := itemsOf(decodeResult(t, stdout))[0]
		if code != 0 || item["status"] != "completed" || item["reconciled"] != true {
			t.Fatalf("exit %d %v", code, item)
		}
	})
	t.Run("5xx sin efecto falla", func(t *testing.T) {
		_, w := authedWorld(t)
		w.fail["DELETE /api/equipment/"+equipmentID+"/down"] = &failure{Status: 500, Skip: true}
		_, _, code := run(t, "equipment", "retire", equipmentID, "--confirm")
		if code != 4 || len(w.Log) != 1 {
			t.Fatalf("exit %d", code)
		}
	})
	t.Run("2xx sin efecto: verificación fallida", func(t *testing.T) {
		_, w := authedWorld(t)
		w.fail["DELETE /api/equipment/"+equipmentID+"/down"] = &failure{Skip: true}
		_, _, code := run(t, "equipment", "retire", equipmentID, "--confirm")
		if code != 6 {
			t.Fatalf("exit %d", code)
		}
	})
	t.Run("restore falla con id inexistente", func(t *testing.T) {
		_, w := authedWorld(t)
		_, _, code := run(t, "equipment", "restore", "5f0000000000000000000999", "--confirm")
		if code != 2 || len(w.Log) != 0 {
			t.Fatalf("exit %d", code)
		}
	})
}

func TestDeleteRequiresBothFlagsAndHistory(t *testing.T) {
	deletePath := "/api/equipment/" + equipmentID
	t.Run("sin banderas solo simula", func(t *testing.T) {
		f, w := authedWorld(t)
		stdout, _, code := run(t, "equipment", "delete", equipmentID)
		if code != 0 || len(w.Log) != 0 || !strings.Contains(stdout, "mantenimientos: 0") || !strings.Contains(stdout, "--i-understand-delete") || !strings.Contains(stdout, "Regional Barranquilla") {
			t.Fatalf("exit %d\n%s", code, stdout)
		}
		readAudit(t, f)
	})
	t.Run("con --confirm pero sin --i-understand-delete no escribe", func(t *testing.T) {
		_, w := authedWorld(t)
		stdout, stderr, code := run(t, "equipment", "delete", equipmentID, "--confirm")
		if code != 2 || len(w.Log) != 0 || !strings.Contains(stdout, "reversible") || !strings.Contains(stderr, "i-understand-delete") {
			t.Fatalf("exit %d\n%s\n%s", code, stdout, stderr)
		}
		if w.records[equipmentID] == nil {
			t.Fatal("no debe borrarse")
		}
	})
	t.Run("con historial exige --force-with-history", func(t *testing.T) {
		_, w := authedWorld(t)
		w.maint[equipmentID] = 3
		stdout, _, code := run(t, "equipment", "delete", equipmentID, "--confirm", "--i-understand-delete")
		if code != 2 || len(w.Log) != 0 || !strings.Contains(stdout, "mantenimientos: 3") || !strings.Contains(stdout, "--force-with-history") {
			t.Fatalf("exit %d\n%s", code, stdout)
		}
		stdout, stderr, code := run(t, "equipment", "delete", equipmentID, "--confirm", "--i-understand-delete", "--force-with-history", "--json")
		if code != 0 {
			t.Fatalf("exit %d: %s\n%s", code, stderr, stdout)
		}
		if w.count("DELETE", deletePath) != 1 || w.records[equipmentID] != nil {
			t.Fatalf("%+v", w.Log)
		}
		item := itemsOf(decodeResult(t, stdout))[0]
		if item["status"] != "completed" || item["details"].(map[string]any)["maintenances"] != float64(3) {
			t.Fatalf("%v", item)
		}
	})
	t.Run("sin historial borra con las dos banderas y verifica 404", func(t *testing.T) {
		_, w := authedWorld(t)
		stdout, stderr, code := run(t, "equipment", "delete", equipmentID, "--confirm", "--i-understand-delete", "--json")
		if code != 0 || w.count("DELETE", deletePath) != 1 {
			t.Fatalf("exit %d: %s\n%s", code, stderr, stdout)
		}
		v := itemsOf(decodeResult(t, stdout))[0]["details"].(map[string]any)["detail"]
		if v != "404" {
			t.Fatalf("detalle %v", v)
		}
	})
	t.Run("borrado lógico: ya no aparece en la lista", func(t *testing.T) {
		_, w := authedWorld(t)
		w.softDelete = true
		_, _, code := run(t, "equipment", "delete", equipmentID, "--confirm", "--i-understand-delete")
		if code != 0 {
			t.Fatalf("exit %d", code)
		}
	})
	t.Run("5xx con efecto se reconcilia", func(t *testing.T) {
		_, w := authedWorld(t)
		w.fail["DELETE "+deletePath] = &failure{Status: 500}
		_, _, code := run(t, "equipment", "delete", equipmentID, "--confirm", "--i-understand-delete")
		if code != 0 || w.count("DELETE", deletePath) != 1 {
			t.Fatalf("exit %d", code)
		}
	})
	t.Run("5xx sin efecto falla; sigue existiendo", func(t *testing.T) {
		_, w := authedWorld(t)
		w.fail["DELETE "+deletePath] = &failure{Status: 500, Skip: true}
		_, _, code := run(t, "equipment", "delete", equipmentID, "--confirm", "--i-understand-delete")
		if code != 4 || w.records[equipmentID] == nil {
			t.Fatalf("exit %d", code)
		}
	})
	t.Run("2xx sin efecto: verificación fallida", func(t *testing.T) {
		_, w := authedWorld(t)
		w.fail["DELETE "+deletePath] = &failure{Skip: true}
		_, _, code := run(t, "equipment", "delete", equipmentID, "--confirm", "--i-understand-delete")
		if code != 6 {
			t.Fatalf("exit %d", code)
		}
	})
}

func TestPhotoAddAndRemove(t *testing.T) {
	f, w := authedWorld(t)
	img := writeFile(t, "placa.PNG", "contenido-de-la-imagen")
	stdout, _, code := run(t, "equipment", "photo", "add", equipmentID, img)
	if code != 0 || len(w.Log) != 0 || !strings.Contains(stdout, "photos: 0 -> 1") {
		t.Fatalf("exit %d\n%s", code, stdout)
	}
	stdout, stderr, code := run(t, "equipment", "photo", "add", equipmentID, img, "--confirm", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s\n%s", code, stderr, stdout)
	}
	if len(w.Log) != 1 || w.Log[0].Path != "/api/equipment/"+equipmentID+"/photo" || w.Log[0].Body["name"] != "placa.PNG" || w.Log[0].Body["file"] != "Y29udGVuaWRvLWRlLWxhLWltYWdlbg==" {
		t.Fatalf("%+v", w.Log)
	}
	if strings.Contains(stdout, "Y29udGVuaWRv") {
		t.Fatal("la salida no debe volcar el contenido en base64")
	}
	newID := itemsOf(decodeResult(t, stdout))[0]["details"].(map[string]any)["newId"].(string)
	files, _ := filepathGlobAudit(f)
	for _, p := range files {
		raw, _ := os.ReadFile(p)
		if strings.Contains(string(raw), "Y29udGVuaWRv") {
			t.Fatal("la auditoría no debe guardar el base64")
		}
	}
	stdout, _, code = run(t, "equipment", "photo", "remove", equipmentID, newID, "--confirm", "--json")
	if code != 0 || len(w.Log) != 2 || w.Log[1].Method != "DELETE" || w.Log[1].Path != "/api/equipment/"+equipmentID+"/photo/"+newID {
		t.Fatalf("exit %d %+v\n%s", code, w.Log, stdout)
	}
	stdout, _, code = run(t, "equipment", "photo", "remove", equipmentID, newID, "--confirm", "--json")
	if code != 0 || itemsOf(decodeResult(t, stdout))[0]["status"] != "alreadyApplied" || len(w.Log) != 2 {
		t.Fatalf("exit %d %s", code, stdout)
	}
}

func filepathGlobAudit(f *fakeSIYS) ([]string, error) {
	entries, err := os.ReadDir(f.AuditDir)
	var out []string
	for _, e := range entries {
		out = append(out, f.AuditDir+string(os.PathSeparator)+e.Name())
	}
	return out, err
}

func TestPhotoValidation(t *testing.T) {
	_, w := authedWorld(t)
	big := writeFile(t, "grande.jpg", "")
	if err := os.Truncate(big, 15<<20+1); err != nil {
		t.Fatal(err)
	}
	for name, args := range map[string][]string{
		"extensión":     {"equipment", "photo", "add", equipmentID, writeFile(t, "doc.pdf", "x"), "--confirm"},
		"demasiado":     {"equipment", "photo", "add", equipmentID, big, "--confirm"},
		"inexistente":   {"equipment", "photo", "add", equipmentID, big + ".no", "--confirm"},
		"vacía":         {"equipment", "photo", "add", equipmentID, writeFile(t, "vacia.png", ""), "--confirm"},
		"id inválido":   {"equipment", "photo", "add", "xx", writeFile(t, "a.png", "x"), "--confirm"},
		"foto inválida": {"equipment", "photo", "remove", equipmentID, "xx", "--confirm"},
	} {
		if _, _, code := run(t, args...); code != 2 {
			t.Errorf("%s: exit %d", name, code)
		}
	}
	if len(w.Log) != 0 {
		t.Fatalf("no debe escribir: %v", w.Log)
	}
}

func TestPhotoWriteFailureModes(t *testing.T) {
	img := writeFile(t, "a.jpg", "x")
	path := "POST /api/equipment/" + equipmentID + "/photo"
	t.Run("5xx con efecto se reconcilia", func(t *testing.T) {
		_, w := authedWorld(t)
		w.fail[path] = &failure{Status: 500}
		if _, _, code := run(t, "equipment", "photo", "add", equipmentID, img, "--confirm"); code != 0 || len(w.Log) != 1 {
			t.Fatalf("exit %d", code)
		}
	})
	t.Run("2xx sin efecto", func(t *testing.T) {
		_, w := authedWorld(t)
		w.fail[path] = &failure{Skip: true}
		if _, _, code := run(t, "equipment", "photo", "add", equipmentID, img, "--confirm"); code != 6 {
			t.Fatalf("exit %d", code)
		}
	})
	t.Run("5xx sin efecto", func(t *testing.T) {
		_, w := authedWorld(t)
		w.fail[path] = &failure{Status: 500, Skip: true}
		if _, _, code := run(t, "equipment", "photo", "add", equipmentID, img, "--confirm"); code != 4 {
			t.Fatalf("exit %d", code)
		}
	})
}

func TestFileAddAndRemove(t *testing.T) {
	_, w := authedWorld(t)
	doc := writeFile(t, "manual.pdf", "%PDF-1.4")
	stdout, stderr, code := run(t, "equipment", "file", "add", equipmentID, doc, "--confirm", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s\n%s", code, stderr, stdout)
	}
	if len(w.Log) != 1 || w.Log[0].Path != "/api/equipment/"+equipmentID+"/file" || w.Log[0].Body["fileName"] != "manual.pdf" || w.Log[0].Body["content"] != "JVBERi0xLjQ=" {
		t.Fatalf("%+v", w.Log)
	}
	if _, present := w.Log[0].Body["name"]; present {
		t.Fatal("los archivos usan fileName, no name")
	}
	newID := itemsOf(decodeResult(t, stdout))[0]["details"].(map[string]any)["newId"].(string)
	// Un archivo no tiene restricción de extensión.
	if _, _, code := run(t, "equipment", "file", "add", equipmentID, writeFile(t, "datos.xyz", "1"), "--confirm"); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if _, _, code := run(t, "equipment", "file", "remove", equipmentID, newID, "--confirm"); code != 0 || w.Log[2].Path != "/api/equipment/"+equipmentID+"/file/"+newID {
		t.Fatalf("exit %d %+v", code, w.Log)
	}
	stdout, _, code = run(t, "equipment", "file", "remove", equipmentID, newID, "--confirm", "--json")
	if code != 0 || itemsOf(decodeResult(t, stdout))[0]["status"] != "alreadyApplied" || len(w.Log) != 3 {
		t.Fatalf("exit %d %s", code, stdout)
	}
}

// SIYS responde al detalle de un equipo borrado con HTTP 500, no con 404 (observado en
// producción el 2026-12-11); la lista de la sede debe confirmar el borrado.
func TestDeleteVerifiesThroughListWhenDetailFailsWith500(t *testing.T) {
	_, w := authedWorld(t)
	w.readFailsAfterWrite["/api/equipment/"+equipmentID+"/detail"] = true
	stdout, stderr, code := run(t, "equipment", "delete", equipmentID, "--confirm", "--i-understand-delete", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s\n%s", code, stderr, stdout)
	}
	if item := itemsOf(decodeResult(t, stdout))[0]; item["status"] != "completed" {
		t.Fatalf("%v", item)
	}
}

func TestRefrigerantAddIsIdempotentAndVerifies(t *testing.T) {
	_, w := authedWorld(t)
	stdout, stderr, code := run(t, "equipment", "refrigerant", "add", "R-410A", "--confirm", "--json")
	if code != 0 || len(w.Log) != 0 {
		t.Fatalf("exit %d: %s %v", code, stderr, w.Log)
	}
	if item := itemsOf(decodeResult(t, stdout))[0]; item["status"] != "alreadyExists" {
		t.Fatalf("R-410A equivale a R410A: %v", item)
	}
	_, stderr, code = run(t, "equipment", "refrigerant", "add", "R1234ze")
	if code != 0 || len(w.Log) != 0 {
		t.Fatalf("la simulación no escribe: exit %d: %s", code, stderr)
	}
	if _, _, code = run(t, "equipment", "refrigerant", "add", "  "); code != 2 {
		t.Fatalf("nombre vacío: exit %d", code)
	}
}
