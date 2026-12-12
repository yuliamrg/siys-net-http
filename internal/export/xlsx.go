package export

import (
	"github.com/xuri/excelize/v2"

	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

const sheetName = "Datos"

// writeXLSX escribe una hoja «Datos» con encabezados, anchos de 12 a 40, primera fila
// congelada y autofiltro sobre los encabezados.
func writeXLSX(rows []*jsvalue.Value, file string) error {
	flatRows, columns := flattenRows(rows)
	book := excelize.NewFile()
	defer book.Close()
	if err := book.SetSheetName(book.GetSheetName(0), sheetName); err != nil {
		return err
	}
	for i, column := range columns {
		cell, err := excelize.CoordinatesToCellName(i+1, 1)
		if err != nil {
			return err
		}
		if err := book.SetCellStr(sheetName, cell, column); err != nil {
			return err
		}
		letter, _ := excelize.ColumnNumberToName(i + 1)
		if err := book.SetColWidth(sheetName, letter, letter, columnWidth(column)); err != nil {
			return err
		}
	}
	for r, row := range flatRows {
		for c, column := range columns {
			value := row[column]
			if value == nil || value.Kind == jsvalue.Null {
				continue
			}
			cell, err := excelize.CoordinatesToCellName(c+1, r+2)
			if err != nil {
				return err
			}
			if err := setCell(book, cell, value); err != nil {
				return err
			}
		}
	}
	last, _ := excelize.CoordinatesToCellName(len(columns), 1)
	if err := book.SetPanes(sheetName, &excelize.Panes{
		Freeze: true, Split: false, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft",
		Selection: []excelize.Selection{{SQRef: "A2", ActiveCell: "A2", Pane: "bottomLeft"}},
	}); err != nil {
		return err
	}
	if err := book.AutoFilter(sheetName, "A1:"+last, nil); err != nil {
		return err
	}
	return book.SaveAs(file)
}

func setCell(book *excelize.File, cell string, value *jsvalue.Value) error {
	switch value.Kind {
	case jsvalue.Number:
		return book.SetCellFloat(sheetName, cell, value.Num, -1, 64)
	case jsvalue.Bool:
		return book.SetCellBool(sheetName, cell, value.B)
	default:
		return book.SetCellStr(sheetName, cell, value.Str)
	}
}

// columnWidth es Math.min(Math.max(column.length + 2, 12), 40); length cuenta unidades UTF-16.
func columnWidth(column string) float64 {
	length := 0
	for _, r := range column {
		length++
		if r > 0xFFFF {
			length++
		}
	}
	return float64(min(max(length+2, 12), 40))
}
