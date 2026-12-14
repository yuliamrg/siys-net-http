package cli

import (
	"strings"

	"github.com/spf13/cobra"

	"github.com/yuliamrg/siys-net-http/internal/application"
	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/presentation"
)

// registerMobile cuelga `mobile complete-activity` del grupo `mobile`.
func registerMobile(root *cobra.Command) {
	ensureGroup(root, "mobile", "Operaciones de la API móvil de SIYS (solo HTTP).").AddCommand(newMobileCompleteActivityCmd())
}

func parseReply(value string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "true":
		return true, nil
	case "false":
		return false, nil
	}
	return false, clierr.New(clierr.Usage, "invalid_input", "--reply debe ser true (Ok) o false (No ejecutado).")
}

func newMobileCompleteActivityCmd() *cobra.Command {
	var (
		f                                  writeFlags
		maintenance, task, activity, reply string
		allowHTTP                          bool
	)
	cmd := &cobra.Command{
		Use:   "complete-activity --maintenance <id> [--task <id>] --activity <id> --reply true|false",
		Short: "Registra la respuesta Ok/No ejecutado de una actividad por la API móvil (simula salvo --confirm).",
		Long: "Replica la app móvil de técnicos: inicia sesión en la API móvil, relee el mantenimiento, envía el\n" +
			"mantenimiento completo a POST maintenance/subir-progreso con la respuesta agregada al historial de\n" +
			"la actividad (una sola vez, sin reintento) y relee para verificar la última respuesta.\n\n" +
			"Requiere SIYS_MOBILE_API_URL y SIYS_MOBILE_EMAIL/SIYS_MOBILE_PASSWORD (o SIYS_EMAIL/SIYS_PASSWORD).\n" +
			"La API móvil solo existe por HTTP: con http:// falla salvo --allow-http, que imprime un aviso porque\n" +
			"las credenciales viajan sin cifrar.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			value, err := parseReply(reply)
			if err != nil {
				return err
			}
			rt, err := runtimeFor(cmd)
			if err != nil {
				return err
			}
			res, err := rt.MobileCompleteActivity(cmd.Context(), application.MobileCompleteInput{
				MaintenanceID: maintenance, TaskID: task, ActivityID: activity, Reply: value,
				AllowHTTP: allowHTTP, WriteOptions: f.options(),
			}, cmd.ErrOrStderr())
			if res.Operation != "" {
				if f.asJSON {
					if jsonErr := presentation.JSON(cmd.OutOrStdout(), res); jsonErr != nil && err == nil {
						return jsonErr
					}
				} else {
					presentation.MutationResult(cmd.OutOrStdout(), res)
				}
			}
			return err
		},
	}
	f.bind(cmd)
	flags := cmd.Flags()
	flags.StringVar(&maintenance, "maintenance", "", "ID del mantenimiento.")
	flags.StringVar(&task, "task", "", "ID de la tarea (opcional; debe ser la de la actividad).")
	flags.StringVar(&activity, "activity", "", "ID de la actividad.")
	flags.StringVar(&reply, "reply", "", "true = Ok, false = No ejecutado.")
	flags.BoolVar(&allowHTTP, "allow-http", false, "Acepta la API móvil por HTTP sin cifrar (las credenciales viajan en claro).")
	_ = cmd.MarkFlagRequired("maintenance")
	_ = cmd.MarkFlagRequired("activity")
	_ = cmd.MarkFlagRequired("reply")
	return cmd
}
