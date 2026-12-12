package equipment

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"strconv"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
	domain "github.com/yuliamrg/siys-net-http/internal/domain/equipment"
)

// MaxInputBytes limita los archivos JSON de entrada.
const MaxInputBytes = 20 << 20

// readJSON lee un archivo JSON conservando los números tal cual (json.Number).
func readJSON(path string) (any, error) {
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, clierr.Newf(clierr.Usage, "equipment.input.not_found", "No existe el archivo de entrada %s.", path)
		}
		return nil, clierr.Newf(clierr.IO, "equipment.input.unreadable", "No fue posible leer el archivo de entrada %s.", path)
	}
	if info.IsDir() || info.Size() > MaxInputBytes {
		return nil, clierr.Newf(clierr.Usage, "equipment.input.invalid", "El archivo de entrada %s no es un archivo JSON razonable (máx. %d MB).", path, MaxInputBytes>>20)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, clierr.Newf(clierr.IO, "equipment.input.unreadable", "No fue posible leer el archivo de entrada %s.", path)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var out any
	if err := dec.Decode(&out); err != nil {
		return nil, clierr.Newf(clierr.Usage, "equipment.input.invalid", "El archivo %s no es JSON válido.", path)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, clierr.Newf(clierr.Usage, "equipment.input.invalid", "El archivo %s tiene contenido después del JSON.", path)
	}
	return out, nil
}

// objects acepta un objeto o un arreglo de objetos.
func objects(path string, raw any) ([]map[string]any, error) {
	switch v := raw.(type) {
	case map[string]any:
		return []map[string]any{v}, nil
	case []any:
		out := make([]map[string]any, 0, len(v))
		for i, item := range v {
			m, ok := item.(map[string]any)
			if !ok {
				return nil, clierr.Newf(clierr.Usage, "equipment.input.invalid", "El elemento %d de %s no es un objeto.", i+1, path)
			}
			out = append(out, m)
		}
		if len(out) == 0 {
			return nil, clierr.Newf(clierr.Usage, "equipment.input.empty", "El archivo %s no contiene ninguna ficha.", path)
		}
		return out, nil
	}
	return nil, clierr.Newf(clierr.Usage, "equipment.input.invalid", "El archivo %s debe contener un objeto o un arreglo de objetos.", path)
}

// ParseFichas lee y valida las fichas de create o import. No consulta SIYS: type, sub_type y
// refrigerant quedan como texto (_id o nombre) hasta que el plan los resuelve contra el
// catálogo vivo.
func ParseFichas(path string, mode domain.Mode) ([]map[string]any, error) {
	raw, err := readJSON(path)
	if err != nil {
		return nil, err
	}
	records, err := objects(path, raw)
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(records))
	seen := map[string]int{}
	for i, record := range records {
		ficha, err := domain.CoerceFields(record, mode)
		if err != nil {
			return nil, withContext(err, "Ficha "+strconv.Itoa(i+1))
		}
		key := domain.Fold(ficha["name"].(string))
		if first, dup := seen[key]; dup {
			return nil, clierr.Newf(clierr.Usage, "equipment.input.duplicate_name", "Las fichas %d y %d tienen el mismo nombre (%q).", first, i+1, ficha["name"])
		}
		seen[key] = i + 1
		out = append(out, ficha)
	}
	return out, nil
}

// Update es una entrada de `equipment update`: el equipo y solo los campos a cambiar.
type Update struct {
	ID  string
	Set map[string]any
}

// ParseUpdates lee y valida un arreglo de {"_id": "...", "set": {...}}.
func ParseUpdates(path string) ([]Update, error) {
	raw, err := readJSON(path)
	if err != nil {
		return nil, err
	}
	records, err := objects(path, raw)
	if err != nil {
		return nil, err
	}
	out := make([]Update, 0, len(records))
	seen := map[string]bool{}
	for i, record := range records {
		prefix := "Entrada " + strconv.Itoa(i+1)
		for key := range record {
			if key != "_id" && key != "set" {
				return nil, clierr.Newf(clierr.Usage, "equipment.input.invalid", "%s: campo %q no permitido; usa solo \"_id\" y \"set\".", prefix, key)
			}
		}
		id, _ := record["_id"].(string)
		if err := domain.ValidateID(prefix+`: "_id"`, id); err != nil {
			return nil, err
		}
		if seen[id] {
			return nil, clierr.Newf(clierr.Usage, "equipment.input.duplicate_id", "%s: el equipo %s aparece más de una vez.", prefix, id)
		}
		seen[id] = true
		set, ok := record["set"].(map[string]any)
		if !ok || len(set) == 0 {
			return nil, clierr.Newf(clierr.Usage, "equipment.input.invalid", "%s: \"set\" debe ser un objeto con al menos un campo.", prefix)
		}
		fields, err := domain.CoerceFields(set, domain.ModeUpdate)
		if err != nil {
			return nil, withContext(err, prefix)
		}
		out = append(out, Update{ID: id, Set: fields})
	}
	return out, nil
}
