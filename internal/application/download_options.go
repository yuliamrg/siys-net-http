package application

import (
	"strings"

	"github.com/yuliamrg/siys-net-http/internal/catalog"
)

// OrderFlags son los filtros de órdenes tal como llegan de la CLI; nil significa que la opción
// no se indicó (rawOptions.x === undefined).
type OrderFlags struct {
	Code, Type, Cause, RootCause, Start, End, State, Invoiced  *string
	Customer, Subsidiary, Technician, CreatedBy, CreatedByName *string
}

func (f OrderFlags) any() bool {
	for _, value := range []*string{f.Code, f.Type, f.Cause, f.RootCause, f.Start, f.End, f.State, f.Invoiced, f.Customer, f.Subsidiary, f.Technician, f.CreatedBy, f.CreatedByName} {
		if value != nil {
			return true
		}
	}
	return false
}

func text(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

// DownloadInput es la solicitud de `siys download` sin validar.
type DownloadInput struct {
	Modules      []string
	Formats      []string
	Params       []string // clave=valor
	MaxPages     int
	OutDir       string
	Output       string
	AllowPartial bool
	Refresh      bool
	Orders       OrderFlags
}

// DownloadOptions es una solicitud validada (DownloadOptions de src/download.ts).
type DownloadOptions struct {
	Modules      []catalog.Module
	Formats      []catalog.Format
	Params       catalog.Params
	MaxPages     int
	OutDir       string
	Output       string
	AllowPartial bool
	Refresh      bool
}

// ParseParams replica parseParams: cada valor es clave=valor.
func ParseParams(values []string) (catalog.Params, error) {
	var params catalog.Params
	for _, value := range values {
		separator := strings.Index(value, "=")
		if separator < 1 {
			return catalog.Params{}, usageError("Parametro invalido: " + value + ". Usa clave=valor.")
		}
		params.Set(value[:separator], value[separator+1:])
	}
	return params, nil
}

// ParseModules replica parseModules: repetible o separado por coma o espacio; `all` expande
// a los seis módulos.
func ParseModules(values []string) ([]catalog.Module, error) {
	requested := splitOptionValues(values, "all")
	var expanded []string
	for _, value := range requested {
		if value == "all" {
			expanded = nil
			for _, module := range catalog.Modules {
				expanded = append(expanded, string(module))
			}
			break
		}
	}
	if expanded == nil {
		expanded = requested
	}
	var invalid []string
	for _, value := range expanded {
		if _, ok := catalog.ParseModule(value); !ok {
			invalid = append(invalid, value)
		}
	}
	if len(invalid) > 0 {
		return nil, usageError("Modulo invalido: " + strings.Join(invalid, ", ") + ". Usa all, " + catalog.ModuleNames() + ".")
	}
	var out []catalog.Module
	seen := map[string]bool{}
	for _, value := range expanded {
		if !seen[value] {
			seen[value] = true
			module, _ := catalog.ParseModule(value)
			out = append(out, module)
		}
	}
	return out, nil
}

// ParseModuleArg valida un único módulo (moduleName de src/cache-commands.ts).
func ParseModuleArg(value string) (catalog.Module, error) {
	module, ok := catalog.ParseModule(value)
	if !ok {
		return "", usageError("Modulo invalido: " + value + ". Usa " + catalog.ModuleNames() + ".")
	}
	return module, nil
}

// ParseFormats replica parseFormats; por defecto, xlsx.
func ParseFormats(values []string) ([]catalog.Format, error) {
	requested := splitOptionValues(values, "xlsx")
	var invalid []string
	for _, value := range requested {
		if _, ok := catalog.ParseFormat(value); !ok {
			invalid = append(invalid, value)
		}
	}
	if len(invalid) > 0 {
		return nil, usageError("Formato invalido: " + strings.Join(invalid, ", ") + ". Usa " + catalog.FormatNames() + ".")
	}
	var out []catalog.Format
	seen := map[string]bool{}
	for _, value := range requested {
		if !seen[value] {
			seen[value] = true
			format, _ := catalog.ParseFormat(value)
			out = append(out, format)
		}
	}
	return out, nil
}

func splitOptionValues(values []string, fallback string) []string {
	if len(values) == 0 {
		values = []string{fallback}
	}
	var out []string
	for _, value := range values {
		out = append(out, catalog.SplitList(value)...)
	}
	return out
}

// BuildDownload replica la validación de runDownload y buildDownloadOptions, en el mismo
// orden: filtros de órdenes (con --created-by-name resuelto desde el catálogo local de
// usuarios), módulos, formatos, --output y --param.
func (c *Catalog) BuildDownload(input DownloadInput) (DownloadOptions, error) {
	flags := input.Orders
	if flags.CreatedBy != nil && flags.CreatedByName != nil {
		return DownloadOptions{}, internalError("Usa --created-by o --created-by-name, no ambos.")
	}
	var orderParams catalog.Params
	hasOrderParams := flags.any()
	if hasOrderParams {
		if len(input.Modules) != 1 || input.Modules[0] != "orders" {
			return DownloadOptions{}, usageError("Los filtros de órdenes requieren --module orders.")
		}
		createdBy := text(flags.CreatedBy)
		if flags.CreatedByName != nil {
			creator, err := c.Resolve(catalog.Users, *flags.CreatedByName)
			if err != nil {
				return DownloadOptions{}, err
			}
			createdBy = creator.ID
		}
		now := c.now().UTC()
		start, end := text(flags.Start), text(flags.End)
		if flags.Start == nil {
			start = now.Format("2006") + "-01-01"
		}
		if flags.End == nil {
			end = now.Format("2006-01-02")
		}
		var err error
		orderParams, err = catalog.OrderFilter{
			Code: text(flags.Code), Type: text(flags.Type), Cause: text(flags.Cause), RootCause: text(flags.RootCause),
			Start: start, End: end, State: text(flags.State), Invoiced: text(flags.Invoiced),
			Customer: text(flags.Customer), Subsidiary: text(flags.Subsidiary), Technician: text(flags.Technician), CreatedBy: createdBy,
		}.Params()
		if err != nil {
			if filterErr, ok := catalog.IsOrderFilterError(err); ok && !filterErr.Usage {
				return DownloadOptions{}, internalError(err.Error())
			}
			return DownloadOptions{}, usageError(err.Error())
		}
	}
	modules, err := ParseModules(input.Modules)
	if err != nil {
		return DownloadOptions{}, err
	}
	formats, err := ParseFormats(input.Formats)
	if err != nil {
		return DownloadOptions{}, err
	}
	if input.Output != "" && (len(modules) != 1 || len(formats) != 1) {
		return DownloadOptions{}, usageError("--output solo se puede usar con exactamente un modulo y un formato.")
	}
	if len(input.Params) > 0 && len(modules) != 1 {
		return DownloadOptions{}, usageError("--param solo se puede usar con un modulo a la vez.")
	}
	params, err := ParseParams(input.Params)
	if err != nil {
		return DownloadOptions{}, err
	}
	return DownloadOptions{
		Modules: modules, Formats: formats, Params: params.Merge(orderParams), MaxPages: input.MaxPages,
		OutDir: input.OutDir, Output: input.Output, AllowPartial: input.AllowPartial, Refresh: input.Refresh,
	}, nil
}
