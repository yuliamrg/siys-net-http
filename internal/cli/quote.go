package cli

import (
	"time"

	"github.com/spf13/cobra"

	"github.com/yuliamrg/siys-net-http/internal/presentation"
	"github.com/yuliamrg/siys-net-http/internal/quote"
	"github.com/yuliamrg/siys-net-http/internal/stamp"
)

// newQuoteCmd agrupa los comandos de cotizaciones (solo lectura).
func newQuoteCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "quote",
		Short: "Consulta cotizaciones y su detalle en modo de solo lectura.",
	}
	cmd.AddCommand(newQuoteInspectCmd())
	return cmd
}

func newQuoteInspectCmd() *cobra.Command {
	var (
		quoteID, output, outDir string
		asJSON, noAutoLogin     bool
	)
	cmd := &cobra.Command{
		Use:   "inspect <code>",
		Short: "Exporta una cotizacion con articulos, desgloses, historial, calculos y datos saneados.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			_, api, err := siysClient(cmd, noAutoLogin)
			if err != nil {
				return err
			}
			inspector := quote.Inspector{API: api}
			inspection, err := inspector.Inspect(cmd.Context(), args[0], optionalString(cmd, "quote-id", quoteID))
			if err != nil {
				return err
			}
			target := output
			if !cmd.Flags().Changed("output") {
				if target, err = quote.OutputPath(inspection.Code, outDir, stamp.Of(time.Now())); err != nil {
					return err
				}
			}
			if err := quote.Write(target, inspection.Snapshot); err != nil {
				return err
			}
			presentation.QuoteInspection(cmd.OutOrStdout(), presentation.QuoteSummary{
				Code: inspection.Code, QuoteID: inspection.QuoteID,
				Items: len(inspection.Items), BillableItems: inspection.BillableItems(),
				Subtotal: inspection.Totals.Subtotal, Total: inspection.Totals.Total,
				Warnings: len(inspection.Totals.Warnings), Output: target,
			}, asJSON)
			return nil
		},
	}
	f := cmd.Flags()
	f.SortFlags = false
	f.StringVar(&quoteID, "quote-id", "", "ID exacto de la cotizacion cuando el codigo devuelve varias coincidencias.")
	f.StringVarP(&output, "output", "o", "", "Archivo JSON de salida.")
	f.StringVar(&outDir, "out-dir", "exports", "Carpeta destino cuando no se usa --output.")
	f.BoolVar(&asJSON, "json", false, "Imprime resumen JSON para integraciones.")
	f.BoolVar(&noAutoLogin, "no-auto-login", false, "No intenta login HTTP si falta o falla la sesion.")
	return cmd
}
