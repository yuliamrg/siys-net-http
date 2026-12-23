package application

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yuliamrg/siys-net-http/internal/basesync"
	"github.com/yuliamrg/siys-net-http/internal/catalog"
	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/fakeapi"
)

const contractFixture = "../basesync/testdata/contract.json"

var allSync = []catalog.Module{catalog.Clients, catalog.Sites, catalog.Users, catalog.Equipment, catalog.Orders}

// baseDatabase crea una Base sintética con la forma que declara el contrato.
func baseDatabase(t *testing.T) string {
	t.Helper()
	contract, err := basesync.LoadContract(contractFixture)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "base.sqlite3")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ddl := []string{
		"CREATE TABLE schema_migrations (version TEXT PRIMARY KEY)",
		"INSERT INTO schema_migrations VALUES ('" + contract.Schema.RequiredMigrations[0] + "')",
		`CREATE TABLE sync_fuentes (fuente TEXT NOT NULL, modulo TEXT NOT NULL, autoridad TEXT NOT NULL, alcance TEXT, filtros_json TEXT, observado_en TEXT,
			vigente_hasta TEXT, ttl_segundos INTEGER, cobertura_json TEXT, completa INTEGER NOT NULL DEFAULT 0, resultado TEXT NOT NULL, error_mensaje TEXT,
			intentos INTEGER NOT NULL DEFAULT 0, actualizado_en TEXT NOT NULL, PRIMARY KEY (fuente, modulo))`,
		"CREATE TABLE local_dm_clientes (cliente_id INTEGER PRIMARY KEY, nombre TEXT, siys_id TEXT)",
		"CREATE TABLE local_dm_sedes (sede_id INTEGER PRIMARY KEY, cliente_id INTEGER, nombre TEXT, siys_id TEXT, estado TEXT NOT NULL DEFAULT 'activa')",
		"INSERT INTO local_dm_clientes VALUES (1, 'Cliente', 'cli-1')",
		"INSERT INTO local_dm_sedes VALUES (1, 1, 'Uno', 'sid-1', 'activa'), (2, 1, 'Dos', 'sid-2', 'inactiva'), (3, 1, 'Pendiente', NULL, 'activa'), (4, 1, 'De otro', NULL, 'inactiva')",
	}
	for _, name := range contract.WriteOrder {
		table := contract.Tables[name]
		var parts []string
		for column, spec := range table.Columns {
			part := column + " " + spec.Type
			if !spec.Nullable {
				part += " NOT NULL"
			}
			if column == "detalle_json" {
				part += " CHECK (json_valid(detalle_json))"
			}
			parts = append(parts, part)
		}
		parts = append(parts, "PRIMARY KEY ("+strings.Join(table.PrimaryKey, ", ")+")")
		for _, key := range table.ForeignKeys {
			parts = append(parts, "FOREIGN KEY ("+strings.Join(key.Columns, ", ")+") REFERENCES "+key.References.Table+"("+strings.Join(key.References.Columns, ", ")+") ON DELETE "+key.OnDelete)
		}
		ddl = append(ddl, "CREATE TABLE "+name+" ("+strings.Join(parts, ", ")+")")
	}
	ddl = append(ddl, "CREATE TABLE local_dm_centros_costo (siys_cotizacion_id TEXT REFERENCES siys_fact_cotizaciones(siys_id) ON DELETE RESTRICT)")
	for _, statement := range ddl {
		if _, err := db.Exec(statement); err != nil {
			t.Fatalf("%v: %s", err, statement)
		}
	}
	return path
}

func ordersPath(site, start, end string) string {
	params, err := (catalog.OrderFilter{Start: start, End: end, Subsidiary: site}).Params()
	if err != nil {
		panic(err)
	}
	params.Set("page", "1")
	params.Set("limit", "100")
	return "/order/v2?" + params.Encode()
}

const (
	januaryStart, decemberEnd = "2026-01-01", "2026-12-23"
	orderOne                  = `{"_id":"or-1","code":"007","state":3,"type":{"_id":"t","name":"Preventivo"},"created_by":{"_id":"us-1"},"subsidiary":{"_id":"sid-1"},"customer":"cli-1","created_at":"2026-02-01T10:00:00.123Z","equipments":[{"_id":"eq-1"},{"_id":"eq-ajeno"}],"users":[{"_id":"us-2"}]}`
)

// siysWorld responde lo que SIYS devolvería para las dos sedes maestras.
func siysWorld(order string) *fakeapi.API {
	return fakeapi.New().
		Set("/customer", `[{"_id":"cli-1","name":"Cliente ","allowShowReport":true},{"_id":"cli-9","name":"Otro"}]`).
		Set("/subsidiary?customer=cli-1", `[{"_id":"sid-1","name":"Uno"},{"_id":"sid-2","name":"Dos","customer":{"_id":"cli-1"}},{"_id":"sid-9","name":"Ajena"}]`).
		Set("/user", `[{"_id":"us-1","name":"Creador","password":"secreta"},{"_id":"us-2","name":"Tecnico"},{"_id":"us-9","name":"Sin ordenes"}]`).
		Set("/equipment?subsidiary=sid-1", `[{"_id":"eq-1","name":"Chiller","model":null,"model_condenser":"MC","state":2,"subsidiary":"sid-1","type":{"_id":"ty","name":"Chiller"},"sub_type":{"_id":"st","name":"Aire"}}]`).
		Set("/equipment?subsidiary=sid-2", `[]`).
		Set(ordersPath("sid-1", januaryStart, decemberEnd), `{"docs":[`+order+`],"total":1}`).
		Set(ordersPath("sid-2", januaryStart, decemberEnd), `{"docs":[],"total":0}`)
}

func syncInput(database string, modules ...catalog.Module) BaseSyncInput {
	return BaseSyncInput{Database: database, Contract: contractFixture, Modules: modules, Start: januaryStart, End: decemberEnd}
}

func value(t *testing.T, database, query string) string {
	t.Helper()
	db, err := sql.Open("sqlite", database)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var out sql.NullString
	if err := db.QueryRow(query).Scan(&out); err != nil {
		t.Fatalf("%v: %s", err, query)
	}
	if !out.Valid {
		return "NULL"
	}
	return out.String
}

func expect(t *testing.T, database, query, want string) {
	t.Helper()
	if got := value(t, database, query); got != want {
		t.Errorf("%s = %q, se esperaba %q", query, got, want)
	}
}

func exitCode(t *testing.T, err error) int {
	t.Helper()
	typed, ok := err.(*clierr.Error)
	if !ok {
		t.Fatalf("se esperaba un error tipado: %v", err)
	}
	return typed.ExitCode()
}

func TestBaseSyncWritesMasterScopeAndIsIdempotent(t *testing.T) {
	database := baseDatabase(t)
	for range 2 {
		result, err := newCatalog(siysWorld(orderOne)).BaseSync(context.Background(), syncInput(database, allSync...))
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != "ok" || !slices.Equal(result.Sites.Pending, []string{"Pendiente"}) {
			t.Fatalf("resultado inesperado: %+v", result)
		}
	}
	for query, want := range map[string]string{
		"SELECT count(*) FROM siys_dm_clientes":                                                        "1",
		"SELECT count(*) FROM siys_dm_sedes":                                                           "2",
		"SELECT siys_cliente_id FROM siys_dm_sedes WHERE siys_id='sid-1'":                              "cli-1",
		"SELECT count(*) FROM siys_dm_usuarios":                                                        "2",
		"SELECT count(*) FROM siys_dm_usuarios WHERE detalle_json LIKE '%secreta%'":                    "0",
		"SELECT coalesce(modelo,'-')||modelo_condensadora||estado_raw FROM siys_fact_equipos":          "-MC2",
		"SELECT nombre FROM siys_dm_subtipos_equipo":                                                   "Aire",
		"SELECT codigo||siys_estado||estado_raw||creada_en FROM siys_fact_ordenes":                     "007332026-02-01T10:00:00.123Z",
		"SELECT group_concat(siys_equipo_id) FROM siys_rel_orden_equipos":                              "eq-1",
		"SELECT group_concat(siys_usuario_id) FROM siys_rel_orden_tecnicos":                            "us-2",
		"SELECT count(*) FROM sync_fuentes WHERE completa=1 AND resultado='ok' AND intentos=2":         "5",
		"SELECT json_extract(filtros_json,'$.periodo.inicio') FROM sync_fuentes WHERE modulo='orders'": januaryStart,
	} {
		expect(t, database, query, want)
	}
}

func TestBaseSyncDryRunDoesNotTouchTheDatabase(t *testing.T) {
	database := baseDatabase(t)
	before, _ := os.ReadFile(database)
	input := syncInput(database, allSync...)
	input.DryRun = true
	result, err := newCatalog(siysWorld(orderOne)).BaseSync(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	orders := result.Modules[4]
	if orders.Dependencies["siys_rel_orden_equipos"] != 1 || orders.Written != 0 {
		t.Fatalf("simulacion inesperada: %+v", orders)
	}
	if after, _ := os.ReadFile(database); string(after) != string(before) {
		t.Fatal("la simulacion modifico la base")
	}
	if _, err := os.Stat(database + ".writer.lock"); err == nil {
		t.Fatal("la simulacion tomo el bloqueo de escritor")
	}
}

func TestBaseSyncReplacesRelationsOfReadOrders(t *testing.T) {
	database := baseDatabase(t)
	if _, err := newCatalog(siysWorld(orderOne)).BaseSync(context.Background(), syncInput(database, allSync...)); err != nil {
		t.Fatal(err)
	}
	changed := strings.Replace(orderOne, `"users":[{"_id":"us-2"}]`, `"users":[{"_id":"us-1"}]`, 1)
	if _, err := newCatalog(siysWorld(changed)).BaseSync(context.Background(), syncInput(database, catalog.Orders)); err != nil {
		t.Fatal(err)
	}
	expect(t, database, "SELECT group_concat(siys_usuario_id) FROM siys_rel_orden_tecnicos", "us-1")
}

// Ni una sola sede ni un rango corto pueden hacer parecer actualizado todo el módulo.
func TestBaseSyncNarrowRunsPublishRowsWithoutRefreshingTheModule(t *testing.T) {
	database := baseDatabase(t)
	if _, err := newCatalog(siysWorld(orderOne)).BaseSync(context.Background(), syncInput(database, allSync...)); err != nil {
		t.Fatal(err)
	}
	state := "SELECT group_concat(modulo||observado_en||intentos||filtros_json) FROM (SELECT * FROM sync_fuentes ORDER BY modulo)"
	before := value(t, database, state)

	updated := strings.Replace(orderOne, `"state":3`, `"state":6`, 1)
	subset := syncInput(database, allSync...)
	subset.Subsidiary = []string{"sid-1"}
	result, err := newCatalog(siysWorld(updated)).BaseSync(context.Background(), subset)
	if err != nil {
		t.Fatal(err)
	}
	if result.Scope != "subconjunto" || result.Modules[4].UpdatesState {
		t.Fatalf("subconjunto inesperado: %+v", result)
	}
	expect(t, database, "SELECT siys_estado FROM siys_fact_ordenes", "6")
	expect(t, database, state, before)

	short := syncInput(database, catalog.Orders)
	short.Start = "2026-12-01"
	api := siysWorld(orderOne).
		Set(ordersPath("sid-1", "2026-12-01", decemberEnd), `{"docs":[`+orderOne+`],"total":1}`).
		Set(ordersPath("sid-2", "2026-12-01", decemberEnd), `{"docs":[],"total":0}`)
	result, err = newCatalog(api).BaseSync(context.Background(), short)
	if err != nil {
		t.Fatal(err)
	}
	if result.Modules[0].UpdatesState || len(result.Modules[0].Warnings) == 0 {
		t.Fatalf("un periodo menor debe avisar y no refrescar: %+v", result.Modules[0])
	}
	expect(t, database, "SELECT siys_estado FROM siys_fact_ordenes", "3")
	expect(t, database, state, before)
}

func TestBaseSyncRejectsIncompleteModuleAndKeepsLastCut(t *testing.T) {
	database := baseDatabase(t)
	if _, err := newCatalog(siysWorld(orderOne)).BaseSync(context.Background(), syncInput(database, allSync...)); err != nil {
		t.Fatal(err)
	}
	cut := "SELECT observado_en||completa||cobertura_json FROM sync_fuentes WHERE modulo='sites'"
	before := value(t, database, cut)
	missing := siysWorld(orderOne).Set("/subsidiary?customer=cli-1", `[{"_id":"sid-1","name":"Renombrada"}]`)
	result, err := newCatalog(missing).BaseSync(context.Background(), syncInput(database, catalog.Sites, catalog.Equipment))
	if exitCode(t, err) != 7 {
		t.Fatalf("se esperaba el codigo 7: %v", err)
	}
	if result.Modules[0].Status != "rechazado" || result.Modules[1].Status != "ok" || !slices.Equal(result.Sites.Absent, []string{"sid-2"}) {
		t.Fatalf("resultado inesperado: %+v", result)
	}
	expect(t, database, "SELECT nombre FROM siys_dm_sedes WHERE siys_id='sid-1'", "Uno")
	expect(t, database, cut, before)
	expect(t, database, "SELECT resultado||intentos FROM sync_fuentes WHERE modulo='sites'", "error2")
	expect(t, database, "SELECT resultado FROM sync_fuentes WHERE modulo='equipment'", "ok")
}

func TestBaseSyncRevertsTheModuleWhenARowIsInvalid(t *testing.T) {
	database := baseDatabase(t)
	noCreator := strings.Replace(orderOne, `"created_by":{"_id":"us-1"},`, "", 1)
	_, err := newCatalog(siysWorld(noCreator)).BaseSync(context.Background(), syncInput(database, catalog.Orders))
	if exitCode(t, err) != 6 {
		t.Fatalf("se esperaba el codigo 6: %v", err)
	}
	expect(t, database, "SELECT count(*) FROM siys_fact_ordenes", "0")
	expect(t, database, "SELECT count(*) FROM siys_dm_usuarios", "0")
	expect(t, database, "SELECT resultado||completa FROM sync_fuentes WHERE modulo='orders'", "error0")
}

func TestBaseSyncRejectsBeforeReadingSIYS(t *testing.T) {
	database := baseDatabase(t)
	unmigrated := baseDatabase(t)
	db, err := sql.Open("sqlite", unmigrated)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("DELETE FROM schema_migrations"); err != nil {
		t.Fatal(err)
	}
	db.Close()

	foreign := syncInput(database, catalog.Equipment)
	foreign.Subsidiary = []string{"sid-9"}
	noPeriod := syncInput(database, catalog.Orders)
	noPeriod.Start = ""
	quotesNoPeriod := syncInput(database, catalog.Quotes)
	quotesNoPeriod.End = ""
	badContract := syncInput(database, catalog.Equipment)
	badContract.Contract = filepath.Join(t.TempDir(), "otro.json")
	raw, _ := os.ReadFile(contractFixture)
	var fixture map[string]any
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	fixture["contract_version"] = "9.9.9"
	raw, _ = json.Marshal(fixture)
	if err := os.WriteFile(badContract.Contract, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		input BaseSyncInput
		code  int
	}{
		"sede ajena":               {foreign, 2},
		"sin periodo":              {noPeriod, 2},
		"cotizaciones sin periodo": {quotesNoPeriod, 2},
		"contrato distinto":        {badContract, 2},
		"base sin la migracion":    {syncInput(unmigrated, catalog.Equipment), 6},
	} {
		api := siysWorld(orderOne)
		_, err := newCatalog(api).BaseSync(context.Background(), c.input)
		if err == nil || exitCode(t, err) != c.code {
			t.Errorf("%s: se esperaba el codigo %d: %v", name, c.code, err)
		}
		if calls := api.Calls(); len(calls) != 0 {
			t.Errorf("%s: no debia consultar SIYS: %v", name, calls)
		}
	}
}

func quotesPath(site string) string {
	return "/cotizacion?sucursal=" + site + "&fecha_busqueda=1&inicio=2026-01-01T05%3A00%3A00.000Z&fin=2026-12-24T04%3A59%3A59.999Z"
}

func TestBaseSyncWritesQuotesWithValuesPerItem(t *testing.T) {
	database := baseDatabase(t)
	const head = `"anio":2026,"fecha":"2026-03-01T10:00:00Z","iva":19,"cliente":{"_id":"cli-1"},"sucursal":{"_id":"sid-1"},"estado":{"nombre":"Aprobado"}`
	const line = `{"_id":"ar-2","tipo":1,"descripcion":" Banda  tipo B ","unidad":"UND","cantidad":3,"factorVenta":60,"materiales":{"valor":100,"desglose":[{"item":"banda","valor":100}]},"viaticos":{"valor":20}}`
	const full = `{"_id":"co-1","fullCode":"C2026001","titulo":"Cambio de banda ","descuento":0,` + head + `,"articulos":[{"_id":"ar-1","tipo":0,"descripcion":"UMA 3"},` + line + `]}`
	list := `[` + full + `,{"_id":"co-2","fullCode":"C2026002",` + head + `}]`
	detail := `{"_id":"co-2","fullCode":"C2026002","descuento":null,` + head + `,"articulos":[` + line + `]}`
	world := func(list string) *fakeapi.API {
		return siysWorld(orderOne).Set(quotesPath("sid-1"), list).Set(quotesPath("sid-2"), `[]`).Set("/cotizacion/co-2", detail)
	}
	for range 2 {
		result, err := newCatalog(world(list)).BaseSync(context.Background(), syncInput(database))
		if err != nil {
			t.Fatal(err)
		}
		quotes := result.Modules[5]
		if len(result.Modules) != 6 || quotes.Written != 2 || !quotes.UpdatesState || len(quotes.Warnings) != 1 || !strings.Contains(quotes.Warnings[0], "C2026002") {
			t.Fatalf("resultado inesperado: %+v", quotes)
		}
	}
	for query, want := range map[string]string{
		"SELECT titulo||'|'||estado||'|'||subtotal||'|'||valor_total FROM siys_fact_cotizaciones WHERE siys_id='co-1'":                                                                                                         "Cambio de banda|Aprobado|600|714",
		"SELECT valor_total FROM siys_fact_cotizaciones WHERE siys_id='co-2'":                                                                                                                                                  "714",
		"SELECT group_concat(posicion||':'||coalesce(total_linea,'-')) FROM siys_fact_cotizacion_items WHERE siys_cotizacion_id='co-1'":                                                                                        "0:-,1:600",
		"SELECT descripcion||'|'||costo_materiales||'|'||costo_viaticos||'|'||costo_unitario_base||'|'||precio_unitario||'|'||siys_articulo_id FROM siys_fact_cotizacion_items WHERE siys_cotizacion_id='co-1' AND posicion=1": "Banda tipo B|100|20|120|200|ar-2",
		"SELECT json_extract(detalle_json,'$.materiales.desglose[0].item') FROM siys_fact_cotizacion_items WHERE siys_cotizacion_id='co-2'":                                                                                    "banda",
	} {
		expect(t, database, query, want)
	}

	// Un artículo retirado en SIYS desaparece; la otra cotización no se toca.
	shorter := strings.Replace(list, `{"_id":"ar-1","tipo":0,"descripcion":"UMA 3"},`, "", 1)
	if _, err := newCatalog(world(shorter)).BaseSync(context.Background(), syncInput(database, catalog.Quotes)); err != nil {
		t.Fatal(err)
	}
	expect(t, database, "SELECT count(*) FROM siys_fact_cotizacion_items WHERE siys_cotizacion_id='co-1'", "1")
	expect(t, database, "SELECT count(*) FROM siys_fact_cotizacion_items", "2")
}
