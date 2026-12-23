package application

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/yuliamrg/siys-net-http/internal/catalog"
)

// selectionAPI entrega respuestas por ruta exacta (con query) y guarda las lecturas.
type selectionAPI struct {
	mu     sync.Mutex
	routes map[string][]string
	paths  []string
}

func newSelectionAPI() *selectionAPI { return &selectionAPI{routes: map[string][]string{}} }

func (a *selectionAPI) Set(path, body string) *selectionAPI {
	a.routes[path] = []string{body}
	return a
}

func (a *selectionAPI) SetPages(path string, bodies ...string) *selectionAPI {
	a.routes[path] = append([]string{}, bodies...)
	return a
}

func (a *selectionAPI) GetRaw(_ context.Context, path string) ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.paths = append(a.paths, path)
	queue := a.routes[path]
	if len(queue) == 0 {
		return []byte(`[]`), nil
	}
	body := queue[0]
	if len(queue) > 1 {
		a.routes[path] = queue[1:]
	}
	return []byte(body), nil
}

func (a *selectionAPI) Calls() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.paths...)
}

func selectionMaster(t *testing.T, rows [][3]any) (string, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "base.sqlite3")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE local_dm_sedes (
		sede_id INTEGER PRIMARY KEY,
		nombre TEXT,
		siys_id TEXT UNIQUE,
		estado TEXT NOT NULL DEFAULT 'activa'
	)`); err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if _, err := db.Exec("INSERT INTO local_dm_sedes(sede_id, nombre, siys_id) VALUES (?, ?, ?)", row[0], row[1], row[2]); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	return path, hex.EncodeToString(sum[:])
}

func rowsForEquipment(t *testing.T, raw string) string {
	t.Helper()
	var rows []map[string]any
	if err := json.Unmarshal([]byte(raw), &rows); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	return string(encoded)
}

func TestSelectSitesEquipmentUsesMasterScopeAndKeepsInactive(t *testing.T) {
	database, before := selectionMaster(t, [][3]any{
		{1, "Sede Uno", "sid-1"},
		{2, "Sede Dos", "sid-2"},
		{3, "Sede Armenia", nil},
	})
	api := newSelectionAPI().
		Set("/equipment?subsidiary=sid-1", rowsForEquipment(t, `[
			{"_id":"eq-1","name":"Evaporadora","state":0,"subsidiary":{"_id":"sid-1"}},
			{"_id":"eq-2","name":"Chiller","state":2,"subsidiary":"sid-1"}
		]`)).
		Set("/equipment?subsidiary=sid-2", rowsForEquipment(t, `[
			{"_id":"eq-3","name":"Paquete","state":1,"subsidiary":{"_id":"sid-2"}}
		]`))

	result, err := newCatalog(api).SelectSites(context.Background(), catalog.Equipment, SelectionRequest{Database: database})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Rows) != 3 {
		t.Fatalf("filas inesperadas: %d", len(result.Rows))
	}
	if result.Rows[0].Get("_id").Str != "eq-1" || result.Rows[1].Get("_id").Str != "eq-2" {
		t.Fatal("los equipos inactivos deben conservarse")
	}
	if len(result.Scope.Pending) != 1 || result.Scope.Pending[0].Nombre != "Sede Armenia" {
		t.Fatalf("pendientes inesperadas: %+v", result.Scope.Pending)
	}
	if result.Scope.Subset || !result.RequestComplete || !result.GlobalComplete {
		t.Fatalf("cobertura inesperada: %+v", result)
	}
	if calls := api.Calls(); !reflect.DeepEqual(calls, []string{"/equipment?subsidiary=sid-1", "/equipment?subsidiary=sid-2"}) {
		t.Fatalf("lecturas inesperadas: %v", calls)
	}
	if raw, _ := os.ReadFile(database); len(raw) == 0 {
		t.Fatal("base maestra vacia")
	}
	sum := sha256.Sum256(mustRead(t, database))
	if hex.EncodeToString(sum[:]) != before {
		t.Fatal("la seleccion modifico la base maestra")
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestSelectSitesRejectsForeignSubsidiaryBeforeHTTP(t *testing.T) {
	database, _ := selectionMaster(t, [][3]any{
		{1, "Sede Uno", "sid-1"},
	})
	api := newSelectionAPI()
	_, err := newCatalog(api).SelectSites(context.Background(), catalog.Equipment, SelectionRequest{
		Database:   database,
		Subsidiary: []string{"sid-1", "sid-ajena"},
	})
	if err == nil || !strings.Contains(err.Error(), "ajena al maestro") {
		t.Fatalf("esperaba rechazo de sede ajena: %v", err)
	}
	if calls := api.Calls(); len(calls) != 0 {
		t.Fatalf("no debe consultar HTTP antes de rechazar: %v", calls)
	}
}

func TestSelectSitesSubsetOnlyQueriesRequestedMaster(t *testing.T) {
	database, _ := selectionMaster(t, [][3]any{
		{1, "Sede Uno", "sid-1"},
		{2, "Sede Dos", "sid-2"},
	})
	api := newSelectionAPI().Set("/equipment?subsidiary=sid-2", `[{"_id":"eq-1","subsidiary":{"_id":"sid-2"}}]`)
	result, err := newCatalog(api).SelectSites(context.Background(), catalog.Equipment, SelectionRequest{
		Database:   database,
		Subsidiary: []string{"sid-2"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Scope.Subset || result.Scope.Modalidad != "subconjunto" || result.GlobalComplete {
		t.Fatalf("cobertura de subconjunto inesperada: %+v", result)
	}
	if !result.RequestComplete || len(result.Rows) != 1 {
		t.Fatalf("resultado inesperado: %+v", result)
	}
	if calls := api.Calls(); !reflect.DeepEqual(calls, []string{"/equipment?subsidiary=sid-2"}) {
		t.Fatalf("solo debe consultar la sede pedida: %v", calls)
	}
}

func TestSelectSitesEquipmentValidatesRowsAndDeduplicates(t *testing.T) {
	database, _ := selectionMaster(t, [][3]any{{1, "Sede Uno", "sid-1"}})
	api := newSelectionAPI().Set("/equipment?subsidiary=sid-1", `[
		{"_id":"eq-1","name":"Igual","subsidiary":{"_id":"sid-1"}},
		{"name":"Igual","subsidiary":{"_id":"sid-1"},"_id":"eq-1"},
		{"_id":"eq-2","name":"Otra sede","subsidiary":{"_id":"sid-9"}},
		{"_id":"eq-3","name":"Sin sede"}
	]`)
	result, err := newCatalog(api).SelectSites(context.Background(), catalog.Equipment, SelectionRequest{Database: database})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Rows) != 1 || result.Rows[0].Get("_id").Str != "eq-1" {
		t.Fatalf("filas aceptadas inesperadas: %+v", result.Rows)
	}
	if result.Duplicates != 1 || result.DiscardedOutsideScope != 1 || result.DiscardedMissingSite != 1 {
		t.Fatalf("conteos inesperados: %+v", result)
	}
	if result.RequestComplete || result.GlobalComplete {
		t.Fatalf("una fila sin sede debe dejar la cobertura incompleta: %+v", result)
	}

	conflict := newSelectionAPI().Set("/equipment?subsidiary=sid-1", `[
		{"_id":"eq-1","name":"Uno","subsidiary":{"_id":"sid-1"}},
		{"_id":"eq-1","name":"Dos","subsidiary":{"_id":"sid-1"}}
	]`)
	_, err = newCatalog(conflict).SelectSites(context.Background(), catalog.Equipment, SelectionRequest{Database: database})
	if err == nil || !strings.Contains(err.Error(), "duplicada con conflicto") {
		t.Fatalf("esperaba rechazo de duplicado incompatible: %v", err)
	}
}

func orderPage(first, count, total int, site string) string {
	docs := make([]string, count)
	for i := range docs {
		docs[i] = fmt.Sprintf(`{"_id":"order-%d","subsidiary":{"_id":"%s"}}`, first+i, site)
	}
	return fmt.Sprintf(`{"docs":[%s],"total":%d}`, strings.Join(docs, ","), total)
}

func orderFirstPagePath(site, start, end string) string {
	filter := catalog.OrderFilter{Start: start, End: end, Subsidiary: site}
	var params catalog.Params
	params, _ = filter.Params()
	params.Set("page", "1")
	params.Set("limit", "100")
	return "/order/v2?" + params.Encode()
}

func TestSelectSitesOrdersUsesPeriodPaginationAndDetectsTruncation(t *testing.T) {
	database, _ := selectionMaster(t, [][3]any{{1, "Sede Uno", "sid-1"}})
	path1 := orderFirstPagePath("sid-1", "2026-01-01", "2026-01-31")
	// La página 2 solo cambia el número de página.
	path2 := strings.Replace(path1, "page=1", "page=2", 1)
	path3 := strings.Replace(path1, "page=1", "page=3", 1)
	api := newSelectionAPI().
		SetPages(path1, orderPage(1, 100, 230, "sid-1")).
		SetPages(path2, orderPage(101, 100, 230, "sid-1")).
		SetPages(path3, orderPage(201, 30, 230, "sid-1"))

	result, err := newCatalog(api).SelectSites(context.Background(), catalog.Orders, SelectionRequest{
		Database: database,
		Start:    "2026-01-01",
		End:      "2026-01-31",
		MaxPages: 3,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Rows) != 230 || result.PagesFetched != 3 || result.Truncated || !result.RequestComplete || !result.GlobalComplete {
		t.Fatalf("paginacion inesperada: rows=%d pages=%d truncated=%v complete=%v", len(result.Rows), result.PagesFetched, result.Truncated, result.RequestComplete)
	}
	for _, call := range api.Calls() {
		if !strings.Contains(call, "subsidiary=sid-1") || !strings.Contains(call, "start=2026-01-01") || !strings.Contains(call, "end=2026-01-31") {
			t.Fatalf("filtros nativos ausentes: %s", call)
		}
		if strings.Contains(call, "created_by") {
			t.Fatalf("orders no debe imponer created_by: %s", call)
		}
	}

	truncatedAPI := newSelectionAPI().SetPages(path1, orderPage(1, 100, 230, "sid-1"))
	truncated, err := newCatalog(truncatedAPI).SelectSites(context.Background(), catalog.Orders, SelectionRequest{
		Database: database,
		Start:    "2026-01-01",
		End:      "2026-01-31",
		MaxPages: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !truncated.Truncated || truncated.RequestComplete || truncated.GlobalComplete || len(truncated.Rows) != 100 {
		t.Fatalf("truncamiento inesperado: %+v", truncated)
	}
	if len(truncated.Warnings) == 0 || !strings.Contains(truncated.Warnings[0], "truncada") {
		t.Fatalf("falta advertencia de truncamiento: %v", truncated.Warnings)
	}
}

func TestSelectSitesQuotesUsesNativeBranchAndExplicitPeriod(t *testing.T) {
	database, _ := selectionMaster(t, [][3]any{{1, "Sede Uno", "sid-1"}})
	var params catalog.Params
	params.Set("sucursal", "sid-1")
	params.Set("fecha_busqueda", "1")
	params.Set("inicio", "2026-01-01T05:00:00.000Z")
	params.Set("fin", "2026-02-01T04:59:59.999Z")
	expectedPath := "/cotizacion?" + params.Encode()
	api := newSelectionAPI().Set(expectedPath, `[{"_id":"quote-1","sucursal":{"_id":"sid-1"}}]`)
	result, err := newCatalog(api).SelectSites(context.Background(), catalog.Quotes, SelectionRequest{
		Database: database,
		Start:    "2026-01-01",
		End:      "2026-01-31",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Rows) != 1 || result.Period == nil || result.Period.Start != "2026-01-01" || result.Period.End != "2026-01-31" {
		t.Fatalf("resultado de cotizaciones inesperado: %+v", result)
	}
	if calls := api.Calls(); !reflect.DeepEqual(calls, []string{expectedPath}) {
		t.Fatalf("consulta de cotizaciones inesperada: %v", calls)
	}
}

func TestSelectSitesRequiresPeriodAndRejectsUnknownModule(t *testing.T) {
	database, _ := selectionMaster(t, [][3]any{{1, "Sede Uno", "sid-1"}})
	api := newSelectionAPI()
	for _, module := range []catalog.Module{catalog.Orders, catalog.Quotes} {
		_, err := newCatalog(api).SelectSites(context.Background(), module, SelectionRequest{Database: database})
		if err == nil || !strings.Contains(err.Error(), "YYYY-MM-DD") {
			t.Fatalf("%s sin periodo debe fallar: %v", module, err)
		}
	}
	_, err := newCatalog(api).SelectSites(context.Background(), catalog.Clients, SelectionRequest{Database: database})
	if err == nil || !strings.Contains(err.Error(), "solo admite") {
		t.Fatalf("modulo no soportado debe fallar: %v", err)
	}
	if calls := api.Calls(); len(calls) != 0 {
		t.Fatalf("no debe consultar HTTP al rechazar parametros: %v", calls)
	}
	var typed *catalog.ErrOrderFilter
	if errors.As(err, &typed) {
		t.Fatal("el error de modulo no debe ser de filtro de ordenes")
	}
}

func TestFetchModuleWithExplicitSubsidiaryDoesNotFanOut(t *testing.T) {
	api := &script{pages: map[string][]string{"/equipment": {`[{"_id":"eq-1"}]`}}}
	var params catalog.Params
	params.Set("subsidiary", "sid-1")
	got, err := newCatalog(api).fetchModule(context.Background(), catalog.Equipment, params, 10, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(api.paths) != 1 || api.paths[0] != "/equipment?subsidiary=sid-1" || len(got.Rows) != 1 {
		t.Fatalf("con subsidiary explicito no debe hacer fan-out: %v %v", api.paths, got.Rows)
	}
}
