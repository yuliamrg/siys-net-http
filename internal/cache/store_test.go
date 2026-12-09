package cache

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const apiURL = "https://api.siys.net/api"

// referenceResponse y los valores esperados salen de ejecutar saveApiRead de src/cache.ts
// (tsx + better-sqlite3) con la misma ruta, respuesta y fecha.
const referenceResponse = `{"b":"  Áéíóú Ñandú  ","2":1.5,"1":1e21,"a":[0.000001,1e-7,100,-0,123456789012345680000,true,null,"x\u2028y\u0007\n<&>\u00e9"],"password":"s3","url":"https://x/y?sig=abc","nested":{"Nombre":"Çôñtrol Ŝ","dup":1,"dup":2},"empty":"   ","n":12345678901234567890,"f":0.1,"g":1.5e300,"h":-1.5e-10}`

const referencePath = "equipment?subsidiary=5f0000000000000000000001&active=1&token=abc&x=%C3%A1+b&x=2&1=z"

func openTemp(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "SIYS", "cache", "default-test.sqlite3")
	store, err := Open(path, apiURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return store, path
}

func TestSaveAPIReadMatchesTypeScript(t *testing.T) {
	store, _ := openTemp(t)
	fetched := time.Date(2026, 12, 9, 10, 11, 12, 345_000_000, time.UTC)
	if err := store.SaveAPIRead(referencePath, []byte(referenceResponse), fetched); err != nil {
		t.Fatal(err)
	}
	reads, err := store.ListAPIReads()
	if err != nil || len(reads) != 1 {
		t.Fatalf("reads %v, %v", reads, err)
	}
	got := reads[0]
	wantResponse := `{"1":1e+21,"2":1.5,"b":"  Áéíóú Ñandú  ","a":[0.000001,1e-7,100,0,123456789012345680000,true,null,"x` + "\u2028" + `y\u0007\n<&>é"],"password":"[REDACTED]","url":"[REDACTED]","nested":{"Nombre":"Çôñtrol Ŝ","dup":2},"empty":"   ","n":12345678901234567000,"f":0.1,"g":1.5e+300,"h":-1.5e-10}`
	wantSearch := "1e+21 1.5 aeiou nandu 0.000001 1e-7 100 0 123456789012345680000 true x\u2028y\u0007\n<&>e [redacted] [redacted] control s 2 12345678901234567000 0.1 1.5e+300 -1.5e-10"
	checks := []struct{ name, got, want string }{
		{"endpoint_path", got.Endpoint, "/api/equipment"},
		{"query_key", got.QueryKey, "ac3ecd22d536bded233d443fe69a3b7f002caad55bb929854b4ba83b2a3b8154"},
		{"params_json", got.ParamsJSON, `{"1":["z"],"active":["1"],"subsidiary":["5f0000000000000000000001"],"x":["á b","2"]}`},
		{"fetched_at", got.FetchedAt, "2026-12-09T10:11:12.345Z"},
		{"response_json", got.ResponseJSON, wantResponse},
		{"search_text", got.SearchText, wantSearch},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s:\n got  %q\n want %q", c.name, c.got, c.want)
		}
	}
}

func TestSchemaMatchesTypeScript(t *testing.T) {
	store, _ := openTemp(t)
	var ddl string
	if err := store.db.QueryRow("SELECT sql FROM sqlite_master WHERE name = 'cache_api_reads'").Scan(&ddl); err != nil {
		t.Fatal(err)
	}
	want := "CREATE TABLE cache_api_reads (\n        snapshot_id INTEGER PRIMARY KEY,\n        endpoint_path TEXT NOT NULL,\n        query_key TEXT NOT NULL,\n        params_json TEXT NOT NULL,\n        fetched_at TEXT NOT NULL,\n        response_json TEXT NOT NULL,\n        search_text TEXT NOT NULL,\n        UNIQUE (endpoint_path, query_key)\n      )"
	if ddl != want {
		t.Fatalf("DDL distinto:\n%q\n%q", ddl, want)
	}
	var version int
	var mode string
	store.db.QueryRow("PRAGMA user_version").Scan(&version)
	store.db.QueryRow("PRAGMA journal_mode").Scan(&mode)
	if version != 3 || mode != "wal" {
		t.Fatalf("user_version %d, journal_mode %s", version, mode)
	}
	var count int
	store.db.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE name LIKE 'cache_%' OR name LIKE 'idx_cache_%'").Scan(&count)
	if count != 10 {
		t.Fatalf("objetos %d, want 10 (4 tablas y 6 índices)", count)
	}
}

func TestUpsertKeepsNewerRead(t *testing.T) {
	store, _ := openTemp(t)
	newer := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	older := newer.Add(-time.Hour)
	for _, c := range []struct {
		body string
		at   time.Time
	}{{`{"v":"nuevo"}`, newer}, {`{"v":"viejo"}`, older}} {
		if err := store.SaveAPIRead("equipment?customer=a", []byte(c.body), c.at); err != nil {
			t.Fatal(err)
		}
	}
	reads, _ := store.ListAPIReads()
	if len(reads) != 1 || reads[0].ResponseJSON != `{"v":"nuevo"}` {
		t.Fatalf("una lectura más vieja no debe sobrescribir: %+v", reads)
	}
	if err := store.SaveAPIRead("/equipment?customer=a", []byte(`{"v":"igual"}`), newer); err != nil {
		t.Fatal(err)
	}
	reads, _ = store.ListAPIReads()
	if len(reads) != 1 || reads[0].ResponseJSON != `{"v":"igual"}` {
		t.Fatalf("la misma fecha sí actualiza: %+v", reads)
	}
}

func TestSensitiveQueryParamsAreDropped(t *testing.T) {
	req, err := canonicalAPIRequest(apiURL, "/x/y?token=a&Password=b&ok=1&u=https%3A%2F%2Fh%2Fp%3Fsig%3D1")
	if err != nil {
		t.Fatal(err)
	}
	if req.endpoint != "/api/x/y" || req.paramsJSON != `{"ok":["1"]}` {
		t.Fatalf("%+v", req)
	}
}

func TestMigratesVersion1(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v1.sqlite3")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = raw.Exec(`
CREATE TABLE cache_records (module TEXT NOT NULL, record_id TEXT NOT NULL, display_name TEXT NOT NULL, customer_id TEXT, state TEXT, search_text TEXT NOT NULL, record_json TEXT NOT NULL, fetched_at TEXT NOT NULL, PRIMARY KEY (module, record_id));
CREATE TABLE cache_snapshots (snapshot_id INTEGER PRIMARY KEY, module TEXT NOT NULL, query_key TEXT NOT NULL, snapshot_kind TEXT NOT NULL CHECK (snapshot_kind IN ('complete', 'partial')), params_json TEXT NOT NULL, fetched_at TEXT NOT NULL, record_count INTEGER NOT NULL CHECK (record_count >= 0), pages_fetched INTEGER NOT NULL CHECK (pages_fetched >= 0), total_available INTEGER, truncated INTEGER NOT NULL CHECK (truncated IN (0, 1)), UNIQUE (module, query_key, snapshot_kind));
CREATE TABLE cache_snapshot_records (snapshot_id INTEGER NOT NULL, ordinal INTEGER NOT NULL, module TEXT NOT NULL, record_id TEXT NOT NULL, PRIMARY KEY (snapshot_id, ordinal));
INSERT INTO cache_records VALUES ('equipment','b','B',NULL,NULL,'b','{"_id":"b","n":1.0}','2026-01-01T00:00:00.000Z');
INSERT INTO cache_records VALUES ('equipment','a','A',NULL,NULL,'a','{"_id":"a"}','2026-01-01T00:00:00.000Z');
INSERT INTO cache_snapshots VALUES (1,'equipment','k','complete','{}','2026-01-01T00:00:00.000Z',2,1,NULL,0);
INSERT INTO cache_snapshot_records VALUES (1,0,'equipment','b'),(1,1,'equipment','a');
PRAGMA user_version = 1;`)
	if err != nil {
		t.Fatal(err)
	}
	raw.Close()
	store, err := Open(path, apiURL)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	var rows string
	var version int
	store.db.QueryRow("SELECT rows_json FROM cache_snapshots WHERE snapshot_id = 1").Scan(&rows)
	store.db.QueryRow("PRAGMA user_version").Scan(&version)
	if rows != `[{"_id":"b","n":1},{"_id":"a"}]` || version != 3 {
		t.Fatalf("rows_json %q, version %d", rows, version)
	}
}

func TestRejectsNewerSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "future.sqlite3")
	raw, _ := sql.Open("sqlite", path)
	if _, err := raw.Exec("PRAGMA user_version = 99"); err != nil {
		t.Fatal(err)
	}
	raw.Close()
	if _, err := Open(path, apiURL); err == nil || !strings.Contains(err.Error(), "esquema 99") {
		t.Fatalf("err = %v", err)
	}
}

func TestJSNumber(t *testing.T) {
	cases := map[float64]string{0: "0", 1: "1", -1.5: "-1.5", 1e21: "1e+21", 1e-7: "1e-7", 0.000001: "0.000001", 123456789012345680000: "123456789012345680000", 1.5e300: "1.5e+300", 100: "100", 0.1: "0.1", 12345678901234567890: "12345678901234567000"}
	for in, want := range cases {
		if got := jsNumber(in); got != want {
			t.Errorf("jsNumber(%v) = %s, want %s", in, got, want)
		}
	}
}

func TestNormalizeText(t *testing.T) {
	if got := normalizeText("  ÁÉÍÓÚ Ñandú Çe  "); got != "aeiou nandu ce" {
		t.Fatalf("%q", got)
	}
	if got := normalizeText("a\u0301bc"); got != "abc" {
		t.Fatalf("marcas combinantes: %q", got)
	}
}

func TestArchiveOpensAndClosesPerWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x", "c.sqlite3")
	a := Archive{Path: path, APIURL: apiURL, Now: func() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }}
	if err := a.SaveAPIRead("equipment?customer=a", []byte(`[{"name":"Uno"}]`)); err != nil {
		t.Fatal(err)
	}
	if err := a.SaveAPIRead("equipment?customer=a", []byte(`not json`)); err == nil {
		t.Fatal("JSON inválido debe devolver error")
	}
}
