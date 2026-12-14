package ordercreate

import (
	"regexp"
	"strconv"
	"time"
)

var localPattern = regexp.MustCompile(`^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2}):(\d{2})$`)

// bogotaOffset es UTC-05:00 todo el año (Colombia no usa horario de verano).
const bogotaOffset = 5 * time.Hour

// localTime es una hora local de Bogotá ya validada.
type localTime struct {
	Local string
	UTC   time.Time
}

// ISO es la hora en UTC con milisegundos, como Date.prototype.toISOString.
func (t localTime) ISO() string { return formatISO(t.UTC) }

// Offset es la hora con su desfase explícito, el formato que espera itAvailable.
func (t localTime) Offset() string { return t.Local + "-05:00" }

func formatISO(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

// parseLocal replica parseLocal: YYYY-MM-DDTHH:mm:ss sin zona, fecha real, minutos en
// múltiplos de 30 y segundos 00.
func parseLocal(local, label string) (localTime, error) {
	match := localPattern.FindStringSubmatch(local)
	if match == nil {
		return localTime{}, usagef("%s debe usar YYYY-MM-DDTHH:mm:ss, sin zona horaria.", label)
	}
	var n [6]int
	for i := range n {
		n[i], _ = strconv.Atoi(match[i+1])
	}
	stamp := time.Date(n[0], time.Month(n[1]), n[2], n[3], n[4], n[5], 0, time.UTC)
	if stamp.Year() != n[0] || int(stamp.Month()) != n[1] || stamp.Day() != n[2] ||
		stamp.Hour() != n[3] || stamp.Minute() != n[4] || stamp.Second() != n[5] {
		return localTime{}, usagef("%s no es una fecha valida.", label)
	}
	if n[4]%30 != 0 || n[5] != 0 {
		return localTime{}, usagef("%s debe estar en intervalos de 30 minutos y segundos 00.", label)
	}
	return localTime{Local: local, UTC: stamp.Add(bogotaOffset)}, nil
}
