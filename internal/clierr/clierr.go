// Package clierr define los errores tipados de la CLI. Las decisiones (reintento,
// reconciliación, código de salida) se toman con estos campos, nunca con el texto.
package clierr

import (
	"errors"
	"fmt"
)

// Category agrupa errores con el mismo código de salida.
type Category string

const (
	Internal  Category = "internal"
	Usage     Category = "usage"
	Auth      Category = "auth"
	Network   Category = "network"
	IO        Category = "io"
	Safety    Category = "safety"
	Cancelled Category = "cancelled"
	// Incomplete: la lectura no cubrió lo pedido y por eso no se escribió nada (base sync).
	Incomplete Category = "incomplete"
)

// Los códigos de salida son los mismos que la versión TypeScript (contrato con consumidores).
var exitCodes = map[Category]int{
	Internal:   1,
	Usage:      2,
	Auth:       3,
	Network:    4,
	IO:         5,
	Safety:     6,
	Cancelled:  130,
	Incomplete: 7,
}

// Error es un error de la CLI con categoría, código estable y contexto opcional.
type Error struct {
	Category   Category
	Code       string
	Message    string
	Operation  string
	RequestID  string
	Retryable  bool
	HTTPStatus int
	Err        error
}

func (e *Error) Error() string { return e.Message }

func (e *Error) Unwrap() error { return e.Err }

// ExitCode devuelve el código de salida del proceso para este error.
func (e *Error) ExitCode() int {
	if code, ok := exitCodes[e.Category]; ok {
		return code
	}
	return exitCodes[Internal]
}

// New crea un error tipado.
func New(category Category, code, message string) *Error {
	return &Error{Category: category, Code: code, Message: message}
}

// Newf crea un error tipado con mensaje formateado.
func Newf(category Category, code, format string, args ...any) *Error {
	return New(category, code, fmt.Sprintf(format, args...))
}

// As convierte cualquier error en *Error; los no tipados quedan como internal.
func As(err error) *Error {
	var typed *Error
	if errors.As(err, &typed) {
		return typed
	}
	return &Error{Category: Internal, Code: "internal_error", Message: err.Error(), Err: err}
}

// Payload es la forma JSON del error en stderr, idéntica a la versión TypeScript.
type Payload struct {
	Code      string  `json:"code"`
	Category  string  `json:"category"`
	Message   string  `json:"message"`
	Operation *string `json:"operation"`
	RequestID *string `json:"requestId"`
	Retryable bool    `json:"retryable"`
}

// ToPayload produce el payload JSON del error.
func (e *Error) ToPayload() Payload {
	return Payload{
		Code:      e.Code,
		Category:  string(e.Category),
		Message:   e.Message,
		Operation: optional(e.Operation),
		RequestID: optional(e.RequestID),
		Retryable: e.Retryable,
	}
}

func optional(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}
