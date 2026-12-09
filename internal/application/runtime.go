// Package application contiene los casos de uso de la CLI. Los comandos Cobra solo parsean
// flags, llaman a estas funciones y presentan el resultado.
package application

import (
	"io"

	"github.com/yuliamrg/siys-net-http/internal/appdir"
	"github.com/yuliamrg/siys-net-http/internal/cache"
	"github.com/yuliamrg/siys-net-http/internal/config"
	"github.com/yuliamrg/siys-net-http/internal/session"
	"github.com/yuliamrg/siys-net-http/internal/siysapi"
)

// Runtime es el contexto resuelto de una ejecución: entorno (con `.env`), configuración,
// carpeta de configuración y sesión.
type Runtime struct {
	Env       config.Env
	Config    config.Config
	ConfigDir string
	Session   *session.Store
	Debug     io.Writer // nil salvo con --debug
}

// NewRuntime resuelve la carpeta de configuración, carga su `.env` (las variables reales del
// proceso tienen prioridad) y valida la configuración. No crea ningún archivo.
func NewRuntime(base config.Env, debug io.Writer) (*Runtime, error) {
	dir, err := appdir.Dir(base)
	if err != nil {
		return nil, err
	}
	dotenv, err := appdir.LoadDotEnv(appdir.EnvFilePath(dir))
	if err != nil {
		return nil, err
	}
	env := config.Env(appdir.Layer(base, dotenv))
	cfg, err := config.Load(env)
	if err != nil {
		return nil, err
	}
	return &Runtime{
		Env:       env,
		Config:    cfg,
		ConfigDir: dir,
		Session:   &session.Store{Path: appdir.SessionPath(dir), Env: env},
		Debug:     debug,
	}, nil
}

// API construye el cliente de SIYS con archivo de lecturas en la caché local.
func (r *Runtime) API() (*siysapi.Client, error) {
	path, err := config.CacheDatabasePath(r.Env, r.Config.APIURL)
	if err != nil {
		return nil, err
	}
	return &siysapi.Client{
		Config:  r.Config,
		Env:     r.Env,
		Session: r.Session,
		Archive: cache.Archive{Path: path, APIURL: r.Config.APIURL},
		Debug:   r.Debug,
	}, nil
}
