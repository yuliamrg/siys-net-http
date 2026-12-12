package presentation

import (
	"fmt"
	"io"
	"strings"

	"github.com/yuliamrg/siys-net-http/internal/application"
	"github.com/yuliamrg/siys-net-http/internal/domain/equipment"
)

func yesNo(v any) string {
	switch equipment.Scalar(v) {
	case "true":
		return "sí"
	case "false":
		return "no"
	}
	return ""
}

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

// EquipmentList escribe la tabla compacta y el total.
func EquipmentList(w io.Writer, items []map[string]any) {
	rows := make([][]string, 0, len(items))
	for _, e := range items {
		rows = append(rows, []string{
			Cell(equipment.Text(e, "_id"), 24),
			Cell(equipment.Text(e, "name"), 32),
			Cell(equipment.Ref(e["type"]), 22),
			Cell(equipment.SubTypeName(e), 22),
			Cell(equipment.StateLabel(equipment.Text(e, "state")), 25),
			Cell(yesNo(e["valid"]), 6),
			Cell(equipment.Text(e, "brand"), 16),
			Cell(equipment.Text(e, "model"), 20),
			Cell(equipment.Text(e, "serial"), 20),
			Cell(equipment.Text(e, "capacity"), 18),
		})
	}
	if len(rows) > 0 {
		Table(w, []string{"ID", "NOMBRE", "TIPO", "SUBTIPO", "ESTADO", "VÁLIDO", "MARCA", "MODELO", "SERIAL", "CAPACIDAD"}, rows)
	}
	fmt.Fprintf(w, "Total: %s\n", plural(len(items), "equipo", "equipos"))
}

// EquipmentDetail escribe la ficha técnica completa.
func EquipmentDetail(w io.Writer, d application.Detail) {
	e := d.Equipment
	state := equipment.Text(e, "state")
	if state != "" {
		state = state + " " + equipment.StateLabel(state)
	}
	fmt.Fprintf(w, "Equipo %s\n\n", equipment.Text(e, "_id"))
	Fields(w, []Field{
		{"Nombre", equipment.Text(e, "name")},
		{"Tipo", equipment.Ref(e["type"])},
		{"Subtipo", equipment.SubTypeName(e)},
		{"Año de instalación", equipment.Text(e, "instalacion")},
		{"Estado", state},
		{"Válido", yesNo(e["valid"])},
		{"QR", equipment.Text(e, "qr")},
		{"Cliente", equipment.Ref(customerOf(e))},
		{"Sede", equipment.Ref(e["subsidiary"])},
		{"Locación", equipment.Ref(e["location"])},
		{"Zona de suministro", equipment.Text(e, "supply_zone")},
		{"Marca", equipment.Text(e, "brand")},
		{"Modelo evaporador", equipment.Text(e, "model")},
		{"Modelo condensador", equipment.Text(e, "model_condenser")},
		{"Serial", equipment.Text(e, "serial")},
		{"Capacidad", equipment.Text(e, "capacity")},
		{"Refrigerante", equipment.Ref(e["refrigerant"])},
		{"Control", equipment.Text(e, "control")},
		{"Placa voltaje", equipment.Text(e, "plate_voltage")},
		{"Placa fases", equipment.Text(e, "plate_phases")},
		{"Placa amperaje", equipment.Text(e, "plate_amperage")},
		{"Observaciones", equipment.Text(e, "observations")},
		{"Equipo padre", equipment.Ref(e["father"])},
		{"Último mantenimiento", equipment.Text(e, "dateLastMaintenance")},
		{"Observación último mant.", equipment.Text(e, "obsum")},
		{"Creado", equipment.Text(e, "created_at")},
		{"Actualizado", equipment.Text(e, "update_at")},
	})
	section(w, "Filtros", e, "filters", []string{"type", "width", "height", "thinkness", "quantity"}, []string{"TIPO", "ANCHO", "ALTO", "ESPESOR", "CANT."})
	section(w, "Correas", e, "bands", []string{"ref", "qty"}, []string{"REF", "CANT."})
	section(w, "Capacitores", e, "capacitors", []string{"uf", "voltage"}, []string{"UF", "VOLTAJE"})
	section(w, "Repuestos", e, "materials", []string{"name", "ref", "qty", "obs"}, []string{"NOMBRE", "REF", "CANT.", "OBS"})
	fmt.Fprintf(w, "\nFotos: %d\n", equipment.Count(e, "photos"))
	fmt.Fprintf(w, "Archivos: %d\n", len(d.Files))
	for _, f := range d.Files {
		name := equipment.Text(f, "name")
		if name == "" {
			name = equipment.Text(f, "fileName")
		}
		fmt.Fprintf(w, "  - %s\n", Cell(name+" "+equipment.Text(f, "_id"), 80))
	}
}

func customerOf(e map[string]any) any {
	if c, ok := e["customer"]; ok && c != nil {
		return c
	}
	if sub, ok := e["subsidiary"].(map[string]any); ok {
		return sub["customer"]
	}
	return nil
}

func section(w io.Writer, title string, e map[string]any, key string, fields, header []string) {
	list, _ := e[key].([]any)
	fmt.Fprintf(w, "\n%s: %d\n", title, len(list))
	rows := make([][]string, 0, len(list))
	for _, raw := range list {
		item, _ := raw.(map[string]any)
		row := make([]string, len(fields))
		for i, f := range fields {
			row[i] = Cell(equipment.Text(item, f), 30)
		}
		rows = append(rows, row)
	}
	if len(rows) > 0 {
		var b strings.Builder
		Table(&b, header, rows)
		for _, line := range strings.Split(strings.TrimRight(b.String(), "\n"), "\n") {
			fmt.Fprintf(w, "  %s\n", line)
		}
	}
}

// EquipmentHistory escribe los mantenimientos del equipo.
func EquipmentHistory(w io.Writer, items []map[string]any) {
	rows := make([][]string, 0, len(items))
	for _, m := range items {
		state := equipment.MaintenanceStateLabel(equipment.Text(m, "equipmentState"))
		// Columnas confirmadas con la respuesta real de maintenance/by-filter y con la pestaña
		// «Mantenimientos» de la hoja de vida en la web de SIYS.
		rows = append(rows, []string{
			Cell(equipment.Text(m, "consecutive"), 10),
			Cell(equipment.Text(m, "start"), 24),
			Cell(equipment.Text(m, "end"), 24),
			Cell(state, 24),
			Cell(equipment.Ref(m["user"]), 24),
			Cell(equipment.Text(m, "observations"), 60),
		})
	}
	if len(rows) > 0 {
		Table(w, []string{"CONSECUTIVO", "INICIO", "FIN", "ESTADO EQUIPO", "TÉCNICO", "OBSERVACIONES"}, rows)
	}
	fmt.Fprintf(w, "Total: %s\n", plural(len(items), "mantenimiento", "mantenimientos"))
}

// EquipmentTypes escribe tipos con subtipos, refrigerantes y controles.
func EquipmentTypes(w io.Writer, t application.Types) {
	fmt.Fprintf(w, "Tipos (%d)\n", len(t.Types))
	for _, typ := range t.Types {
		var subs []string
		if list, ok := typ["subtypes"].([]any); ok {
			for _, raw := range list {
				subs = append(subs, equipment.Ref(raw))
			}
		}
		fmt.Fprintf(w, "  %s  %s\n", equipment.Text(typ, "_id"), equipment.Text(typ, "name"))
		if len(subs) > 0 {
			fmt.Fprintf(w, "      subtipos: %s\n", strings.Join(subs, ", "))
		}
	}
	fmt.Fprintf(w, "\nRefrigerantes (%d)\n", len(t.Refrigerants))
	for _, r := range t.Refrigerants {
		fmt.Fprintf(w, "  %s  %s\n", equipment.Text(r, "_id"), equipment.Text(r, "nombre"))
	}
	fmt.Fprintf(w, "\nControles (%d)\n", len(t.Controls))
	for _, c := range t.Controls {
		fmt.Fprintf(w, "  %s\n", c)
	}
}
