package basemaster

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func masterDatabase(t *testing.T, rows [][4]any, withState bool) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "maestros.sqlite3")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ddl := "CREATE TABLE local_dm_sedes (sede_id INTEGER PRIMARY KEY, nombre TEXT, siys_id TEXT"
	if withState {
		ddl += ", estado TEXT NOT NULL DEFAULT 'activa'"
	}
	ddl += ")"
	if _, err := db.Exec(ddl); err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if withState {
			if _, err := db.Exec("INSERT INTO local_dm_sedes(sede_id, nombre, siys_id, estado) VALUES (?, ?, ?, ?)", row[0], row[1], row[2], row[3]); err != nil {
				t.Fatal(err)
			}
		} else {
			if _, err := db.Exec("INSERT INTO local_dm_sedes(sede_id, nombre, siys_id) VALUES (?, ?, ?)", row[0], row[1], row[2]); err != nil {
				t.Fatal(err)
			}
		}
	}
	return path
}

func digest(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func TestReadScopeDoesNotReportInactiveSedesAsPending(t *testing.T) {
	path := masterDatabase(t, [][4]any{
		{1, "Vinculada inactiva", "sede-0001", "inactiva"},
		{2, "Por vincular", nil, "activa"},
		{3, "De otro coordinador", nil, "inactiva"},
	}, true)
	scope, err := ReadScope(context.Background(), path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(scope.SiysIDs) != 1 || len(scope.Pending) != 1 || scope.Pending[0].Nombre != "Por vincular" {
		t.Fatalf("alcance inesperado: %+v", scope)
	}
}

func TestReadScopePendingAndInactiveSedesStayInScope(t *testing.T) {
	rows := [][4]any{
		{1, "Sede Uno", "sede-0001", nil},
		{2, "Sede Dos", "sede-0002", nil},
		{3, "Sede Armenia", nil, nil},
	}
	path := masterDatabase(t, rows, false)
	before := digest(t, path)

	scope, err := ReadScope(context.Background(), path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if scope.TotalMaestras != 3 || scope.ConSiysID != 2 || len(scope.SiysIDs) != 2 {
		t.Fatalf("scope inesperado: %+v", scope)
	}
	if scope.SiysIDs[0] != "sede-0001" || scope.SiysIDs[1] != "sede-0002" {
		t.Fatalf("IDs inesperados: %v", scope.SiysIDs)
	}
	if scope.Subset || scope.Modalidad != "global" {
		t.Fatalf("modalidad inesperada: %+v", scope)
	}
	if len(scope.Pending) != 1 || scope.Pending[0].Nombre != "Sede Armenia" || scope.Pending[0].SedeID != 3 {
		t.Fatalf("pendientes inesperadas: %+v", scope.Pending)
	}
	if digest(t, path) != before {
		t.Fatal("la lectura de maestros modifico el archivo")
	}
}

func TestReadScopeSubsetRejectsForeignAndEmpty(t *testing.T) {
	path := masterDatabase(t, [][4]any{
		{1, "Sede Uno", "sede-0001", nil},
		{2, "Sede Dos", "sede-0002", nil},
	}, false)

	scope, err := ReadScope(context.Background(), path, []string{" sede-0002 ", "sede-0001", "sede-0002"})
	if err != nil {
		t.Fatal(err)
	}
	if !scope.Subset || scope.Modalidad != "subconjunto" || len(scope.SiysIDs) != 2 {
		t.Fatalf("subconjunto inesperado: %+v", scope)
	}
	if _, err := ReadScope(context.Background(), path, []string{"sede-0001", "otra-sede"}); err == nil || !strings.Contains(err.Error(), "ajena al maestro") {
		t.Fatalf("esperaba rechazo de sede ajena: %v", err)
	}
	if _, err := ReadScope(context.Background(), path, []string{}); err == nil || !strings.Contains(err.Error(), "no puede estar vacio") {
		t.Fatalf("esperaba rechazo de subconjunto vacio: %v", err)
	}
}

func TestReadScopeRejectsDuplicateMasterIdentity(t *testing.T) {
	path := masterDatabase(t, [][4]any{
		{1, "Sede Uno", "sede-0001", nil},
		{2, "Sede Dos", "sede-0001", nil},
	}, false)
	if _, err := ReadScope(context.Background(), path, nil); err == nil || !strings.Contains(err.Error(), "duplicado") {
		t.Fatalf("esperaba rechazo de duplicado: %v", err)
	}
}

func TestOpenReadOnlyBlocksWritesAndRejectsInvalidPaths(t *testing.T) {
	path := masterDatabase(t, [][4]any{{1, "Sede Uno", "sede-0001", "activa"}}, true)
	before := digest(t, path)
	connection, err := OpenReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec("INSERT INTO local_dm_sedes(nombre) VALUES ('no permitido')"); err == nil {
		connection.Close()
		t.Fatal("la conexion de solo lectura permitio escribir")
	}
	connection.Close()
	if digest(t, path) != before {
		t.Fatal("la conexion de solo lectura modifico el archivo")
	}
	if _, err := ReadScope(context.Background(), "", nil); err == nil {
		t.Fatal("esperaba rechazo de ruta vacia")
	}
	if _, err := ReadScope(context.Background(), t.TempDir(), nil); err == nil {
		t.Fatal("esperaba rechazo de directorio")
	}
	if _, err := ReadScope(context.Background(), filepath.Join(t.TempDir(), "falta.sqlite3"), nil); err == nil {
		t.Fatal("esperaba rechazo de archivo ausente")
	}
}

func TestReadScopeKeepsInactiveMasterWithSiysID(t *testing.T) {
	path := masterDatabase(t, [][4]any{
		{1, "Sede Activa", "sede-0001", "activa"},
		{2, "Sede Inactiva", "sede-0002", "inactiva"},
	}, true)
	scope, err := ReadScope(context.Background(), path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(scope.SiysIDs) != 2 || scope.SiysIDs[1] != "sede-0002" {
		t.Fatalf("la sede inactiva no debe salir del alcance: %+v", scope)
	}
}
