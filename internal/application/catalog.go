package application

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/appdir"
	"github.com/yuliamrg/siys-net-http/internal/cache"
	"github.com/yuliamrg/siys-net-http/internal/catalog"
	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/config"
	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
	"github.com/yuliamrg/siys-net-http/internal/siysapi"
)

// RawReader es lo que la descarga necesita de SIYS: el cuerpo JSON de un GET.
type RawReader interface {
	GetRaw(ctx context.Context, path string) ([]byte, error)
}

// betweenBatches es la pausa entre lotes de clientes (setTimeout de 100 ms en TypeScript).
const betweenBatches = 100 * time.Millisecond

// Catalog es el catálogo local abierto: la caché SQLite y, para descargar, SIYS.
type Catalog struct {
	Store     *cache.Store
	Profile   string
	Revision  string // revisión de endpoints.json, o «canonical»
	API       RawReader
	Now       func() time.Time
	Pause     time.Duration // pausa entre lotes de clientes
	endpoints []catalog.Endpoint
	loadPath  string
}

// OpenCatalog abre la caché del perfil y la URL de API configurados. noAutoLogin replica
// --no-auto-login. Quien la abre debe llamar a Close.
func (r *Runtime) OpenCatalog(noAutoLogin bool) (*Catalog, error) {
	profile, err := config.CacheProfile(r.Env)
	if err != nil {
		return nil, err
	}
	path, err := config.CacheDatabasePath(r.Env, r.Config.APIURL)
	if err != nil {
		return nil, err
	}
	store, err := cache.Open(path, r.Config.APIURL)
	if err != nil {
		return nil, err
	}
	endpointsPath := appdir.EndpointsPath(r.ConfigDir)
	content, err := os.ReadFile(endpointsPath)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		store.Close()
		return nil, clierr.New(clierr.IO, "local_io", "No fue posible leer la configuración de endpoints.")
	}
	api, err := r.API()
	if err != nil {
		store.Close()
		return nil, err
	}
	api.NoAutoLogin = noAutoLogin
	return &Catalog{
		Store: store, Profile: profile, Revision: catalog.EndpointRevision(content),
		API: api, Now: time.Now, Pause: betweenBatches, loadPath: endpointsPath,
	}, nil
}

// Close cierra la caché.
func (c *Catalog) Close() error { return c.Store.Close() }

func (c *Catalog) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c *Catalog) scope(module catalog.Module, params catalog.Params) catalog.Scope {
	return catalog.Scope{Module: module, Params: params, EndpointRevision: c.Revision}
}

// definitions carga los endpoints: los de endpoints.json (si existe) más los canónicos que
// falten, como loadEndpointDefinitions.
func (c *Catalog) definitions() ([]catalog.Endpoint, error) {
	if c.endpoints != nil {
		return c.endpoints, nil
	}
	content, err := os.ReadFile(c.loadPath)
	switch {
	case c.loadPath == "" || errors.Is(err, fs.ErrNotExist):
		c.endpoints = catalog.CanonicalEndpoints()
	case err != nil:
		return nil, clierr.New(clierr.IO, "local_io", "No fue posible leer la configuración de endpoints.")
	default:
		raw, parseErr := jsvalue.Parse(content)
		if parseErr != nil {
			return nil, usageError("La configuración de endpoints no es JSON valido.")
		}
		stored, validateErr := catalog.ValidateEndpoints(raw)
		if validateErr != nil {
			return nil, usageError(validateErr.Error())
		}
		c.endpoints = catalog.MergeEndpoints(stored)
	}
	return c.endpoints, nil
}

// usageError es un error de uso (exit 2) con el código que TypeScript le asigna.
func usageError(message string) *clierr.Error {
	return clierr.New(clierr.Usage, "invalid_input", message)
}

// internalError reproduce los errores que TypeScript no reconoce y deja como internos
// (exit 1), como una descarga truncada.
func internalError(message string) *clierr.Error {
	return clierr.New(clierr.Internal, "internal_error", message)
}

var _ RawReader = (*siysapi.Client)(nil)
