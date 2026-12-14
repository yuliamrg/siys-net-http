package orderreview

import (
	"errors"
	"fmt"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/mutation"
)

// plainf es el `new Error(mensaje)` de TypeScript. La CLI TypeScript clasifica los errores sin
// tipo por el texto de su mensaje (asCliError); aquí se conserva ESA categoría, y por tanto el
// código de salida, en el punto donde se crea el error. Ninguna decisión de reconciliación,
// reintento o bloqueo lee este texto: esas se toman con los errores tipados de clierr.
func plainf(format string, args ...any) *clierr.Error {
	return clierr.FromMessage(fmt.Sprintf(format, args...))
}

// plain es plainf con un mensaje ya compuesto.
func plain(message string) *clierr.Error { return clierr.FromMessage(message) }

// IsAuthError replica isAuthError: la categoría tipada, nunca el texto.
func IsAuthError(err error) bool {
	var typed *clierr.Error
	return errors.As(err, &typed) && typed.Category == clierr.Auth
}

// IsNotFound replica isNotFound: el estado HTTP tipado.
func IsNotFound(err error) bool {
	var typed *clierr.Error
	return errors.As(err, &typed) && typed.HTTPStatus == 404
}

// isAmbiguousWrite replica isAmbiguousWrite: una escritura cuyo resultado no puede deducirse
// solo de la respuesta HTTP (timeout, transporte, respuesta inválida o 5xx).
func isAmbiguousWrite(err error) bool {
	var typed *clierr.Error
	if !errors.As(err, &typed) {
		return false
	}
	return mutation.IsAmbiguousWrite(typed)
}

// ApplyError acompaña a un error de Apply con la auditoría parcial (applyResult en TypeScript):
// quien llama la guarda antes de salir.
type ApplyError struct {
	Err    error
	Result *Result
}

func (e *ApplyError) Error() string { return e.Err.Error() }
func (e *ApplyError) Unwrap() error { return e.Err }

// PartialResult devuelve la auditoría parcial adjunta a un error de Apply, o nil.
func PartialResult(err error) *Result {
	var applyErr *ApplyError
	if errors.As(err, &applyErr) {
		return applyErr.Result
	}
	return nil
}

// errMessage es `error instanceof Error ? error.message : String(error)`.
func errMessage(err error) string { return err.Error() }
