package clierr

import "testing"

// Las categorías son las que asCliError de TypeScript da a estos mensajes.
func TestFromMessageMatchesTypeScriptClassification(t *testing.T) {
	cases := []struct {
		message  string
		category Category
		code     string
	}{
		{"SIYS devolvió HTTP 401", Auth, "authentication_failed"},
		{"No se encontro un token.", Auth, "authentication_failed"},
		{"Se requiere confirmación", Safety, "safety_check_failed"},
		{"Codigo de orden invalido: x. Usa solo numeros.", Usage, "invalid_input"},
		{"El snapshot no debe contener BOM", Usage, "invalid_input"},
		{"Falta OPENAI_API_KEY. Configure la clave", Usage, "invalid_input"},
		{"No se encontro la orden 007393.", Internal, "internal_error"},
		{"Respuesta invalida de articulo 1.", Internal, "internal_error"},
		{"El ID de orden no puede estar vacío.", Internal, "internal_error"},
	}
	for _, c := range cases {
		got := FromMessage(c.message)
		if got.Category != c.category || got.Code != c.code || got.Message != c.message {
			t.Errorf("FromMessage(%q) = %s/%s", c.message, got.Category, got.Code)
		}
	}
}
