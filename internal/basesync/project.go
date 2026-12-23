package basesync

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
	"github.com/yuliamrg/siys-net-http/internal/security"
)

// Row es una fila lista para escribir: columna → valor SQLite (nil es NULL).
type Row map[string]any

// Source es un registro nativo y su contexto de lectura.
type Source struct {
	Record  *jsvalue.Value            // objeto nativo tal como llegó
	Context map[string]*jsvalue.Value // datos del recorrido (por ejemplo _customerId)
	Detail  *jsvalue.Value            // objeto de detalle_json; Record si es nil
	Parent  *jsvalue.Value            // registro que contiene a Record (cotización de un artículo)
	Derived map[string]any            // resultado de cada regla de cálculo del contrato
}

// Projector aplica las conversiones declaradas y acumula avisos por columna.
type Projector struct {
	Contract   *Contract
	ObservedAt string
	warnings   map[string]int
}

var (
	isoTimestamp  = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}(?:[T ]\d{2}:\d{2}(?::\d{2}(?:\.\d+)?)?(?:Z|[+-]\d{2}:?\d{2})?)?$`)
	signedInteger = regexp.MustCompile(`^[+-]?\d+$`)
	plainDecimal  = regexp.MustCompile(`^[+-]?\d+(?:\.\d+)?$`)
)

// Project convierte un registro en una fila de la tabla indicada. Falla si una identidad o
// referencia obligatoria falta: un registro así no se escribe.
func (p *Projector) Project(table string, source Source) (Row, error) {
	spec, ok := p.Contract.Tables[table]
	if !ok {
		return nil, clierr.Newf(clierr.Usage, "contract_invalid", "El contrato no declara la tabla %s.", table)
	}
	row := Row{}
	for name, column := range spec.Columns {
		value, warning, err := p.value(source, column)
		if err != nil {
			return nil, err
		}
		if warning != "" {
			p.Warn(table + "." + name + ": " + warning)
		}
		if value == nil && !column.Nullable {
			return nil, clierr.Newf(clierr.Safety, "invalid_record", "Un registro de %s no trae %s; no se escribe el modulo.", table, name)
		}
		row[name] = value
	}
	return row, nil
}

// Warn cuenta un aviso; los avisos iguales se agrupan.
func (p *Projector) Warn(message string) {
	if p.warnings == nil {
		p.warnings = map[string]int{}
	}
	p.warnings[message]++
}

// TakeWarnings devuelve y vacía los avisos acumulados, con su cantidad.
func (p *Projector) TakeWarnings() []string {
	out := make([]string, 0, len(p.warnings))
	for message, count := range p.warnings {
		out = append(out, message+" ("+strconv.Itoa(count)+")")
	}
	slices.Sort(out)
	p.warnings = nil
	return out
}

func (p *Projector) value(source Source, column Column) (any, string, error) {
	switch column.Source.Kind {
	case "metadata":
		if column.Source.Field == "cut_observed_at" {
			return p.ObservedAt, "", nil
		}
		detail := source.Detail
		if detail == nil {
			detail = source.Record
		}
		if detail == nil {
			return nil, "", nil
		}
		return jsvalue.Canonical(security.RedactValue(detail)), "", nil
	case "derived":
		if value, ok := source.Derived[column.Source.Rule]; ok {
			return value, "", nil
		}
	case "native":
		record := source.Record
		if column.Source.From == "parent_quote" {
			record = source.Parent
		}
		value, warning, err := convert(column.Source.Conversion, record.Walk(column.Source.Path))
		if value == nil && err == nil && column.Source.FallbackPath != "" {
			return convert(column.Source.Conversion, source.Context[column.Source.FallbackPath])
		}
		return value, warning, err
	}
	return nil, "", clierr.Newf(clierr.Usage, "contract_unsupported", "Este escritor no calcula la regla %q.", column.Source.Rule)
}

func convert(conversion string, v *jsvalue.Value) (any, string, error) {
	missing := v == nil || v.Kind == jsvalue.Null || v.Kind == jsvalue.String && v.Str == ""
	switch conversion {
	case "text_clean":
		if missing {
			return nil, "", nil
		}
		switch v.Kind {
		case jsvalue.String:
			if text := CleanText(v.Str); text != "" {
				return text, "", nil
			}
			return nil, "", nil
		case jsvalue.Number:
			return strconv.FormatFloat(v.Num, 'f', -1, 64), "", nil
		case jsvalue.Bool:
			return strconv.FormatBool(v.B), "", nil
		}
		return nil, "valor no escalar", nil
	case "text_id":
		if v != nil && v.Kind == jsvalue.String && strings.TrimSpace(v.Str) != "" {
			return v.Str, "", nil
		}
		return nil, "", nil
	case "path_id", "path_id_required":
		if id := NativeID(v); id != "" {
			return id, "", nil
		}
		return nil, "sin referencia nativa", nil
	case "flag_01":
		if !missing {
			switch strings.ToLower(strings.TrimSpace(v.ToString())) {
			case "true", "1", "si", "sí":
				return int64(1), "", nil
			case "false", "0", "no":
				return int64(0), "", nil
			}
		}
		return nil, "indicador ausente o desconocido", nil
	case "integer_native", "count_integer":
		if !missing {
			if v.Kind == jsvalue.Number && v.Num == math.Trunc(v.Num) && math.Abs(v.Num) < 1<<53 {
				return int64(v.Num), "", nil
			}
			if v.Kind == jsvalue.String && signedInteger.MatchString(v.Str) {
				if number, err := strconv.ParseInt(v.Str, 10, 64); err == nil {
					return number, "", nil
				}
			}
		}
		if missing || conversion == "count_integer" {
			return nil, "", nil
		}
		return nil, "entero invalido", nil
	case "number_decimal":
		if missing {
			return nil, "", nil
		}
		if v.Kind == jsvalue.Number && !math.IsInf(v.Num, 0) && !math.IsNaN(v.Num) {
			return v.Num, "", nil
		}
		if v.Kind == jsvalue.String && plainDecimal.MatchString(v.Str) {
			if number, err := strconv.ParseFloat(v.Str, 64); err == nil {
				return number, "", nil
			}
		}
		return nil, "numero invalido", nil
	case "timestamp_literal":
		if missing {
			return nil, "", nil
		}
		if v.Kind == jsvalue.String && isoTimestamp.MatchString(v.Str) {
			return v.Str, "", nil
		}
		return nil, "fecha no ISO", nil
	}
	return nil, "", clierr.Newf(clierr.Usage, "contract_unsupported", "El contrato usa una conversion desconocida: %q.", conversion)
}

// CleanText quita los espacios sobrantes: los extremos de cada línea y los repetidos. Conserva
// los saltos de línea interiores y todo lo demás.
func CleanText(text string) string {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i, line := range lines {
		lines[i] = strings.Join(strings.Fields(line), " ")
	}
	return strings.Trim(strings.Join(lines, "\n"), "\n")
}

// NativeID es el _id de un objeto o la cadena no vacía de una referencia textual.
func NativeID(v *jsvalue.Value) string {
	if v.IsObject() {
		v = v.Get("_id")
	}
	if v == nil || v.Kind != jsvalue.String || strings.TrimSpace(v.Str) == "" {
		return ""
	}
	return v.Str
}
