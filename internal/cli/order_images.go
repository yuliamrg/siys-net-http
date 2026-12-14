package cli

import (
	"time"

	"github.com/spf13/cobra"

	"github.com/yuliamrg/siys-net-http/internal/images"
	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
	"github.com/yuliamrg/siys-net-http/internal/presentation"
)

// visionFlags son las opciones comunes a analyze-images y review-images.
type visionFlags struct {
	model               string
	guidesDir           string
	downloadConcurrency string
	analysisConcurrency string
}

func (v *visionFlags) bind(cmd *cobra.Command) {
	f := cmd.Flags()
	f.StringVar(&v.model, "model", "", "Modelo multimodal. Por defecto usa SIYS_VISION_MODEL o gpt-5.4-mini.")
	f.StringVar(&v.guidesDir, "guides-dir", "", "Carpeta de guías Markdown por tipo de equipo.")
	f.StringVar(&v.downloadConcurrency, "download-concurrency", "", "Descargas simultáneas de fotos; por defecto 6.")
	f.StringVar(&v.analysisConcurrency, "analysis-concurrency", "", "Análisis simultáneos; por defecto 2.")
}

// options arma las opciones del analizador; analyze fija si se pide análisis visual.
func (v *visionFlags) options(cmd *cobra.Command, analyze bool) (images.Options, error) {
	options := images.Options{Analyze: analyze, Model: optionalString(cmd, "model", v.model), GuidesDir: v.guidesDir}
	var err error
	if cmd.Flags().Changed("download-concurrency") {
		if options.DownloadConcurrency, err = positiveInteger(v.downloadConcurrency); err != nil {
			return options, err
		}
	}
	if cmd.Flags().Changed("analysis-concurrency") {
		if options.AnalysisConcurrency, err = positiveInteger(v.analysisConcurrency); err != nil {
			return options, err
		}
	}
	return options, nil
}

func newOrderAnalyzeImagesCmd() *cobra.Command {
	var (
		output  string
		analyze bool
		vision  visionFlags
	)
	cmd := &cobra.Command{
		Use:   "analyze-images <snapshot>",
		Short: "Descarga fotos visibles de un snapshot y prepara evidencia visual por actividad; con --analyze usa el proveedor multimodal configurado.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			options, err := vision.options(cmd, analyze)
			if err != nil {
				return err
			}
			rt, err := runtimeFor(cmd)
			if err != nil {
				return err
			}
			target, _ := images.DefaultOutputs(args[0])
			if cmd.Flags().Changed("output") {
				target = output
			}
			report, err := images.Analyzer{Env: rt.Env}.Run(cmd.Context(), args[0], target, options)
			if err != nil {
				return err
			}
			presentation.JSONObject(cmd.OutOrStdout(),
				jsvalue.E("orderCode", jsvalue.NewString(report.OrderCode)),
				jsvalue.E("evidence", jsvalue.NewNumber(float64(len(report.Evidence)))),
				jsvalue.E("analyses", jsvalue.NewNumber(float64(len(report.Analyses)))),
				jsvalue.E("output", jsvalue.NewString(target)),
			)
			return nil
		},
	}
	f := cmd.Flags()
	f.SortFlags = false
	f.StringVarP(&output, "output", "o", "", "JSON de evidencia y análisis. Por defecto se guarda en private/image-analysis/.")
	f.BoolVar(&analyze, "analyze", false, "Analiza las fotos con OPENAI_API_KEY; sin esta opción solo descarga y organiza evidencia.")
	vision.bind(cmd)
	return cmd
}

func newOrderBuildVisionReviewCmd() *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:   "build-vision-review <snapshot> <manifest>",
		Short: "Convierte hechos visuales de confianza alta en un borrador trazable; no escribe en SIYS.",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			_, target := images.DefaultOutputs(args[0])
			if cmd.Flags().Changed("output") {
				target = output
			}
			result, err := images.BuildVisionReview(args[0], args[1], target, time.Now())
			if err != nil {
				return err
			}
			presentation.JSONObject(cmd.OutOrStdout(),
				jsvalue.E("orderCode", jsvalue.NewString(result.OrderCode)),
				jsvalue.E("proposals", jsvalue.NewNumber(float64(result.Proposals))),
				jsvalue.E("manual", jsvalue.NewNumber(float64(result.Manual))),
				jsvalue.E("output", jsvalue.NewString(target)),
			)
			return nil
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", "", "JSON draft de revisión; por defecto en private/image-analysis/.")
	return cmd
}

func newOrderReviewImagesCmd() *cobra.Command {
	var (
		output, analysisOutput string
		vision                 visionFlags
	)
	cmd := &cobra.Command{
		Use:   "review-images <snapshot>",
		Short: "Descarga y analiza las fotos visibles con el proveedor multimodal configurado y genera un borrador visual; no escribe en SIYS.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			options, err := vision.options(cmd, true)
			if err != nil {
				return err
			}
			rt, err := runtimeFor(cmd)
			if err != nil {
				return err
			}
			manifest, draft := images.DefaultOutputs(args[0])
			if cmd.Flags().Changed("analysis-output") {
				manifest = analysisOutput
			}
			if cmd.Flags().Changed("output") {
				draft = output
			}
			report, err := images.Analyzer{Env: rt.Env}.Run(cmd.Context(), args[0], manifest, options)
			if err != nil {
				return err
			}
			result, err := images.BuildVisionReview(args[0], manifest, draft, time.Now())
			if err != nil {
				return err
			}
			presentation.JSONObject(cmd.OutOrStdout(),
				jsvalue.E("orderCode", jsvalue.NewString(report.OrderCode)),
				jsvalue.E("evidence", jsvalue.NewNumber(float64(len(report.Evidence)))),
				jsvalue.E("analyses", jsvalue.NewNumber(float64(len(report.Analyses)))),
				jsvalue.E("analysisOutput", jsvalue.NewString(manifest)),
				jsvalue.E("proposals", jsvalue.NewNumber(float64(result.Proposals))),
				jsvalue.E("manual", jsvalue.NewNumber(float64(result.Manual))),
				jsvalue.E("output", jsvalue.NewString(draft)),
			)
			return nil
		},
	}
	f := cmd.Flags()
	f.SortFlags = false
	f.StringVarP(&output, "output", "o", "", "JSON draft visual de salida. Por defecto se guarda en private/image-analysis/.")
	f.StringVar(&analysisOutput, "analysis-output", "", "JSON de evidencia visual y análisis. Por defecto se guarda en private/image-analysis/.")
	vision.bind(cmd)
	return cmd
}
