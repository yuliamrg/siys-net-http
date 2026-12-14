package orderreview

// Versiones de esquema que esta CLI entiende, tanto para borradores como para contratos. Una
// versión posterior se rechaza; una anterior nunca se reinterpreta como una posterior.
const (
	Schema10 = "1.0"
	Schema11 = "1.1"
	Schema12 = "1.2"
	Schema13 = "1.3"
)

// SupportedSchemas es la lista cerrada de schemaVersion aceptados (consumidores como
// siys-order-improver exigen una CLI que declare soporte para 1.2 y 1.3).
var SupportedSchemas = []string{Schema10, Schema11, Schema12, Schema13}

// minimumCLIVersion es la primera versión de la CLI que entiende cada esquema, la misma que
// exigen los consumidores (siys-order-improver: «≥0.4.0 para 1.2 y ≥0.5.0 para 1.3»; 1.0 y 1.1
// no tienen mínimo documentado). Una CLI anterior falla cerrado ante una acción que no conoce.
// El binario Go debe reportar una versión igual o posterior cuando `siys` pase a ser Go (fase 6).
var minimumCLIVersion = map[string]string{Schema10: "", Schema11: "", Schema12: "0.4.0", Schema13: "0.5.0"}

// MinimumCLIVersion devuelve la versión mínima de la CLI que soporta el esquema (vacía si no
// hay un mínimo documentado) y si el esquema es conocido.
func MinimumCLIVersion(schemaVersion string) (string, bool) {
	version, ok := minimumCLIVersion[schemaVersion]
	return version, ok
}

// ResponseKind es la modalidad de respuesta permitida para un paso de escritura.
type ResponseKind string

// Modalidades de respuesta.
const (
	ResponseJSON  ResponseKind = "json"
	ResponseText  ResponseKind = "text"
	ResponseEmpty ResponseKind = "empty"
)

// ExpectedStep es el método y la plantilla exactos que un contrato debe declarar para un
// paso, con las modalidades de respuesta que puede autorizar.
type ExpectedStep struct {
	Name      string
	Method    string
	Path      string
	Responses []ResponseKind
	Default   ResponseKind
}

// ActionSpec es la ficha de una acción del contrato: sus pasos exactos y la versión mínima
// de esquema desde la que existe. Es una lista cerrada: el contrato no admite rutas
// arbitrarias ni habilita borrados fuera de ella.
type ActionSpec struct {
	Name  string
	Steps []ExpectedStep
	// Since es la primera versión de esquema que admite la acción ("1.1", "1.2" o "1.3").
	Since string
}

func step(name, method, path string, def ResponseKind, responses ...ResponseKind) ExpectedStep {
	return ExpectedStep{Name: name, Method: method, Path: path, Responses: responses, Default: def}
}

var (
	jsonOrEmpty        = []ResponseKind{ResponseJSON, ResponseEmpty}
	jsonEmptyOrText    = []ResponseKind{ResponseJSON, ResponseEmpty, ResponseText}
	textJSONOrEmptyAll = []ResponseKind{ResponseText, ResponseJSON, ResponseEmpty}
)

// actionSpecs replica EXPECTED_ACTIONS de src/order-review.ts, en su orden de declaración
// (el orden decide qué error aparece primero al validar un contrato). Está completa aunque
// no todas las acciones tengan implementación todavía: así un contrato real se valida igual
// que en TypeScript y los borradores de una versión incorrecta reciben el mismo mensaje.
var actionSpecs = []ActionSpec{
	{Name: "addActivity", Since: Schema11, Steps: []ExpectedStep{
		step("create", "PATCH", "/maintenance/{maintenanceId}/task/{taskId}/add-activity", ResponseJSON, jsonOrEmpty...),
		step("name", "PUT", "/maintenance/{maintenanceId}/task/{taskId}/activity/{activityId}?field=nameCorrected", ResponseJSON, jsonOrEmpty...),
		step("reply", "PUT", "/maintenance/{maintenanceId}/task/{taskId}/activity/{activityId}?field=replyCorrected", ResponseJSON, jsonOrEmpty...),
	}},
	{Name: "addImage", Since: Schema11, Steps: []ExpectedStep{
		step("upload", "POST", "/file", ResponseJSON, ResponseJSON),
		step("attach", "PATCH", "/maintenance/{maintenanceId}/task/{taskIndex}/activity/{activityIndex}/add-file/{fileId}", ResponseJSON, jsonOrEmpty...),
	}},
	{Name: "setImageVisibility", Since: Schema11, Steps: []ExpectedStep{
		step("toggle", "PATCH", "/maintenance/{maintenanceId}/task/{taskIndex}/activity/{activityIndex}/file/{fileId}/toggle-hidden", ResponseJSON, jsonOrEmpty...),
	}},
	{Name: "setActivityVisibility", Since: Schema11, Steps: []ExpectedStep{
		step("update", "PUT", "/maintenance/{maintenanceId}/task/{taskId}/activity/{activityId}?field=visible", ResponseJSON, jsonOrEmpty...),
	}},
	{Name: "addTaskGeneral", Since: Schema12, Steps: []ExpectedStep{
		step("create", "POST", "/maintenance/{maintenanceId}/add-task-general", ResponseText, textJSONOrEmptyAll...),
	}},
	{Name: "ensureEquipmentMaintenance", Since: Schema12, Steps: []ExpectedStep{
		step("linkEquipment", "PUT", "/order/{orderId}", ResponseJSON, jsonEmptyOrText...),
		step("createMaintenance", "POST", "/maintenance/empty", ResponseJSON, jsonEmptyOrText...),
	}},
	{Name: "startOrder", Since: Schema12, Steps: []ExpectedStep{
		step("start", "PUT", "/order/{orderId}", ResponseJSON, jsonEmptyOrText...),
	}},
	{Name: "finalizeOrder", Since: Schema12, Steps: []ExpectedStep{
		step("update", "PUT", "/order/{orderId}", ResponseJSON, jsonEmptyOrText...),
	}},
	{Name: "closeOrder", Since: Schema13, Steps: []ExpectedStep{
		step("close", "PUT", "/order/{orderId}", ResponseJSON, jsonEmptyOrText...),
	}},
	{Name: "updateOrder", Since: Schema12, Steps: []ExpectedStep{
		step("update", "PUT", "/order/{orderId}", ResponseJSON, jsonEmptyOrText...),
	}},
	{Name: "cancelOrder", Since: Schema12, Steps: []ExpectedStep{
		step("cancel", "DELETE", "/order/{orderId}", ResponseJSON, jsonEmptyOrText...),
	}},
	{Name: "deleteMaintenance", Since: Schema12, Steps: []ExpectedStep{
		step("delete", "DELETE", "/maintenance/{maintenanceId}?orderId={orderId}", ResponseJSON, jsonEmptyOrText...),
	}},
	{Name: "deleteActivity", Since: Schema12, Steps: []ExpectedStep{
		step("delete", "DELETE", "/maintenance/{maintenanceId}/task/{taskId}/activity/{activityId}", ResponseJSON, jsonEmptyOrText...),
	}},
	{Name: "reopenOrder", Since: Schema12, Steps: []ExpectedStep{
		step("update", "PUT", "/order/{orderId}", ResponseJSON, jsonEmptyOrText...),
	}},
	{Name: "removeFile", Since: Schema12, Steps: []ExpectedStep{
		step("remove", "PATCH", "/maintenance/remove-file", ResponseJSON, jsonEmptyOrText...),
	}},
}

// specOf devuelve la ficha de una acción del catálogo.
func specOf(name string) (ActionSpec, bool) {
	for _, spec := range actionSpecs {
		if spec.Name == name {
			return spec, true
		}
	}
	return ActionSpec{}, false
}

// supportsRefs indica si el esquema admite referencias operationId (1.2 y 1.3).
func supportsRefs(schemaVersion string) bool {
	return schemaVersion == Schema12 || schemaVersion == Schema13
}

func isSupportedSchema(version string) bool {
	for _, supported := range SupportedSchemas {
		if version == supported {
			return true
		}
	}
	return false
}
