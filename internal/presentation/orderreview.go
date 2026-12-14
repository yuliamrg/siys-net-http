package presentation

import (
	"fmt"
	"io"

	"github.com/yuliamrg/siys-net-http/internal/application"
	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

// OrderApplyReview presenta el resultado de `order apply-review`: con --json, el resumen con
// el orden de campos de TypeScript; sin él, la línea de resumen.
func OrderApplyReview(w io.Writer, summary application.OrderApplyReviewSummary, asJSON bool) {
	if asJSON {
		printJSON(w, jsvalue.Build(
			jsvalue.E("dryRun", jsvalue.NewBool(summary.DryRun)),
			jsvalue.E("orderCode", jsvalue.NewString(summary.OrderCode)),
			jsvalue.E("planned", jsvalue.NewNumber(float64(summary.Planned))),
			jsvalue.E("plannedWrites", jsvalue.NewNumber(float64(summary.PlannedWrites))),
			jsvalue.E("applied", jsvalue.NewNumber(float64(summary.Applied))),
			jsvalue.E("alreadyApplied", jsvalue.NewNumber(float64(summary.AlreadyApplied))),
			jsvalue.E("audit", jsvalue.NewString(summary.Audit)),
		))
		return
	}
	kind := "Aplicación"
	if summary.DryRun {
		kind = "Simulación"
	}
	fmt.Fprintf(w, "%s de orden %s: %d/%d cambios; %d ya aplicados. Auditoría: %s\n",
		kind, summary.OrderCode, summary.Applied, summary.Planned, summary.AlreadyApplied, summary.Audit)
}
