package basesync

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	_ "modernc.org/sqlite" // controlador SQLite en Go puro

	"github.com/yuliamrg/siys-net-http/internal/clierr"
)

// lockWait es el tiempo máximo de espera por otro escritor de Base.
var lockWait = 30 * time.Second

// Period es el periodo civil declarado de un corte.
type Period struct {
	Start string `json:"inicio"`
	End   string `json:"fin"`
}

func (p Period) contains(other Period) bool { return p.Start <= other.Start && p.End >= other.End }

// State es lo que se registra en sync_fuentes tras un corte global completo.
type State struct {
	Module   string
	Filters  map[string]any
	Coverage map[string]any
	Observed string
}

// Batch son las filas de un módulo. Replace indica, por tabla hija, los registros padre leídos
// cuyas filas se sustituyen por las actuales (relaciones de una orden, artículos de una cotización).
type Batch struct {
	Rows    map[string][]Row
	Replace map[string][]string
}

// Store es el destino abierto para escribir, con el bloqueo de escritor tomado.
type Store struct {
	contract *Contract
	db       *sql.DB
	conn     *sql.Conn
	lock     *os.File
}

// CheckDestination comprueba en solo lectura que la base puede recibir al escritor.
func CheckDestination(ctx context.Context, contract *Contract, db *sql.DB) error {
	problems, err := destinationProblems(ctx, contract, db)
	if err != nil {
		return clierr.New(clierr.Safety, "destination_unreadable", "El destino no es una SQLite de Base Operativa legible.")
	}
	if len(problems) > 0 {
		return clierr.New(clierr.Safety, "destination_incompatible", "La base de destino no es compatible: "+strings.Join(problems, "; ")+".")
	}
	return nil
}

func destinationProblems(ctx context.Context, contract *Contract, db *sql.DB) ([]string, error) {
	var problems []string
	ddl := map[string]string{}
	rows, err := db.QueryContext(ctx, "SELECT name, coalesce(sql, '') FROM sqlite_master WHERE type = 'table'")
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var name, text string
		if err := rows.Scan(&name, &text); err != nil {
			rows.Close()
			return nil, err
		}
		ddl[name] = normalizeSQL(text)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	for _, name := range []string{"schema_migrations", "sync_fuentes"} {
		if _, ok := ddl[name]; !ok {
			return append(problems, "falta la tabla "+name), nil
		}
	}
	for _, migration := range contract.Schema.RequiredMigrations {
		var count int
		if err := db.QueryRowContext(ctx, "SELECT count(*) FROM schema_migrations WHERE version = ?", migration).Scan(&count); err != nil {
			return nil, err
		}
		if count == 0 {
			problems = append(problems, "falta la migracion "+migration)
		}
	}
	for _, name := range contract.WriteOrder {
		table := contract.Tables[name]
		if _, ok := ddl[name]; !ok {
			problems = append(problems, "falta la tabla "+name)
			continue
		}
		found, err := tableProblems(ctx, db, name, table)
		if err != nil {
			return nil, err
		}
		problems = append(problems, found...)
	}
	for _, check := range contract.Schema.RequiredChecks {
		if text, ok := ddl[check.Table]; ok && !strings.Contains(text, normalizeSQL(check.Fragment)) {
			problems = append(problems, "falta la restriccion "+check.Fragment+" en "+check.Table)
		}
	}
	for _, protected := range contract.Protected {
		found, err := foreignKeyProblems(ctx, db, protected.Table, []ForeignKey{protected.ForeignKey})
		if err != nil {
			return nil, err
		}
		problems = append(problems, found...)
	}
	return problems, nil
}

func normalizeSQL(text string) string {
	return strings.ToLower(strings.Join(strings.Fields(text), ""))
}

func tableProblems(ctx context.Context, db *sql.DB, name string, table Table) ([]string, error) {
	var problems []string
	type info struct {
		kind    string
		notNull bool
		key     int
	}
	actual := map[string]info{}
	rows, err := db.QueryContext(ctx, `SELECT name, type, "notnull", pk FROM pragma_table_info(?)`, name)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var column string
		var item info
		if err := rows.Scan(&column, &item.kind, &item.notNull, &item.key); err != nil {
			rows.Close()
			return nil, err
		}
		actual[column] = item
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	keys := make([]string, len(table.PrimaryKey))
	for _, column := range table.columnNames() {
		item, ok := actual[column]
		spec := table.Columns[column]
		switch {
		case !ok:
			problems = append(problems, "falta la columna "+name+"."+column)
		case !strings.EqualFold(item.kind, spec.Type):
			problems = append(problems, "tipo incompatible en "+name+"."+column)
		case item.key == 0 && !spec.Nullable && !item.notNull:
			problems = append(problems, name+"."+column+" debe ser NOT NULL")
		}
		if item.key > 0 && item.key <= len(keys) {
			keys[item.key-1] = column
		}
	}
	if !slices.Equal(keys, table.PrimaryKey) {
		problems = append(problems, "clave primaria incompatible en "+name)
	}
	found, err := foreignKeyProblems(ctx, db, name, table.ForeignKeys)
	return append(problems, found...), err
}

func foreignKeyProblems(ctx context.Context, db *sql.DB, name string, declared []ForeignKey) ([]string, error) {
	if len(declared) == 0 {
		return nil, nil
	}
	actual := map[string]string{}
	rows, err := db.QueryContext(ctx, `SELECT "from", "table", coalesce("to", ''), on_delete FROM pragma_foreign_key_list(?)`, name)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var from, table, to, onDelete string
		if err := rows.Scan(&from, &table, &to, &onDelete); err != nil {
			rows.Close()
			return nil, err
		}
		actual[from+"→"+table+"."+to] = onDelete
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	var problems []string
	for _, key := range declared {
		for i, column := range key.Columns {
			onDelete, ok := actual[column+"→"+key.References.Table+"."+key.References.Columns[i]]
			if !ok || !strings.EqualFold(onDelete, key.OnDelete) {
				problems = append(problems, "clave foranea incompatible en "+name+"."+column)
			}
		}
	}
	return problems, nil
}

// Open toma el bloqueo de escritor compartido con Base y abre el destino existente.
func Open(ctx context.Context, contract *Contract, database string) (*Store, error) {
	absolute, err := filepath.Abs(database)
	if err != nil {
		return nil, ioError("No fue posible resolver la ruta de la base de destino.", err)
	}
	if resolved, err := filepath.EvalSymlinks(absolute); err == nil {
		absolute = resolved // writer_lock también resuelve enlaces antes de nombrar el bloqueo
	}
	lock, err := acquire(ctx, absolute+".writer.lock")
	if err != nil {
		return nil, err
	}
	store := &Store{contract: contract, lock: lock}
	slash := filepath.ToSlash(absolute)
	if !strings.HasPrefix(slash, "/") {
		slash = "/" + slash
	}
	uri := url.URL{Scheme: "file", Path: slash, RawQuery: "mode=rw&_pragma=foreign_keys(1)&_pragma=busy_timeout(30000)"}
	if store.db, err = sql.Open("sqlite", uri.String()); err == nil {
		store.conn, err = store.db.Conn(ctx)
	}
	if err != nil {
		store.Close()
		return nil, ioError("No fue posible abrir la base de destino para escribir.", err)
	}
	var enabled int
	if err := store.conn.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&enabled); err != nil || enabled != 1 {
		store.Close()
		return nil, ioError("No fue posible activar las claves foraneas del destino.", err)
	}
	return store, nil
}

func acquire(ctx context.Context, path string) (*os.File, error) {
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, ioError("No fue posible crear el bloqueo de escritor de Base.", err)
	}
	for deadline := time.Now().Add(lockWait); ; {
		if lockFile(file) == nil {
			return file, nil
		}
		if time.Now().After(deadline) {
			file.Close()
			return nil, clierr.New(clierr.Safety, "writer_busy", "Otro escritor mantiene ocupada la base de destino; no se escribio nada.")
		}
		select {
		case <-ctx.Done():
			file.Close()
			return nil, clierr.New(clierr.Cancelled, "cancelled", "Operación cancelada por el usuario.")
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// Close cierra la base y suelta el bloqueo.
func (s *Store) Close() error {
	if s.conn != nil {
		s.conn.Close()
	}
	var err error
	if s.db != nil {
		err = s.db.Close()
	}
	if s.lock != nil {
		_ = unlockFile(s.lock)
		s.lock.Close()
	}
	return err
}

func ioError(message string, err error) error {
	e := clierr.New(clierr.IO, "local_io", message)
	e.Err = err
	return e
}

// transaction ejecuta body con BEGIN IMMEDIATE y revierte todo ante cualquier error.
func (s *Store) transaction(ctx context.Context, body func() error) (err error) {
	if _, err := s.conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return ioError("No fue posible iniciar la transaccion en la base de destino.", err)
	}
	defer func() {
		if err != nil {
			// La reversión no depende del contexto, que puede estar cancelado.
			_, _ = s.conn.ExecContext(context.Background(), "ROLLBACK")
		}
	}()
	if err := body(); err != nil {
		return err
	}
	if _, err := s.conn.ExecContext(ctx, "COMMIT"); err != nil {
		return ioError("No fue posible confirmar la transaccion en la base de destino.", err)
	}
	return nil
}

// Existing devuelve los siys_id presentes en una tabla del contrato.
func (s *Store) Existing(ctx context.Context, table string) (map[string]bool, error) {
	if _, ok := s.contract.Tables[table]; !ok {
		return nil, fmt.Errorf("tabla fuera del contrato: %s", table)
	}
	rows, err := s.conn.QueryContext(ctx, "SELECT siys_id FROM "+table)
	if err != nil {
		return nil, ioError("No fue posible leer "+table+".", err)
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, ioError("No fue posible leer "+table+".", err)
		}
		out[id] = true
	}
	return out, rows.Err()
}

// CoversPrevious indica si un corte global con ese periodo puede reemplazar el estado del
// módulo: no lo hace si dejaría por fuera parte del último periodo completo.
func (s *Store) CoversPrevious(ctx context.Context, module string, period *Period) (bool, error) {
	if period == nil {
		return true, nil
	}
	var raw sql.NullString
	err := s.conn.QueryRowContext(ctx, "SELECT filtros_json FROM sync_fuentes WHERE fuente = 'siys' AND modulo = ? AND completa = 1", module).Scan(&raw)
	if err == sql.ErrNoRows {
		return true, nil
	}
	if err != nil {
		return false, ioError("No fue posible leer sync_fuentes.", err)
	}
	var previous struct {
		Period *Period `json:"periodo"`
	}
	if json.Unmarshal([]byte(raw.String), &previous) != nil || previous.Period == nil {
		return true, nil // corte anterior al contrato: no declara periodo
	}
	return period.contains(*previous.Period), nil
}

// Write publica un módulo en una transacción. state nil publica las filas sin tocar
// sync_fuentes (subconjunto o periodo menor). Devuelve las filas escritas por tabla.
func (s *Store) Write(ctx context.Context, batch Batch, state *State) (map[string]int, error) {
	written := map[string]int{}
	err := s.transaction(ctx, func() error {
		for _, table := range s.contract.WriteOrder {
			rows := batch.Rows[table]
			for _, parent := range batch.Replace[table] {
				if _, err := s.conn.ExecContext(ctx, "DELETE FROM "+table+" WHERE "+s.contract.Tables[table].PrimaryKey[0]+" = ?", parent); err != nil {
					return ioError("No fue posible sustituir las filas de "+table+".", err)
				}
			}
			if len(rows) == 0 {
				continue
			}
			if err := s.upsert(ctx, table, rows); err != nil {
				return err
			}
			written[table] = len(rows)
		}
		violations, err := s.conn.QueryContext(ctx, "PRAGMA foreign_key_check")
		if err != nil {
			return ioError("No fue posible comprobar las claves foraneas.", err)
		}
		broken := violations.Next()
		if err := violations.Close(); err != nil {
			return ioError("No fue posible comprobar las claves foraneas.", err)
		}
		if broken {
			return clierr.New(clierr.Safety, "foreign_key_violation", "La escritura dejaria referencias rotas; se revirtio el modulo.")
		}
		if state == nil {
			return nil
		}
		return s.recordSuccess(ctx, *state)
	})
	if err != nil {
		return nil, err
	}
	return written, nil
}

func (s *Store) upsert(ctx context.Context, table string, rows []Row) error {
	spec := s.contract.Tables[table]
	columns := spec.columnNames()
	var updates []string
	for _, column := range columns {
		if !slices.Contains(spec.PrimaryKey, column) {
			updates = append(updates, column+" = excluded."+column)
		}
	}
	statement, err := s.conn.PrepareContext(ctx, "INSERT INTO "+table+" ("+strings.Join(columns, ", ")+") VALUES (?"+strings.Repeat(", ?", len(columns)-1)+
		") ON CONFLICT ("+strings.Join(spec.PrimaryKey, ", ")+") DO UPDATE SET "+strings.Join(updates, ", "))
	if err != nil {
		return ioError("No fue posible preparar la escritura de "+table+".", err)
	}
	defer statement.Close()
	values := make([]any, len(columns))
	for _, row := range rows {
		for i, column := range columns {
			values[i] = row[column]
		}
		if _, err := statement.ExecContext(ctx, values...); err != nil {
			return ioError("La base rechazo una fila de "+table+"; se revirtio el modulo.", err)
		}
	}
	return nil
}

func (s *Store) recordSuccess(ctx context.Context, state State) error {
	filters, err := json.Marshal(state.Filters)
	if err != nil {
		return err
	}
	coverage, err := json.Marshal(state.Coverage)
	if err != nil {
		return err
	}
	_, err = s.conn.ExecContext(ctx, `INSERT INTO sync_fuentes
		(fuente, modulo, autoridad, alcance, filtros_json, observado_en, vigente_hasta, ttl_segundos, cobertura_json, completa, resultado, error_mensaje, intentos, actualizado_en)
		VALUES ('siys', ?, 'externa', 'sedes_maestro_local', ?, ?, NULL, NULL, ?, 1, 'ok', NULL, 1, ?)
		ON CONFLICT (fuente, modulo) DO UPDATE SET autoridad = excluded.autoridad, alcance = excluded.alcance,
			filtros_json = excluded.filtros_json, observado_en = excluded.observado_en, vigente_hasta = NULL, ttl_segundos = NULL,
			cobertura_json = excluded.cobertura_json, completa = 1, resultado = 'ok', error_mensaje = NULL,
			intentos = sync_fuentes.intentos + 1, actualizado_en = excluded.actualizado_en`,
		state.Module, string(filters), state.Observed, string(coverage), now())
	if err != nil {
		return ioError("No fue posible registrar la frescura del modulo.", err)
	}
	return nil
}

// RecordFailure registra un intento global fallido sin tocar el último corte completo.
func (s *Store) RecordFailure(ctx context.Context, module, message string) error {
	return s.transaction(ctx, func() error {
		_, err := s.conn.ExecContext(ctx, `INSERT INTO sync_fuentes (fuente, modulo, autoridad, alcance, completa, resultado, error_mensaje, intentos, actualizado_en)
			VALUES ('siys', ?, 'externa', 'sedes_maestro_local', 0, 'error', ?, 1, ?)
			ON CONFLICT (fuente, modulo) DO UPDATE SET resultado = 'error', error_mensaje = excluded.error_mensaje,
				intentos = sync_fuentes.intentos + 1, actualizado_en = excluded.actualizado_en`, module, message, now())
		if err != nil {
			return ioError("No fue posible registrar el intento fallido.", err)
		}
		return nil
	})
}

func now() string { return time.Now().UTC().Format("2006-01-02T15:04:05Z") }
