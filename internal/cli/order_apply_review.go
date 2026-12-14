package cli

import (
	"time"

	"github.com/spf13/cobra"

	"github.com/yuliamrg/siys-net-http/internal/application"
	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/presentation"
)

// registerOrderApplyReview cuelga `order apply-review` del grupo `order`.
func registerOrderApplyReview(root *cobra.Command) {
	ensureGroup(root, "order", orderGroupShort).AddCommand(newOrderApplyReviewCmd())
}

func newOrderApplyReviewCmd() *cobra.Command {
	var (
		confirm, asJSON, noAutoLogin               bool
		contract, outDir, auditOutput, resumeAudit string
		delayMs, timeoutMs, maxChanges             string
	)
	cmd := &cobra.Command{
		Use:   "apply-review <file>",
		Short: "Simula o aplica una revisión aprobada, con relectura, detección de conflictos y auditoría local.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			// commander valida los números al leer las opciones y la opción obligatoria antes
			// de ejecutar la acción; después, la acción exige un valor no vacío.
			delay, err := nonNegativeInteger(delayMs)
			if err != nil {
				return err
			}
			timeout, err := positiveInteger(timeoutMs)
			if err != nil {
				return err
			}
			changes, err := positiveInteger(maxChanges)
			if err != nil {
				return err
			}
			if !cmd.Flags().Changed("contract") {
				return clierr.New(clierr.Usage, "commander.missingMandatoryOptionValue", "error: required option '--contract <file>' not specified")
			}
			if contract == "" {
				return clierr.FromMessage("Indica --contract <archivo>. El contrato debe provenir de una captura validada de la app SIYS.")
			}
			rt, err := runtimeFor(cmd)
			if err != nil {
				return err
			}
			summary, err := rt.OrderApplyReview(cmd.Context(), application.OrderApplyReviewInput{
				File: args[0], Contract: contract, Confirm: confirm, OutDir: outDir, AuditOutput: auditOutput, ResumeAudit: resumeAudit,
				Delay: time.Duration(delay) * time.Millisecond, Timeout: time.Duration(timeout) * time.Millisecond,
				MaxChanges: changes, NoAutoLogin: noAutoLogin,
			})
			if err != nil {
				return err
			}
			presentation.OrderApplyReview(cmd.OutOrStdout(), summary, asJSON)
			return nil
		},
	}
	f := cmd.Flags()
	f.SortFlags = false
	f.StringVar(&contract, "contract", "", "Contrato local de endpoints/payloads validado mediante captura de SIYS.")
	f.BoolVar(&confirm, "confirm", false, "Autoriza escritura; sin esta opción solo simula.")
	f.StringVar(&outDir, "out-dir", "exports", "Carpeta para la auditoría.")
	f.StringVar(&auditOutput, "audit-output", "", "Archivo exacto para la auditoría JSON.")
	f.StringVar(&resumeAudit, "resume-audit", "", "Retoma una ejecución parcial usando su auditoría; exige los mismos hashes de revisión y contrato.")
	f.StringVar(&delayMs, "delay-ms", "350", "Espera entre escrituras, para no saturar SIYS.")
	f.StringVar(&timeoutMs, "timeout-ms", "15000", "Tiempo máximo de una escritura; no se reintenta.")
	f.StringVar(&maxChanges, "max-changes", "20", "Máximo de cambios por ejecución; default: 20.")
	f.BoolVar(&asJSON, "json", false, "Imprime resumen en JSON para integraciones.")
	f.BoolVar(&noAutoLogin, "no-auto-login", false, "No intenta login HTTP si falta o falla la sesion.")
	return cmd
}
