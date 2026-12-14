// Package ordercreate porta `order create` de TypeScript (src/order-create.ts): validación del
// archivo de solicitud, resolución de catálogos, simulación, contrato privado, recibo anti
// repetición, un único POST sin reintento, auditoría y verificación posterior.
//
// No usa internal/mutation.Engine porque el flujo difiere en lo esencial: la auditoría debe
// existir como `in_progress` ANTES del POST y conservar la forma de TypeScript (simulation,
// contract, attempt, receipt, verification), hay un recibo atómico por solicitud que impide
// repetir el POST, y ante una respuesta ambigua no existe relectura posible porque no hay
// ID de la orden. Se mantienen los principios del motor: errores tipados, sin reintento,
// relectura para verificar y auditoría redactada.
package ordercreate

import "encoding/json"

// Versión del esquema de solicitud, simulación, auditoría y recibo.
const schemaVersion = "1.0"

// Estados de la auditoría.
const (
	StatusInProgress         = "in_progress"
	StatusSubmitted          = "submitted"
	StatusVerified           = "verified"
	StatusVerificationFailed = "verification_failed"
	StatusFailed             = "failed"
	StatusAmbiguous          = "ambiguous"
)

// Estados de la verificación.
const (
	VerificationVerified     = "verified"
	VerificationMismatch     = "mismatch"
	VerificationInconclusive = "inconclusive"
)

// ScheduleInput es una franja del archivo de solicitud.
type ScheduleInput struct {
	StartLocal     string `json:"startLocal"`
	EndLocal       string `json:"endLocal"`
	TechnicianID   string `json:"technicianId,omitempty"`
	TechnicianName string `json:"technicianName,omitempty"`
}

// Request es la solicitud validada. El orden de los campos es el de TypeScript.
type Request struct {
	SchemaVersion  string          `json:"schemaVersion"`
	Status         string          `json:"status"`
	Mode           string          `json:"mode"`
	CustomerID     string          `json:"customerId,omitempty"`
	CustomerName   string          `json:"customerName,omitempty"`
	SubsidiaryID   string          `json:"subsidiaryId,omitempty"`
	SubsidiaryName string          `json:"subsidiaryName,omitempty"`
	OrderTypeID    string          `json:"orderTypeId,omitempty"`
	OrderTypeName  string          `json:"orderTypeName,omitempty"`
	Material       string          `json:"material"`
	Observations   string          `json:"observations"`
	EquipmentIDs   *[]string       `json:"equipmentIds,omitempty"`
	EquipmentNames *[]string       `json:"equipmentNames,omitempty"`
	Schedule       []ScheduleInput `json:"schedule"`
	TimeZone       string          `json:"timeZone"`
	AllowNoEquip   bool            `json:"allowNoEquipment,omitempty"`
}

// DatePayload es una franja del payload de SIYS, en UTC.
type DatePayload struct {
	Start string `json:"start"`
	End   string `json:"end"`
	User  string `json:"user"`
}

// Payload es el cuerpo exacto del POST /order.
type Payload struct {
	Equipments   []string      `json:"equipments"`
	Type         string        `json:"type"`
	Customer     string        `json:"customer"`
	Subsidiary   string        `json:"subsidiary"`
	Material     string        `json:"material"`
	Observations string        `json:"observations"`
	Users        []string      `json:"users"`
	Dates        []DatePayload `json:"dates"`
}

// Entity es una entidad resuelta del catálogo.
type Entity struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Resolved agrupa lo que la simulación resolvió contra los catálogos.
type Resolved struct {
	Customer    Entity   `json:"customer"`
	Subsidiary  Entity   `json:"subsidiary"`
	OrderType   Entity   `json:"orderType"`
	Equipments  []Entity `json:"equipments"`
	Technicians []Entity `json:"technicians"`
}

// Availability es la disponibilidad que SIYS informó para una franja.
type Availability struct {
	TechnicianID string `json:"technicianId"`
	StartLocal   string `json:"startLocal"`
	EndLocal     string `json:"endLocal"`
	StartUTC     string `json:"startUtc"`
	EndUTC       string `json:"endUtc"`
	Available    bool   `json:"available"`
}

// Source identifica el archivo de solicitud simulado.
type Source struct {
	File   string `json:"file"`
	SHA256 string `json:"sha256"`
}

// Validation dice si la simulación puede pasar a escritura.
type Validation struct {
	Ready    bool     `json:"ready"`
	Blockers []string `json:"blockers"`
}

// Safety es la evidencia de que la simulación no escribe.
type Safety struct {
	SiysWritesAttempted          int    `json:"siysWritesAttempted"`
	CatalogAndAvailabilityMethod string `json:"catalogAndAvailabilityMethod"`
	OrderEndpointCalled          bool   `json:"orderEndpointCalled"`
}

// Simulation es el resultado de validar y simular una solicitud.
type Simulation struct {
	SchemaVersion string         `json:"schemaVersion"`
	Kind          string         `json:"kind"`
	DryRun        bool           `json:"dryRun"`
	SimulatedAt   string         `json:"simulatedAt"`
	Source        Source         `json:"source"`
	Request       Request        `json:"request"`
	Resolved      Resolved       `json:"resolved"`
	Availability  []Availability `json:"availability"`
	Payload       Payload        `json:"payload"`
	Validation    Validation     `json:"validation"`
	Safety        Safety         `json:"safety"`
}

// Contract es el contrato de escritura privado ya validado.
type Contract struct {
	File   string `json:"file"`
	SHA256 string `json:"sha256"`
	Method string `json:"method"`
	Path   string `json:"path"`
}

// Attempt es el intento único de POST. RetryAllowed siempre es false.
type Attempt struct {
	Method       string          `json:"method"`
	Path         string          `json:"path"`
	TimeoutMs    int64           `json:"timeoutMs"`
	StartedAt    string          `json:"startedAt"`
	RetryAllowed bool            `json:"retryAllowed"`
	FinishedAt   string          `json:"finishedAt,omitempty"`
	Response     json.RawMessage `json:"response,omitempty"`
	Error        string          `json:"error,omitempty"`
}

// Check es la comparación de un campo entre el payload y el detalle releído.
type Check struct {
	Field    string `json:"field"`
	Expected any    `json:"expected"`
	Actual   any    `json:"actual,omitempty"`
	Matches  bool   `json:"matches"`
}

// Verification es la relectura posterior a la creación.
type Verification struct {
	Status    string  `json:"status"`
	CheckedAt string  `json:"checkedAt"`
	Source    string  `json:"source"`
	OrderID   string  `json:"orderId,omitempty"`
	OrderCode string  `json:"orderCode,omitempty"`
	Checks    []Check `json:"checks"`
	Error     string  `json:"error,omitempty"`
}

// ReceiptRef apunta al recibo que bloquea la repetición.
type ReceiptRef struct {
	File          string `json:"file"`
	RequestSHA256 string `json:"requestSha256"`
}

// Audit es la auditoría de una ejecución confirmada.
type Audit struct {
	SchemaVersion string        `json:"schemaVersion"`
	Kind          string        `json:"kind"`
	Status        string        `json:"status"`
	GeneratedAt   string        `json:"generatedAt"`
	UpdatedAt     string        `json:"updatedAt"`
	Simulation    Simulation    `json:"simulation"`
	Contract      Contract      `json:"contract"`
	Attempt       Attempt       `json:"attempt"`
	Receipt       ReceiptRef    `json:"receipt"`
	Verification  *Verification `json:"verification,omitempty"`
}

// Receipt es el recibo atómico por solicitud aprobada.
type Receipt struct {
	SchemaVersion  string `json:"schemaVersion"`
	Kind           string `json:"kind"`
	RequestSHA256  string `json:"requestSha256"`
	ContractSHA256 string `json:"contractSha256"`
	Status         string `json:"status"`
	ReservedAt     string `json:"reservedAt"`
	UpdatedAt      string `json:"updatedAt"`
	OrderID        string `json:"orderId,omitempty"`
	OrderCode      string `json:"orderCode,omitempty"`
	Error          string `json:"error,omitempty"`
}

// Execution es el resultado de una creación confirmada y verificada.
type Execution struct {
	Simulation Simulation
	Contract   Contract
	Response   json.RawMessage
	Audit      *Audit
}

// Outcome es el resultado de Run: una simulación o una ejecución confirmada.
type Outcome struct {
	Simulation *Simulation // simulación (dry run) o la de la ejecución
	Execution  *Execution  // nil si fue simulación
}

// Created identifica la orden creada.
type Created struct {
	OrderID   string `json:"orderId,omitempty"`
	OrderCode string `json:"orderCode,omitempty"`
}

// State replica orderCreateExecutionState.
type State struct {
	DryRun              bool
	SiysWritesAttempted int
	AuditStatus         string
	Created             *Created
}
