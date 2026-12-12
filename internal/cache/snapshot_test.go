package cache

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/catalog"
	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

func loadRows(t *testing.T) []*jsvalue.Value {
	t.Helper()
	raw, err := os.ReadFile("testdata/input.json")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := jsvalue.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return parsed.Arr
}

// dump devuelve las filas de una consulta como mapas JSON genéricos.
func dump(t *testing.T, store *Store, query string) []any {
	t.Helper()
	rows, err := store.db.Query(query)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	columns, _ := rows.Columns()
	out := []any{}
	for rows.Next() {
		values := make([]any, len(columns))
		pointers := make([]any, len(columns))
		for i := range values {
			pointers[i] = &values[i]
		}
		if err := rows.Scan(pointers...); err != nil {
			t.Fatal(err)
		}
		entry := map[string]any{}
		for i, column := range columns {
			entry[column] = values[i]
		}
		out = append(out, entry)
	}
	raw, _ := json.Marshal(out)
	var generic []any
	_ = json.Unmarshal(raw, &generic)
	return generic
}

// TestSnapshotsMatchTypeScript compara las filas de las tres tablas con las que produjo
// saveCacheSnapshot de src/cache.ts (tsx + better-sqlite3) con las mismas entradas
// (testdata/db.json, generado por la versión TypeScript).
func TestSnapshotsMatchTypeScript(t *testing.T) {
	store, _ := openTemp(t)
	rows := loadRows(t)
	fetched := time.Date(2026, 12, 9, 10, 11, 12, 345_000_000, time.UTC)

	var orders catalog.Params
	orders.Set("start", "2026-01-01")
	orders.Set("end", "2026-12-09")
	orders.SetList("range[]", `"2026-01-01T05:00:00.000Z"`, `"2026-12-10T04:59:59.999Z"`)
	orders.Set("code", "")
	var quotes catalog.Params
	quotes.Set("fecha_busqueda", "1")
	quotes.Set("inicio", "2026-01-01T05:00:00.000Z")
	quotes.Set("fin", "2026-12-09T10:29:59.999Z")

	steps := []struct {
		scope catalog.Scope
		rows  []*jsvalue.Value
		meta  Meta
	}{
		{catalog.Scope{Module: catalog.Users}, rows, Meta{PagesFetched: 2, TotalAvailable: ptr(3), FetchedAt: fetched}},
		{catalog.Scope{Module: catalog.Orders, Params: orders}, rows[:2], Meta{PagesFetched: 1, FetchedAt: fetched}},
		{catalog.Scope{Module: catalog.Quotes, Params: quotes}, rows[1:], Meta{PagesFetched: 1, Truncated: true, FetchedAt: fetched}},
	}
	for _, step := range steps {
		if err := store.SaveSnapshot(step.scope, step.rows, step.meta); err != nil {
			t.Fatal(err)
		}
	}

	raw, err := os.ReadFile("testdata/db.json")
	if err != nil {
		t.Fatal(err)
	}
	var want struct {
		Records   []any `json:"records"`
		Snapshots []any `json:"snapshots"`
		Members   []any `json:"members"`
	}
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	checks := []struct {
		name  string
		query string
		want  []any
	}{
		{"cache_records", "SELECT * FROM cache_records ORDER BY module, record_id", want.Records},
		{"cache_snapshots", "SELECT * FROM cache_snapshots ORDER BY snapshot_id", want.Snapshots},
		{"cache_snapshot_records", "SELECT * FROM cache_snapshot_records ORDER BY snapshot_id, ordinal", want.Members},
	}
	for _, c := range checks {
		got := dump(t, store, c.query)
		if !reflect.DeepEqual(got, c.want) {
			gotJSON, _ := json.MarshalIndent(got, "", " ")
			wantJSON, _ := json.MarshalIndent(c.want, "", " ")
			t.Errorf("%s distinta:\n got  %s\n want %s", c.name, gotJSON, wantJSON)
		}
	}
}

func ptr(f float64) *float64 { return &f }

func TestFreshSnapshotPolicy(t *testing.T) {
	store, _ := openTemp(t)
	rows := loadRows(t)
	fetched := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	scope := catalog.Scope{Module: catalog.Orders}
	if err := store.SaveSnapshot(scope, rows[:2], Meta{PagesFetched: 1, FetchedAt: fetched}); err != nil {
		t.Fatal(err)
	}
	fresh, err := store.ReadFreshSnapshot(scope, fetched.Add(14*time.Minute))
	if err != nil || fresh == nil || len(fresh.Rows) != 2 || fresh.PagesFetched != 1 || fresh.FetchedAt != "2026-12-09T10:00:00.000Z" || fresh.TotalAvailable != nil {
		t.Fatalf("snapshot vigente: %+v, %v", fresh, err)
	}
	if stale, _ := store.ReadFreshSnapshot(scope, fetched.Add(16*time.Minute)); stale != nil {
		t.Fatal("orders vence a los 15 minutos")
	}
	if future, _ := store.ReadFreshSnapshot(scope, fetched.Add(-time.Minute)); future != nil {
		t.Fatal("una descarga del futuro no está vigente")
	}
	if other, _ := store.ReadFreshSnapshot(catalog.Scope{Module: catalog.Quotes}, fetched); other != nil {
		t.Fatal("otro alcance no coincide")
	}

	// Una consulta parcial no se sirve como snapshot completo vigente.
	partial := catalog.Scope{Module: catalog.Users}
	if err := store.SaveSnapshot(partial, rows[:1], Meta{PagesFetched: 1, Truncated: true, FetchedAt: fetched}); err != nil {
		t.Fatal(err)
	}
	if got, _ := store.ReadFreshSnapshot(partial, fetched); got != nil {
		t.Fatal("una consulta parcial nunca es cache-first")
	}
	// Un snapshot completo posterior del mismo alcance convive con el parcial.
	if err := store.SaveSnapshot(partial, rows, Meta{PagesFetched: 1, FetchedAt: fetched}); err != nil {
		t.Fatal(err)
	}
	if got, _ := store.ReadFreshSnapshot(partial, fetched); got == nil || len(got.Rows) != 3 {
		t.Fatalf("completo tras parcial: %+v", got)
	}
	status, err := store.Status(fetched)
	if err != nil {
		t.Fatal(err)
	}
	users := status.Modules[3]
	if users.Module != catalog.Users || users.CompleteScopes != 1 || users.PartialScopes != 1 || users.FreshCompleteScopes != 1 || !users.LatestSnapshotFresh || users.Records != 3 {
		t.Fatalf("estado de users: %+v", users)
	}
}

func TestQuoteScopeBucketsEnd(t *testing.T) {
	var a, b catalog.Params
	for _, p := range []*catalog.Params{&a, &b} {
		p.Set("fecha_busqueda", "1")
		p.Set("inicio", "2026-01-01T05:00:00.000Z")
	}
	a.Set("fin", "2026-12-09T10:01:00.000Z")
	b.Set("fin", "2026-12-09T10:14:59.999Z")
	keyA, jsonA := catalog.Scope{Module: catalog.Quotes, Params: a}.Canonical()
	keyB, _ := catalog.Scope{Module: catalog.Quotes, Params: b}.Canonical()
	if keyA != keyB || jsonA != `{"fecha_busqueda":"1","fin":"2026-12-09T10:00:00.000Z","inicio":"2026-01-01T05:00:00.000Z"}` {
		t.Fatalf("%s / %s", keyA, jsonA)
	}
}
