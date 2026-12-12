package cache

import (
	"strings"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/catalog"
)

// Match es un registro encontrado (CacheSearchResult).
type Match struct {
	ID         string
	Label      string
	CustomerID string // vacío si no hay
	State      string // vacío si no hay
	FetchedAt  string
	Stale      bool
}

// SearchRecords replica searchCacheRecords: busca por ID exacto o por todos los tokens de
// texto (ya normalizados) en los registros observados del módulo. limit ya viene acotado.
func (s *Store) SearchRecords(module catalog.Module, tokens []string, id string, limit int, now time.Time) ([]Match, error) {
	predicate := "0"
	if len(tokens) > 0 {
		predicate = "(" + strings.TrimSuffix(strings.Repeat("instr(search_text, ?) > 0 AND ", len(tokens)), " AND ") + ")"
	}
	args := []any{string(module), id, id}
	for _, token := range tokens {
		args = append(args, token)
	}
	args = append(args, limit)
	rows, err := s.db.Query(`
      SELECT record_id, display_name, customer_id, state, fetched_at
      FROM cache_records
      WHERE module = ? AND ((? <> '' AND record_id = ?) OR `+predicate+`)
      ORDER BY display_name COLLATE NOCASE, record_id
      LIMIT ?
    `, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Match
	for rows.Next() {
		var m Match
		var customer, state *string
		if err := rows.Scan(&m.ID, &m.Label, &customer, &state, &m.FetchedAt); err != nil {
			return nil, err
		}
		if customer != nil {
			m.CustomerID = *customer
		}
		if state != nil {
			m.State = *state
		}
		m.Stale = !module.IsFresh(m.FetchedAt, now)
		out = append(out, m)
	}
	return out, rows.Err()
}
