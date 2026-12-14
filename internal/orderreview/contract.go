package orderreview

import (
	"regexp"
	"strings"

	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

// FieldContract es un campo editable de maintenance, task o activity (contrato 1.0 en adelante).
type FieldContract struct {
	OriginalPath string
	VerifyPath   string
	BodyPath     string
	// Method y Path solo existen si el campo usa una URL distinta a la de su operación.
	Method string
	Path   string
}

// OperationContract es la operación PATCH/PUT de una entidad con sus campos.
type OperationContract struct {
	Method string
	Path   string
	Fields map[string]FieldContract
}

// Endpoint es un paso de una acción tal como lo autoriza el contrato.
type Endpoint struct {
	Method     string
	Path       string
	BodyPath   string
	VerifyPath string
	Folder     string
	Miniatura  string
	Response   ResponseKind
}

// ActionContract son los pasos autorizados de una acción, por nombre de paso.
type ActionContract map[string]Endpoint

// Contract es el contrato de escritura validado.
type Contract struct {
	SchemaVersion string
	Operations    map[string]OperationContract // maintenance, task, activity
	Actions       map[string]ActionContract
}

var fieldPathPattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.]*$`)

// legacyEntities son las entidades con edición de campos, en el orden de TypeScript.
var legacyEntities = []string{"maintenance", "task", "activity"}

func isPatchOrPut(method string) bool { return method == "PATCH" || method == "PUT" }

// parseLegacyOperations replica parseLegacyOperations().
func parseLegacyOperations(value *jsvalue.Value) (map[string]OperationContract, error) {
	parsed := map[string]OperationContract{}
	if value == nil {
		return parsed, nil
	}
	operations, err := record(value, "operations del contrato")
	if err != nil {
		return nil, err
	}
	for _, entity := range legacyEntities {
		raw := operations.Get(entity)
		if raw == nil {
			continue
		}
		item, err := record(raw, "operación "+entity)
		if err != nil {
			return nil, err
		}
		method := ""
		if m := item.Get("method"); m != nil && m.Kind == jsvalue.String {
			method = m.Str
		}
		endpoint, _ := str(item.Get("path"))
		if !isPatchOrPut(method) || !strings.HasPrefix(endpoint, "/") {
			return nil, plainf("Contrato inválido para %s.", entity)
		}
		fieldsInput, err := record(item.Get("fields"), "campos de "+entity)
		if err != nil {
			return nil, err
		}
		fields := map[string]FieldContract{}
		for _, name := range fieldsInput.Keys {
			input, err := record(fieldsInput.Vals[name], "campo "+name)
			if err != nil {
				return nil, err
			}
			legacyPath, _ := str(input.Get("path"))
			override := ""
			if strings.HasPrefix(legacyPath, "/") {
				override = legacyPath
			}
			pick := func(key string) string {
				if s, ok := str(input.Get(key)); ok {
					return s
				}
				return legacyPath
			}
			originalPath, verifyPath, bodyPath := pick("originalPath"), pick("verifyPath"), pick("bodyPath")
			if originalPath == "" || verifyPath == "" || bodyPath == "" ||
				!fieldPathPattern.MatchString(originalPath) || !fieldPathPattern.MatchString(verifyPath) || !fieldPathPattern.MatchString(bodyPath) {
				return nil, plainf("Ruta de campo inválida: %s.", name)
			}
			fieldMethod := ""
			if m := input.Get("method"); m != nil {
				if m.Kind != jsvalue.String || !isPatchOrPut(m.Str) {
					return nil, plainf("Método de campo inválido: %s.", name)
				}
				fieldMethod = m.Str
			}
			if fieldMethod != "" && override == "" {
				return nil, plainf("La ruta de operación del campo %s debe comenzar con /.", name)
			}
			fields[name] = FieldContract{OriginalPath: originalPath, VerifyPath: verifyPath, BodyPath: bodyPath, Method: fieldMethod, Path: override}
		}
		parsed[entity] = OperationContract{Method: method, Path: endpoint, Fields: fields}
	}
	return parsed, nil
}

// endpointContract replica endpointContract(): el contrato debe declarar el método y la
// plantilla exactos del paso, y solo una modalidad de respuesta de la lista cerrada.
func endpointContract(raw *jsvalue.Value, action string, expected ExpectedStep) (Endpoint, error) {
	input, err := record(raw, "contrato "+action+"."+expected.Name)
	if err != nil {
		return Endpoint{}, err
	}
	method, path := "", ""
	if m := input.Get("method"); m != nil && m.Kind == jsvalue.String {
		method = m.Str
	}
	if p := input.Get("path"); p != nil && p.Kind == jsvalue.String {
		path = p.Str
	}
	if method != expected.Method || path != expected.Path {
		return Endpoint{}, plainf("El contrato no autoriza la ruta exacta de %s.%s.", action, expected.Name)
	}
	out := Endpoint{Method: expected.Method, Path: expected.Path, Response: expected.Default}
	for _, key := range []string{"bodyPath", "verifyPath", "folder", "miniatura"} {
		if input.Get(key) == nil {
			continue
		}
		value, ok := str(input.Get(key))
		if !ok {
			return Endpoint{}, plainf("Contrato inválido en %s.%s.%s.", action, expected.Name, key)
		}
		switch key {
		case "bodyPath":
			out.BodyPath = value
		case "verifyPath":
			out.VerifyPath = value
		case "folder":
			out.Folder = value
		case "miniatura":
			out.Miniatura = value
		}
	}
	if response := input.Get("response"); response != nil {
		value, ok := str(response)
		allowed := false
		for _, kind := range expected.Responses {
			if ok && string(kind) == value {
				allowed = true
			}
		}
		if !allowed {
			return Endpoint{}, plainf(`El contrato no autoriza la respuesta "%s" de %s.%s.`, response.ToString(), action, expected.Name)
		}
		out.Response = ResponseKind(value)
	}
	return out, nil
}

// parseContract replica parseContract().
func parseContract(value *jsvalue.Value) (*Contract, error) {
	version := ""
	if v := value.Get("schemaVersion"); v != nil && v.Kind == jsvalue.String {
		version = v.Str
	}
	enabled := value.Get("enabled")
	if !isSupportedSchema(version) || enabled == nil || enabled.Kind != jsvalue.Bool || !enabled.B {
		return nil, plain(`El contrato debe declarar schemaVersion "1.0", "1.1", "1.2" o "1.3" y enabled: true.`)
	}
	actions := map[string]ActionContract{}
	if version != Schema10 {
		source := value.Get("actions")
		if source == nil || source.Kind == jsvalue.Null {
			source = jsvalue.EmptyObject()
		}
		source, err := record(source, "actions del contrato")
		if err != nil {
			return nil, err
		}
		for _, spec := range actionSpecs {
			raw := source.Get(spec.Name)
			if raw == nil {
				continue
			}
			if version != Schema13 && spec.Name == "closeOrder" {
				return nil, plainf(`La acción %s requiere un contrato schemaVersion "1.3".`, spec.Name)
			}
			if version == Schema11 && (spec.Since == Schema12) {
				return nil, plainf(`La acción %s requiere un contrato schemaVersion "1.2".`, spec.Name)
			}
			actionRecord, err := record(raw, "acción "+spec.Name)
			if err != nil {
				return nil, err
			}
			parsed := ActionContract{}
			for _, expected := range spec.Steps {
				endpoint, err := endpointContract(actionRecord.Get(expected.Name), spec.Name, expected)
				if err != nil {
					return nil, err
				}
				parsed[expected.Name] = endpoint
			}
			actions[spec.Name] = parsed
		}
	} else if value.Get("actions") != nil {
		return nil, plain(`Las acciones requieren un contrato schemaVersion "1.1".`)
	}
	operations, err := parseLegacyOperations(value.Get("operations"))
	if err != nil {
		return nil, err
	}
	return &Contract{SchemaVersion: version, Operations: operations, Actions: actions}, nil
}
