package clierr

import "regexp"

// Los patrones replican asCliError de src/errors.ts: TypeScript clasifica los errores sin tipo
// por el texto de su mensaje. Aquí se usan solo para los mensajes que se portan literalmente
// y deben conservar el código de salida que tenían.
var (
	authPattern   = regexp.MustCompile(`(?i)\b(?:401|403)\b|token|credencial|login rechazado`)
	safetyPattern = regexp.MustCompile(`(?i)contrato|aprob|confirm|conflict|conflicto|ambiguous|ambiguo|verific|recibo|no reintentar`)
	usagePattern  = regexp.MustCompile(`(?i)invalido|inválido|requiere|indica --|debe |no existe|falta |solo se puede|no hay endpoint|schema|JSON valido`)
)

// FromMessage clasifica un error de texto libre como lo hace TypeScript: autenticación,
// seguridad, uso o interno, en ese orden de prioridad.
func FromMessage(message string) *Error {
	switch {
	case authPattern.MatchString(message):
		return New(Auth, "authentication_failed", message)
	case safetyPattern.MatchString(message):
		return New(Safety, "safety_check_failed", message)
	case usagePattern.MatchString(message):
		return New(Usage, "invalid_input", message)
	}
	return New(Internal, "internal_error", message)
}
