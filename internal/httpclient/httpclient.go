// Package httpclient es el cliente HTTP único de la CLI, con errores tipados (src/http.ts).
package httpclient

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
)

// Request describe una petición. Timeout <= 0 significa sin límite propio.
type Request struct {
	Method    string
	URL       string
	Headers   map[string]string
	Body      string
	Timeout   time.Duration
	Operation string
	Binary    bool
}

// Response es una respuesta 2xx. Con Binary, Text queda vacío y Bytes lleva el cuerpo.
type Response struct {
	Status     int
	StatusText string
	Text       string
	Bytes      []byte
	RequestID  string
}

var requestIDHeaders = []string{"X-Request-Id", "X-Correlation-Id", "Request-Id"}

func requestIDOf(h http.Header) string {
	for _, name := range requestIDHeaders {
		if v := h.Get(name); v != "" {
			return v
		}
	}
	return ""
}

// statusText devuelve la frase de razón ("Not Found") sin el código.
func statusText(resp *http.Response) string {
	_, text, _ := strings.Cut(resp.Status, " ")
	return strings.TrimSpace(text)
}

func httpError(status int, text, requestID, operation string) *clierr.Error {
	suffix := ""
	if requestID != "" {
		suffix = " Solicitud: " + requestID + "."
	}
	var err *clierr.Error
	switch {
	case status == 401 || status == 403:
		code := "forbidden"
		if status == 401 {
			code = "unauthorized"
		}
		err = clierr.Newf(clierr.Auth, code, "SIYS rechazó la autenticación o autorización (HTTP %d).%s", status, suffix)
	default:
		code := "http_error"
		if status == 429 {
			code = "rate_limited"
		}
		err = clierr.Newf(clierr.Network, code, "El servicio respondió HTTP %d %s durante %s.%s", status, text, operation, suffix)
		err.Retryable = status == 429 || status >= 500
	}
	err.Operation, err.RequestID, err.HTTPStatus = operation, requestID, status
	return err
}

func failure(parent, attempt context.Context, cause error, req Request) *clierr.Error {
	var err *clierr.Error
	switch {
	case parent.Err() != nil:
		err = clierr.New(clierr.Cancelled, "cancelled", "Operación cancelada por el usuario.")
	case errors.Is(attempt.Err(), context.DeadlineExceeded):
		err = clierr.Newf(clierr.Network, "timeout", "Tiempo de espera agotado después de %d ms durante %s.", req.Timeout.Milliseconds(), req.Operation)
		err.Retryable = true
	default:
		err = clierr.Newf(clierr.Network, "transport_error", "No fue posible comunicarse con el servicio durante %s.", req.Operation)
		err.Retryable = true
	}
	err.Operation, err.Err = req.Operation, cause
	return err
}

// Do ejecuta la petición. Todo error devuelto es *clierr.Error.
func Do(ctx context.Context, req Request) (*Response, error) {
	attempt := ctx
	if req.Timeout > 0 {
		var cancel context.CancelFunc
		attempt, cancel = context.WithTimeout(ctx, req.Timeout)
		defer cancel()
	}
	var body io.Reader
	if req.Body != "" {
		body = strings.NewReader(req.Body)
	}
	method := req.Method
	if method == "" {
		method = http.MethodGet
	}
	httpReq, err := http.NewRequestWithContext(attempt, method, req.URL, body)
	if err != nil {
		return nil, failure(ctx, attempt, err, req)
	}
	for k, v := range req.Headers {
		httpReq.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		return nil, failure(ctx, attempt, err, req)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, failure(ctx, attempt, err, req)
	}
	result := &Response{Status: resp.StatusCode, StatusText: statusText(resp), RequestID: requestIDOf(resp.Header)}
	if req.Binary {
		result.Bytes = data
	} else {
		result.Text = string(data)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, httpError(resp.StatusCode, result.StatusText, result.RequestID, req.Operation)
	}
	return result, nil
}

// ParseJSON decodifica resp.Text en target.
func ParseJSON(resp *Response, operation string, target any) error {
	if err := json.Unmarshal([]byte(resp.Text), target); err != nil {
		e := clierr.Newf(clierr.Network, "invalid_response", "El servicio devolvió JSON inválido durante %s.", operation)
		e.Operation, e.RequestID, e.Err = operation, resp.RequestID, err
		return e
	}
	return nil
}
