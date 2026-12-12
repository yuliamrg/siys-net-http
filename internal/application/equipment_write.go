package application

import (
	"context"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/config"
	domain "github.com/yuliamrg/siys-net-http/internal/domain/equipment"
	"github.com/yuliamrg/siys-net-http/internal/mutation"
	actions "github.com/yuliamrg/siys-net-http/internal/mutation/actions/equipment"
	"github.com/yuliamrg/siys-net-http/internal/siysapi"
)

// WriterAPI es lo que el motor de escritura necesita de SIYS: lecturas y mutaciones sin reintento.
type WriterAPI interface {
	GetJSON(ctx context.Context, path string, target any) error
	Send(ctx context.Context, method, path string, body any) (siysapi.Receipt, error)
}

// EquipmentWriter agrupa las escrituras de equipos sobre el motor común.
type EquipmentWriter struct {
	API      WriterAPI
	AuditDir string
	Now      func() time.Time
}

// WriteOptions son las opciones comunes de todo comando de escritura.
type WriteOptions struct {
	Confirm     bool
	AuditOutput string
}

// Writer arma el escritor de equipos con el cliente de SIYS y la carpeta de auditoría del runtime.
func (r *Runtime) Writer() (EquipmentWriter, error) {
	api, err := r.API()
	if err != nil {
		return EquipmentWriter{}, err
	}
	dir, err := config.AuditDir(r.Env)
	if err != nil {
		return EquipmentWriter{}, err
	}
	return EquipmentWriter{API: api, AuditDir: dir}, nil
}

func (w EquipmentWriter) env() actions.Env { return actions.Env{API: w.API, Now: w.Now} }

func (w EquipmentWriter) run(ctx context.Context, op mutation.Operation, opts WriteOptions) (mutation.Result, error) {
	engine := mutation.Engine{
		Send: func(ctx context.Context, wr mutation.Write) (mutation.Receipt, error) {
			receipt, err := w.API.Send(ctx, wr.Method, wr.Path, wr.Body)
			return mutation.Receipt{Status: receipt.Status, RequestID: receipt.RequestID}, err
		},
		AuditDir: w.AuditDir,
		Now:      w.Now,
	}
	return engine.Run(ctx, op, mutation.RunOptions{Confirm: opts.Confirm, AuditOutput: opts.AuditOutput})
}

// Create crea las fichas del archivo en la sede (idempotente por nombre).
func (w EquipmentWriter) Create(ctx context.Context, file, subsidiary string, opts WriteOptions) (mutation.Result, error) {
	if err := domain.ValidateID("--subsidiary", subsidiary); err != nil {
		return mutation.Result{}, err
	}
	fichas, err := actions.ParseFichas(file, domain.ModeCreate)
	if err != nil {
		return mutation.Result{}, err
	}
	return w.run(ctx, actions.Create(w.env(), subsidiary, fichas), opts)
}

// Import crea las fichas del archivo con una sola llamada de importación masiva.
func (w EquipmentWriter) Import(ctx context.Context, file, subsidiary string, opts WriteOptions) (mutation.Result, error) {
	if err := domain.ValidateID("--subsidiary", subsidiary); err != nil {
		return mutation.Result{}, err
	}
	fichas, err := actions.ParseFichas(file, domain.ModeImport)
	if err != nil {
		return mutation.Result{}, err
	}
	return w.run(ctx, actions.Import(w.env(), subsidiary, fichas), opts)
}

// Update aplica los `set` del archivo a equipos existentes con un PUT completo.
func (w EquipmentWriter) Update(ctx context.Context, file string, opts WriteOptions) (mutation.Result, error) {
	updates, err := actions.ParseUpdates(file)
	if err != nil {
		return mutation.Result{}, err
	}
	return w.run(ctx, actions.Edit(w.env(), updates), opts)
}

// Move cambia la locación o el equipo padre.
func (w EquipmentWriter) Move(ctx context.Context, id, location, father string, opts WriteOptions) (mutation.Result, error) {
	op, err := actions.Move(w.env(), id, location, father)
	if err != nil {
		return mutation.Result{}, err
	}
	return w.run(ctx, op, opts)
}

// Retire da de baja un equipo (reversible).
func (w EquipmentWriter) Retire(ctx context.Context, id string, opts WriteOptions) (mutation.Result, error) {
	op, err := actions.Retire(w.env(), id)
	if err != nil {
		return mutation.Result{}, err
	}
	return w.run(ctx, op, opts)
}

// AddRefrigerant agrega un refrigerante al catálogo de SIYS.
func (w EquipmentWriter) AddRefrigerant(ctx context.Context, name string, opts WriteOptions) (mutation.Result, error) {
	op, err := actions.AddRefrigerant(w.env(), name)
	if err != nil {
		return mutation.Result{}, err
	}
	return w.run(ctx, op, opts)
}

// Restore reactiva un equipo dado de baja.
func (w EquipmentWriter) Restore(ctx context.Context, id string, opts WriteOptions) (mutation.Result, error) {
	op, err := actions.Restore(w.env(), id)
	if err != nil {
		return mutation.Result{}, err
	}
	return w.run(ctx, op, opts)
}

// Delete borra un equipo; exige las banderas reforzadas para escribir.
func (w EquipmentWriter) Delete(ctx context.Context, id string, flags actions.DeleteFlags, opts WriteOptions) (mutation.Result, error) {
	op, err := actions.Delete(w.env(), id, flags)
	if err != nil {
		return mutation.Result{}, err
	}
	return w.run(ctx, op, opts)
}

// PhotoAdd sube una foto.
func (w EquipmentWriter) PhotoAdd(ctx context.Context, id, file string, opts WriteOptions) (mutation.Result, error) {
	op, err := actions.AddPhoto(w.env(), id, file)
	if err != nil {
		return mutation.Result{}, err
	}
	return w.run(ctx, op, opts)
}

// PhotoRemove borra una foto.
func (w EquipmentWriter) PhotoRemove(ctx context.Context, id, photoID string, opts WriteOptions) (mutation.Result, error) {
	op, err := actions.RemovePhoto(w.env(), id, photoID)
	if err != nil {
		return mutation.Result{}, err
	}
	return w.run(ctx, op, opts)
}

// FileAdd sube un archivo.
func (w EquipmentWriter) FileAdd(ctx context.Context, id, file string, opts WriteOptions) (mutation.Result, error) {
	op, err := actions.AddFile(w.env(), id, file)
	if err != nil {
		return mutation.Result{}, err
	}
	return w.run(ctx, op, opts)
}

// FileRemove borra un archivo.
func (w EquipmentWriter) FileRemove(ctx context.Context, id, fileID string, opts WriteOptions) (mutation.Result, error) {
	op, err := actions.RemoveFile(w.env(), id, fileID)
	if err != nil {
		return mutation.Result{}, err
	}
	return w.run(ctx, op, opts)
}
