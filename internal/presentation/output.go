// Package presentation da formato a los resultados: tablas y fichas legibles, y JSON redactado.
package presentation

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"unicode/utf8"

	"github.com/yuliamrg/siys-net-http/internal/security"
)

// JSON escribe value redactado, con sangría de dos espacios y sin escapar <, > ni &. El valor
// pasa primero por una ronda JSON para que security.Redact vea mapas y listas genéricos
// cualquiera sea el tipo de entrada.
func JSON(w io.Writer, value any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(value); err != nil {
		return err
	}
	dec := json.NewDecoder(&buf)
	dec.UseNumber()
	var generic any
	if err := dec.Decode(&generic); err != nil {
		return err
	}
	out := json.NewEncoder(w)
	out.SetIndent("", "  ")
	out.SetEscapeHTML(false)
	return out.Encode(security.Redact(generic))
}

// Table escribe una tabla alineada con encabezado.
func Table(w io.Writer, header []string, rows [][]string) {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, strings.Join(header, "\t"))
	for _, row := range rows {
		fmt.Fprintln(tw, strings.Join(row, "\t"))
	}
	tw.Flush()
}

// Cell deja una celda en una sola línea y la recorta a max caracteres.
func Cell(value string, max int) string {
	value = strings.Join(strings.Fields(value), " ")
	if value == "" {
		return "-"
	}
	if utf8.RuneCountInString(value) > max {
		runes := []rune(value)
		return string(runes[:max-1]) + "…"
	}
	return value
}

// Field es una línea «Etiqueta: valor» de una ficha.
type Field struct{ Label, Value string }

// Fields escribe una ficha con las etiquetas alineadas; los valores vacíos salen como «-».
func Fields(w io.Writer, fields []Field) {
	width := 0
	for _, f := range fields {
		if n := utf8.RuneCountInString(f.Label); n > width {
			width = n
		}
	}
	for _, f := range fields {
		value := f.Value
		if value == "" {
			value = "-"
		}
		fmt.Fprintf(w, "%s%s  %s\n", f.Label+":", strings.Repeat(" ", width-utf8.RuneCountInString(f.Label)), value)
	}
}
