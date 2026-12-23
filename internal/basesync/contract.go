// Package basesync escribe en la SQLite de Base Operativa lo que la CLI leyó de SIYS. El
// contrato declarativo de Base (schema/siys-write-contract.json) define tablas, columnas y
// conversiones; este paquete lo interpreta, comprueba el destino y escribe por módulo en
// una transacción. No crea ni modifica el esquema.
package basesync

import (
	"encoding/json"
	"os"
	"regexp"
	"slices"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
)

// SupportedContract es la versión del contrato que este escritor sabe cumplir.
const SupportedContract = "1.0.4"

// Contract es la parte del contrato compartido que usa el escritor.
type Contract struct {
	ID         string           `json:"contract"`
	Version    string           `json:"contract_version"`
	Tables     map[string]Table `json:"tables"`
	WriteOrder []string         `json:"write_order"`
	Schema     struct {
		RequiredMigrations []string `json:"required_migrations"`
		RequiredChecks     []struct {
			Table    string `json:"table"`
			Fragment string `json:"fragment"`
		} `json:"required_checks"`
	} `json:"schema_dependency"`
	Protected []struct {
		Table string `json:"table"`
		ForeignKey
	} `json:"protected_objects"`
}

// Table declara identidad, claves y procedencia de cada columna.
type Table struct {
	Module      string            `json:"module"`
	PrimaryKey  []string          `json:"primary_key"`
	ForeignKeys []ForeignKey      `json:"foreign_keys"`
	Columns     map[string]Column `json:"columns"`
}

// ForeignKey es una relación exigida en el destino.
type ForeignKey struct {
	Columns    []string `json:"columns"`
	References struct {
		Table   string   `json:"table"`
		Columns []string `json:"columns"`
	} `json:"references"`
	OnDelete string `json:"on_delete"`
}

// Column declara el tipo y el origen de una columna.
type Column struct {
	Type     string `json:"type"`
	Nullable bool   `json:"nullable"`
	Source   struct {
		Kind         string `json:"kind"`
		Path         string `json:"path"`
		FallbackPath string `json:"fallback_path"`
		Conversion   string `json:"conversion"`
		Field        string `json:"field"`
		Rule         string `json:"rule"`
		From         string `json:"from"`
	} `json:"source"`
}

// Los nombres del contrato se insertan en SQL, así que solo se admiten identificadores simples.
var identifier = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// LoadContract lee y valida el contrato; rechaza otro identificador u otra versión.
func LoadContract(path string) (*Contract, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, clierr.New(clierr.Usage, "contract_missing", "No fue posible leer el contrato de escritura de Base. Usa --contract o define BASE_OPERATIVA_PROJECT_ROOT.")
	}
	var contract Contract
	if err := json.Unmarshal(raw, &contract); err != nil {
		return nil, clierr.New(clierr.Usage, "contract_invalid", "El contrato de escritura de Base no es JSON valido.")
	}
	if contract.ID != "siys-write-contract" || contract.Version != SupportedContract {
		return nil, clierr.Newf(clierr.Usage, "contract_version", "El contrato %q %q no es compatible con este escritor (requiere siys-write-contract %s).", contract.ID, contract.Version, SupportedContract)
	}
	for name, table := range contract.Tables {
		valid := identifier.MatchString(name) && len(table.PrimaryKey) > 0 && slices.Contains(contract.WriteOrder, name)
		for column := range table.Columns {
			valid = valid && identifier.MatchString(column)
		}
		for _, key := range table.PrimaryKey {
			_, declared := table.Columns[key]
			valid = valid && declared
		}
		if !valid {
			return nil, clierr.Newf(clierr.Usage, "contract_invalid", "El contrato declara de forma invalida la tabla %q.", name)
		}
	}
	return &contract, nil
}

func (t Table) columnNames() []string {
	names := make([]string, 0, len(t.Columns))
	for name := range t.Columns {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}
