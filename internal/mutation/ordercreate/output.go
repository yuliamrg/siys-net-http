package ordercreate

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/security"
)

// Timestamp replica timestamp() de TypeScript: toISOString con ':' y '.' cambiados por '-'.
func Timestamp(at time.Time) string {
	return strings.NewReplacer(":", "-", ".", "-").Replace(formatISO(at))
}

// SimulationOutputPath es <dir>/order-create-simulation-<sello>.json.
func SimulationOutputPath(outDir, stamp string) string {
	return filepath.Join(outDir, "order-create-simulation-"+stamp+".json")
}

// AuditOutputPath es <dir>/order-create-audit-<sello>.json.
func AuditOutputPath(outDir, stamp string) string {
	return filepath.Join(outDir, "order-create-audit-"+stamp+".json")
}

// writeAtomic escribe en un temporal junto al destino y lo renombra, creando la carpeta.
func writeAtomic(output string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(output), 0o700); err != nil {
		return clierr.Newf(clierr.IO, "local_io", "No fue posible crear la carpeta de %s.", output)
	}
	temporary := fmt.Sprintf("%s.%d.%d.tmp", output, os.Getpid(), time.Now().UnixMilli())
	if err := os.WriteFile(temporary, data, 0o600); err != nil {
		_ = os.Remove(temporary)
		return clierr.Newf(clierr.IO, "local_io", "No fue posible escribir %s.", output)
	}
	if err := os.Rename(temporary, output); err != nil {
		_ = os.Remove(temporary)
		return clierr.Newf(clierr.IO, "local_io", "No fue posible escribir %s.", output)
	}
	return nil
}

// WriteSimulation guarda la simulación de forma atómica y redactada.
func WriteSimulation(output string, simulation Simulation) error {
	data, err := security.RedactedJSON(simulation)
	if err != nil {
		return clierr.New(clierr.Internal, "simulation.encode", "No fue posible codificar la simulación.")
	}
	return writeAtomic(output, data)
}

// WriteAudit guarda la auditoría de forma atómica y redactada.
func WriteAudit(output string, audit *Audit) error {
	data, err := security.RedactedJSON(audit)
	if err != nil {
		return clierr.New(clierr.Internal, "audit.encode", "No fue posible codificar la auditoría.")
	}
	return writeAtomic(output, data)
}

// ExecutionState replica orderCreateExecutionState.
func ExecutionState(outcome Outcome) State {
	if outcome.Execution == nil {
		return State{DryRun: true}
	}
	audit := outcome.Execution.Audit
	created := &Created{OrderID: responseOrderID(outcome.Execution.Response), OrderCode: ""}
	if audit.Verification != nil {
		if audit.Verification.OrderID != "" {
			created.OrderID = audit.Verification.OrderID
		}
		created.OrderCode = audit.Verification.OrderCode
	}
	return State{DryRun: false, SiysWritesAttempted: 1, AuditStatus: audit.Status, Created: created}
}
