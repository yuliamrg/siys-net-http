// Package basemaster resuelve el conjunto de sedes maestras de Base Operativa en una
// SQLite explicita. Todas las lecturas se hacen en modo solo lectura; este paquete nunca
// crea ni modifica la base de maestros.
package basemaster

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"

	_ "modernc.org/sqlite" // controlador SQLite en Go puro
)

// PendingSede es una sede maestra sin siys_id acreditado.
type PendingSede struct {
	SedeID int64
	Nombre string
}

// Scope es el conjunto de sedes que puede seleccionar el sincronizador futuro.
type Scope struct {
	SiysIDs       []string
	Pending       []PendingSede
	TotalMaestras int
	ConSiysID     int
	Subset        bool
	RequestedIDs  []string
	Modalidad     string
	DatabasePath  string
}

// OpenReadOnly abre una SQLite existente sin posibilidad de escritura. La ruta es
// obligatoria y debe apuntar a un archivo regular; se rechazan directorios y archivos
// ausentes. El llamador debe cerrar la conexion.
func OpenReadOnly(database string) (*sql.DB, error) {
	path := strings.TrimSpace(database)
	if path == "" {
		return nil, errors.New("La base maestra requiere una ruta explicita")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("No fue posible resolver la ruta de la base maestra: %w", err)
	}
	info, err := os.Stat(absolute)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("La base maestra no existe: %s", absolute)
		}
		return nil, fmt.Errorf("No fue posible consultar la base maestra: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("La base maestra no es un archivo regular: %s", absolute)
	}
	slash := filepath.ToSlash(absolute)
	if !strings.HasPrefix(slash, "/") {
		slash = "/" + slash
	}
	uri := &url.URL{Scheme: "file", Path: slash, RawQuery: "mode=ro&_pragma=query_only(1)"}
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return nil, fmt.Errorf("No fue posible abrir la base maestra en solo lectura: %w", err)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.ExecContext(context.Background(), "PRAGMA query_only = ON"); err != nil {
		db.Close()
		return nil, fmt.Errorf("No fue posible activar query_only en la base maestra: %w", err)
	}
	if _, err := db.ExecContext(context.Background(), "PRAGMA foreign_keys = ON"); err != nil {
		db.Close()
		return nil, fmt.Errorf("No fue posible preparar la base maestra: %w", err)
	}
	return db, nil
}

// ScopeFrom resuelve el conjunto maestro usando una conexion ya abierta. `requested`
// nil significa todas las sedes maestras con siys_id; una lista no nil restringe el
// conjunto sin agregar IDs ajenos.
func ScopeFrom(ctx context.Context, connection *sql.DB, requested []string) (Scope, error) {
	if connection == nil {
		return Scope{}, errors.New("La conexion de maestros es obligatoria")
	}
	var table string
	err := connection.QueryRowContext(
		ctx,
		"SELECT name FROM sqlite_master WHERE type = 'table' AND name = 'local_dm_sedes'",
	).Scan(&table)
	if errors.Is(err, sql.ErrNoRows) {
		return Scope{}, errors.New("El destino no contiene local_dm_sedes")
	}
	if err != nil {
		return Scope{}, fmt.Errorf("No fue posible consultar local_dm_sedes: %w", err)
	}

	columns := map[string]bool{}
	rows, err := connection.QueryContext(ctx, "PRAGMA table_info(local_dm_sedes)")
	if err != nil {
		return Scope{}, fmt.Errorf("No fue posible inspeccionar local_dm_sedes: %w", err)
	}
	for rows.Next() {
		var cid int
		var name, kind string
		var notNull int
		var defaultValue any
		var primaryKey int
		if err := rows.Scan(&cid, &name, &kind, &notNull, &defaultValue, &primaryKey); err != nil {
			rows.Close()
			return Scope{}, fmt.Errorf("No fue posible inspeccionar local_dm_sedes: %w", err)
		}
		columns[name] = true
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return Scope{}, fmt.Errorf("No fue posible inspeccionar local_dm_sedes: %w", err)
	}
	rows.Close()
	for _, required := range []string{"sede_id", "nombre", "siys_id"} {
		if !columns[required] {
			return Scope{}, errors.New("local_dm_sedes no expone sede_id, nombre y siys_id")
		}
	}

	// Una sede inactiva sin siys_id no espera vinculación; con siys_id sigue en el alcance.
	inactive := "0"
	if columns["estado"] {
		inactive = "estado = 'inactiva'"
	}
	queryRows, err := connection.QueryContext(
		ctx,
		"SELECT sede_id, nombre, siys_id, "+inactive+" FROM local_dm_sedes ORDER BY sede_id",
	)
	if err != nil {
		return Scope{}, fmt.Errorf("No fue posible leer local_dm_sedes: %w", err)
	}
	defer queryRows.Close()

	var resolved []string
	pending := make([]PendingSede, 0)
	total := 0
	for queryRows.Next() {
		var sedeID int64
		var nombre sql.NullString
		var siysID sql.NullString
		var inactiva bool
		if err := queryRows.Scan(&sedeID, &nombre, &siysID, &inactiva); err != nil {
			return Scope{}, fmt.Errorf("No fue posible leer local_dm_sedes: %w", err)
		}
		total++
		text := ""
		if siysID.Valid {
			text = strings.TrimSpace(siysID.String)
		}
		if text != "" {
			resolved = append(resolved, text)
			continue
		}
		if inactiva {
			continue
		}
		pending = append(pending, PendingSede{SedeID: sedeID, Nombre: nombre.String})
	}
	if err := queryRows.Err(); err != nil {
		return Scope{}, fmt.Errorf("No fue posible leer local_dm_sedes: %w", err)
	}

	unique := uniqueSorted(resolved)
	if len(unique) != len(resolved) {
		return Scope{}, errors.New("local_dm_sedes contiene siys_id duplicado; la identidad es ambigua")
	}
	if len(unique) == 0 {
		return Scope{}, errors.New("local_dm_sedes no tiene ninguna sede con siys_id acreditado")
	}

	selected := unique
	subset := requested != nil
	requestedIDs := unique
	if subset {
		normalized := make([]string, 0, len(requested))
		for _, item := range requested {
			text := strings.TrimSpace(item)
			if text == "" {
				return Scope{}, errors.New("El subconjunto de sedes no puede estar vacio")
			}
			normalized = append(normalized, text)
		}
		if len(normalized) == 0 {
			return Scope{}, errors.New("El subconjunto de sedes no puede estar vacio")
		}
		foreignSet := map[string]bool{}
		for _, item := range normalized {
			if !contains(unique, item) {
				foreignSet[item] = true
			}
		}
		if len(foreignSet) > 0 {
			foreign := make([]string, 0, len(foreignSet))
			for item := range foreignSet {
				foreign = append(foreign, item)
			}
			sort.Strings(foreign)
			return Scope{}, fmt.Errorf("Sede ajena al maestro local: %s", strings.Join(foreign, ", "))
		}
		selected = uniqueSorted(normalized)
		requestedIDs = selected
	}

	modalidad := "global"
	if subset {
		modalidad = "subconjunto"
	}
	return Scope{
		SiysIDs:       selected,
		Pending:       pending,
		TotalMaestras: total,
		ConSiysID:     len(unique),
		Subset:        subset,
		RequestedIDs:  requestedIDs,
		Modalidad:     modalidad,
	}, nil
}

// ReadScope abre la base maestra en solo lectura, resuelve el alcance y cierra la
// conexion antes de devolverlo.
func ReadScope(ctx context.Context, database string, requested []string) (Scope, error) {
	connection, err := OpenReadOnly(database)
	if err != nil {
		return Scope{}, err
	}
	defer connection.Close()
	scope, err := ScopeFrom(ctx, connection, requested)
	if err != nil {
		return Scope{}, err
	}
	absolute, _ := filepath.Abs(strings.TrimSpace(database))
	scope.DatabasePath = absolute
	return scope, nil
}

// Customers devuelve los siys_id de los clientes maestros a los que pertenecen las sedes.
// Sirve para recorrer SIYS por cliente; nunca amplía el conjunto de sedes.
func Customers(ctx context.Context, database string, siteIDs []string) ([]string, error) {
	connection, err := OpenReadOnly(database)
	if err != nil {
		return nil, err
	}
	defer connection.Close()
	rows, err := connection.QueryContext(ctx, `SELECT s.siys_id, coalesce(c.siys_id, '') FROM local_dm_sedes s
		JOIN local_dm_clientes c ON c.cliente_id = s.cliente_id WHERE s.siys_id IS NOT NULL`)
	if err != nil {
		return nil, fmt.Errorf("No fue posible leer los clientes maestros: %w", err)
	}
	defer rows.Close()
	var customers []string
	for rows.Next() {
		var site, customer string
		if err := rows.Scan(&site, &customer); err != nil {
			return nil, fmt.Errorf("No fue posible leer los clientes maestros: %w", err)
		}
		if contains(siteIDs, strings.TrimSpace(site)) {
			customers = append(customers, strings.TrimSpace(customer))
		}
	}
	return uniqueSorted(customers), rows.Err()
}

func uniqueSorted(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}

func contains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
