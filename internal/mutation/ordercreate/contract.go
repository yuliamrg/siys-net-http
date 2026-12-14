package ordercreate

import (
	"path/filepath"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

// ContractFileName es el nombre del contrato de creación dentro de la carpeta `contracts\`
// de la configuración (D-12).
const ContractFileName = "order-create-contract.json"

var (
	contractKeys  = keySet("schemaVersion", "enabled", "operation")
	operationKeys = keySet("method", "path")
)

func isString(value *jsvalue.Value, want string) bool {
	return value != nil && value.Kind == jsvalue.String && value.Str == want
}

// ReadContract valida el contrato privado: debe autorizar exactamente POST /order. Todo
// defecto del contrato es de categoría safety (TypeScript lo clasifica por la palabra
// «contrato»); solo un archivo ilegible es de E/S.
func ReadContract(file string) (Contract, error) {
	root, sha, err := readJSONFile(file, "El contrato")
	if err != nil {
		typed := clierr.As(err)
		if typed.Category == clierr.IO {
			return Contract{}, err
		}
		return Contract{}, safetyf("No se pudo leer el contrato %s: %s", file, typed.Message)
	}
	raw, err := record(root, "El contrato")
	if err != nil {
		return Contract{}, safetyf("No se pudo leer el contrato %s: %s", file, clierr.As(err).Message)
	}
	if err := exactKeys(raw, contractKeys, "El contrato"); err != nil {
		return Contract{}, safetyf("%s", clierr.As(err).Message)
	}
	enabled := raw.Vals["enabled"]
	if !isString(raw.Vals["schemaVersion"], schemaVersion) || enabled == nil || enabled.Kind != jsvalue.Bool || !enabled.B {
		return Contract{}, safetyf(`El contrato debe declarar schemaVersion "1.0" y enabled: true.`)
	}
	operation, err := record(raw.Vals["operation"], "operation del contrato")
	if err != nil {
		return Contract{}, safetyf("%s", clierr.As(err).Message)
	}
	if err := exactKeys(operation, operationKeys, "operation del contrato"); err != nil {
		return Contract{}, safetyf("%s", clierr.As(err).Message)
	}
	if !isString(operation.Vals["method"], "POST") || !isString(operation.Vals["path"], "/order") {
		return Contract{}, safetyf("El contrato no autoriza exactamente POST /order.")
	}
	absolute, err := filepath.Abs(file)
	if err != nil {
		absolute = file
	}
	return Contract{File: absolute, SHA256: sha, Method: "POST", Path: "/order"}, nil
}
