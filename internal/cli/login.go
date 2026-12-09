package cli

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/yuliamrg/siys-net-http/internal/application"
	"github.com/yuliamrg/siys-net-http/internal/presentation"
)

func newLoginCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "login",
		Short: "Autentica por HTTP directo con SIYS_EMAIL y SIYS_PASSWORD y guarda la sesión local.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			rt, err := runtimeFor(cmd)
			if err != nil {
				return err
			}
			result, err := application.Login(cmd.Context(), rt)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if asJSON {
				var expires *string
				if result.ExpiresAt != nil {
					s := result.ExpiresAt.Format(time.RFC3339)
					expires = &s
				}
				return presentation.JSON(out, struct {
					OK          bool    `json:"ok"`
					ExpiresAt   *string `json:"expiresAt"`
					SessionPath string  `json:"sessionPath"`
				}{true, expires, result.SessionPath})
			}
			fmt.Fprintln(out, "Login HTTP directo completado.")
			fmt.Fprintf(out, "Sesión guardada en %s\n", result.SessionPath)
			fmt.Fprintf(out, "Emitido: %s\n", timeOr(result.IssuedAt, "no informado por el token"))
			fmt.Fprintf(out, "Vencimiento declarado: %s\n", timeOr(result.ExpiresAt, "no informado; la CLI reutilizará la sesión guardada"))
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Imprime el resultado como JSON.")
	return cmd
}

func timeOr(t *time.Time, fallback string) string {
	if t == nil {
		return fallback
	}
	return t.Format(time.RFC3339)
}
