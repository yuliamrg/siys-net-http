package presentation

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/yuliamrg/siys-net-http/internal/mutation"
	"github.com/yuliamrg/siys-net-http/internal/security"
)

var statusLabels = map[string]string{
	mutation.StatusPlanned:        "SE HARÍA",
	mutation.StatusAlreadyApplied: "YA APLICADO",
	mutation.StatusAlreadyExists:  "YA EXISTE",
	mutation.StatusCompleted:      "COMPLETADO",
	mutation.StatusFailed:         "FALLÓ",
	mutation.StatusAmbiguous:      "AMBIGUO",
	mutation.StatusNotAttempted:   "NO SE INTENTÓ",
	mutation.StatusBlocked:        "BLOQUEADO",
}

// MutationResult escribe el plan o el resultado de una escritura de forma legible. Todo
// pasa por la redacción de secretos.
func MutationResult(w io.Writer, res mutation.Result) {
	safe := func(v any) string {
		out := security.Redact(v)
		return fmt.Sprint(out)
	}
	switch {
	case res.Status == mutation.StatusBlocked:
		fmt.Fprintf(w, "%s bloqueada: no se escribió nada.\n", res.Operation)
	case res.Mode == mutation.ModeSimulation:
		fmt.Fprintf(w, "Simulación de %s: no se escribió nada.\n", res.Operation)
	default:
		fmt.Fprintf(w, "Escritura confirmada de %s: %s.\n", res.Operation, statusLabels[res.Status])
	}
	for _, item := range res.Items {
		fmt.Fprintf(w, "\n[%s] %s\n", statusLabels[item.Status], item.Label)
		for _, c := range item.Changes {
			fmt.Fprintf(w, "    %s: %s -> %s\n", c.Field, shown(c.Before, safe), shown(c.After, safe))
		}
		for _, n := range item.Notes {
			fmt.Fprintf(w, "    nota: %s\n", n)
		}
		if id, ok := item.Details["_id"]; ok && (item.Status == mutation.StatusCompleted || item.Status == mutation.StatusAlreadyExists) {
			fmt.Fprintf(w, "    _id: %s\n", safe(id))
		}
		if created, ok := item.Details["created"].([]any); ok {
			for _, c := range created {
				if m, ok := c.(map[string]any); ok {
					fmt.Fprintf(w, "    creado: %v (%v)\n", m["name"], m["_id"])
				}
			}
		}
		if item.Write != nil && item.Write.HTTP != 0 {
			fmt.Fprintf(w, "    escritura: %s /%s -> HTTP %d\n", item.Write.Method, item.Write.Path, item.Write.HTTP)
		}
		if v := item.Verification; v != nil {
			line := string(v.Verdict)
			if v.Reason != "" {
				line += ": " + v.Reason
			}
			fmt.Fprintf(w, "    verificación: %s\n", line)
		}
		if item.Reconciled {
			fmt.Fprintln(w, "    reconciliado por relectura tras una escritura ambigua")
		}
		if item.Error != nil {
			fmt.Fprintf(w, "    error: [%s] %s\n", item.Error.Code, item.Error.Message)
		}
	}
	for _, n := range res.Notices {
		fmt.Fprintf(w, "\nAviso: %s\n", n)
	}
	if res.Mode == mutation.ModeSimulation {
		fmt.Fprintln(w, "\nAgrega --confirm para escribir en SIYS.")
	} else if res.Status == mutation.StatusBlocked {
		fmt.Fprintln(w, "\nCompleta las confirmaciones indicadas y repite el comando.")
	} else if wrote(res) && strings.HasPrefix(res.Operation, "equipment") {
		fmt.Fprintln(w, "\nBase Operativa queda desactualizada hasta su siguiente refresco (siys download --refresh).")
	}
	if res.AuditPath != "" {
		fmt.Fprintf(w, "Auditoría: %s\n", res.AuditPath)
	}
}

func wrote(res mutation.Result) bool {
	for _, item := range res.Items {
		if item.Status == mutation.StatusCompleted {
			return true
		}
	}
	return false
}

func shown(v any, safe func(any) string) string {
	switch x := v.(type) {
	case nil:
		return "(vacío)"
	case string:
		if x == "" {
			return "(vacío)"
		}
	case []any, map[string]any:
		if redacted, err := security.RedactJSON(x); err == nil {
			var b strings.Builder
			enc := json.NewEncoder(&b)
			enc.SetEscapeHTML(false)
			if enc.Encode(redacted) == nil {
				v = strings.TrimSpace(b.String())
			}
		}
	}
	text := strings.Join(strings.Fields(safe(v)), " ")
	if len([]rune(text)) > 120 {
		text = string([]rune(text)[:119]) + "…"
	}
	return text
}
