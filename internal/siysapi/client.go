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

// Client habla con SIYS. No es seguro para uso concurrente.
type Client struct {
	Config  config.Config
	Env     config.Env
	Session *session.Store
	Archive Archiver  // opcional
	Debug   io.Writer // opcional; avisos de archivo solo con --debug
	Now     func() time.Time

	token string // token vigente en memoria tras un login o una lectura de sesión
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
	if c.token != "" {
		return c.token, nil
	}
	token, err := c.Session.Load()
	if err == nil {
		c.token = token
		return token, nil
	}
	// getAuthenticatedToken: sin sesión, intenta el login directo.
	return c.Login(context.Background(), c.Env("SIYS_EMAIL"), c.Env("SIYS_PASSWORD"))
}

func (c *Client) canRelogin() bool {
	return c.Env("SIYS_EMAIL") != "" && c.Env("SIYS_PASSWORD") != ""
}

// GetJSON hace GET a APIURL+path y decodifica la respuesta en target (con json.Number para
// no perder precisión). Ante 401 reintenta una sola vez tras un login nuevo si hay
// SIYS_EMAIL y SIYS_PASSWORD. Cada lectura exitosa se archiva sin poder hacerla fallar.
func (c *Client) GetJSON(ctx context.Context, path string, target any) error {
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	operation := "GET " + strings.SplitN(path, "?", 2)[0]
	token, err := c.currentToken()
	if err != nil {
		return err
	}
	resp, err := c.get(ctx, path, token, operation)
	if err != nil {
		typed := clierr.As(err)
		if typed.HTTPStatus != 401 || !c.canRelogin() {
			return err
		}
		if token, err = c.Login(ctx, c.Env("SIYS_EMAIL"), c.Env("SIYS_PASSWORD")); err != nil {
			return err
		}
		if resp, err = c.get(ctx, path, token, operation); err != nil {
			return err
		}
	}
	dec := json.NewDecoder(strings.NewReader(resp.Text))
	dec.UseNumber()
	if err := dec.Decode(target); err != nil {
		e := clierr.Newf(clierr.Network, "invalid_response", "El servicio devolvió JSON inválido durante %s.", operation)
		e.Operation, e.RequestID, e.Err = operation, resp.RequestID, err
		return e
	}
	c.archive(path, resp.Text)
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

func (c *Client) archive(path, text string) {
	if c.Archive == nil {
		return
	}
	if err := c.Archive.SaveAPIRead(path, []byte(text)); err != nil && c.Debug != nil {
		fmt.Fprintf(c.Debug, "aviso: no se archivó la lectura %s: %v\n", strings.SplitN(path, "?", 2)[0], err)
	}
}
