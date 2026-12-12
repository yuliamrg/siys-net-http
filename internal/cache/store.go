// Package cache es el read model SQLite compartido con la versión TypeScript
// (src/cache.ts). Go y TypeScript abren el mismo archivo, así que el esquema, los PRAGMA, la
// migración y la forma de cada fila se mantienen idénticos.
package cache

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite" // controlador SQLite en Go puro

	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/security"
)

const schemaVersion = 3

// schemaDDL es el DDL de openCache copiado literalmente (incluida la sangría, que SQLite
// conserva en sqlite_master).
const schemaDDL = `
      CREATE TABLE IF NOT EXISTS cache_records (
        module TEXT NOT NULL,
        record_id TEXT NOT NULL,
        display_name TEXT NOT NULL,
        customer_id TEXT,
        state TEXT,
        search_text TEXT NOT NULL,
        record_json TEXT NOT NULL,
        fetched_at TEXT NOT NULL,
        PRIMARY KEY (module, record_id)
      );
      CREATE INDEX IF NOT EXISTS idx_cache_records_search ON cache_records(module, search_text);
      CREATE INDEX IF NOT EXISTS idx_cache_records_fetched ON cache_records(module, fetched_at);
      CREATE TABLE IF NOT EXISTS cache_snapshots (
        snapshot_id INTEGER PRIMARY KEY,
        module TEXT NOT NULL,
        query_key TEXT NOT NULL,
        snapshot_kind TEXT NOT NULL CHECK (snapshot_kind IN ('complete', 'partial')),
        params_json TEXT NOT NULL,
        fetched_at TEXT NOT NULL,
        record_count INTEGER NOT NULL CHECK (record_count >= 0),
        pages_fetched INTEGER NOT NULL CHECK (pages_fetched >= 0),
        total_available INTEGER,
        truncated INTEGER NOT NULL CHECK (truncated IN (0, 1)),
        rows_json TEXT NOT NULL,
        UNIQUE (module, query_key, snapshot_kind)
      );
      CREATE INDEX IF NOT EXISTS idx_cache_snapshots_module ON cache_snapshots(module, fetched_at);
      CREATE TABLE IF NOT EXISTS cache_snapshot_records (
        snapshot_id INTEGER NOT NULL REFERENCES cache_snapshots(snapshot_id) ON DELETE CASCADE,
        ordinal INTEGER NOT NULL CHECK (ordinal >= 0),
        module TEXT NOT NULL,
        record_id TEXT NOT NULL,
        PRIMARY KEY (snapshot_id, ordinal),
        FOREIGN KEY (module, record_id) REFERENCES cache_records(module, record_id) ON DELETE CASCADE
      );
      CREATE INDEX IF NOT EXISTS idx_cache_snapshot_records_id ON cache_snapshot_records(module, record_id);
      CREATE TABLE IF NOT EXISTS cache_api_reads (
        snapshot_id INTEGER PRIMARY KEY,
        endpoint_path TEXT NOT NULL,
        query_key TEXT NOT NULL,
        params_json TEXT NOT NULL,
        fetched_at TEXT NOT NULL,
        response_json TEXT NOT NULL,
        search_text TEXT NOT NULL,
        UNIQUE (endpoint_path, query_key)
      );
      CREATE INDEX IF NOT EXISTS idx_cache_api_reads_search ON cache_api_reads(search_text);
      CREATE INDEX IF NOT EXISTS idx_cache_api_reads_fetched ON cache_api_reads(fetched_at);
    `

// Store es una conexión abierta a la base de la caché.
type Store struct {
	db     *sql.DB
	apiURL string
}

// Open abre (y crea si falta) la base en path con el mismo procedimiento que openCache.
func Open(path, apiURL string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, clierr.New(clierr.IO, "cache.open", "No fue posible crear la carpeta de la caché.")
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, clierr.New(clierr.IO, "cache.open", "No fue posible abrir la caché local.")
	}
	db.SetMaxOpenConns(1) // los PRAGMA son por conexión
	store := &Store{db: db, apiURL: apiURL}
	if err := store.init(); err != nil {
		db.Close()
		return nil, clierr.New(clierr.IO, "cache.open", "No fue posible preparar la caché local: "+err.Error())
	}
	return store, nil
}

// Close cierra la conexión.
func (s *Store) Close() error { return s.db.Close() }

func (s *Store) init() error {
	for _, pragma := range []string{"busy_timeout = 5000", "synchronous = NORMAL", "foreign_keys = ON"} {
		if _, err := s.db.Exec("PRAGMA " + pragma); err != nil {
			return err
		}
	}
	var mode string
	if err := s.db.QueryRow("PRAGMA journal_mode = WAL").Scan(&mode); err != nil {
		return err
	}
	var current int
	if err := s.db.QueryRow("PRAGMA user_version").Scan(&current); err != nil {
		return err
	}
	if current > schemaVersion {
		return fmt.Errorf("La base SIYS usa un esquema %d posterior al admitido (%d).", current, schemaVersion)
	}
	if _, err := s.db.Exec(schemaDDL); err != nil {
		return err
	}
	switch current {
	case 1:
		return s.migrateFromV1()
	case 0, 2:
		_, err := s.db.Exec(fmt.Sprintf("PRAGMA user_version = %d", schemaVersion))
		return err
	}
	return nil
}

func (s *Store) migrateFromV1() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec("ALTER TABLE cache_snapshots ADD COLUMN rows_json TEXT NOT NULL DEFAULT '[]'"); err != nil {
		return err
	}
	rows, err := tx.Query("SELECT snapshot_id FROM cache_snapshots")
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		recs, err := tx.Query(`
          SELECT records.record_json
          FROM cache_snapshot_records AS members
          JOIN cache_records AS records ON records.module = members.module AND records.record_id = members.record_id
          WHERE members.snapshot_id = ?
          ORDER BY members.ordinal
        `, id)
		if err != nil {
			return err
		}
		list := &node{kind: kindArray, arr: []*node{}}
		for recs.Next() {
			var raw string
			if err := recs.Scan(&raw); err != nil {
				recs.Close()
				return err
			}
			parsed, err := parseJSON([]byte(raw))
			if err != nil {
				recs.Close()
				return err
			}
			list.arr = append(list.arr, parsed)
		}
		recs.Close()
		if _, err := tx.Exec("UPDATE cache_snapshots SET rows_json = ? WHERE snapshot_id = ?", stringify(list), id); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", schemaVersion)); err != nil {
		return err
	}
	return tx.Commit()
}

// APIRead es una fila de cache_api_reads (para pruebas y consultas futuras).
type APIRead struct {
	SnapshotID   int64
	Endpoint     string
	QueryKey     string
	ParamsJSON   string
	FetchedAt    string
	ResponseJSON string
	SearchText   string
}

// FormatTimestamp es new Date().toISOString().
func FormatTimestamp(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

// SaveAPIRead replica saveApiRead: archiva la respuesta JSON de un GET. apiPath es la ruta
// relativa a la API (con query); responseJSON es el cuerpo recibido, tal cual.
func (s *Store) SaveAPIRead(apiPath string, responseJSON []byte, fetchedAt time.Time) error {
	request, err := canonicalAPIRequest(s.apiURL, apiPath)
	if err != nil {
		return err
	}
	payload, err := parseJSON(responseJSON)
	if err != nil {
		return err
	}
	safe := redactNode(payload)
	var values []string
	collectSearchValues(safe, &values)
	searchText := normalizeText(strings.Join(values, " "))
	_, err = s.db.Exec(`
      INSERT INTO cache_api_reads(endpoint_path, query_key, params_json, fetched_at, response_json, search_text)
      VALUES (?, ?, ?, ?, ?, ?)
      ON CONFLICT(endpoint_path, query_key) DO UPDATE SET
        params_json = excluded.params_json,
        fetched_at = excluded.fetched_at,
        response_json = excluded.response_json,
        search_text = excluded.search_text
      WHERE excluded.fetched_at >= cache_api_reads.fetched_at
    `, request.endpoint, request.queryKey, request.paramsJSON, FormatTimestamp(fetchedAt), stringify(safe), searchText)
	return err
}

// ListAPIReads devuelve todas las lecturas archivadas, ordenadas por snapshot_id.
func (s *Store) ListAPIReads() ([]APIRead, error) {
	rows, err := s.db.Query(`SELECT snapshot_id, endpoint_path, query_key, params_json, fetched_at, response_json, search_text FROM cache_api_reads ORDER BY snapshot_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []APIRead
	for rows.Next() {
		var r APIRead
		if err := rows.Scan(&r.SnapshotID, &r.Endpoint, &r.QueryKey, &r.ParamsJSON, &r.FetchedAt, &r.ResponseJSON, &r.SearchText); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

type apiRequest struct {
	endpoint   string
	paramsJSON string
	queryKey   string
}

// canonicalAPIRequest replica canonicalApiRequest: endpoint (pathname), parámetros
// ordenados sin claves ni valores sensibles y la query_key sha256(pathname\nparams_json).
func canonicalAPIRequest(apiURL, apiPath string) (apiRequest, error) {
	if !strings.HasPrefix(apiPath, "/") {
		apiPath = "/" + apiPath
	}
	u, err := url.Parse(apiURL + apiPath)
	if err != nil {
		return apiRequest{}, fmt.Errorf("ruta de API inválida: %w", err)
	}
	grouped := map[string][]string{}
	var keys []string
	for _, pair := range strings.Split(u.RawQuery, "&") {
		if pair == "" {
			continue
		}
		rawKey, rawValue, _ := strings.Cut(pair, "=")
		key, value := formDecode(rawKey), formDecode(rawValue)
		if _, ok := grouped[key]; !ok {
			keys = append(keys, key)
		}
		grouped[key] = append(grouped[key], value)
	}
	sort.Slice(keys, func(i, j int) bool { return compareUTF16(keys[i], keys[j]) < 0 })
	params := map[string]*node{}
	var kept []string
	for _, key := range keys {
		if security.SensitiveKeys.MatchString(key) {
			continue
		}
		list := &node{kind: kindArray, arr: []*node{}}
		for _, value := range grouped[key] {
			if security.Redact(value) == "[REDACTED]" {
				continue
			}
			list.arr = append(list.arr, stringNode(value))
		}
		if len(list.arr) > 0 {
			params[key] = list
			kept = append(kept, key)
		}
	}
	paramsJSON := stringify(newObject(kept, params))
	sum := sha256.Sum256([]byte(u.EscapedPath() + "\n" + paramsJSON))
	return apiRequest{endpoint: u.EscapedPath(), paramsJSON: paramsJSON, queryKey: hex.EncodeToString(sum[:])}, nil
}

// formDecode decodifica application/x-www-form-urlencoded como URLSearchParams: '+' es
// espacio y un % inválido se conserva literalmente.
func formDecode(s string) string {
	s = strings.ReplaceAll(s, "+", " ")
	var out []byte
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s)+0 && isHex(s[i+1]) && isHex(s[i+2]) {
			out = append(out, unhex(s[i+1])<<4|unhex(s[i+2]))
			i += 2
			continue
		}
		out = append(out, s[i])
	}
	return strings.ToValidUTF8(string(out), "\uFFFD")
}

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

func unhex(c byte) byte {
	switch {
	case c >= '0' && c <= '9':
		return c - '0'
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10
	}
	return c - 'A' + 10
}

// redactNode replica redact() sobre el árbol ordenado.
func redactNode(n *node) *node {
	switch n.kind {
	case kindString:
		if security.Redact(n.str) == "[REDACTED]" {
			return stringNode("[REDACTED]")
		}
		return n
	case kindArray:
		out := &node{kind: kindArray, arr: make([]*node, len(n.arr))}
		for i, child := range n.arr {
			out.arr[i] = redactNode(child)
		}
		return out
	case kindObject:
		out := &node{kind: kindObject, keys: n.keys, vals: make(map[string]*node, len(n.vals))}
		for _, key := range n.keys {
			if security.SensitiveKeys.MatchString(key) {
				out.vals[key] = stringNode("[REDACTED]")
			} else {
				out.vals[key] = redactNode(n.vals[key])
			}
		}
		return out
	}
	return n
}

// collectSearchValues replica collectSearchValues de src/cache.ts.
func collectSearchValues(n *node, out *[]string) {
	switch n.kind {
	case kindString:
		if trimmed := jsTrim(n.str); trimmed != "" {
			*out = append(*out, trimmed)
		}
	case kindNumber:
		*out = append(*out, jsNumber(n.num))
	case kindBool:
		if n.b {
			*out = append(*out, "true")
		} else {
			*out = append(*out, "false")
		}
	case kindArray:
		for _, child := range n.arr {
			collectSearchValues(child, out)
		}
	case kindObject:
		for _, key := range n.keys {
			collectSearchValues(n.vals[key], out)
		}
	}
}

// Archive abre la caché solo el tiempo de cada escritura, como hace saveApiRead.
type Archive struct {
	Path   string
	APIURL string
	Now    func() time.Time
}

// SaveAPIRead archiva una lectura; abre y cierra la base en cada llamada.
func (a Archive) SaveAPIRead(apiPath string, responseJSON []byte) error {
	store, err := Open(a.Path, a.APIURL)
	if err != nil {
		return err
	}
	defer store.Close()
	now := time.Now
	if a.Now != nil {
		now = a.Now
	}
	return store.SaveAPIRead(apiPath, responseJSON, now())
}
