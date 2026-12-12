// Package catalog reúne las reglas de dominio del catálogo local de SIYS: módulos y su
// frescura, endpoints, filtros de órdenes, parámetros de consulta, alcance de un snapshot e
// identidad de un registro. No hace E/S; la versión TypeScript equivalente está en
// src/types.ts, src/endpoints.ts, src/order-filters.ts y src/cache.ts.
package catalog

import (
	"strings"
	"time"
)

// Module es uno de los seis módulos descargables.
type Module string

// Módulos descargables.
const (
	Orders    Module = "orders"
	Quotes    Module = "quotes"
	Clients   Module = "clients"
	Users     Module = "users"
	Sites     Module = "sites"
	Equipment Module = "equipment"
)

// Modules es la lista ordenada de módulos (el orden de `all`).
var Modules = []Module{Orders, Quotes, Clients, Users, Sites, Equipment}

// ModuleNames es la lista de módulos separada por coma, para mensajes.
func ModuleNames() string {
	names := make([]string, len(Modules))
	for i, m := range Modules {
		names[i] = string(m)
	}
	return strings.Join(names, ", ")
}

// ParseModule valida un nombre de módulo.
func ParseModule(value string) (Module, bool) {
	for _, m := range Modules {
		if string(m) == value {
			return m, true
		}
	}
	return "", false
}

// TTL es la vigencia de un snapshot completo de este módulo (cacheTtlMs de src/cache.ts).
func (m Module) TTL() time.Duration {
	switch m {
	case Orders, Quotes:
		return 15 * time.Minute
	default:
		return 24 * time.Hour
	}
}

// IsFresh indica si una descarga hecha en fetchedAt (ISO 8601) sigue vigente en now. Una
// fecha ilegible o futura no está vigente.
func (m Module) IsFresh(fetchedAt string, now time.Time) bool {
	fetched, ok := ParseDate(fetchedAt)
	if !ok {
		return false
	}
	age := now.Sub(fetched)
	return age >= 0 && age <= m.TTL()
}

// Format es ExportFormat de src/types.ts.
type Format string

// Formatos de exportación.
const (
	JSON Format = "json"
	CSV  Format = "csv"
	XLSX Format = "xlsx"
)

// Formats es la lista de formatos válidos, en el orden de la ayuda.
var Formats = []Format{JSON, CSV, XLSX}

// FormatNames es la lista de formatos separada por coma, para mensajes.
func FormatNames() string {
	names := make([]string, len(Formats))
	for i, f := range Formats {
		names[i] = string(f)
	}
	return strings.Join(names, ", ")
}

// ParseFormat valida un nombre de formato.
func ParseFormat(value string) (Format, bool) {
	for _, f := range Formats {
		if string(f) == value {
			return f, true
		}
	}
	return "", false
}
