package application

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/appdir"
	"github.com/yuliamrg/siys-net-http/internal/mutation/ordercreate"
)

// OrderCreateInput son las opciones de `siys order create`.
type OrderCreateInput struct {
	File        string
	Confirm     bool
	Contract    string
	Timeout     time.Duration
	AuditOutput string
	Output      string
	OutDir      string
	NoAutoLogin bool
}

// OrderCreateSummary es el resumen que imprime el comando (con --json, tal cual). El orden
// de los campos y sus nombres son los de TypeScript; los opcionales se omiten en simulación.
type OrderCreateSummary struct {
	DryRun              bool                      `json:"dryRun"`
	Ready               bool                      `json:"ready"`
	Blockers            []string                  `json:"blockers"`
	Customer            ordercreate.Entity        `json:"customer"`
	Subsidiary          ordercreate.Entity        `json:"subsidiary"`
	OrderType           ordercreate.Entity        `json:"orderType"`
	Equipments          int                       `json:"equipments"`
	Technicians         int                       `json:"technicians"`
	Schedules           int                       `json:"schedules"`
	SiysWritesAttempted int                       `json:"siysWritesAttempted"`
	AuditStatus         string                    `json:"auditStatus,omitempty"`
	Created             *ordercreate.Created      `json:"created,omitempty"`
	Audit               string                    `json:"audit,omitempty"`
	Verification        *ordercreate.Verification `json:"verification,omitempty"`
	Output              string                    `json:"output"`
}

// defaultContract devuelve la ruta del contrato en la carpeta de configuración (D-12), exista
// o no, para el mensaje de error y la búsqueda.
func (r *Runtime) defaultContract() string {
	return filepath.Join(r.ConfigDir, appdir.ContractsDirName, ordercreate.ContractFileName)
}

// resolveContract prefiere --contract (que se acepta mientras convivan TypeScript y Go) y, si
// falta, usa el contrato de la carpeta de configuración cuando existe.
func (r *Runtime) resolveContract(explicit string) string {
	if explicit != "" {
		return explicit
	}
	if info, err := os.Stat(r.defaultContract()); err == nil && !info.IsDir() {
		return r.defaultContract()
	}
	return ""
}

// OrderCreate valida y simula la solicitud y, solo con Confirm, crea la orden. Guarda la
// simulación y, en una ejecución confirmada, la auditoría (aun si el POST falla).
func (r *Runtime) OrderCreate(ctx context.Context, in OrderCreateInput) (OrderCreateSummary, error) {
	api, err := r.API()
	if err != nil {
		return OrderCreateSummary{}, err
	}
	api.NoAutoLogin = in.NoAutoLogin
	auditOutput := in.AuditOutput
	if auditOutput == "" {
		auditOutput = ordercreate.AuditOutputPath(in.OutDir, ordercreate.Timestamp(time.Now()))
	}
	opts := ordercreate.Options{
		Confirm:      in.Confirm,
		ContractPath: r.resolveContract(in.Contract),
		ContractHint: r.defaultContract(),
		Timeout:      in.Timeout,
		ReceiptDir:   filepath.Join(r.ConfigDir, ordercreate.ReceiptDirName),
	}
	if in.Confirm {
		opts.OnProgress = func(audit *ordercreate.Audit) error { return ordercreate.WriteAudit(auditOutput, audit) }
	}
	outcome, err := ordercreate.Run(ctx, api, in.File, opts)
	if err != nil {
		if audit := ordercreate.AuditOf(err); audit != nil {
			_ = ordercreate.WriteAudit(auditOutput, audit) // el error original sigue mandando
			return OrderCreateSummary{}, ordercreate.Annotate(err, " Auditoría: "+auditOutput)
		}
		return OrderCreateSummary{}, err
	}
	output := in.Output
	if output == "" {
		output = ordercreate.SimulationOutputPath(in.OutDir, ordercreate.Timestamp(time.Now()))
	}
	if err := ordercreate.WriteSimulation(output, *outcome.Simulation); err != nil {
		return OrderCreateSummary{}, err
	}
	return orderCreateSummary(outcome, output, auditOutput), nil
}

func orderCreateSummary(outcome ordercreate.Outcome, output, auditOutput string) OrderCreateSummary {
	simulation := outcome.Simulation
	state := ordercreate.ExecutionState(outcome)
	summary := OrderCreateSummary{
		DryRun: state.DryRun, Ready: simulation.Validation.Ready, Blockers: simulation.Validation.Blockers,
		Customer: simulation.Resolved.Customer, Subsidiary: simulation.Resolved.Subsidiary, OrderType: simulation.Resolved.OrderType,
		Equipments: len(simulation.Resolved.Equipments), Technicians: len(simulation.Resolved.Technicians),
		Schedules: len(simulation.Availability), SiysWritesAttempted: state.SiysWritesAttempted,
		AuditStatus: state.AuditStatus, Created: state.Created, Output: output,
	}
	if outcome.Execution != nil {
		summary.Audit = auditOutput
		summary.Verification = outcome.Execution.Audit.Verification
	}
	return summary
}
