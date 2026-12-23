package cli

import (
	"slices"

	"github.com/spf13/cobra"

	"github.com/yuliamrg/siys-net-http/internal/application"
	"github.com/yuliamrg/siys-net-http/internal/catalog"
	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/presentation"
)

// newBaseCmd agrupa los comandos que escriben en la SQLite de Base Operativa.
func newBaseCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "base",
		Short: "Sincroniza la replica de SIYS en la SQLite de Base Operativa.",
	}
	cmd.AddCommand(newBaseSyncCmd())
	return cmd
}

func newBaseSyncCmd() *cobra.Command {
	var (
		input               application.BaseSyncInput
		modules, subsidiary []string
		asJSON, noAutoLogin bool
	)
	cmd := &cobra.Command{
		Use:   "sync",
		Short: "Lee SIYS para las sedes maestras y escribe directo en la SQLite indicada. Nunca escribe en SIYS.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if input.MaxPages < 1 {
				return clierr.New(clierr.Usage, "invalid_input", "--max-pages debe ser un entero positivo.")
			}
			if !cmd.Flags().Changed("contract") {
				input.Contract = application.DefaultContractPath()
			}
			if cmd.Flags().Changed("subsidiary") {
				input.Subsidiary = append([]string{}, subsidiary...)
			}
			if !slices.Contains(modules, "all") {
				for _, name := range modules {
					module, ok := catalog.ParseModule(name)
					if !ok {
						return clierr.Newf(clierr.Usage, "invalid_input", "Modulo invalido: %s. Usa all o %s.", name, catalog.ModuleNames())
					}
					input.Modules = append(input.Modules, module)
				}
			}
			rt, err := runtimeFor(cmd)
			if err != nil {
				return err
			}
			source, err := rt.OpenBaseSource(noAutoLogin)
			if err != nil {
				return err
			}
			result, err := source.BaseSync(cmd.Context(), input)
			if result != nil {
				if printErr := presentation.BaseSync(cmd.OutOrStdout(), result, asJSON); printErr != nil {
					return printErr
				}
			}
			return err
		},
	}
	f := cmd.Flags()
	f.SortFlags = false
	f.StringVar(&input.Database, "database", "", "SQLite de Base Operativa de destino (obligatoria; debe existir).")
	f.StringVar(&input.Contract, "contract", "", "Contrato de escritura. Por defecto, el de BASE_OPERATIVA_PROJECT_ROOT.")
	f.StringSliceVar(&modules, "module", []string{"all"}, "Modulos separados por coma: clients, sites, users, equipment, orders, quotes; all los incluye todos.")
	f.StringSliceVar(&subsidiary, "subsidiary", nil, "Limita a estas sedes maestras; no cambia la frescura del modulo.")
	f.StringVar(&input.Start, "start", "", "Fecha inicial YYYY-MM-DD; obligatoria con orders o quotes.")
	f.StringVar(&input.End, "end", "", "Fecha final YYYY-MM-DD; obligatoria con orders o quotes.")
	f.BoolVar(&input.DryRun, "dry-run", false, "Lee y valida sin escribir nada en la base.")
	f.IntVar(&input.MaxPages, "max-pages", 100, "Maximo de paginas por endpoint y sede.")
	f.BoolVar(&asJSON, "json", false, "Imprime el resumen JSON para integraciones.")
	f.BoolVar(&noAutoLogin, "no-auto-login", false, "No intenta login HTTP si falta o falla la sesion.")
	_ = cmd.MarkFlagRequired("database")
	return cmd
}
