package ordercreate

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/security"
)

// ReceiptDirName es la carpeta de recibos dentro de la carpeta de configuración.
const ReceiptDirName = "order-create-receipts"

func receiptPath(dir, requestSHA256 string) string {
	return filepath.Join(dir, requestSHA256+".json")
}

// reserveReceipt crea el recibo de forma atómica (O_EXCL): si ya existe uno para la misma
// solicitud aprobada, otro proceso o una ejecución anterior ya escribió, y no se repite el
// POST aunque cambie el nombre de la auditoría.
func reserveReceipt(file string, receipt Receipt) error {
	data, err := security.RedactedJSON(receipt)
	if err != nil {
		return clierr.New(clierr.Internal, "receipt.encode", "No fue posible codificar el recibo de ejecución.")
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return clierr.Newf(clierr.IO, "local_io", "No fue posible crear la carpeta de recibos %s.", filepath.Dir(file))
	}
	handle, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return safetyf("La solicitud aprobada ya tiene un recibo de ejecución (%s) en %s. No se permite repetir el POST.", describeReceipt(file), file)
	}
	if err != nil {
		return clierr.Newf(clierr.IO, "local_io", "No fue posible reservar el recibo %s.", file)
	}
	_, writeErr := handle.Write(data)
	closeErr := handle.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		return clierr.Newf(clierr.IO, "local_io", "No fue posible escribir el recibo %s.", file)
	}
	return nil
}

// describeReceipt resume el recibo existente: «estado» o «estado, orden NNNNNN».
func describeReceipt(file string) string {
	data, err := os.ReadFile(file)
	if err != nil {
		return "estado desconocido"
	}
	var previous struct {
		Status    string `json:"status"`
		OrderCode string `json:"orderCode"`
	}
	if json.Unmarshal(data, &previous) != nil {
		return "estado desconocido"
	}
	status := previous.Status
	if status == "" {
		status = "desconocido"
	}
	if previous.OrderCode != "" {
		status += ", orden " + previous.OrderCode
	}
	return status
}

func updateReceipt(file string, receipt Receipt) error {
	data, err := security.RedactedJSON(receipt)
	if err != nil {
		return clierr.New(clierr.Internal, "receipt.encode", "No fue posible codificar el recibo de ejecución.")
	}
	return writeAtomic(file, data)
}
