package cli

import (
	"io"

	"github.com/spf13/cobra"

	"github.com/yuliamrg/siys-net-http/internal/application"
	"github.com/yuliamrg/siys-net-http/internal/config"
)

// runtimeFor resuelve el contexto de ejecución del comando; con --debug los avisos internos
// (por ejemplo, un archivo de lectura que falló) van a stderr.
func runtimeFor(cmd *cobra.Command) (*application.Runtime, error) {
	var debug io.Writer
	if on, _ := cmd.Flags().GetBool("debug"); on {
		debug = cmd.ErrOrStderr()
	}
	return application.NewRuntime(config.OSEnv(), debug)
}
