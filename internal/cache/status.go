package cache

import (
	"sort"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/catalog"
)

// ModuleStatus es CacheModuleStatus.
type ModuleStatus struct {
	Module                  catalog.Module
	Records                 int
	CompleteScopes          int
	PartialScopes           int
	FreshCompleteScopes     int
	LatestFetchedAt         string // vacío si no hay consultas
	LatestCompleteFetchedAt string // vacío si no hay consultas completas
	LatestSnapshotFresh     bool
	TTL                     time.Duration
}

// Status es lo que devuelve readCacheStatus (sin perfil: lo conoce quien abre la caché).
type Status struct {
	Path             string
	APIReadSnapshots int
	Modules          []ModuleStatus
}

// Path es la ruta del archivo SQLite abierto.
func (s *Store) Path() string { return s.path }

// Status replica readCacheStatus.
func (s *Store) Status(now time.Time) (Status, error) {
	counts := map[string]int{}
	rows, err := s.db.Query("SELECT module, COUNT(*) FROM cache_records GROUP BY module")
	if err != nil {
		return Status{}, err
	}
	for rows.Next() {
		var module string
		var n int
		if err := rows.Scan(&module, &n); err != nil {
			rows.Close()
			return Status{}, err
		}
		counts[module] = n
	}
	rows.Close()

	type scope struct{ kind, fetchedAt string }
	scopes := map[string][]scope{}
	rows, err = s.db.Query("SELECT module, snapshot_kind, fetched_at FROM cache_snapshots")
	if err != nil {
		return Status{}, err
	}
	for rows.Next() {
		var module string
		var item scope
		if err := rows.Scan(&module, &item.kind, &item.fetchedAt); err != nil {
			rows.Close()
			return Status{}, err
		}
		scopes[module] = append(scopes[module], item)
	}
	rows.Close()

	status := Status{Path: s.path}
	if err := s.db.QueryRow("SELECT COUNT(*) FROM cache_api_reads").Scan(&status.APIReadSnapshots); err != nil {
		return Status{}, err
	}
	for _, module := range catalog.Modules {
		entry := ModuleStatus{Module: module, Records: counts[string(module)], TTL: module.TTL()}
		var all, complete []string
		for _, item := range scopes[string(module)] {
			all = append(all, item.fetchedAt)
			if item.kind == "complete" {
				complete = append(complete, item.fetchedAt)
				entry.CompleteScopes++
				if module.IsFresh(item.fetchedAt, now) {
					entry.FreshCompleteScopes++
				}
			} else {
				entry.PartialScopes++
			}
		}
		entry.LatestFetchedAt = latest(all)
		entry.LatestCompleteFetchedAt = latest(complete)
		entry.LatestSnapshotFresh = entry.LatestCompleteFetchedAt != "" && module.IsFresh(entry.LatestCompleteFetchedAt, now)
		status.Modules = append(status.Modules, entry)
	}
	return status, nil
}

func latest(values []string) string {
	if len(values) == 0 {
		return ""
	}
	sort.Strings(values)
	return values[len(values)-1]
}
