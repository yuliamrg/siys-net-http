package cli

import (
	"github.com/spf13/cobra"

	"github.com/yuliamrg/siys-net-http/internal/application"
	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/presentation"
)

// openCatalog abre el catálogo local del runtime del comando.
func openCatalog(cmd *cobra.Command, noAutoLogin bool) (*application.Catalog, error) {
	rt, err := runtimeFor(cmd)
	if err != nil {
		return nil, err
	}
	return rt.OpenCatalog(noAutoLogin)
}

func newCacheCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "cache",
		Short: "Consulta y actualiza el catálogo local SQLite de datos ya descargados.",
	}
	cmd.AddCommand(newCacheStatusCmd(), newCacheRefreshCmd(), newCacheSearchCmd(), newCacheReadCmd(), newCacheResolveCmd())
	return cmd
}

func newCacheStatusCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Muestra la antigüedad, cobertura y ubicación de la caché local.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cat, err := openCatalog(cmd, false)
			if err != nil {
				return err
			}
			defer cat.Close()
			status, err := cat.Status()
			if err != nil {
				return err
			}
			if asJSON {
				return presentation.StatusJSON(cmd.OutOrStdout(), cat.Profile, status)
			}
			presentation.StatusText(cmd.OutOrStdout(), cat.Profile, status)
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Imprime el resultado como JSON.")
	return cmd
}

func newCacheRefreshCmd() *cobra.Command {
	var modules []string
	var maxPages string
	var allowPartial, noAutoLogin, asJSON bool
	cmd := &cobra.Command{
		Use:   "refresh",
		Short: "Descarga y guarda en SQLite uno o todos los módulos, sin crear exportaciones.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			pages, err := positiveInteger(maxPages)
			if err != nil {
				return err
			}
			selected, err := application.ParseModules(modules)
			if err != nil {
				return err
			}
			cat, err := openCatalog(cmd, noAutoLogin)
			if err != nil {
				return err
			}
			defer cat.Close()
			results, err := cat.Refresh(cmd.Context(), selected, pages, allowPartial)
			if err != nil {
				return err
			}
			if asJSON {
				return presentation.RefreshJSON(cmd.OutOrStdout(), results)
			}
			presentation.RefreshText(cmd.OutOrStdout(), results)
			return nil
		},
	}
	f := cmd.Flags()
	f.SortFlags = false
	f.StringArrayVarP(&modules, "module", "m", nil, "Módulos: all, orders, quotes, clients, users, sites, equipment. Se puede repetir o separar por coma.")
	f.StringVar(&maxPages, "max-pages", "100", "Limite de paginas por endpoint.")
	f.BoolVar(&allowPartial, "allow-partial", false, "Guarda el resultado incompleto como parcial; no se reutilizara para descargas cache-first.")
	f.BoolVar(&noAutoLogin, "no-auto-login", false, "No intenta login HTTP si falta o falla la sesion.")
	f.BoolVar(&asJSON, "json", false, "Imprime el resumen en JSON.")
	return cmd
}

func newCacheSearchCmd() *cobra.Command {
	var text, id, limit string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "search <module>",
		Short: "Busca sin red en los registros que ya se guardaron localmente.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			limitN, err := positiveInteger(limit)
			if err != nil {
				return err
			}
			flags := cmd.Flags()
			hasText, hasID := flags.Changed("text") && text != "", flags.Changed("id") && id != ""
			if args[0] == "reads" {
				if !hasText || hasID {
					return clierr.New(clierr.Internal, "internal_error", "Para buscar lecturas usa: siys cache search reads --text <texto>.")
				}
				cat, err := openCatalog(cmd, false)
				if err != nil {
					return err
				}
				defer cat.Close()
				reads, err := cat.SearchReads(text, limitN)
				if err != nil {
					return err
				}
				if asJSON {
					return presentation.ReadsJSON(cmd.OutOrStdout(), reads)
				}
				presentation.ReadsText(cmd.OutOrStdout(), reads)
				return nil
			}
			module, err := application.ParseModuleArg(args[0])
			if err != nil {
				return err
			}
			cat, err := openCatalog(cmd, false)
			if err != nil {
				return err
			}
			defer cat.Close()
			matches, err := cat.Search(module, text, id, limitN)
			if err != nil {
				return err
			}
			if asJSON {
				return presentation.SearchJSON(cmd.OutOrStdout(), string(module), matches)
			}
			presentation.SearchText(cmd.OutOrStdout(), string(module), matches)
			return nil
		},
	}
	f := cmd.Flags()
	f.SortFlags = false
	f.StringVar(&text, "text", "", "Busca texto en los campos de los registros.")
	f.StringVar(&id, "id", "", "Busca el ID exacto del registro.")
	f.StringVar(&limit, "limit", "20", "Máximo de resultados (1-100).")
	f.BoolVar(&asJSON, "json", false, "Imprime los candidatos como JSON.")
	return cmd
}

func newCacheReadCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "read <snapshot-id>",
		Short: "Imprime una respuesta GET JSON archivada por su ID de snapshot; no consulta SIYS.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := positiveInteger(args[0])
			if err != nil {
				return err
			}
			cat, err := openCatalog(cmd, false)
			if err != nil {
				return err
			}
			defer cat.Close()
			read, err := cat.ReadArchived(int64(id), args[0])
			if err != nil {
				return err
			}
			return presentation.ArchivedReadJSON(cmd.OutOrStdout(), read)
		},
	}
}

func newCacheResolveCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "resolve <module> <name>",
		Short: "Resuelve un nombre a un único ID desde un catálogo completo y vigente.",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			module, err := application.ParseModuleArg(args[0])
			if err != nil {
				return err
			}
			cat, err := openCatalog(cmd, false)
			if err != nil {
				return err
			}
			defer cat.Close()
			match, err := cat.Resolve(module, args[1])
			if err != nil {
				return err
			}
			if asJSON {
				return presentation.ResolveJSON(cmd.OutOrStdout(), string(module), args[1], match)
			}
			presentation.ResolveText(cmd.OutOrStdout(), match)
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Imprime el resultado como JSON.")
	return cmd
}
