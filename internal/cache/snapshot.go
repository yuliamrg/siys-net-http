package cache

import (
	"database/sql"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/catalog"
	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
	"github.com/yuliamrg/siys-net-http/internal/security"
)

// Meta son los metadatos de alcance de un snapshot (CacheSnapshotMetadata).
type Meta struct {
	PagesFetched   int
	TotalAvailable *float64 // nil si SIYS no informó el total
	Truncated      bool
	FetchedAt      time.Time
}

// Snapshot es una consulta guardada (CachedModuleData).
type Snapshot struct {
	Rows           []*jsvalue.Value
	PagesFetched   int
	TotalAvailable *float64
	Truncated      bool
	FetchedAt      string // ISO 8601, tal como está guardado
}

// SaveSnapshot replica saveCacheSnapshot: guarda cada registro (último observado por módulo
// e ID), la consulta (completa o parcial según truncamiento) y su pertenencia ordenada, todo
// en una transacción. Los datos pasan por redact antes de persistirse.
func (s *Store) SaveSnapshot(scope catalog.Scope, rows []*jsvalue.Value, meta Meta) error {
	key, paramsJSON := scope.Canonical()
	kind := "complete"
	if meta.Truncated {
		kind = "partial"
	}
	fetchedAt := FormatTimestamp(meta.FetchedAt)
	safeRows := make([]*jsvalue.Value, len(rows))
	for i, row := range rows {
		safeRows[i] = security.RedactValue(row)
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	ids := make([]string, len(rows))
	for i, safe := range safeRows {
		if ids[i], err = saveRecord(tx, scope.Module, safe, fetchedAt); err != nil {
			return err
		}
	}
	var total any
	if meta.TotalAvailable != nil {
		total = sqlNumber(*meta.TotalAvailable)
	}
	truncated := 0
	if meta.Truncated {
		truncated = 1
	}
	_, err = tx.Exec(`
        INSERT INTO cache_snapshots(module, query_key, snapshot_kind, params_json, fetched_at, record_count, pages_fetched, total_available, truncated, rows_json)
        VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
        ON CONFLICT(module, query_key, snapshot_kind) DO UPDATE SET
          params_json = excluded.params_json,
          fetched_at = excluded.fetched_at,
          record_count = excluded.record_count,
          pages_fetched = excluded.pages_fetched,
          total_available = excluded.total_available,
          truncated = excluded.truncated,
          rows_json = excluded.rows_json
      `, string(scope.Module), key, kind, paramsJSON, fetchedAt, len(rows), meta.PagesFetched, total, truncated, jsvalue.Stringify(jsvalue.NewArray(safeRows...)))
	if err != nil {
		return err
	}
	var snapshotID int64
	if err := tx.QueryRow("SELECT snapshot_id FROM cache_snapshots WHERE module = ? AND query_key = ? AND snapshot_kind = ?", string(scope.Module), key, kind).Scan(&snapshotID); err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM cache_snapshot_records WHERE snapshot_id = ?", snapshotID); err != nil {
		return err
	}
	for ordinal, id := range ids {
		if _, err := tx.Exec("INSERT INTO cache_snapshot_records(snapshot_id, ordinal, module, record_id) VALUES (?, ?, ?, ?)", snapshotID, ordinal, string(scope.Module), id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// sqlNumber enlaza un número como entero si lo es, como hace better-sqlite3 con los
// números de JavaScript.
func sqlNumber(f float64) any {
	if f == float64(int64(f)) {
		return int64(f)
	}
	return f
}

func saveRecord(tx *sql.Tx, module catalog.Module, safe *jsvalue.Value, fetchedAt string) (string, error) {
	identity := catalog.IdentityOf(module, safe)
	_, err := tx.Exec(`
    INSERT INTO cache_records(module, record_id, display_name, customer_id, state, search_text, record_json, fetched_at)
    VALUES (?, ?, ?, ?, ?, ?, ?, ?)
    ON CONFLICT(module, record_id) DO UPDATE SET
      display_name = excluded.display_name,
      customer_id = excluded.customer_id,
      state = excluded.state,
      search_text = excluded.search_text,
      record_json = excluded.record_json,
      fetched_at = excluded.fetched_at
    WHERE excluded.fetched_at >= cache_records.fetched_at
  `, string(module), identity.ID, identity.Label, nullable(identity.CustomerID), nullable(identity.State), identity.SearchText, jsvalue.Stringify(safe), fetchedAt)
	return identity.ID, err
}

func nullable(value string) any {
	if value == "" {
		return nil
	}
	return value
}

// ReadFreshSnapshot replica readFreshCacheSnapshot: devuelve la consulta completa del
// alcance si sigue vigente en now y es íntegra; si no, nil. Una consulta parcial nunca se
// sirve.
func (s *Store) ReadFreshSnapshot(scope catalog.Scope, now time.Time) (*Snapshot, error) {
	key, _ := scope.Canonical()
	var (
		fetchedAt string
		count     int
		pages     int
		total     sql.NullFloat64
		truncated int
		rowsJSON  string
	)
	err := s.db.QueryRow(`
      SELECT fetched_at, record_count, pages_fetched, total_available, truncated, rows_json
      FROM cache_snapshots
      WHERE module = ? AND query_key = ? AND snapshot_kind = 'complete'
    `, string(scope.Module), key).Scan(&fetchedAt, &count, &pages, &total, &truncated, &rowsJSON)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if truncated != 0 || !scope.Module.IsFresh(fetchedAt, now) {
		return nil, nil
	}
	parsed, err := jsvalue.Parse([]byte(rowsJSON))
	if err != nil || parsed.Kind != jsvalue.Array || len(parsed.Arr) != count {
		return nil, nil
	}
	for _, row := range parsed.Arr {
		if !row.IsObject() {
			return nil, nil
		}
	}
	snapshot := &Snapshot{Rows: parsed.Arr, PagesFetched: pages, FetchedAt: fetchedAt}
	if total.Valid {
		snapshot.TotalAvailable = &total.Float64
	}
	return snapshot, nil
}
