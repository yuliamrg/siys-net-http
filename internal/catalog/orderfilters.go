package catalog

import (
	"errors"
	"fmt"
	"regexp"
	"time"
)

// OrderFilter son los filtros de `download --module orders` (OrderFilterInput).
type OrderFilter struct {
	Code       string
	Type       string
	Cause      string
	RootCause  string
	Start      string
	End        string
	State      string
	Invoiced   string
	Customer   string
	Subsidiary string
	Technician string
	CreatedBy  string
}

// ErrOrderFilter es un filtro de órdenes inválido; Usage indica que TypeScript lo clasifica
// como error de uso (exit 2) y no como interno (exit 1).
type ErrOrderFilter struct {
	Message string
	Usage   bool
}

func (e *ErrOrderFilter) Error() string { return e.Message }

var orderStates = map[string]string{
	"abierta": "1", "en ejecucion": "2", "finalizada": "3", "pendiente por cotizar": "4",
	"cotizada": "5", "cerrada": "6", "anulada": "0",
}

var (
	datePattern  = regexp.MustCompile(`^(\d{4})-(\d{2})-(\d{2})$`)
	statePattern = regexp.MustCompile(`^[0-6]$`)
)

func normalized(value string) string { return NormalizeText(value) }

func validDate(value, option string) error {
	if m := datePattern.FindStringSubmatch(value); m != nil {
		if parsed, err := time.Parse("2006-01-02", value); err == nil && parsed.Format("2006-01-02") == value {
			return nil
		}
	}
	return &ErrOrderFilter{Message: option + " debe tener formato YYYY-MM-DD.", Usage: true}
}

func endOfBogotaDay(date string) string {
	next, _ := time.Parse("2006-01-02", date)
	return next.AddDate(0, 0, 1).Format("2006-01-02") + "T04:59:59.999Z"
}

// ParseOrderState convierte el nombre de un estado (o su código 0 a 6) en su código.
func ParseOrderState(value string) (string, error) {
	state, ok := orderStates[normalized(value)]
	if !ok {
		state = value
	}
	if !statePattern.MatchString(state) {
		return "", &ErrOrderFilter{Message: fmt.Sprintf("Estado de orden invalido: %s.", value), Usage: true}
	}
	return state, nil
}

// ParseInvoiced convierte si/no en true/false.
func ParseInvoiced(value string) (string, error) {
	switch normalized(value) {
	case "si", "yes", "true":
		return "true", nil
	case "no", "false":
		return "false", nil
	}
	return "", &ErrOrderFilter{Message: "--invoiced acepta si o no."}
}

// Params arma los parámetros observados en SIYS > Mantenimiento > Órdenes, en el mismo orden
// que buildOrderFilterParams.
func (f OrderFilter) Params() (Params, error) {
	if err := validDate(f.Start, "--start"); err != nil {
		return Params{}, err
	}
	if err := validDate(f.End, "--end"); err != nil {
		return Params{}, err
	}
	if f.Start > f.End {
		return Params{}, &ErrOrderFilter{Message: "--start no puede ser posterior a --end."}
	}
	state := ""
	if f.State != "" {
		parsed, err := ParseOrderState(f.State)
		if err != nil {
			return Params{}, err
		}
		state = parsed
	}
	invoiced := ""
	if f.Invoiced != "" {
		parsed, err := ParseInvoiced(f.Invoiced)
		if err != nil {
			return Params{}, err
		}
		invoiced = parsed
	}
	var p Params
	p.Set("code", f.Code)
	p.Set("causa", f.Cause)
	p.Set("raiz", f.RootCause)
	p.Set("state", state)
	p.Set("checkIn", invoiced)
	p.Set("subsidiary", f.Subsidiary)
	p.Set("start", f.Start)
	p.Set("end", f.End)
	p.SetList("range[]", `"`+f.Start+`T05:00:00.000Z"`, `"`+endOfBogotaDay(f.End)+`"`)
	if f.Type != "" {
		p.Set("type", f.Type)
	}
	if f.Customer != "" {
		p.Set("customer", f.Customer)
	}
	if f.Technician != "" {
		p.Set("user", f.Technician)
	}
	if f.CreatedBy != "" {
		p.Set("created_by", f.CreatedBy)
	}
	return p, nil
}

// IsOrderFilterError indica si err es un ErrOrderFilter.
func IsOrderFilterError(err error) (*ErrOrderFilter, bool) {
	var typed *ErrOrderFilter
	return typed, errors.As(err, &typed)
}
