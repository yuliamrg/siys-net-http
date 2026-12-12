package cache

import (
	"strings"
	"testing"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/catalog"
	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

func rowsOf(t *testing.T, raw string) []*jsvalue.Value {
	t.Helper()
	parsed, err := jsvalue.Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	return parsed.Arr
}

var fetchedAt = time.Date(2026, 9, 24, 12, 0, 0, 0, time.UTC)

// Porta «writes reusable snapshots, applies TTL, and marks expired search results».
func TestSearchMarksExpiredRecords(t *testing.T) {
	store, _ := openTemp(t)
	if err := store.SaveSnapshot(catalog.Scope{Module: catalog.Users}, rowsOf(t, `[{"_id":"user-1","fullName":"Ana Pérez"}]`), Meta{PagesFetched: 1, FetchedAt: fetchedAt}); err != nil {
		t.Fatal(err)
	}
	fresh, err := store.SearchRecords(catalog.Users, []string{"ana"}, "", 20, fetchedAt)
	if err != nil || len(fresh) != 1 || fresh[0].ID != "user-1" || fresh[0].Stale || fresh[0].Label != "Ana Pérez" {
		t.Fatalf("%+v %v", fresh, err)
	}
	stale, _ := store.SearchRecords(catalog.Users, []string{"ana"}, "", 20, fetchedAt.Add(catalog.Users.TTL()+time.Millisecond))
	if len(stale) != 1 || !stale[0].Stale {
		t.Fatalf("debe marcar vencido: %+v", stale)
	}
	byID, _ := store.SearchRecords(catalog.Users, nil, "user-1", 20, fetchedAt)
	other, _ := store.SearchRecords(catalog.Users, nil, "user-2", 20, fetchedAt)
	if len(byID) != 1 || len(other) != 0 {
		t.Fatalf("por ID: %d, %d", len(byID), len(other))
	}
	if inOther, _ := store.SearchRecords(catalog.Clients, []string{"ana"}, "", 20, fetchedAt); len(inOther) != 0 {
		t.Fatal("la búsqueda es por módulo")
	}
}

func TestSearchOrdersByLabelAndLimits(t *testing.T) {
	store, _ := openTemp(t)
	rows := rowsOf(t, `[{"_id":"3","name":"beta"},{"_id":"1","name":"Alfa"},{"_id":"2","name":"alfa"}]`)
	if err := store.SaveSnapshot(catalog.Scope{Module: catalog.Clients}, rows, Meta{PagesFetched: 1, FetchedAt: fetchedAt}); err != nil {
		t.Fatal(err)
	}
	all, _ := store.SearchRecords(catalog.Clients, []string{"a"}, "", 2, fetchedAt)
	if len(all) != 2 || all[0].ID != "1" || all[1].ID != "2" {
		t.Fatalf("orden por nombre sin distinguir mayúsculas y luego ID: %+v", all)
	}
}

// Porta «does not use partial or corrupt snapshots as a cache-first source».
func TestCorruptSnapshotIsNotServed(t *testing.T) {
	store, _ := openTemp(t)
	scope := catalog.Scope{Module: catalog.Clients}
	if err := store.SaveSnapshot(scope, rowsOf(t, `[{"_id":"client-1","name":"Corruptible"}]`), Meta{PagesFetched: 1, FetchedAt: fetchedAt}); err != nil {
		t.Fatal(err)
	}
	for _, corrupt := range []string{`{invalid`, `{"a":1}`, `[1]`, `[]`} {
		if _, err := store.db.Exec("UPDATE cache_snapshots SET rows_json = ? WHERE module = 'clients'", corrupt); err != nil {
			t.Fatal(err)
		}
		if got, err := store.ReadFreshSnapshot(scope, fetchedAt); got != nil || err != nil {
			t.Fatalf("%s no debe servirse: %+v %v", corrupt, got, err)
		}
	}
}

// Porta «redacts secret fields and signed URL values before caching API reads and records».
func TestSecretsAreRedactedBeforeStoring(t *testing.T) {
	store, _ := openTemp(t)
	if err := store.SaveAPIRead("/customer?id=42&access_token=query-secret", []byte(`{"name":"Cliente","password":"password-secret","signedUrl":"https://files.example/item?sig=url-secret"}`), fetchedAt); err != nil {
		t.Fatal(err)
	}
	scope := catalog.Scope{Module: catalog.Clients}
	row := rowsOf(t, `[{"_id":"client-42","name":"Cliente","credentials":"credential-secret","cookie":"cookie-secret","signature":"signature-secret"}]`)
	if err := store.SaveSnapshot(scope, row, Meta{PagesFetched: 1, FetchedAt: fetchedAt}); err != nil {
		t.Fatal(err)
	}
	read, err := store.ReadArchived(1)
	if err != nil || read == nil {
		t.Fatal(err)
	}
	if got := jsvalue.Stringify(read.Params); got != `{"id":["42"]}` {
		t.Fatalf("params %s", got)
	}
	snapshot, _ := store.ReadFreshSnapshot(scope, fetchedAt)
	text := jsvalue.Stringify(read.Response) + jsvalue.Stringify(jsvalue.NewArray(snapshot.Rows...))
	for _, secret := range []string{"query-secret", "password-secret", "url-secret", "credential-secret", "cookie-secret", "signature-secret"} {
		if strings.Contains(text, secret) {
			t.Errorf("%s no debe persistirse", secret)
		}
	}
	if got := jsvalue.Stringify(snapshot.Rows[0]); got != `{"_id":"client-42","name":"Cliente","credentials":"[REDACTED]","cookie":"[REDACTED]","signature":"[REDACTED]"}` {
		t.Fatal(got)
	}
}

func TestSearchAndReadArchivedReads(t *testing.T) {
	store, _ := openTemp(t)
	for _, call := range []struct {
		path, body string
		at         time.Time
	}{
		{"/equipment?customer=c1", `{"name":"Mantenimiento preventivo"}`, fetchedAt},
		{"/order/v2?page=1", `[{"x":"mantenimiento correctivo"}]`, fetchedAt.Add(time.Hour)},
	} {
		if err := store.SaveAPIRead(call.path, []byte(call.body), call.at); err != nil {
			t.Fatal(err)
		}
	}
	found, err := store.SearchReads([]string{"mantenimiento"}, 20)
	if err != nil || len(found) != 2 || found[0].Endpoint != "/api/order/v2" {
		t.Fatalf("más reciente primero: %+v %v", found, err)
	}
	if one, _ := store.SearchReads([]string{"mantenimiento", "preventivo"}, 20); len(one) != 1 || one[0].Endpoint != "/api/equipment" || jsvalue.Stringify(one[0].Params) != `{"customer":["c1"]}` {
		t.Fatalf("%+v", one)
	}
	if missing, _ := store.ReadArchived(99); missing != nil {
		t.Fatal("ID inexistente")
	}
}

func TestStatusCountsScopes(t *testing.T) {
	store, _ := openTemp(t)
	empty, err := store.Status(fetchedAt)
	if err != nil || len(empty.Modules) != 6 || empty.Modules[0].LatestCompleteFetchedAt != "" || empty.Modules[0].LatestSnapshotFresh {
		t.Fatalf("%+v %v", empty, err)
	}
	var params catalog.Params
	params.Set("start", "2026-01-01")
	rows := rowsOf(t, `[{"_id":"o1"},{"_id":"o2"}]`)
	for _, step := range []struct {
		params catalog.Params
		meta   Meta
	}{
		{catalog.Params{}, Meta{PagesFetched: 1, FetchedAt: fetchedAt.Add(-time.Hour)}},
		{params, Meta{PagesFetched: 1, FetchedAt: fetchedAt}},
		{params, Meta{PagesFetched: 1, Truncated: true, FetchedAt: fetchedAt}},
	} {
		if err := store.SaveSnapshot(catalog.Scope{Module: catalog.Orders, Params: step.params}, rows, step.meta); err != nil {
			t.Fatal(err)
		}
	}
	status, _ := store.Status(fetchedAt)
	orders := status.Modules[0]
	if orders.Records != 2 || orders.CompleteScopes != 2 || orders.PartialScopes != 1 || orders.FreshCompleteScopes != 1 ||
		orders.LatestFetchedAt != "2026-09-24T12:00:00.000Z" || orders.LatestCompleteFetchedAt != "2026-09-24T12:00:00.000Z" || !orders.LatestSnapshotFresh {
		t.Fatalf("%+v", orders)
	}
}
