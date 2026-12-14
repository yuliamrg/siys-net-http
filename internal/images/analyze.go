package images

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/catalog"
	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/jsonfile"
	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
	"github.com/yuliamrg/siys-net-http/internal/pool"
)

const (
	defaultDownloadConcurrency = 6
	defaultAnalysisConcurrency = 2
)

// Analyzer prepara la evidencia visual de un snapshot y, si se pide, la analiza.
type Analyzer struct {
	Env func(string) string // OPENAI_API_KEY y SIYS_VISION_MODEL
	Now func() time.Time
}

// Options son los parámetros de Analyze; el cero de cada campo es el valor por defecto.
type Options struct {
	Analyze             bool
	Model               *string // nil: SIYS_VISION_MODEL o el modelo por defecto
	GuidesDir           string  // vacío: ./guides/hvac-ejemplos
	DownloadConcurrency int
	AnalysisConcurrency int
}

// Analysis es el estado del análisis de una actividad.
type Analysis struct {
	ActivityID string
	Status     string // "pending", "analyzed" o "failed"
	Result     *jsvalue.Value
	Error      string
}

func (a Analysis) value() *jsvalue.Value {
	entries := []jsvalue.Entry{jsvalue.E("activityId", jsvalue.NewString(a.ActivityID)), jsvalue.E("status", jsvalue.NewString(a.Status))}
	switch a.Status {
	case "analyzed":
		entries = append(entries, jsvalue.E("result", a.Result))
	case "failed":
		entries = append(entries, jsvalue.E("error", jsvalue.NewString(a.Error)))
	}
	return jsvalue.Build(entries...)
}

// Report es el manifiesto de evidencia (ImageAnalysisReport, esquema 1.0).
type Report struct {
	OrderCode string
	Evidence  []Evidence
	Analyses  []Analysis
}

func (r Report) value(snapshotPath string, now time.Time) *jsvalue.Value {
	evidence := make([]*jsvalue.Value, len(r.Evidence))
	for i, item := range r.Evidence {
		evidence[i] = item.value()
	}
	analyses := make([]*jsvalue.Value, len(r.Analyses))
	for i, item := range r.Analyses {
		analyses[i] = item.value()
	}
	return jsvalue.Build(
		jsvalue.E("schemaVersion", jsvalue.NewString("1.0")),
		jsvalue.E("orderCode", jsvalue.NewString(r.OrderCode)),
		jsvalue.E("generatedAt", jsvalue.NewString(catalog.FormatISO(now))),
		jsvalue.E("sourceSnapshot", jsvalue.NewString(snapshotPath)),
		jsvalue.E("evidence", jsvalue.NewArray(evidence...)),
		jsvalue.E("analyses", jsvalue.NewArray(analyses...)),
	)
}

func (a Analyzer) env(name string) string {
	if a.Env == nil {
		return os.Getenv(name)
	}
	return a.Env(name)
}

func (a Analyzer) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

// Run replica analyzeImages: descarga las fotos visibles del snapshot, calcula su SHA-256,
// opcionalmente las analiza por actividad y escribe el manifiesto en outputPath.
func (a Analyzer) Run(ctx context.Context, snapshotPath, outputPath string, options Options) (*Report, error) {
	snapshot, err := jsonfile.Read(snapshotPath, "El snapshot")
	if err != nil {
		return nil, err
	}
	snapshot = rec(snapshot)
	orderCode := text(snapshot.Get("code"))
	if orderCode == "" {
		return nil, clierr.FromMessage("El snapshot no tiene código de orden.")
	}
	planned := planEvidence(snapshot, filepath.Join(filepath.Dir(outputPath), "images"))
	apiKey := a.env("OPENAI_API_KEY")
	if options.Analyze && len(planned) > 0 && apiKey == "" {
		return nil, clierr.FromMessage("Falta OPENAI_API_KEY. Configure la clave antes de solicitar análisis visual; no se generó una revisión textual sin fotos.")
	}
	downloads := orDefault(options.DownloadConcurrency, defaultDownloadConcurrency)
	evidence, err := pool.Map(planned, downloads, func(item Evidence) (Evidence, error) {
		hash, err := download(ctx, item.ImageURL, item.LocalFile)
		item.SHA256 = hash
		return item, err
	})
	if err != nil {
		return nil, err
	}
	generatedAt := a.now()
	report := &Report{OrderCode: orderCode, Evidence: evidence}
	report.Analyses, err = a.analyzeActivities(ctx, evidence, options, apiKey)
	if err != nil {
		return nil, err
	}
	if err := jsonfile.Write(outputPath, report.value(snapshotPath, generatedAt)); err != nil {
		return nil, err
	}
	return report, nil
}

func orDefault(value, fallback int) int {
	if value > 0 {
		return value
	}
	return fallback
}

// analyzeActivities agrupa las fotos por actividad (en orden de aparición) y analiza cada
// grupo. El fallo de una actividad queda registrado en su entrada y no detiene a las demás.
func (a Analyzer) analyzeActivities(ctx context.Context, evidence []Evidence, options Options, apiKey string) ([]Analysis, error) {
	var order []string
	groups := map[string][]Evidence{}
	for _, item := range evidence {
		if _, seen := groups[item.ActivityID]; !seen {
			order = append(order, item.ActivityID)
		}
		groups[item.ActivityID] = append(groups[item.ActivityID], item)
	}
	limit := 1
	if options.Analyze {
		limit = orDefault(options.AnalysisConcurrency, defaultAnalysisConcurrency)
	}
	model := a.model(options)
	guides := options.GuidesDir
	if guides == "" {
		cwd, _ := os.Getwd()
		guides = filepath.Join(cwd, "guides", "hvac-ejemplos")
	}
	return pool.Map(order, limit, func(activityID string) (Analysis, error) {
		if !options.Analyze {
			return Analysis{ActivityID: activityID, Status: "pending"}, nil
		}
		images := groups[activityID]
		guide := readGuide(guides, images[0])
		result, err := analyze(ctx, distinctByHash(images), guide, model, apiKey)
		if err != nil {
			return Analysis{ActivityID: activityID, Status: "failed", Error: clierr.As(err).Message}, nil
		}
		return Analysis{ActivityID: activityID, Status: "analyzed", Result: result}, nil
	})
}

func (a Analyzer) model(options Options) string {
	if options.Model != nil {
		return *options.Model
	}
	if model := a.env("SIYS_VISION_MODEL"); model != "" {
		return model
	}
	return defaultModel
}
