package images

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/httpclient"
	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

const (
	openAIURL     = "https://api.openai.com/v1/responses"
	openAITimeout = 120 * time.Second
	// defaultModel es el modelo multimodal cuando ni --model ni SIYS_VISION_MODEL lo fijan.
	defaultModel = "gpt-5.4-mini"
	// maxImagesPerActivity limita las fotos distintas que se envían por actividad.
	maxImagesPerActivity = 8
)

var (
	chillerGuide = regexp.MustCompile(`(?i)chiller`)
	fancoilGuide = regexp.MustCompile(`(?i)fan.?coil|manejadora`)
)

// guideName elige la guía de redacción según el tipo y el nombre del equipo.
func guideName(equipmentType, equipmentName string) string {
	source := equipmentType + " " + equipmentName
	switch {
	case chillerGuide.MatchString(source):
		return "chiller.md"
	case fancoilGuide.MatchString(source):
		return "fancoil.md"
	}
	return "minisplit.md"
}

// readGuide lee la guía del equipo; si no existe, devuelve texto vacío.
func readGuide(dir string, first Evidence) string {
	content, err := os.ReadFile(filepath.Join(dir, guideName(first.EquipmentType, first.EquipmentName)))
	if err != nil {
		return ""
	}
	return string(content)
}

// distinctByHash conserva una foto por huella en la posición de su primera aparición, con los
// datos de la última (como `new Map(images.map(...)).values()`), hasta el máximo por actividad.
func distinctByHash(items []Evidence) []Evidence {
	position := map[string]int{}
	var out []Evidence
	for _, item := range items {
		if at, seen := position[item.SHA256]; seen {
			out[at] = item
			continue
		}
		position[item.SHA256] = len(out)
		out = append(out, item)
	}
	return out[:min(len(out), maxImagesPerActivity)]
}

func prompt(first Evidence, guide string) string {
	equipmentType := first.EquipmentType
	if equipmentType == "" {
		equipmentType = "no informado"
	}
	if guide == "" {
		guide = "(sin guía específica)"
	}
	return strings.Join([]string{
		"Analiza evidencia fotográfica HVAC de una sola actividad. Devuelve JSON estricto con:",
		"visible_components (string[]), visible_actions (string[]), visible_conditions (string[]),",
		"unverified_claims (string[]), confidence (high|medium|low), proposed_facts (string[]), proposed_description (string).",
		"Solo declara componentes, acciones o condiciones directamente visibles. No inventes mediciones, refrigerante, pruebas, limpieza o cambios de repuesto.",
		"proposed_description debe ser una frase profesional para el cliente, en pasado, que verbalice solo los hechos visibles; si no hay suficiente evidencia, devuelve cadena vacía.",
		"Equipo: " + first.EquipmentName + ". Tipo: " + equipmentType + ". Actividad actual: " + first.ActivityName + ".",
		"Guía de redacción aplicable:", guide,
	}, "\n")
}

func stringArraySchema() *jsvalue.Value {
	return jsvalue.Build(jsvalue.E("type", jsvalue.NewString("array")),
		jsvalue.E("items", jsvalue.Build(jsvalue.E("type", jsvalue.NewString("string")))))
}

// requestBody es el cuerpo de POST /v1/responses: salida JSON estricta y las fotos por URL
// (ya se descargaron y se les calculó la huella; enviar la URL evita subir base64).
func requestBody(evidence []Evidence, guide, model string) *jsvalue.Value {
	str := func(s string) *jsvalue.Value { return jsvalue.NewString(s) }
	content := []*jsvalue.Value{jsvalue.Build(
		jsvalue.E("type", str("input_text")),
		jsvalue.E("text", str(prompt(evidence[0], guide))),
	)}
	for _, image := range evidence {
		content = append(content, jsvalue.Build(
			jsvalue.E("type", str("input_image")),
			jsvalue.E("image_url", str(image.ImageURL)),
			jsvalue.E("detail", str("high")),
		))
	}
	schema := jsvalue.Build(
		jsvalue.E("type", str("object")),
		jsvalue.E("additionalProperties", jsvalue.NewBool(false)),
		jsvalue.E("required", jsvalue.Strings([]string{"visible_components", "visible_actions", "visible_conditions", "unverified_claims", "confidence", "proposed_facts", "proposed_description"})),
		jsvalue.E("properties", jsvalue.Build(
			jsvalue.E("visible_components", stringArraySchema()),
			jsvalue.E("visible_actions", stringArraySchema()),
			jsvalue.E("visible_conditions", stringArraySchema()),
			jsvalue.E("unverified_claims", stringArraySchema()),
			jsvalue.E("confidence", jsvalue.Build(
				jsvalue.E("type", str("string")),
				jsvalue.E("enum", jsvalue.Strings([]string{"high", "medium", "low"})),
			)),
			jsvalue.E("proposed_facts", stringArraySchema()),
			jsvalue.E("proposed_description", jsvalue.Build(jsvalue.E("type", str("string")))),
		)),
	)
	return jsvalue.Build(
		jsvalue.E("model", str(model)),
		jsvalue.E("store", jsvalue.NewBool(false)),
		jsvalue.E("text", jsvalue.Build(jsvalue.E("format", jsvalue.Build(
			jsvalue.E("type", str("json_schema")),
			jsvalue.E("name", str("hvac_visual_evidence")),
			jsvalue.E("strict", jsvalue.NewBool(true)),
			jsvalue.E("schema", schema),
		)))),
		jsvalue.E("input", jsvalue.NewArray(jsvalue.Build(
			jsvalue.E("role", str("user")),
			jsvalue.E("content", jsvalue.NewArray(content...)),
		))),
	)
}

// analyze envía las fotos de una actividad al modelo y devuelve su respuesta ya decodificada.
// La clave solo viaja en la cabecera; nunca se imprime ni se guarda.
func analyze(ctx context.Context, evidence []Evidence, guide, model, apiKey string) (*jsvalue.Value, error) {
	response, err := httpclient.Do(ctx, httpclient.Request{
		Method:    "POST",
		URL:       openAIURL,
		Headers:   map[string]string{"authorization": "Bearer " + apiKey, "content-type": "application/json"},
		Body:      jsvalue.Stringify(requestBody(evidence, guide, model)),
		Timeout:   openAITimeout,
		Operation: "análisis visual OpenAI",
	})
	if err != nil {
		return nil, err
	}
	result, err := jsvalue.Parse([]byte(response.Text))
	if err != nil {
		e := clierr.New(clierr.Network, "invalid_response", "El servicio devolvió JSON inválido durante análisis visual OpenAI.")
		e.Operation, e.RequestID = "análisis visual OpenAI", response.RequestID
		return nil, e
	}
	return parseAnalysis(responseText(result)), nil
}

// responseText es el texto de la respuesta: `output_text` o el primer texto de `output`.
func responseText(value *jsvalue.Value) string {
	root := rec(value)
	if output := root.Get("output_text"); output != nil && output.Kind == jsvalue.String {
		return output.Str
	}
	for _, item := range entries(root.Get("output")) {
		for _, content := range entries(item.Get("content")) {
			if t := content.Get("text"); t != nil && t.Kind == jsvalue.String {
				return t.Str
			}
		}
	}
	return ""
}

var (
	fencedJSON  = regexp.MustCompile("(?i)```(?:json)?\\s*([\\s\\S]*?)```")
	bracedBlock = regexp.MustCompile(`(\{[\s\S]*\})`)
)

// parseAnalysis decodifica la respuesta del modelo: JSON directo, JSON dentro de un bloque de
// código o de llaves; si nada sirve, {raw: <texto>}.
func parseAnalysis(value string) *jsvalue.Value {
	if parsed, err := jsvalue.Parse([]byte(value)); err == nil {
		return parsed
	}
	var candidate string
	if m := fencedJSON.FindStringSubmatch(value); m != nil {
		candidate = m[1]
	} else if m := bracedBlock.FindStringSubmatch(value); m != nil {
		candidate = m[1]
	}
	raw := jsvalue.Build(jsvalue.E("raw", jsvalue.NewString(value)))
	if candidate == "" {
		return raw
	}
	if parsed, err := jsvalue.Parse([]byte(candidate)); err == nil {
		return parsed
	}
	return raw
}
