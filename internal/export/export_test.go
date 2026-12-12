package export

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"

	"github.com/yuliamrg/siys-net-http/internal/catalog"
	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

func input(t *testing.T) []*jsvalue.Value {
	t.Helper()
	raw, err := os.ReadFile("testdata/input.json")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := jsvalue.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return parsed.Arr
}

// Los archivos de testdata los produjo exportRows de src/exporters.ts con la misma entrada
// (filas con claves enteras, números grandes, arreglos, objetos vacíos, comas y comillas).
func TestJSONAndCSVAreByteIdenticalToTypeScript(t *testing.T) {
	cases := []struct {
		name   string
		rows   []*jsvalue.Value
		format catalog.Format
	}{
		{"rows.json", input(t), catalog.JSON},
		{"rows.csv", input(t), catalog.CSV},
		{"empty.json", nil, catalog.JSON},
		{"empty.csv", nil, catalog.CSV},
	}
	for _, c := range cases {
		out := filepath.Join(t.TempDir(), "sub", "dir", c.name)
		if err := Rows(c.rows, c.format, out); err != nil {
			t.Fatal(err)
		}
		got, _ := os.ReadFile(out)
		want, err := os.ReadFile(filepath.Join("testdata", c.name))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s difiere de TypeScript:\n got  %q\n want %q", c.name, got, want)
		}
	}
}

func TestXLSXSheetHeadersFreezeAndFilter(t *testing.T) {
	out := filepath.Join(t.TempDir(), "datos.xlsx")
	if err := Rows(input(t), catalog.XLSX, out); err != nil {
		t.Fatal(err)
	}
	book, err := excelize.OpenFile(out)
	if err != nil {
		t.Fatal(err)
	}
	defer book.Close()
	if sheets := book.GetSheetList(); len(sheets) != 1 || sheets[0] != "Datos" {
		t.Fatalf("hojas %v", sheets)
	}
	rows, _ := book.GetRows("Datos")
	if len(rows) != 4 {
		t.Fatalf("filas %d, quiero encabezado + 3", len(rows))
	}
	if rows[0][0] != "10" || rows[0][1] != "2" || rows[0][2] != "_id" {
		t.Fatalf("encabezados ordenados como TypeScript: %v", rows[0][:4])
	}
	columns := len(rows[0])
	last, _ := excelize.CoordinatesToCellName(columns, 1)
	panes, err := book.GetPanes("Datos")
	if err != nil || !panes.Freeze || panes.YSplit != 1 || panes.TopLeftCell != "A2" {
		t.Fatalf("panel congelado: %+v, %v", panes, err)
	}
	if got := strings.ReplaceAll(autoFilterRef(t, out), "$", ""); got != "A1:"+last {
		t.Fatalf("autofiltro %q, quiero A1:%s", got, last)
	}
	// Tipos: el número sigue siendo número y null queda vacío.
	cell, _ := excelize.CoordinatesToCellName(indexOf(rows[0], "n")+1, 2)
	if value, _ := book.GetCellValue("Datos", cell); value != "1.5" {
		t.Fatalf("n = %q", value)
	}
	if kind, _ := book.GetCellType("Datos", cell); kind != excelize.CellTypeUnset && kind != excelize.CellTypeNumber {
		t.Fatalf("tipo %v", kind)
	}
	nilCell, _ := excelize.CoordinatesToCellName(indexOf(rows[0], "nil")+1, 2)
	if value, _ := book.GetCellValue("Datos", nilCell); value != "" {
		t.Fatalf("null debe quedar vacío: %q", value)
	}
	width, _ := book.GetColWidth("Datos", "A")
	if width != 12 {
		t.Fatalf("ancho mínimo 12, quiero %v", width)
	}
}

// autoFilterRef lee el rango del autofiltro directamente del XML de la hoja.
func autoFilterRef(t *testing.T, file string) string {
	t.Helper()
	archive, err := zip.OpenReader(file)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	for _, entry := range archive.File {
		if entry.Name != "xl/worksheets/sheet1.xml" {
			continue
		}
		reader, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		defer reader.Close()
		xml, _ := io.ReadAll(reader)
		match := regexp.MustCompile(`<autoFilter ref="([^"]+)"`).FindSubmatch(xml)
		if match == nil {
			t.Fatalf("la hoja no tiene autofiltro: %s", xml)
		}
		return string(match[1])
	}
	t.Fatal("no hay hoja 1")
	return ""
}

func indexOf(list []string, want string) int {
	for i, item := range list {
		if item == want {
			return i
		}
	}
	return -1
}

func TestColumnWidthBounds(t *testing.T) {
	for column, want := range map[string]float64{"a": 12, "0123456789": 12, "01234567890": 13, "x123456789012345678901234567890123456789012": 40} {
		if got := columnWidth(column); got != want {
			t.Errorf("columnWidth(%q) = %v, quiero %v", column, got, want)
		}
	}
}

func TestWriteErrorIsIOCategory(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "file")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Rows(nil, catalog.JSON, filepath.Join(blocker, "out.json")); err == nil {
		t.Fatal("debe fallar al crear la carpeta bajo un archivo")
	}
}
