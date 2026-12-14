package presentation

import (
	"fmt"
	"io"

	"github.com/yuliamrg/siys-net-http/internal/application"
	"github.com/yuliamrg/siys-net-http/internal/security"
)

// OrderCreateJSON imprime el resumen de `order create` con el orden de campos de TypeScript.
func OrderCreateJSON(w io.Writer, summary application.OrderCreateSummary) error {
	data, err := security.RedactedJSON(summary)
	if err != nil {
		return err
	}
	_, err = w.Write(data)
	return err
}

// OrderCreateText imprime la línea de resumen de `order create`.
func OrderCreateText(w io.Writer, summary application.OrderCreateSummary) {
	kind := "Creacion enviada"
	if summary.DryRun {
		kind = "Simulacion"
	}
	state := "bloqueada"
	if summary.Ready {
		state = "lista"
	}
	fmt.Fprintf(w, "%s: %s, %d equipos, %d tecnicos, %d horarios, %d escritura(s) en SIYS. Archivo: %s\n",
		kind, state, summary.Equipments, summary.Technicians, summary.Schedules, summary.SiysWritesAttempted, summary.Output)
}
