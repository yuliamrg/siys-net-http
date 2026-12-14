// Package mobileapi es el cliente de la API móvil de SIYS (host y login propios, distintos de
// api.siys.net). Esa API solo existe por HTTP (comprobado el 2026-12-12: únicamente el puerto
// 3200), por eso aceptar http:// exige una decisión explícita de quien llama.
package mobileapi

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/httpclient"
)

// DefaultTimeout es el tiempo máximo de cada petición (60 s, como el script de PowerShell).
const DefaultTimeout = 60 * time.Second

var schemePattern = regexp.MustCompile(`(?i)^https?://`)

// User es el usuario autenticado, resuelto desde las reclamaciones del token.
type User struct {
	ID   string
	Name string
}

// Client habla con la API móvil. Base no lleva barra final.
type Client struct {
	Base    string
	Timeout time.Duration
}

// BaseURL valida SIYS_MOBILE_API_URL. Devuelve la URL sin barra final y si viaja sin cifrar.
// Una URL http:// sin allowHTTP es un error de seguridad.
func BaseURL(raw string, allowHTTP bool) (base string, insecure bool, err error) {
	raw = strings.TrimSpace(raw)
	if !schemePattern.MatchString(raw) {
		return "", false, clierr.New(clierr.Usage, "mobile.url.invalid", "SIYS_MOBILE_API_URL debe ser una URL http(s).")
	}
	parsed, parseErr := url.Parse(raw)
	if parseErr != nil || parsed.Host == "" || parsed.User != nil {
		return "", false, clierr.New(clierr.Usage, "mobile.url.invalid", "SIYS_MOBILE_API_URL debe ser una URL http(s) válida y sin credenciales embebidas.")
	}
	insecure = strings.EqualFold(parsed.Scheme, "http")
	if insecure && !allowHTTP {
		return "", true, clierr.New(clierr.Safety, "mobile.insecure_transport", "La API móvil no es HTTPS. Repita con --allow-http solo si acepta el riesgo de transporte.")
	}
	return strings.TrimRight(raw, "/"), insecure, nil
}

func (c Client) timeout() time.Duration {
	if c.Timeout > 0 {
		return c.Timeout
	}
	return DefaultTimeout
}

func (c Client) do(ctx context.Context, method, path, token string, body any, operation string) (*httpclient.Response, error) {
	headers := map[string]string{"accept": "application/json"}
	if token != "" {
		headers["authentication"] = "Bearer " + token
	}
	payload := ""
	if body != nil {
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(body); err != nil {
			return nil, clierr.Newf(clierr.Internal, "mobile.encode", "No fue posible codificar el cuerpo de %s.", operation)
		}
		payload = strings.TrimSuffix(buf.String(), "\n")
		headers["content-type"] = "application/json"
	}
	return httpclient.Do(ctx, httpclient.Request{
		Method: method, URL: c.Base + "/" + strings.TrimLeft(path, "/"), Headers: headers,
		Body: payload, Timeout: c.timeout(), Operation: operation,
	})
}

// Login inicia sesión en la API móvil (POST login) y devuelve el token y el usuario que
// resuelve su payload. El token nunca se imprime ni se persiste.
func (c Client) Login(ctx context.Context, email, password string) (string, User, error) {
	resp, err := c.do(ctx, "POST", "login", "", map[string]string{"email": email, "password": password}, "login móvil")
	if err != nil {
		return "", User{}, err
	}
	token := tokenFromResponse(resp.Text)
	if token == "" {
		return "", User{}, clierr.New(clierr.Auth, "mobile.token_missing", "La API móvil no devolvió un token.")
	}
	user, ok := userFromToken(token)
	if !ok {
		return "", User{}, clierr.New(clierr.Auth, "mobile.user_unresolved", "No se pudo resolver el usuario autenticado desde el token móvil.")
	}
	return token, user, nil
}

// tokenFromResponse acepta el token como cadena JSON, como texto plano o dentro de {token}
// o {data}.
func tokenFromResponse(text string) string {
	var parsed any
	if err := json.Unmarshal([]byte(text), &parsed); err != nil {
		return strings.TrimSpace(text)
	}
	switch v := parsed.(type) {
	case string:
		return v
	case map[string]any:
		for _, key := range []string{"token", "data"} {
			if s, ok := v[key].(string); ok {
				return s
			}
		}
	}
	return ""
}

func userFromToken(token string) (User, bool) {
	parts := strings.Split(token, ".")
	if len(parts) < 2 {
		return User{}, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return User{}, false
	}
	var claims struct {
		ID   any `json:"_id"`
		Name any `json:"name"`
	}
	if json.Unmarshal(raw, &claims) != nil || claims.ID == nil || fmt.Sprint(claims.ID) == "" {
		return User{}, false
	}
	user := User{ID: fmt.Sprint(claims.ID)}
	if claims.Name != nil {
		user.Name = fmt.Sprint(claims.Name)
	}
	return user, true
}

// Detail lee GET maintenance/{id}/detail conservando los números tal cual llegan.
func (c Client) Detail(ctx context.Context, token, maintenanceID string) (map[string]any, error) {
	operation := "GET maintenance/" + maintenanceID + "/detail"
	resp, err := c.do(ctx, "GET", "maintenance/"+url.PathEscape(maintenanceID)+"/detail", token, nil, operation)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(strings.NewReader(resp.Text))
	dec.UseNumber()
	var detail map[string]any
	if err := dec.Decode(&detail); err != nil || detail == nil {
		failure := clierr.Newf(clierr.Network, "invalid_response", "La API móvil devolvió un detalle de mantenimiento inválido durante %s.", operation)
		failure.Operation, failure.RequestID = operation, resp.RequestID
		return nil, failure
	}
	return detail, nil
}

// Post envía una escritura sin reintentar. Devuelve el estado HTTP y el id de la solicitud.
func (c Client) Post(ctx context.Context, token, path string, body any) (*httpclient.Response, error) {
	return c.do(ctx, "POST", path, token, body, "POST "+path)
}
