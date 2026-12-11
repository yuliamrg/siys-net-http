package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const listBody = `[
 {"_id":"5f00000000000000000000aa","name":"Evaporadora 1","type":{"_id":"t1","name":"Expansión Directa"},"sub_type":{"_id":"s1","name":"Mini Split"},"state":1,"valid":false,"brand":"Carrier","model":"X1","serial":"S-001","capacity":"20100 Btu/h","token":"no-debe-salir"},
 {"_id":"5f00000000000000000000bb","name":"Chiller A","type":{"_id":"t2","name":"Chiller"},"state":4,"valid":true}
]`

const detailBody = `{"_id":"5f00000000000000000000aa","name":"Evaporadora 1","type":{"_id":"t1","name":"Expansión Directa","subtypes":[{"_id":"s1","name":"Mini Split"}]},"sub_type":"s1","state":2,"valid":true,"instalacion":2019,"subsidiary":{"_id":"sub1","name":"Regional Barranquilla","customer":{"_id":"c1","name":"Coopidrogas"}},"brand":"Carrier","model":"X1","model_condenser":"C1","serial":"S-001","capacity":"20100 Btu/h","refrigerant":"R410A","control":"PLC","plate_voltage":"220","plate_phases":1,"plate_amperage":"9","supply_zone":"Piso 2","observations":"Sin novedades",
 "filters":[{"type":"Plano","width":20,"height":25,"thinkness":1,"quantity":2}],"bands":[{"ref":"A42","qty":2}],"capacitors":[{"uf":35,"voltage":440}],"materials":[{"name":"Contactor","ref":"C-9","qty":1,"obs":"nuevo"}],"photos":["p1","p2","p3"],"created_at":"2026-01-01"}`

const filesBody = `[{"_id":"f1","name":"manual.pdf"},{"_id":"f2","name":"placa.jpg"}]`

func authedSession(t *testing.T) (*fakeSIYS, string) {
	t.Helper()
	f, configDir, _ := newFake(t)
	writeSession(t, configDir, f.Valid)
	return f, configDir
}

func TestEquipmentListHuman(t *testing.T) {
	f, _ := authedSession(t)
	f.Routes["/api/equipment"] = listBody
	stdout, stderr, code := run(t, "equipment", "list", "--subsidiary", subsidiaryID, "--active")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	for _, want := range []string{"ID", "NOMBRE", "SUBTIPO", "Evaporadora 1", "Mini Split", "Funcionando correctamente", "Dado de baja", "Carrier", "S-001", "20100 Btu/h", "Total: 2 equipos"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("falta %q en:\n%s", want, stdout)
		}
	}
	if strings.Contains(stdout, "no-debe-salir") {
		t.Error("la tabla no muestra campos sensibles")
	}
	if got := f.Requests[len(f.Requests)-1]; got != "GET /api/equipment?subsidiary="+subsidiaryID+"&active=1" {
		t.Fatalf("petición %q", got)
	}
}

func TestEquipmentListJSONIsRedactedAndArchived(t *testing.T) {
	f, _ := authedSession(t)
	f.Routes["/api/equipment"] = listBody
	stdout, stderr, code := run(t, "equipment", "list", "--customer", subsidiaryID, "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	var items []map[string]any
	if err := json.Unmarshal([]byte(stdout), &items); err != nil || len(items) != 2 {
		t.Fatalf("%v: %s", err, stdout)
	}
	if items[0]["token"] != "[REDACTED]" || items[0]["serial"] != "S-001" {
		t.Fatalf("redacción: %v", items[0])
	}
	if got := f.Requests[len(f.Requests)-1]; got != "GET /api/equipment?customer="+subsidiaryID {
		t.Fatalf("petición %q", got)
	}
	reads := archivedReads(t, f)
	if len(reads) != 1 || reads[0].Endpoint != "/api/equipment" || reads[0].ParamsJSON != `{"customer":["`+subsidiaryID+`"]}` {
		t.Fatalf("lecturas archivadas: %+v", reads)
	}
	if strings.Contains(reads[0].ResponseJSON, "no-debe-salir") || !strings.Contains(reads[0].ResponseJSON, `"token":"[REDACTED]"`) {
		t.Fatalf("el archivo debe quedar redactado: %s", reads[0].ResponseJSON)
	}
}

func TestEquipmentListScopeErrors(t *testing.T) {
	f, _ := authedSession(t)
	for _, args := range [][]string{
		{"equipment", "list"},
		{"equipment", "list", "--customer", subsidiaryID, "--subsidiary", subsidiaryID},
		{"equipment", "list", "--customer", "no-es-id"},
	} {
		if _, _, code := run(t, args...); code != 2 {
			t.Errorf("%v: exit %d, want 2", args, code)
		}
	}
	if len(f.Requests) != 0 {
		t.Fatalf("no debe haber peticiones: %v", f.Requests)
	}
}

func TestEquipmentShowHuman(t *testing.T) {
	f, _ := authedSession(t)
	f.Routes["/api/equipment/"+equipmentID+"/detail"] = detailBody
	f.Routes["/api/equipment/"+equipmentID+"/files"] = filesBody
	stdout, stderr, code := run(t, "equipment", "show", equipmentID)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	for _, want := range []string{
		"Equipo " + equipmentID, "Nombre:", "Evaporadora 1", "Expansión Directa", "Mini Split", "2 Con novedad", "Coopidrogas", "Regional Barranquilla",
		"Modelo condensador", "C1", "R410A", "PLC", "Piso 2", "Sin novedades", "Año de instalación", "2019",
		"Filtros: 1", "Plano", "Correas: 1", "A42", "Capacitores: 1", "440", "Repuestos: 1", "Contactor",
		"Fotos: 3", "Archivos: 2", "manual.pdf",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("falta %q en:\n%s", want, stdout)
		}
	}
}

func TestEquipmentShowJSON(t *testing.T) {
	f, _ := authedSession(t)
	f.Routes["/api/equipment/"+equipmentID+"/detail"] = detailBody
	f.Routes["/api/equipment/"+equipmentID+"/files"] = filesBody
	stdout, _, code := run(t, "equipment", "show", equipmentID, "--json")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	var payload struct {
		Equipment map[string]any   `json:"equipment"`
		Files     []map[string]any `json:"files"`
	}
	if err := json.Unmarshal([]byte(stdout), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Equipment["name"] != "Evaporadora 1" || len(payload.Files) != 2 {
		t.Fatalf("%+v", payload)
	}
	if f.Count("GET /api/equipment/"+equipmentID+"/detail") != 1 || f.Count("GET /api/equipment/"+equipmentID+"/files") != 1 {
		t.Fatalf("peticiones %v", f.Requests)
	}
	if len(archivedReads(t, f)) != 2 {
		t.Fatal("ambas lecturas deben archivarse")
	}
}

func TestEquipmentHistory(t *testing.T) {
	f, _ := authedSession(t)
	f.Routes["/api/maintenance/by-filter"] = `[{"_id":"m1","consecutive":59893,"start":"2026-03-01T08:00:00Z","end":"2026-03-01T10:00:00Z","status":2,"equipmentState":1,"user":{"_id":"u1","name":"Técnico Uno"},"observations":"Limpieza completa"}]`
	stdout, stderr, code := run(t, "equipment", "history", equipmentID, "--start", "2026-01-01", "--end", "2026-06-30")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	for _, want := range []string{"59893", "2026-03-01T08:00:00Z", "Operando", "Técnico Uno", "Limpieza completa", "Total: 1 mantenimiento"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("falta %q en:\n%s", want, stdout)
		}
	}
	if got := f.Requests[len(f.Requests)-1]; got != "GET /api/maintenance/by-filter?equipment="+equipmentID+"&start=2026-01-01&end=2026-06-30" {
		t.Fatalf("petición %q", got)
	}
	jsonOut, _, code := run(t, "equipment", "history", equipmentID, "--json")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	var items []map[string]any
	if err := json.Unmarshal([]byte(jsonOut), &items); err != nil || len(items) != 1 {
		t.Fatalf("%v: %s", err, jsonOut)
	}
	last := f.Requests[len(f.Requests)-1]
	if !strings.Contains(last, "&start=") || !strings.Contains(last, "&end=") {
		t.Fatalf("el rango por defecto debe enviarse: %q", last)
	}
}

func TestEquipmentHistoryDateErrors(t *testing.T) {
	f, _ := authedSession(t)
	for _, args := range [][]string{
		{"equipment", "history", equipmentID, "--start", "01/01/2026"},
		{"equipment", "history", equipmentID, "--start", "2026-06-01", "--end", "2026-01-01"},
	} {
		if _, _, code := run(t, args...); code != 2 {
			t.Errorf("%v: exit %d, want 2", args, code)
		}
	}
	if len(f.Requests) != 0 {
		t.Fatal("no debe haber peticiones")
	}
}

func TestEquipmentTypes(t *testing.T) {
	f, _ := authedSession(t)
	f.Routes["/api/equipment-type"] = `[{"_id":"t1","name":"Chiller","subtypes":[{"_id":"s1","name":"Enfriado por aire"},{"_id":"s2","name":"Enfriado por agua"}]}]`
	f.Routes["/api/refrigerante"] = `{"success":true,"data":[{"_id":"r1","nombre":"R410A"},{"_id":"r2","nombre":"R22"}]}`
	stdout, stderr, code := run(t, "equipment", "types")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	for _, want := range []string{"Tipos (1)", "Chiller", "Enfriado por aire, Enfriado por agua", "Refrigerantes (2)", "R410A", "Controles (7)", "Termostato programable", "Control remoto"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("falta %q en:\n%s", want, stdout)
		}
	}
	jsonOut, _, code := run(t, "equipment", "types", "--json")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	var payload struct {
		Types        []map[string]any `json:"types"`
		Refrigerants []map[string]any `json:"refrigerants"`
		Controls     []string         `json:"controls"`
	}
	if err := json.Unmarshal([]byte(jsonOut), &payload); err != nil || len(payload.Types) != 1 || len(payload.Refrigerants) != 2 || len(payload.Controls) != 7 {
		t.Fatalf("%v: %s", err, jsonOut)
	}
}

func TestInvalidIDIsUsageError(t *testing.T) {
	f, _ := authedSession(t)
	for _, args := range [][]string{
		{"equipment", "show", "abc"},
		{"equipment", "history", "5f00000000000000000000zz"},
		{"equipment", "show"},
	} {
		_, stderr, code := run(t, append(args, "--json")...)
		if code != 2 {
			t.Errorf("%v: exit %d, want 2", args, code)
		}
		var payload map[string]any
		if err := json.Unmarshal([]byte(stderr), &payload); err != nil || payload["category"] != "usage" {
			t.Errorf("%v: stderr %q", args, stderr)
		}
	}
	if len(f.Requests) != 0 {
		t.Fatalf("no debe haber peticiones: %v", f.Requests)
	}
}

func TestRetriesOnceAfter401WithCredentials(t *testing.T) {
	f, configDir, _ := newFake(t)
	writeSession(t, configDir, "viejo.token.vencido")
	t.Setenv("SIYS_EMAIL", "tec@example.com")
	t.Setenv("SIYS_PASSWORD", "secreto")
	f.Routes["/api/equipment"] = listBody
	_, stderr, code := run(t, "equipment", "list", "--subsidiary", subsidiaryID, "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if f.Logins != 1 || f.Count("GET /api/equipment") != 2 {
		t.Fatalf("logins %d, peticiones %v", f.Logins, f.Requests)
	}
	if readSessionToken(t, configDir) != f.Valid {
		t.Fatal("la sesión nueva debe guardarse")
	}
}

func TestNo401RetryWithoutCredentials(t *testing.T) {
	f, configDir, _ := newFake(t)
	writeSession(t, configDir, "viejo.token.vencido")
	_, _, code := run(t, "equipment", "list", "--subsidiary", subsidiaryID)
	if code != 3 {
		t.Fatalf("exit %d, want 3", code)
	}
	if f.Logins != 0 || f.Count("GET /api/equipment") != 1 {
		t.Fatalf("sin credenciales no hay reintento: %v", f.Requests)
	}
}

func TestPersistent401StopsAfterOneRetry(t *testing.T) {
	f, configDir, _ := newFake(t)
	writeSession(t, configDir, "viejo.token.vencido")
	t.Setenv("SIYS_EMAIL", "tec@example.com")
	t.Setenv("SIYS_PASSWORD", "secreto")
	f.DenyAll = true
	if _, _, code := run(t, "equipment", "list", "--subsidiary", subsidiaryID); code != 3 {
		t.Fatalf("exit %d, want 3", code)
	}
	if f.Logins != 1 || f.Count("GET /api/equipment") != 2 {
		t.Fatalf("un solo reintento: logins %d, %v", f.Logins, f.Requests)
	}
}

func TestMissingSessionLogsInAutomatically(t *testing.T) {
	f, configDir, _ := newFake(t)
	t.Setenv("SIYS_EMAIL", "tec@example.com")
	t.Setenv("SIYS_PASSWORD", "secreto")
	f.Routes["/api/equipment"] = listBody
	if _, stderr, code := run(t, "equipment", "list", "--subsidiary", subsidiaryID); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if f.Logins != 1 || readSessionToken(t, configDir) != f.Valid {
		t.Fatal("debe iniciar sesión y guardarla")
	}
}

func TestArchiveFailureNeverBreaksRead(t *testing.T) {
	f, configDir, cacheDir := newFake(t)
	writeSession(t, configDir, f.Valid)
	// SIYS_CACHE_DIR apunta a un archivo: la caché no se puede abrir.
	if err := os.WriteFile(cacheDir, []byte("no es carpeta"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.Routes["/api/equipment"] = listBody
	stdout, stderr, code := run(t, "equipment", "list", "--subsidiary", subsidiaryID)
	if code != 0 || !strings.Contains(stdout, "Total: 2 equipos") {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if stderr != "" {
		t.Fatalf("sin --debug el fallo es silencioso: %q", stderr)
	}
	_, stderr, code = run(t, "equipment", "list", "--subsidiary", subsidiaryID, "--debug")
	if code != 0 || !strings.Contains(stderr, "no se archivó") {
		t.Fatalf("con --debug debe avisar: exit %d, %q", code, stderr)
	}
	if strings.Contains(stderr, f.Valid) {
		t.Fatal("nunca imprimir el token")
	}
}

func TestNoResiduesOutsideTemp(t *testing.T) {
	f, configDir := authedSession(t)
	f.Routes["/api/equipment"] = listBody
	if _, _, code := run(t, "equipment", "list", "--subsidiary", subsidiaryID); code != 0 {
		t.Fatal("falló")
	}
	entries, err := os.ReadDir(configDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != "session.json" {
			t.Errorf("archivo inesperado en la carpeta de configuración: %s", filepath.Join(configDir, e.Name()))
		}
	}
}
