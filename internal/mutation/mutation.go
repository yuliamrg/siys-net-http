// Package mutation es el motor de escritura único (PLAN.md): cada operación declara su plan
// (qué hará), su prelectura, su escritura y su verificación, y el motor impone el ciclo
// seguro: sin --confirm solo simula; con --confirm relee en vivo, escribe UNA vez sin
// reintentar, reconcilia por relectura si el resultado es ambiguo, verifica y audita.
package mutation

import (
	"context"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
)

// Estados de un ítem y del resultado global.
const (
	StatusPlanned        = "planned"        // simulación: se haría
	StatusAlreadyApplied = "alreadyApplied" // el estado pedido ya existe: no se escribe
	StatusAlreadyExists  = "alreadyExists"  // el recurso ya existe: no se crea
	StatusCompleted      = "completed"      // escrito y verificado (o reconciliado)
	StatusFailed         = "failed"         // no se aplicó, o la verificación falló
	StatusAmbiguous      = "ambiguous"      // no se pudo saber si se aplicó
	StatusNotAttempted   = "notAttempted"   // un ítem anterior falló: no se intentó
	StatusBlocked        = "blocked"        // falta una confirmación reforzada: solo se simuló
)

// Verdict es lo que concluye una relectura frente a lo que se quería escribir.
type Verdict string

const (
	// Applied: la relectura muestra exactamente el efecto pedido.
	Applied Verdict = "applied"
	// NotApplied: la relectura muestra el estado de antes de la escritura.
	NotApplied Verdict = "notApplied"
	// Unexpected: ni lo uno ni lo otro (aplicación parcial o cambios ajenos).
	Unexpected Verdict = "unexpected"
)

// Check es el resultado de una verificación por relectura.
type Check struct {
	Verdict Verdict
	Reason  string
	Details map[string]any // datos observados al releer (por ejemplo, el _id creado)
}

// Write es una mutación HTTP. AuditBody, si existe, sustituye a Body en la auditoría y en la
// salida (por ejemplo, para no volcar archivos en base64).
type Write struct {
	Method    string
	Path      string
	Body      any
	AuditBody any
}

// Change es un cambio de campo para el plan.
type Change struct {
	Field  string `json:"field"`
	Before any    `json:"before"`
	After  any    `json:"after"`
}

// Item es la unidad que se escribe y se verifica. Status preasignado a alreadyApplied o
// alreadyExists significa que no hay nada que escribir.
type Item struct {
	Key     string
	Label   string
	Status  string
	Notes   []string
	Details map[string]any
	Changes []Change
	Write   *Write
	// Verify relee en vivo y compara con el efecto pedido. Obligatorio si hay Write.
	Verify func(ctx context.Context) (Check, error)
}

// Plan es la prelectura de una operación: lo que hará, con datos vivos.
type Plan struct {
	Items   []Item
	Notices []string
	// Blocked impide escribir aunque haya --confirm (falta una confirmación reforzada). Con
	// --confirm el motor simula y devuelve este error; sin --confirm solo lo muestra como aviso.
	Blocked *clierr.Error
}

// Operation es una mutación completa. Plan lee en vivo y no escribe nada.
type Operation struct {
	Name   string
	Params map[string]any
	Plan   func(ctx context.Context) (Plan, error)
}

// Receipt es el acuse de una escritura 2xx.
type Receipt struct {
	Status    int
	RequestID string
}

// Engine ejecuta operaciones. Send es la única vía de escritura y no debe reintentar.
type Engine struct {
	Send     func(ctx context.Context, w Write) (Receipt, error)
	AuditDir string
	Now      func() time.Time
}

// RunOptions son las opciones de una ejecución.
type RunOptions struct {
	Confirm     bool
	AuditOutput string // ruta del JSON de auditoría; vacío usa AuditDir
}

func (e Engine) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now()
}

// IsAmbiguousWrite indica que el resultado de una escritura no puede deducirse de la
// respuesta HTTP: timeout, error de transporte, respuesta inválida o http_error 5xx. Se
// decide por código y estado tipados, nunca por el texto del mensaje.
func IsAmbiguousWrite(err error) bool {
	typed := clierr.As(err)
	switch typed.Code {
	case "timeout", "transport_error", "invalid_response":
		return true
	case "http_error":
		return typed.HTTPStatus >= 500
	}
	return false
}
