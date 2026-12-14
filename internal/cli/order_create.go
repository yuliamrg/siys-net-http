package cli

import (
	"time"

	"github.com/spf13/cobra"

	"github.com/yuliamrg/siys-net-http/internal/application"
	"github.com/yuliamrg/siys-net-http/internal/presentation"
)

const orderGroupShort = "Inspecciona, simula la creacion o aplica una revision aprobada de una orden."

// ensureGroup devuelve el comando de grupo con ese nombre, creándolo si no existe. Así
// `order` lo comparten varios archivos de comandos sin depender del orden de registro.
func ensureGroup(root *cobra.Command, name, short string) *cobra.Command {
	for _, child := range root.Commands() {
		if child.Name() == name {
			return child
		}
	}
	group := &cobra.Command{Use: name, Short: short}
	root.AddCommand(group)
	return group
}

// registerOrderCreate cuelga `order create` del grupo `order`.
func registerOrderCreate(root *cobra.Command) {
	ensureGroup(root, "order", orderGroupShort).AddCommand(newOrderCreateCmd())
}

func newOrderCreateCmd() *cobra.Command {
	var (
		confirm, asJSON, noAutoLogin             bool
		contract, timeoutMs, auditOutput, output string
		outDir                                   string
	)
	cmd := &cobra.Command{
		Use:   "create <file>",
		Short: "Valida y simula una orden manual; solo escribe con aprobación, contrato y --confirm.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			timeout, err := positiveInteger(timeoutMs)
			if err != nil {
				return err
			}
			rt, err := runtimeFor(cmd)
			if err != nil {
				return err
			}
			summary, err := rt.OrderCreate(cmd.Context(), application.OrderCreateInput{
				File: args[0], Confirm: confirm, Contract: contract, Timeout: time.Duration(timeout) * time.Millisecond,
				AuditOutput: auditOutput, Output: output, OutDir: outDir, NoAutoLogin: noAutoLogin,
			})
			if err != nil {
				return err
			}
			if asJSON {
				return presentation.OrderCreateJSON(cmd.OutOrStdout(), summary)
			}
			presentation.OrderCreateText(cmd.OutOrStdout(), summary)
			return nil
		},
	}
	f := cmd.Flags()
	f.SortFlags = false
	f.BoolVar(&confirm, "confirm", false, "Autoriza un único POST después de repetir toda la prevalidación.")
	f.StringVar(&contract, "contract", "", "Contrato privado que debe autorizar exactamente POST /order.")
	f.StringVar(&timeoutMs, "timeout-ms", "15000", "Tiempo máximo del POST; nunca se reintenta.")
	f.StringVar(&auditOutput, "audit-output", "", "Archivo JSON de auditoría para una ejecución confirmada.")
	f.StringVarP(&output, "output", "o", "", "Archivo JSON con el resultado completo de la simulacion.")
	f.StringVar(&outDir, "out-dir", "exports", "Carpeta destino cuando no se usa --output.")
	f.BoolVar(&asJSON, "json", false, "Imprime el resumen de la simulacion en JSON.")
	f.BoolVar(&noAutoLogin, "no-auto-login", false, "No intenta login HTTP si falta o falla la sesion.")
	return cmd
}
