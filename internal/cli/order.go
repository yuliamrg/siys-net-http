package cli

import (
	"github.com/spf13/cobra"

	"github.com/yuliamrg/siys-net-http/internal/application"
	"github.com/yuliamrg/siys-net-http/internal/siysapi"
)

// newOrderCmd agrupa los comandos de órdenes.
func newOrderCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "order",
		Short: "Inspecciona, simula la creacion o aplica una revision aprobada de una orden.",
	}
	cmd.AddCommand(newOrderInspectCmd(), newOrderAnalyzeImagesCmd(), newOrderBuildVisionReviewCmd(), newOrderReviewImagesCmd())
	return cmd
}

// siysClient construye el cliente de SIYS del comando: cada lectura GET queda archivada en la
// caché local. noAutoLogin replica --no-auto-login.
func siysClient(cmd *cobra.Command, noAutoLogin bool) (*application.Runtime, *siysapi.Client, error) {
	rt, err := runtimeFor(cmd)
	if err != nil {
		return nil, nil, err
	}
	api, err := rt.API()
	if err != nil {
		return nil, nil, err
	}
	api.NoAutoLogin = noAutoLogin
	return rt, api, nil
}

// optionalString devuelve el valor de una opción de texto solo si se indicó en la línea de
// comandos (como un `undefined` de commander); una opción vacía explícita sí cuenta.
func optionalString(cmd *cobra.Command, name, value string) *string {
	if !cmd.Flags().Changed(name) {
		return nil
	}
	return &value
}
