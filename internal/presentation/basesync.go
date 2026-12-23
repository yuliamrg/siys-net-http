package presentation

import (
	"fmt"
	"io"

	"github.com/yuliamrg/siys-net-http/internal/application"
)

// BaseSync imprime el resumen de siys base sync: una línea por módulo, o el JSON completo.
func BaseSync(w io.Writer, result *application.BaseSyncResult, asJSON bool) error {
	if asJSON {
		return OrderedJSON(w, result)
	}
	for _, m := range result.Modules {
		if result.DryRun {
			fmt.Fprintf(w, "%s: %s, %d leidos, simulacion sin escribir, %d aviso(s)\n", m.Module, m.Status, m.Read, len(m.Warnings))
			continue
		}
		fmt.Fprintf(w, "%s: %s, %d leidos, %d escritos, %d aviso(s)\n", m.Module, m.Status, m.Read, m.Written, len(m.Warnings))
	}
	_, err := fmt.Fprintf(w, "Cobertura: %s, %d sedes, %d pendientes de vincular, %d ausentes en SIYS\n",
		result.Scope, result.Sites.Requested, len(result.Sites.Pending), len(result.Sites.Absent))
	return err
}
