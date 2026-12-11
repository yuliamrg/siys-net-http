package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Identificadores fijos del mundo simulado de pruebas.
const (
	customerID  = "5f00000000000000000000c1"
	typeExpID   = "5f0000000000000000000a01"
	typeChilID  = "5f0000000000000000000a02"
	subMiniID   = "5f0000000000000000000b01"
	subCassID   = "5f0000000000000000000b02"
	subAirID    = "5f0000000000000000000b03"
	refR410ID   = "5f0000000000000000000d01"
	refR22ID    = "5f0000000000000000000d02"
	locationID  = "5f0000000000000000000e01"
	equipmentB  = "5f00000000000000000000bb"
	typesBody   = `[{"_id":"` + typeExpID + `","name":"Expansión Directa","subtypes":[{"_id":"` + subMiniID + `","name":"Mini Split"},{"_id":"` + subCassID + `","name":"Cassette"}]},{"_id":"` + typeChilID + `","name":"Chiller","subtypes":[{"_id":"` + subAirID + `","name":"Enfriado por aire"}]}]`
	refrigBody  = `{"success":true,"data":[{"_id":"` + refR410ID + `","nombre":"R410A"},{"_id":"` + refR22ID + `","nombre":"R22"},{"_id":"5f0000000000000000000d03","nombre":"R134A"},{"_id":"5f0000000000000000000d04","nombre":"R134A"}]}`
	equipmentA1 = `{"_id":"` + equipmentID + `","name":"Evaporadora 1","type":{"_id":"` + typeExpID + `","name":"Expansión Directa","subtypes":[{"_id":"` + subMiniID + `","name":"Mini Split"},{"_id":"` + subCassID + `","name":"Cassette"}]},"sub_type":"` + subMiniID + `","state":1,"valid":false,"instalacion":2019,` +
		`"subsidiary":{"_id":"` + subsidiaryID + `","name":"Regional Barranquilla","customer":{"_id":"` + customerID + `","name":"Coopidrogas"}},` +
		`"brand":"Carrier","model":"X1","serial":"S-001","capacity":"20100 Btu/h","refrigerant":"R-410A","control":"PLC","plate_phases":1,"location":null,"supply_zone":"Piso 2","observations":"obs",` +
		`"filters":[{"type":"Plano","width":20,"height":25,"thinkness":1,"quantity":2}],"bands":[{"ref":"A42","qty":2}],"capacitors":[],"materials":[],` +
		`"photos":[],"files":[],"countFiles":0,"father":null,"dateLastMaintenance":"2026-01-01","obsum":"x","um":"u","usuario_um":"v","created_by":"z","created_at":"2026-01-01","update_at":"2026-02-01","__v":3}`
)

// failure inyecta un fallo en la primera mutación que coincide con "MÉTODO /ruta".
type failure struct {
	Status int                      // 0 = 200
	Abort  bool                     // corta la conexión (error de transporte)
	Skip   bool                     // no aplica el efecto
	Side   func(rec map[string]any) // efecto colateral sobre el equipo
}

type mutationLog struct {
	Method string
	Path   string
	Body   map[string]any
	Raw    string
}

// world es un SIYS simulado con estado: equipos, catálogos y fallos inyectables.
type world struct {
	records   map[string]map[string]any
	order     []string
	maint     map[string]int
	locations string
	fail      map[string]*failure
	// readFailsAfterWrite: lecturas de esta ruta responden 500 tras la primera mutación.
	readFailsAfterWrite map[string]bool
	softDelete          bool
	importMax           int // si > 0, una importación solo crea las primeras N filas
	Log                 []mutationLog
	nextID              int
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{
		records: map[string]map[string]any{}, maint: map[string]int{},
		locations: `[{"_id":"` + locationID + `","name":"Piso 1","children":[]}]`,
		fail:      map[string]*failure{}, readFailsAfterWrite: map[string]bool{}, nextID: 1,
	}
	w.add(t, equipmentA1)
	return w
}

func (w *world) add(t *testing.T, raw string) map[string]any {
	t.Helper()
	var rec map[string]any
	if err := json.Unmarshal([]byte(raw), &rec); err != nil {
		t.Fatal(err)
	}
	id := rec["_id"].(string)
	w.records[id] = rec
	w.order = append(w.order, id)
	return rec
}

func (w *world) typeObject(id string) any {
	var types []map[string]any
	_ = json.Unmarshal([]byte(typesBody), &types)
	for _, ty := range types {
		if ty["_id"] == id {
			return ty
		}
	}
	return id
}

func (w *world) subsidiaryObject() any {
	var sub map[string]any
	_ = json.Unmarshal([]byte(`{"_id":"`+subsidiaryID+`","name":"Regional Barranquilla","customer":{"_id":"`+customerID+`","name":"Coopidrogas"}}`), &sub)
	return sub
}

func (w *world) count(method, path string) int {
	n := 0
	for _, m := range w.Log {
		if m.Method == method && m.Path == path {
			n++
		}
	}
	return n
}

// install conecta el mundo al servidor de pruebas.
func (w *world) install(f *fakeSIYS) {
	f.Custom = func(rw http.ResponseWriter, r *http.Request) bool { return w.handle(rw, r) }
}

func writeJSON(rw http.ResponseWriter, status int, v any) {
	rw.Header().Set("content-type", "application/json")
	rw.WriteHeader(status)
	_ = json.NewEncoder(rw).Encode(v)
}

func (w *world) handle(rw http.ResponseWriter, r *http.Request) bool {
	if r.Method == http.MethodGet {
		return w.read(rw, r)
	}
	raw, _ := io.ReadAll(r.Body)
	entry := mutationLog{Method: r.Method, Path: r.URL.Path, Raw: string(raw)}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &entry.Body)
	}
	if r.Header.Get("content-type") != "application/json" {
		http.Error(rw, "content-type", http.StatusUnsupportedMediaType)
		return true
	}
	w.Log = append(w.Log, entry)
	fl := w.fail[r.Method+" "+r.URL.Path]
	if fl == nil || !fl.Skip {
		w.apply(entry)
		if fl != nil && fl.Side != nil {
			if rec := w.records[entry.idFromPath()]; rec != nil {
				fl.Side(rec)
			}
		}
	}
	if fl != nil && fl.Abort {
		panic(http.ErrAbortHandler)
	}
	if fl != nil && fl.Status >= 400 {
		http.Error(rw, "fallo inyectado", fl.Status)
		return true
	}
	writeJSON(rw, http.StatusOK, map[string]any{"ok": true})
	return true
}

func (m mutationLog) idFromPath() string {
	for _, part := range strings.Split(m.Path, "/") {
		if len(part) == 24 {
			return part
		}
	}
	if id, ok := m.Body["_id"].(string); ok {
		return id
	}
	if id, ok := m.Body["equipment"].(string); ok {
		return id
	}
	return ""
}

func (w *world) read(rw http.ResponseWriter, r *http.Request) bool {
	path := r.URL.Path
	if w.readFailsAfterWrite[path] && len(w.Log) > 0 {
		http.Error(rw, "lectura caída", http.StatusInternalServerError)
		return true
	}
	q := r.URL.Query()
	switch {
	case path == "/api/equipment-type":
		rw.Header().Set("content-type", "application/json")
		_, _ = rw.Write([]byte(typesBody))
	case path == "/api/refrigerante":
		rw.Header().Set("content-type", "application/json")
		_, _ = rw.Write([]byte(refrigBody))
	case path == "/api/crud/findOne":
		var filter map[string]string
		_ = json.Unmarshal([]byte(q.Get("f")), &filter)
		if q.Get("c") != "subsidiaries" || filter["_id"] != subsidiaryID || q.Get("p") != `{"customer":1,"name":1}` {
			writeJSON(rw, 200, nil)
			return true
		}
		writeJSON(rw, 200, map[string]any{"_id": subsidiaryID, "name": "Regional Barranquilla", "customer": customerID})
	case path == "/api/location":
		rw.Header().Set("content-type", "application/json")
		_, _ = rw.Write([]byte(w.locations))
	case path == "/api/equipment":
		list := []any{}
		for _, id := range w.order {
			if rec := w.records[id]; rec != nil && rec["_deleted"] == nil {
				list = append(list, rec)
			}
		}
		writeJSON(rw, 200, list)
	case path == "/api/maintenance/by-filter":
		list := []any{}
		for i := 0; i < w.maint[q.Get("equipment")]; i++ {
			list = append(list, map[string]any{"_id": fmt.Sprintf("m%d", i)})
		}
		writeJSON(rw, 200, list)
	case strings.HasPrefix(path, "/api/equipment/") && strings.HasSuffix(path, "/detail"):
		rec := w.records[strings.Split(path, "/")[3]]
		if rec == nil {
			http.NotFound(rw, r)
			return true
		}
		writeJSON(rw, 200, rec)
	case strings.HasPrefix(path, "/api/equipment/") && strings.HasSuffix(path, "/files"):
		rec := w.records[strings.Split(path, "/")[3]]
		if rec == nil {
			http.NotFound(rw, r)
			return true
		}
		files, _ := rec["files"].([]any)
		writeJSON(rw, 200, files)
	default:
		return false
	}
	return true
}

func (w *world) newID() string {
	id := fmt.Sprintf("5f00000000000000000a%04d", w.nextID)
	w.nextID++
	return id
}

func (w *world) create(body map[string]any) string {
	rec := map[string]any{"photos": []any{}, "files": []any{}, "state": float64(1), "valid": false}
	for k, v := range body {
		switch k {
		case "type":
			rec[k] = w.typeObject(v.(string))
		case "subsidiary":
			rec[k] = w.subsidiaryObject()
		default:
			rec[k] = v
		}
	}
	id := w.newID()
	rec["_id"] = id
	w.records[id] = rec
	w.order = append(w.order, id)
	return id
}

func (w *world) apply(m mutationLog) {
	parts := strings.Split(strings.Trim(m.Path, "/"), "/") // api equipment {id} ...
	rec := w.records[m.idFromPath()]
	switch {
	case m.Method == "POST" && m.Path == "/api/equipment":
		w.create(m.Body)
	case m.Method == "POST" && m.Path == "/api/equipment/import":
		rows, _ := m.Body["data"].([]any)
		for i, row := range rows {
			if w.importMax > 0 && i >= w.importMax {
				break
			}
			w.create(row.(map[string]any))
		}
	case m.Method == "PUT" && m.Path == "/api/equipment":
		if rec == nil {
			return
		}
		for k, v := range m.Body {
			switch k {
			case "_id", "subsidiary", "customer":
			case "type":
				rec[k] = w.typeObject(v.(string))
			default:
				rec[k] = v
			}
		}
	case m.Method == "PUT" && m.Path == "/api/equipment/set-location":
		if rec == nil {
			return
		}
		if v := m.Body["location"]; v != nil {
			rec["location"] = map[string]any{"_id": v}
		}
		if v := m.Body["father"]; v != nil {
			rec["father"] = map[string]any{"_id": v}
		}
	case m.Method == "DELETE" && len(parts) == 4 && parts[3] == "down":
		rec["state"] = float64(4)
	case m.Method == "POST" && len(parts) == 4 && parts[3] == "up":
		rec["state"] = float64(1)
	case m.Method == "DELETE" && len(parts) == 3:
		if w.softDelete {
			rec["_deleted"] = true
		} else {
			delete(w.records, m.idFromPath())
		}
	case m.Method == "POST" && len(parts) == 4 && (parts[3] == "photo" || parts[3] == "file"):
		key := parts[3] + "s"
		list, _ := rec[key].([]any)
		name, _ := m.Body["name"].(string)
		if parts[3] == "file" {
			name, _ = m.Body["fileName"].(string)
		}
		rec[key] = append(list, map[string]any{"_id": w.newID(), "name": name})
	case m.Method == "DELETE" && len(parts) == 5 && (parts[3] == "photo" || parts[3] == "file"):
		key := parts[3] + "s"
		list, _ := rec[key].([]any)
		var kept []any
		for _, it := range list {
			if it.(map[string]any)["_id"] != parts[4] {
				kept = append(kept, it)
			}
		}
		if kept == nil {
			kept = []any{}
		}
		rec[key] = kept
	}
}

// writeFile crea un archivo de prueba y devuelve su ruta.
func writeFile(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// authedWorld deja sesión válida y el mundo simulado instalado.
func authedWorld(t *testing.T) (*fakeSIYS, *world) {
	t.Helper()
	f, _ := authedSession(t)
	w := newWorld(t)
	w.install(f)
	return f, w
}

// readAudit devuelve la única auditoría escrita en la carpeta de pruebas.
func readAudit(t *testing.T, f *fakeSIYS) (string, map[string]any) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(f.AuditDir, "equipment-*.json"))
	if err != nil || len(files) != 1 {
		t.Fatalf("auditorías: %v %v", files, err)
	}
	raw, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	var audit map[string]any
	if err := json.Unmarshal(raw, &audit); err != nil {
		t.Fatalf("auditoría inválida: %v", err)
	}
	if strings.Contains(string(raw), f.Valid) {
		t.Fatal("la auditoría no puede contener el token")
	}
	return files[0], audit
}

func decodeResult(t *testing.T, stdout string) map[string]any {
	t.Helper()
	var res map[string]any
	if err := json.Unmarshal([]byte(stdout), &res); err != nil {
		t.Fatalf("salida JSON inválida: %v\n%s", err, stdout)
	}
	return res
}

func itemsOf(res map[string]any) []map[string]any {
	var out []map[string]any
	for _, it := range res["items"].([]any) {
		out = append(out, it.(map[string]any))
	}
	return out
}
