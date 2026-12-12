package cli

import (
	"github.com/spf13/cobra"

	"github.com/yuliamrg/siys-net-http/internal/application"
	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/presentation"
)

func newEquipmentCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "equipment",
		Short: "Consulta y modifica equipos de SIYS (las escrituras simulan salvo --confirm).",
	}
	cmd.AddCommand(newEquipmentListCmd(), newEquipmentShowCmd(), newEquipmentHistoryCmd(), newEquipmentTypesCmd())
	cmd.AddCommand(newEquipmentWriteCmds()...)
	return cmd
}

// equipmentService arma el servicio con el cliente de SIYS del runtime.
func equipmentService(cmd *cobra.Command) (application.EquipmentService, error) {
	rt, err := runtimeFor(cmd)
	if err != nil {
		return application.EquipmentService{}, err
	}
	api, err := rt.API()
	if err != nil {
		return application.EquipmentService{}, err
	}
	return application.EquipmentService{API: api}, nil
}

func idArg(cmd *cobra.Command, args []string) error {
	if len(args) != 1 {
		return clierr.New(clierr.Usage, "equipment.id.required", "Indica el ID del equipo (24 caracteres hexadecimales).")
	}
	return nil
}

func newEquipmentListCmd() *cobra.Command {
	var customer, subsidiary string
	var active, asJSON bool
	cmd := &cobra.Command{
		Use:   "list (--customer <id> | --subsidiary <id>)",
		Short: "Lista los equipos de un cliente o de una sede.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			svc, err := equipmentService(cmd)
			if err != nil {
				return err
			}
			items, err := svc.List(cmd.Context(), application.ListQuery{Customer: customer, Subsidiary: subsidiary, Active: active})
			if err != nil {
				return err
			}
			if asJSON {
				return presentation.JSON(cmd.OutOrStdout(), items)
			}
			presentation.EquipmentList(cmd.OutOrStdout(), items)
			return nil
		},
	}
	cmd.Flags().StringVar(&customer, "customer", "", "ID del cliente.")
	cmd.Flags().StringVar(&subsidiary, "subsidiary", "", "ID de la sede.")
	cmd.Flags().BoolVar(&active, "active", false, "Solo equipos activos (excluye los dados de baja).")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Imprime el resultado como JSON.")
	return cmd
}

func newEquipmentShowCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "show <id>",
		Short: "Muestra la ficha técnica de un equipo con sus archivos.",
		Args:  idArg,
		RunE: func(cmd *cobra.Command, args []string) error {
			svc, err := equipmentService(cmd)
			if err != nil {
				return err
			}
			detail, err := svc.Show(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			if asJSON {
				return presentation.JSON(cmd.OutOrStdout(), map[string]any{"equipment": detail.Equipment, "files": detail.Files})
			}
			presentation.EquipmentDetail(cmd.OutOrStdout(), detail)
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Imprime el resultado como JSON.")
	return cmd
}

func newEquipmentHistoryCmd() *cobra.Command {
	var start, end string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "history <id>",
		Short: "Lista los mantenimientos de un equipo (por defecto, el último año).",
		Args:  idArg,
		RunE: func(cmd *cobra.Command, args []string) error {
			svc, err := equipmentService(cmd)
			if err != nil {
				return err
			}
			items, err := svc.History(cmd.Context(), args[0], start, end)
			if err != nil {
				return err
			}
			if asJSON {
				return presentation.JSON(cmd.OutOrStdout(), items)
			}
			presentation.EquipmentHistory(cmd.OutOrStdout(), items)
			return nil
		},
	}
	cmd.Flags().StringVar(&start, "start", "", "Fecha inicial YYYY-MM-DD (por defecto, un año antes de --end).")
	cmd.Flags().StringVar(&end, "end", "", "Fecha final YYYY-MM-DD (por defecto, hoy).")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Imprime el resultado como JSON.")
	return cmd
}

func newEquipmentTypesCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "types",
		Short: "Muestra tipos y subtipos, refrigerantes y controles de equipos.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			svc, err := equipmentService(cmd)
			if err != nil {
				return err
			}
			types, err := svc.Types(cmd.Context())
			if err != nil {
				return err
			}
			if asJSON {
				return presentation.JSON(cmd.OutOrStdout(), map[string]any{
					"types":        types.Types,
					"refrigerants": types.Refrigerants,
					"controls":     types.Controls,
				})
			}
			presentation.EquipmentTypes(cmd.OutOrStdout(), types)
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Imprime el resultado como JSON.")
	return cmd
}
