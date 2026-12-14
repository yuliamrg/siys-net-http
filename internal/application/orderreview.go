package application

import (
	"context"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/orderreview"
)

// Clock es el reloj de `order apply-review` (la fecha de la auditoría y el sello de sus
// nombres de archivo). Las pruebas lo fijan para comparar la auditoría byte a byte.
var Clock = time.Now

// OrderApplyReviewInput son las opciones de `siys order apply-review`.
type OrderApplyReviewInput struct {
	File        string
	Contract    string
	Confirm     bool
	OutDir      string
	AuditOutput string
	ResumeAudit string
	Delay       time.Duration
	Timeout     time.Duration
	MaxChanges  int
	NoAutoLogin bool
}

// OrderApplyReviewSummary es el resumen que imprime el comando (con --json, tal cual).
type OrderApplyReviewSummary struct {
	DryRun         bool
	OrderCode      string
	Planned        int
	PlannedWrites  int
	Applied        int
	AlreadyApplied int
	Audit          string
}

// OrderApplyReview simula o aplica una revisión aprobada y guarda su auditoría. La auditoría
// se escribe tras cada paso confirmado (en un archivo nuevo por sello de fecha cuando no se
// indica --audit-output, como TypeScript) y, si la ejecución falla, la parcial antes de salir.
func (r *Runtime) OrderApplyReview(ctx context.Context, in OrderApplyReviewInput) (OrderApplyReviewSummary, error) {
	api, err := r.API()
	if err != nil {
		return OrderApplyReviewSummary{}, err
	}
	api.NoAutoLogin = in.NoAutoLogin
	auditPath := func(code string) string {
		if in.AuditOutput != "" {
			return in.AuditOutput
		}
		return orderreview.AuditOutputPath(code, in.OutDir, Clock())
	}
	result, err := orderreview.Apply(ctx, api, in.File, orderreview.Options{
		Confirm: in.Confirm, ContractPath: in.Contract, ResumeAuditPath: in.ResumeAudit,
		Delay: in.Delay, Timeout: in.Timeout, MaxChanges: in.MaxChanges, Now: Clock,
		OnProgress: func(progress *orderreview.Result) error {
			return orderreview.WriteAudit(auditPath(progress.OrderCode), progress)
		},
	})
	if err != nil {
		partial := orderreview.PartialResult(err)
		if partial == nil {
			return OrderApplyReviewSummary{}, err
		}
		output := auditPath(partial.OrderCode)
		if err := orderreview.WriteAudit(output, partial); err != nil {
			return OrderApplyReviewSummary{}, err
		}
		// TypeScript relanza un Error simple con el texto ampliado y lo clasifica de nuevo por
		// su mensaje (asCliError): el código de salida sale de ese texto, no del error original.
		return OrderApplyReviewSummary{}, clierr.FromMessage(err.Error() + " Auditoría parcial: " + output)
	}
	output := auditPath(result.OrderCode)
	if err := orderreview.WriteAudit(output, result); err != nil {
		return OrderApplyReviewSummary{}, err
	}
	return OrderApplyReviewSummary{
		DryRun: result.DryRun, OrderCode: result.OrderCode, Planned: len(result.Planned), PlannedWrites: result.PlannedWrites,
		Applied: len(result.Applied), AlreadyApplied: len(result.AlreadyApplied), Audit: output,
	}, nil
}
