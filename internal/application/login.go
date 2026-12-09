package application

import (
	"context"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/session"
)

// LoginResult describe una sesión recién guardada. Nunca incluye el token.
type LoginResult struct {
	IssuedAt    *time.Time
	ExpiresAt   *time.Time
	SessionPath string
}

// Login inicia sesión con SIYS_EMAIL y SIYS_PASSWORD y guarda session.json.
func Login(ctx context.Context, rt *Runtime) (LoginResult, error) {
	api, err := rt.API()
	if err != nil {
		return LoginResult{}, err
	}
	token, err := api.Login(ctx, rt.Env("SIYS_EMAIL"), rt.Env("SIYS_PASSWORD"))
	if err != nil {
		return LoginResult{}, err
	}
	result := LoginResult{SessionPath: rt.Session.Path}
	if t, ok := session.IssuedAt(token); ok {
		result.IssuedAt = &t
	}
	if t, ok := session.Expiration(token); ok {
		result.ExpiresAt = &t
	}
	return result, nil
}
