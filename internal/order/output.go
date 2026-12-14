package order

import (
	"path/filepath"

	"github.com/yuliamrg/siys-net-http/internal/jsonfile"
	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

// OutputPath es inspectionOutputPath: <carpeta>/order-<código a seis dígitos>-<sello>.json.
func OutputPath(code, outDir, stamp string) (string, error) {
	normalized, err := normalizeCode(code)
	if err != nil {
		return "", err
	}
	return filepath.Join(outDir, "order-"+formatCode(normalized)+"-"+stamp+".json"), nil
}

// Write guarda el snapshot de forma atómica.
func Write(output string, snapshot *jsvalue.Value) error {
	return jsonfile.WriteAtomic(output, snapshot)
}
