package images

import (
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/catalog"
	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/jsonfile"
	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

// ReviewResult resume el borrador generado.
type ReviewResult struct {
	OrderCode string
	Proposals int
	Manual    int
}

// genericReply reconoce las descripciones vacías de contenido técnico («Mantenimiento
// preventivo», «Llamado»...), las únicas que se enriquecen con hechos visibles.
var genericReply = regexp.MustCompile(`(?i)^(llamado|emergencia|atendido|realizado|mantenimiento|preventivo|actividad|revision)(\s+(preventivo|realizado|general))*\.?$`)

// visualFacts son los hechos visibles de una actividad según el manifiesto.
type visualFacts struct {
	facts       []string
	description string
	confidence  string
	evidence    []string
}

// BuildVisionReview replica buildVisionReview: convierte hechos visibles de confianza alta en
// un borrador de revisión trazable. Solo propone para descripciones vacías o genéricas; nunca
// escribe en SIYS.
func BuildVisionReview(snapshotPath, manifestPath, outputPath string, now time.Time) (*ReviewResult, error) {
	snapshotValue, err := jsonfile.Read(snapshotPath, "El snapshot")
	if err != nil {
		return nil, err
	}
	manifestValue, err := jsonfile.Read(manifestPath, "El manifiesto visual")
	if err != nil {
		return nil, err
	}
	snapshot, manifest := rec(snapshotValue), rec(manifestValue)
	orderCode := text(snapshot.Get("code"))
	if orderCode == "" || text(manifest.Get("orderCode")) != orderCode {
		return nil, clierr.FromMessage("El snapshot y el manifiesto visual no pertenecen a la misma orden.")
	}
	visual := collectFacts(manifest)

	result := &ReviewResult{OrderCode: orderCode}
	var reviews []*jsvalue.Value
	for _, maintenance := range entries(snapshot.Get("maintenances")) {
		review := reviewMaintenance(maintenance, visual, result)
		if review != nil {
			reviews = append(reviews, review)
		}
	}
	order := rec(snapshot.Get("order"))
	orderID := text(order.Get("_id"))
	if orderID == "" {
		orderID = text(rec(snapshot.Get("source")).Get("orderId"))
	}
	snapshotAbs, manifestAbs := absolute(snapshotPath), absolute(manifestPath)
	draft := jsvalue.Build(
		jsvalue.E("schemaVersion", jsvalue.NewString("1.0")),
		jsvalue.E("status", jsvalue.NewString("draft")),
		jsvalue.E("generatedAt", jsvalue.NewString(catalog.FormatISO(now))),
		jsvalue.E("order", jsvalue.Build(
			jsvalue.E("id", jsvalue.NewString(orderID)),
			jsvalue.E("code", jsvalue.NewString(orderCode)),
			jsvalue.E("serviceType", jsvalue.NewString(text(rec(order.Get("type")).Get("name")))),
			jsvalue.E("sourceSnapshot", jsvalue.NewString(snapshotAbs)),
		)),
		jsvalue.E("source", jsvalue.Build(jsvalue.E("visionManifest", jsvalue.NewString(manifestAbs)))),
		jsvalue.E("reviews", jsvalue.NewArray(reviews...)),
		jsvalue.E("summary", jsvalue.Build(
			jsvalue.E("proposals", jsvalue.NewNumber(float64(result.Proposals))),
			jsvalue.E("manual", jsvalue.NewNumber(float64(result.Manual))),
			jsvalue.E("policy", jsvalue.NewString("Solo descripciones vacías o genéricas y hechos visibles de confianza alta; nunca escribe SIYS.")),
		)),
	)
	if err := jsonfile.Write(outputPath, draft); err != nil {
		return nil, err
	}
	return result, nil
}

func absolute(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		return abs
	}
	return path
}

// collectFacts indexa por actividad los análisis con hechos y les agrega las fotos.
func collectFacts(manifest *jsvalue.Value) map[string]*visualFacts {
	visual := map[string]*visualFacts{}
	for _, item := range entries(manifest.Get("analyses")) {
		result := rec(item.Get("result"))
		activityID, facts := text(item.Get("activityId")), nonEmptyStrings(result.Get("proposed_facts"))
		if text(item.Get("status")) != "analyzed" || activityID == "" || len(facts) == 0 {
			continue
		}
		confidence := text(result.Get("confidence"))
		if confidence == "" {
			confidence = "low"
		}
		visual[activityID] = &visualFacts{facts: facts, description: text(result.Get("proposed_description")), confidence: confidence}
	}
	for _, item := range entries(manifest.Get("evidence")) {
		if found := visual[text(item.Get("activityId"))]; found != nil {
			found.evidence = append(found.evidence, text(item.Get("imageUrl"))+"#sha256="+text(item.Get("sha256")))
		}
	}
	return visual
}

// reviewMaintenance revisa las actividades de un mantenimiento y devuelve su entrada del
// borrador, o nil si no aporta propuestas ni validaciones. Acumula los totales en result.
func reviewMaintenance(maintenance *jsvalue.Value, visual map[string]*visualFacts, result *ReviewResult) *jsvalue.Value {
	detail := rec(maintenance.Get("detail"))
	equipment := rec(detail.Get("equipment"))
	var activities []*jsvalue.Value
	var validations []string
	for _, task := range entries(detail.Get("tasks")) {
		for _, activity := range entries(task.Get("activitys")) {
			activityID := text(activity.Get("_id"))
			found := visual[activityID]
			if found == nil {
				continue
			}
			editable := text(activity.Get("reply"))
			if text(rec(activity.Get("replyCorrected")).Get("reply")) != "" {
				result.Manual++
				validations = append(validations, "Actividad "+activityID+": ya tiene una corrección de descripción en SI&S; requiere revisión humana.")
				continue
			}
			generic := editable == "" || genericReply.MatchString(editable)
			if found.confidence != "high" || !generic {
				result.Manual++
				why := "ya tiene descripción técnica"
				if found.confidence != "high" {
					why = "confianza visual " + found.confidence
				}
				validations = append(validations, "Actividad "+activityID+": "+why+"; requiere revisión humana.")
				continue
			}
			activities = append(activities, proposal(task, activity, found, editable))
			result.Proposals++
		}
	}
	if len(activities) == 0 && len(validations) == 0 {
		return nil
	}
	equipmentID := text(maintenance.Get("equipmentId"))
	if equipmentID == "" {
		equipmentID = text(equipment.Get("_id"))
	}
	return jsvalue.Build(
		jsvalue.E("maintenanceId", jsvalue.NewString(text(maintenance.Get("maintenanceId")))),
		jsvalue.E("equipmentId", jsvalue.NewString(equipmentID)),
		jsvalue.E("equipmentName", jsvalue.NewString(text(equipment.Get("name")))),
		jsvalue.E("original", jsvalue.Build(
			jsvalue.E("observations", nullish(detail.Get("observations"))),
			jsvalue.E("equipmentState", nullish(detail.Get("equipmentState"))),
		)),
		jsvalue.E("proposed", jsvalue.EmptyObject()),
		jsvalue.E("activities", jsvalue.NewArray(activities...)),
		jsvalue.E("manualReview", jsvalue.NewBool(len(validations) > 0)),
		jsvalue.E("validations", jsvalue.Strings(validations)),
	)
}

// proposal es la edición propuesta para una actividad con descripción vacía o genérica.
func proposal(task, activity *jsvalue.Value, found *visualFacts, editable string) *jsvalue.Value {
	reply := found.description
	if reply == "" {
		reply = "Evidencia fotográfica de la actividad: " + strings.Join(found.facts, "; ") + "."
	}
	reason := "Descripción vacía o genérica enriquecida solo con hechos visuales de confianza alta."
	if history := entries(activity.Get("replies")); len(history) > 0 && text(history[len(history)-1].Get("reply")) != "" {
		reason = "El historial de respuestas aporta contexto, pero el valor original se toma del campo editable. " + reason
	}
	original := jsvalue.NewNull()
	if editable != "" {
		original = jsvalue.NewString(editable)
	}
	name := text(activity.Get("name"))
	return jsvalue.Build(
		jsvalue.E("action", jsvalue.NewString("edit")),
		jsvalue.E("taskId", jsvalue.NewString(text(task.Get("_id")))),
		jsvalue.E("activityId", jsvalue.NewString(text(activity.Get("_id")))),
		jsvalue.E("original", jsvalue.Build(jsvalue.E("name", jsvalue.NewString(name)), jsvalue.E("reply", original))),
		jsvalue.E("proposed", jsvalue.Build(jsvalue.E("name", jsvalue.NewString(name)), jsvalue.E("reply", jsvalue.NewString(reply)))),
		jsvalue.E("reason", jsvalue.NewString(reason)),
		jsvalue.E("evidence", jsvalue.Strings(found.evidence)),
		jsvalue.E("confidence", jsvalue.NewString("high")),
		jsvalue.E("manualReview", jsvalue.NewBool(false)),
	)
}

// nullish es `value ?? null`.
func nullish(value *jsvalue.Value) *jsvalue.Value {
	if value == nil {
		return jsvalue.NewNull()
	}
	return value
}
