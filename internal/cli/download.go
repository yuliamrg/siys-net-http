package cli

import (
	"github.com/spf13/cobra"

	"github.com/yuliamrg/siys-net-http/internal/application"
	"github.com/yuliamrg/siys-net-http/internal/presentation"
)

const (
	downloadShort = "Exporta módulos usando primero la caché local vigente; --refresh fuerza SIYS."
	exportShort   = "Alias compatible de download con caché local."
)

func newDownloadCmd() *cobra.Command { return newDownloadLikeCmd("download", downloadShort) }

func newExportCmd() *cobra.Command { return newDownloadLikeCmd("export", exportShort) }

// orderFlag registra una opción de texto y devuelve su lectura: nil si no se indicó.
type orderFlag struct {
	name  string
	value string
}

func newDownloadLikeCmd(use, short string) *cobra.Command {
	var (
		modules, formats, params                                       []string
		maxPages, outDir, output                                       string
		refresh, allowPartial, asJSON, noAutoLogin                     bool
		orderCode, orderType, cause, rootCause, start, end, state      orderFlag
		invoiced, customer, subsidiary, technician, createdBy, creator orderFlag
	)
	cmd := &cobra.Command{
		Use:   use,
		Short: short,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			pages, err := positiveInteger(maxPages)
			if err != nil {
				return err
			}
			flags := cmd.Flags()
			pick := func(f *orderFlag) *string {
				if !flags.Changed(f.name) {
					return nil
				}
				return &f.value
			}
			input := application.DownloadInput{
				Modules: modules, Formats: formats, Params: params, MaxPages: pages,
				OutDir: outDir, Output: output, AllowPartial: allowPartial, Refresh: refresh,
				Orders: application.OrderFlags{
					Code: pick(&orderCode), Type: pick(&orderType), Cause: pick(&cause), RootCause: pick(&rootCause),
					Start: pick(&start), End: pick(&end), State: pick(&state), Invoiced: pick(&invoiced),
					Customer: pick(&customer), Subsidiary: pick(&subsidiary), Technician: pick(&technician),
					CreatedBy: pick(&createdBy), CreatedByName: pick(&creator),
				},
			}
			catalog, err := openCatalog(cmd, noAutoLogin)
			if err != nil {
				return err
			}
			defer catalog.Close()
			options, err := catalog.BuildDownload(input)
			if err != nil {
				return err
			}
			results, err := catalog.Download(cmd.Context(), options)
			if err != nil {
				return err
			}
			if asJSON {
				return presentation.DownloadJSON(cmd.OutOrStdout(), results)
			}
			presentation.DownloadText(cmd.OutOrStdout(), results)
			return nil
		},
	}
	f := cmd.Flags()
	f.SortFlags = false
	f.StringArrayVarP(&modules, "module", "m", nil, "Modulo(s): all, orders, quotes, clients, users, sites, equipment. Se puede repetir o separar por coma.")
	f.StringArrayVarP(&formats, "format", "f", nil, "Formato(s): json, csv, xlsx. Se puede repetir o separar por coma.")
	f.StringArrayVarP(&params, "param", "p", nil, "Parametro o filtro; se puede repetir. Solo para un modulo.")
	bind := func(target *orderFlag, name, usage string) {
		target.name = name
		f.StringVar(&target.value, name, "", usage)
	}
	bind(&orderCode, "order-code", "Filtro de órdenes: número/código.")
	bind(&orderType, "order-type", "Filtro de órdenes: ID de tipo.")
	bind(&cause, "cause", "Filtro de órdenes: ID de causa.")
	bind(&rootCause, "root-cause", "Filtro de órdenes: ID de causa raíz.")
	bind(&start, "start", "Filtro de órdenes: fecha inicial.")
	bind(&end, "end", "Filtro de órdenes: fecha final.")
	bind(&state, "state", "Filtro de órdenes: Abierta, En ejecución, Finalizada, Pendiente por cotizar, Cotizada, Cerrada o Anulada.")
	bind(&invoiced, "invoiced", "Filtro de órdenes: Facturadas.")
	bind(&customer, "customer", "Filtro de órdenes: ID de cliente.")
	bind(&subsidiary, "subsidiary", "Filtro de órdenes: ID de sucursal.")
	bind(&technician, "technician", "Filtro de órdenes: ID de técnico.")
	bind(&createdBy, "created-by", "Filtro de órdenes: ID del usuario que la generó.")
	bind(&creator, "created-by-name", "Resuelve el generador desde un catálogo local users vigente.")
	f.BoolVar(&refresh, "refresh", false, "Consulta SIYS aunque haya una copia local vigente para esos filtros.")
	f.StringVar(&maxPages, "max-pages", "100", "Limite de paginas.")
	f.BoolVar(&allowPartial, "allow-partial", false, "Permite exportar explícitamente resultados potencialmente truncados por --max-pages.")
	f.StringVar(&outDir, "out-dir", "exports", "Carpeta destino.")
	f.StringVarP(&output, "output", "o", "", "Archivo de salida. Solo con un modulo y un formato.")
	f.BoolVar(&asJSON, "json", false, "Imprime resumen en JSON para integraciones.")
	f.BoolVar(&noAutoLogin, "no-auto-login", false, "No intenta login HTTP si falta o falla la sesion.")
	return cmd
}
