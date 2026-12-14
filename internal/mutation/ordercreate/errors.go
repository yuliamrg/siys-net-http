package ordercreate

import (
	"errors"
	"fmt"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
)

// Los códigos son los que TypeScript asigna por categoría (asCliError).
const (
	codeInvalidInput = "invalid_input"
	codeSafety       = "safety_check_failed"
	codeAuth         = "authentication_failed"
)

func usagef(format string, args ...any) *clierr.Error {
	return clierr.Newf(clierr.Usage, codeInvalidInput, format, args...)
}

func safetyf(format string, args ...any) *clierr.Error {
	return clierr.Newf(clierr.Safety, codeSafety, format, args...)
}

// auditedError lleva la auditoría parcial para que quien llama la guarde antes de salir.
type auditedError struct {
	err   *clierr.Error
	audit *Audit
}

func (e *auditedError) Error() string { return e.err.Error() }
func (e *auditedError) Unwrap() error { return e.err }

func withAudit(err *clierr.Error, audit *Audit) error { return &auditedError{err: err, audit: audit} }

// AuditOf devuelve la auditoría parcial adjunta a un error de Run, o nil.
func AuditOf(err error) *Audit {
	var audited *auditedError
	if errors.As(err, &audited) {
		return audited.audit
	}
	return nil
}

// Annotate agrega texto al mensaje del error conservando su categoría, código y auditoría.
func Annotate(err error, suffix string) error {
	typed := *clierr.As(err)
	typed.Message += suffix
	// TypeScript relanza un Error simple: se pierden el código propio, la operación y la solicitud.
	typed.Operation, typed.RequestID, typed.HTTPStatus = "", "", 0
	if typed.Code == "verification_failed" {
		typed.Code = codeSafety
	}
	if audit := AuditOf(err); audit != nil {
		return withAudit(&typed, audit)
	}
	return &typed
}

func wrapf(err error, format string, args ...any) *clierr.Error {
	typed := clierr.As(err)
	out := clierr.New(typed.Category, typed.Code, fmt.Sprintf(format, args...))
	out.Err = err
	return out
}
