package cache

import (
	"database/sql"
	"strings"

	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

// ReadMatch es una respuesta GET archivada encontrada (CachedApiReadMatch).
type ReadMatch struct {
	SnapshotID int64
	Endpoint   string
	Params     *jsvalue.Value // objeto de arreglos de textos, en el orden guardado
	FetchedAt  string
}

// ArchivedRead es una respuesta GET archivada completa.
type ArchivedRead struct {
	Endpoint  string
	Params    *jsvalue.Value
	FetchedAt string
	Response  *jsvalue.Value
}

// SearchReads replica searchCachedApiReads: las respuestas archivadas cuyo texto contiene
// todos los tokens (ya normalizados). limit ya viene acotado. Solo lee copias archivadas.
func (s *Store) SearchReads(tokens []string, limit int) ([]ReadMatch, error) {
	predicate := strings.TrimSuffix(strings.Repeat("instr(search_text, ?) > 0 AND ", len(tokens)), " AND ")
	args := make([]any, 0, len(tokens)+1)
	for _, token := range tokens {
		args = append(args, token)
	}
	args = append(args, limit)
	rows, err := s.db.Query(`
      SELECT snapshot_id, endpoint_path, params_json, fetched_at
      FROM cache_api_reads
      WHERE `+predicate+`
      ORDER BY fetched_at DESC, endpoint_path
      LIMIT ?
    `, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ReadMatch
	for rows.Next() {
		var m ReadMatch
		var params string
		if err := rows.Scan(&m.SnapshotID, &m.Endpoint, &params, &m.FetchedAt); err != nil {
			return nil, err
		}
		if m.Params, err = jsvalue.Parse([]byte(params)); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// ReadArchived replica readCachedApiResponse: la respuesta archivada con ese ID, o nil.
func (s *Store) ReadArchived(snapshotID int64) (*ArchivedRead, error) {
	var read ArchivedRead
	var params, response string
	err := s.db.QueryRow(`
      SELECT endpoint_path, params_json, fetched_at, response_json
      FROM cache_api_reads
      WHERE snapshot_id = ?
    `, snapshotID).Scan(&read.Endpoint, &params, &read.FetchedAt, &response)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if read.Params, err = jsvalue.Parse([]byte(params)); err != nil {
		return nil, err
	}
	if read.Response, err = jsvalue.Parse([]byte(response)); err != nil {
		return nil, err
	}
	return &read, nil
}
