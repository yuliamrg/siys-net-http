// Package siysapi es el cliente de la API de SIYS sobre internal/httpclient: login, lecturas
// GET con reintento tras 401 y archivo de cada lectura en la caché local.
package siysapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/config"
	"github.com/yuliamrg/siys-net-http/internal/httpclient"
	"github.com/yuliamrg/siys-net-http/internal/session"
)

// Archiver guarda una lectura GET exitosa (cache.Archive lo implementa).
type Archiver interface {
	SaveAPIRead(apiPath string, responseJSON []byte) error
}

// Client habla con SIYS. Las lecturas (GetRaw y GetJSON) pueden usarse en paralelo; el token
// compartido se protege con un candado y un solo login atiende a todas las lecturas que
// reciben 401 o 403 a la vez.
type Client struct {
	Config      config.Config
	Env         config.Env
	Session     *session.Store
	Archive     Archiver  // opcional
	Debug       io.Writer // opcional; avisos de archivo solo con --debug
	Now         func() time.Time
	NoAutoLogin bool // --no-auto-login: sin sesión o con 401/403 no intenta login

	mu        sync.Mutex
	archiveMu sync.Mutex // un solo archivo de lectura a la vez
	token     string     // token vigente en memoria tras un login o una lectura de sesión
}

func (c *Client) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// Login replica loginDirect de src/auth.ts: POST a LoginURL con {email, password}; el token
// es la respuesta (texto), o su campo `token` o `data`, y debe ser un JWT de tres partes.
// Guarda la sesión y devuelve el token.
func (c *Client) Login(ctx context.Context, email, password string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.login(ctx, email, password)
}

func (c *Client) login(ctx context.Context, email, password string) (string, error) {
	if email == "" || password == "" {
		return "", clierr.New(clierr.Usage, "login.credentials_missing", "Define SIYS_EMAIL y SIYS_PASSWORD en .env para login HTTP directo.")
	}
	var body bytes.Buffer
	enc := json.NewEncoder(&body)
	enc.SetEscapeHTML(false) // JSON.stringify no escapa <, > ni &
	if err := enc.Encode(struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}{email, password}); err != nil {
		return "", clierr.New(clierr.Internal, "login.encode", "No fue posible codificar la solicitud de login.")
	}
	const operation = "login SIYS"
	resp, err := httpclient.Do(ctx, httpclient.Request{
		Method:    "POST",
		URL:       c.Config.LoginURL,
		Headers:   map[string]string{"accept": "application/json, text/plain, */*", "content-type": "application/json"},
		Body:      strings.TrimSuffix(body.String(), "\n"),
		Timeout:   c.Config.HTTPTimeout,
		Operation: operation,
	})
	if err != nil {
		return "", err
	}
	token := tokenFromLoginResponse(resp.Text)
	if token == "" || len(strings.Split(token, ".")) != 3 {
		e := clierr.New(clierr.Auth, "invalid_login_response", "Login exitoso, pero la respuesta no contiene un JWT reconocible.")
		e.Operation, e.RequestID = operation, resp.RequestID
		return "", e
	}
	if err := c.Session.Save(token, c.now()); err != nil {
		return "", err
	}
	c.token = token
	return token, nil
}

// tokenFromLoginResponse replica tokenFromLoginResponse: JSON string, {token} o {data};
// si el cuerpo no es JSON, el texto recortado.
func tokenFromLoginResponse(text string) string {
	var parsed any
	if err := json.Unmarshal([]byte(text), &parsed); err != nil {
		return strings.TrimSpace(text)
	}
	switch v := parsed.(type) {
	case string:
		return v
	case map[string]any:
		if s, ok := v["token"].(string); ok {
			return s
		}
		if s, ok := v["data"].(string); ok {
			return s
		}
	}
	return ""
}

func (c *Client) currentToken() (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != "" {
		return c.token, nil
	}
	token, err := c.Session.Load()
	if err == nil {
		c.token = token
		return token, nil
	}
	if c.NoAutoLogin {
		return "", err
	}
	// getAuthenticatedToken: sin sesión, intenta el login directo.
	return c.login(context.Background(), c.Env("SIYS_EMAIL"), c.Env("SIYS_PASSWORD"))
}

func (c *Client) canRelogin() bool {
	return !c.NoAutoLogin && c.Env("SIYS_EMAIL") != "" && c.Env("SIYS_PASSWORD") != ""
}

// refreshToken hace un login nuevo, salvo que otra lectura ya haya renovado el token que
// esta usó (stale): entonces reutiliza el nuevo.
func (c *Client) refreshToken(ctx context.Context, stale string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != "" && c.token != stale {
		return c.token, nil
	}
	return c.login(ctx, c.Env("SIYS_EMAIL"), c.Env("SIYS_PASSWORD"))
}

// GetRaw hace GET a APIURL+path y devuelve el cuerpo JSON tal cual lo envió SIYS. Ante 401 o
// 403 reintenta una sola vez tras un login nuevo si hay SIYS_EMAIL y SIYS_PASSWORD y no se
// pidió --no-auto-login. Cada lectura exitosa se archiva sin poder hacerla fallar.
func (c *Client) GetRaw(ctx context.Context, path string) ([]byte, error) {
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	operation := "GET " + strings.SplitN(path, "?", 2)[0]
	token, err := c.currentToken()
	if err != nil {
		return nil, err
	}
	resp, err := c.get(ctx, path, token, operation)
	if err != nil {
		typed := clierr.As(err)
		if (typed.HTTPStatus != 401 && typed.HTTPStatus != 403) || !c.canRelogin() {
			return nil, err
		}
		if token, err = c.refreshToken(ctx, token); err != nil {
			return nil, err
		}
		if resp, err = c.get(ctx, path, token, operation); err != nil {
			return nil, err
		}
	}
	if !json.Valid([]byte(resp.Text)) {
		e := clierr.Newf(clierr.Network, "invalid_response", "El servicio devolvió JSON inválido durante %s.", operation)
		e.Operation, e.RequestID = operation, resp.RequestID
		return nil, e
	}
	c.archive(path, resp.Text)
	return []byte(resp.Text), nil
}

// GetJSON hace GET como GetRaw y decodifica la respuesta en target (con json.Number para no
// perder precisión).
func (c *Client) GetJSON(ctx context.Context, path string, target any) error {
	raw, err := c.GetRaw(ctx, path)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber()
	if err := dec.Decode(target); err != nil {
		operation := "GET " + strings.SplitN(path, "?", 2)[0]
		e := clierr.Newf(clierr.Network, "invalid_response", "El servicio devolvió JSON inválido durante %s.", operation)
		e.Operation, e.Err = operation, err
		return e
	}
	return nil
}

func (c *Client) get(ctx context.Context, path, token, operation string) (*httpclient.Response, error) {
	return httpclient.Do(ctx, httpclient.Request{
		Method:    "GET",
		URL:       c.Config.APIURL + path,
		Headers:   map[string]string{"accept": "application/json", "authentication": "Bearer " + token},
		Timeout:   c.Config.HTTPTimeout,
		Operation: operation,
	})
}

// Receipt es el acuse de una escritura 2xx. El motor de escritura no interpreta el cuerpo
// (las formas de respuesta no están confirmadas y la verdad es la relectura); Body queda
// disponible solo para los flujos que conservan la respuesta íntegra en su auditoría.
type Receipt struct {
	Status    int
	RequestID string
	Body      string
}

// Send ejecuta una mutación (POST, PUT, PATCH o DELETE) contra APIURL+path. NUNCA reintenta:
// ni tras 401 ni tras timeout o 5xx; el motor de escritura reconcilia por relectura. El token
// se resuelve igual que en las lecturas (puede hacer login si no hay sesión, que no es una
// mutación). Las mutaciones no se archivan en la caché. body nil no envía cuerpo.
func (c *Client) Send(ctx context.Context, method, path string, body any) (Receipt, error) {
	return c.SendWithTimeout(ctx, method, path, body, c.Config.HTTPTimeout)
}

// SendWithTimeout es Send con un tiempo máximo propio para esta escritura (por ejemplo,
// --timeout-ms de order create). Tampoco reintenta.
func (c *Client) SendWithTimeout(ctx context.Context, method, path string, body any, timeout time.Duration) (Receipt, error) {
	if err := checkWriteMethod(method); err != nil {
		return Receipt{}, err
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	operation := method + " " + strings.SplitN(path, "?", 2)[0]
	payload := ""
	if body != nil {
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(body); err != nil {
			return Receipt{}, clierr.Newf(clierr.Internal, "send.encode", "No fue posible codificar el cuerpo de %s.", operation)
		}
		payload = strings.TrimSuffix(buf.String(), "\n")
	}
	return c.send(ctx, method, path, payload, operation, timeout)
}

// SendJSONText es Send para un cuerpo ya serializado (JSON.stringify de TypeScript, byte a
// byte); un cuerpo nil no envía contenido. A diferencia de Send, la operación de los errores
// conserva la query de la ruta, como sendApiJson de src/api.ts. Tampoco reintenta.
func (c *Client) SendJSONText(ctx context.Context, method, path string, body *string, timeout time.Duration) (Receipt, error) {
	if err := checkWriteMethod(method); err != nil {
		return Receipt{}, err
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	payload := ""
	if body != nil {
		payload = *body
	}
	return c.send(ctx, method, path, payload, method+" "+path, timeout)
}

// EnsureToken resuelve el token como lo hace la primera petición (sesión local o login
// directo si no hay y no se pidió --no-auto-login), sin enviar nada a SIYS salvo el login.
func (c *Client) EnsureToken() error {
	_, err := c.currentToken()
	return err
}

func checkWriteMethod(method string) error {
	switch method {
	case "POST", "PUT", "PATCH", "DELETE":
		return nil
	}
	return clierr.Newf(clierr.Internal, "send.method", "Método de escritura no soportado: %s.", method)
}

func (c *Client) send(ctx context.Context, method, path, payload, operation string, timeout time.Duration) (Receipt, error) {
	token, err := c.currentToken()
	if err != nil {
		return Receipt{}, err
	}
	resp, err := httpclient.Do(ctx, httpclient.Request{
		Method: method,
		URL:    c.Config.APIURL + path,
		Headers: map[string]string{
			"accept":         "application/json",
			"content-type":   "application/json",
			"authentication": "Bearer " + token,
		},
		Body:      payload,
		Timeout:   timeout,
		Operation: operation,
	})
	if err != nil {
		return Receipt{}, err
	}
	return Receipt{Status: resp.Status, RequestID: resp.RequestID, Body: resp.Text}, nil
}

func (c *Client) archive(path, text string) {
	if c.Archive == nil {
		return
	}
	c.archiveMu.Lock()
	defer c.archiveMu.Unlock()
	if err := c.Archive.SaveAPIRead(path, []byte(text)); err != nil && c.Debug != nil {
		fmt.Fprintf(c.Debug, "aviso: no se archivó la lectura %s: %v\n", strings.SplitN(path, "?", 2)[0], err)
	}
}
