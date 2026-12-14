package application

import (
	"context"
	"fmt"
	"io"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/config"
	"github.com/yuliamrg/siys-net-http/internal/mobileapi"
	"github.com/yuliamrg/siys-net-http/internal/mutation"
	actions "github.com/yuliamrg/siys-net-http/internal/mutation/actions/mobile"
)

// MobileCompleteInput son las opciones de `siys mobile complete-activity`.
type MobileCompleteInput struct {
	MaintenanceID string
	TaskID        string
	ActivityID    string
	Reply         bool
	AllowHTTP     bool
	WriteOptions
}

// firstEnv devuelve la primera variable no vacía.
func firstEnv(env config.Env, names ...string) string {
	for _, name := range names {
		if value := env(name); value != "" {
			return value
		}
	}
	return ""
}

// MobileCompleteActivity registra la respuesta Ok/No ejecutado de una actividad por la API
// móvil. Sin Confirm solo simula (igual inicia sesión y lee el mantenimiento). warn recibe el
// aviso de transporte sin cifrar cuando se usa --allow-http.
func (r *Runtime) MobileCompleteActivity(ctx context.Context, in MobileCompleteInput, warn io.Writer) (mutation.Result, error) {
	rawURL := r.Env("SIYS_MOBILE_API_URL")
	if rawURL == "" {
		return mutation.Result{}, clierr.New(clierr.Usage, "mobile.url.missing", "Configure SIYS_MOBILE_API_URL con la API móvil, por ejemplo http://143.198.236.253:3200/api.")
	}
	email := firstEnv(r.Env, "SIYS_MOBILE_EMAIL", "SIYS_EMAIL")
	password := firstEnv(r.Env, "SIYS_MOBILE_PASSWORD", "SIYS_PASSWORD")
	if email == "" || password == "" {
		return mutation.Result{}, clierr.New(clierr.Usage, "mobile.credentials_missing", "Configure SIYS_MOBILE_EMAIL/SIYS_MOBILE_PASSWORD o SIYS_EMAIL/SIYS_PASSWORD.")
	}
	base, insecure, err := mobileapi.BaseURL(rawURL, in.AllowHTTP)
	if err != nil {
		return mutation.Result{}, err
	}
	if insecure && warn != nil {
		fmt.Fprintln(warn, "Aviso: la API móvil usa HTTP sin cifrar; el correo, la contraseña y el token viajan en claro por la red (se continúa por --allow-http).")
	}
	client := mobileapi.Client{Base: base}
	token, user, err := client.Login(ctx, email, password)
	if err != nil {
		return mutation.Result{}, err
	}
	auditDir, err := config.AuditDir(r.Env)
	if err != nil {
		return mutation.Result{}, err
	}
	detailAPI := mobileDetail{client: client, token: token}
	op := actions.CompleteActivity(actions.Env{API: detailAPI}, actions.Params{
		MaintenanceID: in.MaintenanceID, TaskID: in.TaskID, ActivityID: in.ActivityID, Reply: in.Reply,
		UserID: user.ID, UserName: user.Name, APIURL: base,
	})
	engine := mutation.Engine{
		Send: func(ctx context.Context, w mutation.Write) (mutation.Receipt, error) {
			resp, err := client.Post(ctx, token, w.Path, w.Body)
			if err != nil {
				return mutation.Receipt{}, err
			}
			return mutation.Receipt{Status: resp.Status, RequestID: resp.RequestID}, nil
		},
		AuditDir: auditDir,
	}
	return engine.Run(ctx, op, mutation.RunOptions{Confirm: in.Confirm, AuditOutput: in.AuditOutput})
}

// mobileDetail adapta el cliente móvil a la lectura que necesita la acción.
type mobileDetail struct {
	client mobileapi.Client
	token  string
}

func (m mobileDetail) Detail(ctx context.Context, maintenanceID string) (map[string]any, error) {
	return m.client.Detail(ctx, m.token, maintenanceID)
}
