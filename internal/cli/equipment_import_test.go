package cli

import (
	"strings"
	"testing"
)

func importFicha(name string) map[string]any {
	return map[string]any{
		"name": name, "type": "Chiller", "sub_type": "enfriado por aire", "refrigerant": "r410a",
		"brand": "York", "serial": "Y-" + name, "plate_phases": 3, "location": locationID,
	}
}

func TestImportSimulationAndConfirm(t *testing.T) {
	f, w := authedWorld(t)
	file := jsonFile(t, []any{importFicha("Chiller Uno"), importFicha("Chiller Dos"), importFicha("evaporadora 1")})
	stdout, stderr, code := run(t, "equipment", "import", file, "--subsidiary", subsidiaryID)
	if code != 0 || len(w.Log) != 0 || !strings.Contains(stdout, "YA EXISTE") || !strings.Contains(stdout, "Importar 2 equipos en una sola llamada") {
		t.Fatalf("exit %d: %s\n%s", code, stderr, stdout)
	}
	stdout, stderr, code = run(t, "equipment", "import", file, "--subsidiary", subsidiaryID, "--confirm", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s\n%s", code, stderr, stdout)
	}
	if len(w.Log) != 1 || w.Log[0].Method != "POST" || w.Log[0].Path != "/api/equipment/import" {
		t.Fatalf("una sola llamada: %+v", w.Log)
	}
	rows, _ := w.Log[0].Body["data"].([]any)
	if len(rows) != 2 {
		t.Fatalf("filas %v", rows)
	}
	row := rows[0].(map[string]any)
	for k, want := range map[string]any{"customer": customerID, "subsidiary": subsidiaryID, "type": typeChilID, "sub_type": subAirID, "refrigerant": refR410ID, "location": locationID, "name": "Chiller Uno"} {
		if row[k] != want {
			t.Errorf("fila[%s] = %v, quiero %v", k, row[k], want)
		}
	}
	items := itemsOf(decodeResult(t, stdout))
	var existing, completed int
	for _, it := range items {
		switch it["status"] {
		case "alreadyExists":
			existing++
		case "completed":
			completed++
		}
	}
	if existing != 1 || completed != 1 || len(w.records) != 3 {
		t.Fatalf("existentes %d, completados %d, equipos %d", existing, completed, len(w.records))
	}
	if files, _ := filepathGlobAudit(f); len(files) != 2 {
		t.Fatalf("una auditoría por ejecución (simulación y escritura): %v", files)
	}
}

func TestImportEverythingExistsDoesNotWrite(t *testing.T) {
	_, w := authedWorld(t)
	stdout, _, code := run(t, "equipment", "import", jsonFile(t, []any{importFicha("Evaporadora 1")}), "--subsidiary", subsidiaryID, "--confirm", "--json")
	if code != 0 || len(w.Log) != 0 || itemsOf(decodeResult(t, stdout))[0]["status"] != "alreadyExists" {
		t.Fatalf("exit %d %v", code, w.Log)
	}
}

func TestImportRejectsFieldsOutsideTheUIColumns(t *testing.T) {
	_, w := authedWorld(t)
	ficha := importFicha("X")
	ficha["state"] = 2
	_, stderr, code := run(t, "equipment", "import", jsonFile(t, ficha), "--subsidiary", subsidiaryID, "--confirm")
	if code != 2 || len(w.Log) != 0 || !strings.Contains(stderr, "importación") {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	_, _, code = run(t, "equipment", "import", jsonFile(t, map[string]any{"name": "X", "type": "Inexistente"}), "--subsidiary", subsidiaryID, "--confirm")
	if code != 2 || len(w.Log) != 0 {
		t.Fatalf("exit %d", code)
	}
}

func TestImportFailureModes(t *testing.T) {
	file := func(t *testing.T) string { return jsonFile(t, []any{importFicha("Uno"), importFicha("Dos")}) }
	t.Run("5xx con efecto se reconcilia", func(t *testing.T) {
		_, w := authedWorld(t)
		w.fail["POST /api/equipment/import"] = &failure{Status: 504}
		stdout, _, code := run(t, "equipment", "import", file(t), "--subsidiary", subsidiaryID, "--confirm", "--json")
		if code != 0 || len(w.Log) != 1 || itemsOf(decodeResult(t, stdout))[0]["reconciled"] != true {
			t.Fatalf("exit %d", code)
		}
	})
	t.Run("5xx sin efecto falla", func(t *testing.T) {
		_, w := authedWorld(t)
		w.fail["POST /api/equipment/import"] = &failure{Status: 500, Skip: true}
		if _, _, code := run(t, "equipment", "import", file(t), "--subsidiary", subsidiaryID, "--confirm"); code != 4 || len(w.Log) != 1 {
			t.Fatalf("exit %d", code)
		}
	})
	t.Run("2xx sin efecto: verificación fallida", func(t *testing.T) {
		_, w := authedWorld(t)
		w.fail["POST /api/equipment/import"] = &failure{Skip: true}
		if _, _, code := run(t, "equipment", "import", file(t), "--subsidiary", subsidiaryID, "--confirm"); code != 6 {
			t.Fatalf("exit %d", code)
		}
	})
	t.Run("importación parcial es ambigua", func(t *testing.T) {
		_, w := authedWorld(t)
		w.importMax = 1
		stdout, _, code := run(t, "equipment", "import", file(t), "--subsidiary", subsidiaryID, "--confirm", "--json")
		if code != 6 || itemsOf(decodeResult(t, stdout))[0]["status"] != "failed" {
			t.Fatalf("exit %d: %s", code, stdout)
		}
	})
	t.Run("importación parcial con 5xx es ambigua", func(t *testing.T) {
		_, w := authedWorld(t)
		w.importMax = 1
		w.fail["POST /api/equipment/import"] = &failure{Status: 500}
		stdout, _, code := run(t, "equipment", "import", file(t), "--subsidiary", subsidiaryID, "--confirm", "--json")
		if code != 6 || itemsOf(decodeResult(t, stdout))[0]["status"] != "ambiguous" {
			t.Fatalf("exit %d: %s", code, stdout)
		}
	})
}
