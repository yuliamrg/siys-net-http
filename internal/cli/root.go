// Package cli define los comandos Cobra. Solo parsea flags, invoca casos de uso
// y presenta resultados; no contiene reglas de negocio.
package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"

	"github.com/spf13/cobra"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/version"
)

// newRoot construye el árbol de comandos. Cada grupo portado se registra aquí.
func newRoot(stdout, stderr io.Writer) *cobra.Command {
	root := &cobra.Command{
		Use:           "siys",
		Short:         "CLI para descargar y gestionar datos de SIYS por HTTP directo.",
		Version:       version.Version,
		SilenceErrors: true,
		SilenceUsage:  true,
	}
	root.SetOut(stdout)
	root.SetErr(stderr)
	root.SetVersionTemplate("{{.Version}}\n")
	root.PersistentFlags().Bool("debug", false, "Muestra detalles internos de errores en stderr.")
	root.AddCommand(newLoginCmd(), newDownloadCmd(), newExportCmd(), newCacheCmd(), newEquipmentCmd(), newOrderCmd(), newQuoteCmd(), newBaseCmd())
	// order create se cuelga del grupo «order» ya registrado (ensureGroup lo busca antes de crear).
	registerOrderCreate(root)
	registerOrderApplyReview(root)
	registerMobile(root)
	return root
}

// Execute corre la CLI y devuelve el código de salida. Con --json, el error va
// a stderr como JSON con la misma forma que la versión TypeScript.
func Execute(args []string, stdout, stderr io.Writer) int {
	root := newRoot(stdout, stderr)
	root.SetArgs(args)
	err := root.Execute()
	if err == nil {
		return 0
	}
	var typed *clierr.Error
	if !errors.As(err, &typed) {
		// Los errores no tipados que llegan aquí son de Cobra: flags o comandos inválidos.
		typed = clierr.New(clierr.Usage, "invalid_usage", err.Error())
	}
	if slices.Contains(args, "--json") {
		// JSON.stringify no escapa <, > ni & (los mensajes citan opciones como «--contract <file>»).
		var raw bytes.Buffer
		encoder := json.NewEncoder(&raw)
		encoder.SetEscapeHTML(false)
		_ = encoder.Encode(typed.ToPayload())
		fmt.Fprint(stderr, raw.String())
	} else {
		fmt.Fprintf(stderr, "Error: %s\n", typed.Message)
	}
	return typed.ExitCode()
}
