package equipment

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
	domain "github.com/yuliamrg/siys-net-http/internal/domain/equipment"
	"github.com/yuliamrg/siys-net-http/internal/mutation"
)

// MaxAttachmentBytes es el límite de tamaño de fotos y archivos (15 MB).
const MaxAttachmentBytes = 15 << 20

var photoExtensions = map[string]bool{".jpg": true, ".jpeg": true, ".png": true, ".gif": true}

// upload es un archivo local leído y listo para enviar.
type upload struct {
	Name   string
	Base64 string
	Bytes  int
	SHA256 string
}

func readUpload(path string, onlyPhotoExtensions bool) (upload, error) {
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return upload{}, clierr.Newf(clierr.Usage, "equipment.attachment.not_found", "No existe el archivo %s.", path)
		}
		return upload{}, clierr.Newf(clierr.IO, "equipment.attachment.unreadable", "No fue posible leer el archivo %s.", path)
	}
	if info.IsDir() || info.Size() == 0 {
		return upload{}, clierr.Newf(clierr.Usage, "equipment.attachment.invalid", "%s debe ser un archivo no vacío.", path)
	}
	if info.Size() > MaxAttachmentBytes {
		return upload{}, clierr.Newf(clierr.Usage, "equipment.attachment.too_large", "%s pesa %d bytes y el límite es %d MB.", path, info.Size(), MaxAttachmentBytes>>20)
	}
	name := filepath.Base(path)
	if onlyPhotoExtensions && !photoExtensions[strings.ToLower(filepath.Ext(name))] {
		return upload{}, clierr.Newf(clierr.Usage, "equipment.photo.extension", "La foto %s debe ser jpg, jpeg, png o gif.", name)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return upload{}, clierr.Newf(clierr.IO, "equipment.attachment.unreadable", "No fue posible leer el archivo %s.", path)
	}
	sum := sha256.Sum256(data)
	return upload{Name: name, Base64: base64.StdEncoding.EncodeToString(data), Bytes: len(data), SHA256: hex.EncodeToString(sum[:])}, nil
}

// attachmentKind describe fotos o archivos: dónde se leen y cómo se llaman sus campos.
type attachmentKind struct {
	label         string // «foto» o «archivo»
	plural        string
	article       string
	demonstrative string
	segment       string // photo | file
	bodyData      string // campo con el contenido en base64
	bodyName      string // campo con el nombre
	listPhotos    bool   // se leen del detalle (photos) y no de /files
}

var (
	photoKind = attachmentKind{label: "foto", plural: "fotos", article: "la", demonstrative: "esa", segment: "photo", bodyData: "file", bodyName: "name", listPhotos: true}
	fileKind  = attachmentKind{label: "archivo", plural: "archivos", article: "el", demonstrative: "ese", segment: "file", bodyData: "content", bodyName: "fileName"}
)

// current lee la lista de adjuntos del equipo: photos del detalle o `equipment/{id}/files`.
func (k attachmentKind) current(ctx context.Context, env Env, id string) (equipmentName string, items []any, err error) {
	live, err := env.detail(ctx, id)
	if err != nil {
		return "", nil, err
	}
	if k.listPhotos {
		list, _ := live["photos"].([]any)
		return domain.Text(live, "name"), list, nil
	}
	files, err := env.list(ctx, "equipment/"+id+"/files")
	if err != nil {
		return "", nil, err
	}
	items = make([]any, len(files))
	for i, f := range files {
		items[i] = f
	}
	return domain.Text(live, "name"), items, nil
}

func idsOf(items []any) []string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		if id := domain.IDOf(it); id != "" {
			out = append(out, id)
		}
	}
	return out
}

func contains(list []string, id string) bool {
	for _, v := range list {
		if v == id {
			return true
		}
	}
	return false
}

// AddPhoto sube una foto: POST equipment/{id}/photo {file: base64, name}.
func AddPhoto(env Env, id, path string) (mutation.Operation, error) {
	return addAttachment(env, photoKind, id, path)
}

// AddFile sube un archivo: POST equipment/{id}/file {content: base64, fileName}.
func AddFile(env Env, id, path string) (mutation.Operation, error) {
	return addAttachment(env, fileKind, id, path)
}

// RemovePhoto borra una foto: DELETE equipment/{id}/photo/{photoId}.
func RemovePhoto(env Env, id, photoID string) (mutation.Operation, error) {
	return removeAttachment(env, photoKind, id, photoID)
}

// RemoveFile borra un archivo: DELETE equipment/{id}/file/{fileId}.
func RemoveFile(env Env, id, fileID string) (mutation.Operation, error) {
	return removeAttachment(env, fileKind, id, fileID)
}

func addAttachment(env Env, kind attachmentKind, id, path string) (mutation.Operation, error) {
	if err := domain.ValidateID("El ID del equipo", id); err != nil {
		return mutation.Operation{}, err
	}
	up, err := readUpload(path, kind.listPhotos)
	if err != nil {
		return mutation.Operation{}, err
	}
	return mutation.Operation{
		Name:   "equipment-" + kind.segment + "-add",
		Params: map[string]any{"id": id, "name": up.Name, "bytes": up.Bytes, "sha256": up.SHA256},
		Plan: func(ctx context.Context) (mutation.Plan, error) {
			equipmentName, before, err := kind.current(ctx, env, id)
			if err != nil {
				return mutation.Plan{}, err
			}
			beforeIDs := idsOf(before)
			item := mutation.Item{
				Key:     id,
				Label:   "Subir " + kind.label + " «" + up.Name + "» a «" + equipmentName + "» (" + id + ")",
				Details: map[string]any{"_id": id, "name": up.Name, "bytes": up.Bytes},
				Changes: []mutation.Change{{Field: kind.segment + "s", Before: len(before), After: len(before) + 1}},
				Write: &mutation.Write{
					Method: "POST", Path: "equipment/" + id + "/" + kind.segment,
					Body:      map[string]any{kind.bodyData: up.Base64, kind.bodyName: up.Name},
					AuditBody: map[string]any{kind.bodyName: up.Name, "bytes": up.Bytes, "sha256": up.SHA256},
				},
			}
			for _, existing := range before {
				if m, ok := existing.(map[string]any); ok && domain.Fold(domain.Text(m, "name")) == domain.Fold(up.Name) {
					item.Notes = append(item.Notes, "ya hay un adjunto con el mismo nombre; subir no es idempotente")
				}
			}
			item.Verify = func(ctx context.Context) (mutation.Check, error) {
				_, after, err := kind.current(ctx, env, id)
				if err != nil {
					return mutation.Check{}, err
				}
				afterIDs := idsOf(after)
				var added []string
				for _, a := range afterIDs {
					if !contains(beforeIDs, a) {
						added = append(added, a)
					}
				}
				lostOld := false
				for _, b := range beforeIDs {
					lostOld = lostOld || !contains(afterIDs, b)
				}
				details := map[string]any{"before": len(before), "after": len(after)}
				if len(added) == 1 {
					details["newId"] = added[0]
				}
				switch {
				case len(after) == len(before)+1 && !lostOld:
					return mutation.Check{Verdict: mutation.Applied, Details: details}, nil
				case len(after) == len(before) && !lostOld:
					return mutation.Check{Verdict: mutation.NotApplied, Reason: "la cantidad de " + kind.plural + " no cambió", Details: details}, nil
				}
				return mutation.Check{Verdict: mutation.Unexpected, Reason: "había " + strconv.Itoa(len(before)) + " y ahora hay " + strconv.Itoa(len(after)), Details: details}, nil
			}
			return mutation.Plan{Items: []mutation.Item{item}}, nil
		},
	}, nil
}

func removeAttachment(env Env, kind attachmentKind, id, attachmentID string) (mutation.Operation, error) {
	if err := domain.ValidateID("El ID del equipo", id); err != nil {
		return mutation.Operation{}, err
	}
	if err := domain.ValidateID("El ID de "+kind.article+" "+kind.label, attachmentID); err != nil {
		return mutation.Operation{}, err
	}
	return mutation.Operation{
		Name:   "equipment-" + kind.segment + "-remove",
		Params: map[string]any{"id": id, kind.segment + "Id": attachmentID},
		Plan: func(ctx context.Context) (mutation.Plan, error) {
			equipmentName, before, err := kind.current(ctx, env, id)
			if err != nil {
				return mutation.Plan{}, err
			}
			beforeIDs := idsOf(before)
			item := mutation.Item{
				Key:     attachmentID,
				Label:   "Borrar " + kind.label + " " + attachmentID + " de «" + equipmentName + "» (" + id + ")",
				Details: map[string]any{"_id": id, kind.segment + "Id": attachmentID},
			}
			if !contains(beforeIDs, attachmentID) {
				item.Status = mutation.StatusAlreadyApplied
				item.Notes = []string{"el equipo no tiene " + kind.demonstrative + " " + kind.label}
				return mutation.Plan{Items: []mutation.Item{item}}, nil
			}
			item.Changes = []mutation.Change{{Field: kind.segment + "s", Before: len(before), After: len(before) - 1}}
			item.Write = &mutation.Write{Method: "DELETE", Path: "equipment/" + id + "/" + kind.segment + "/" + attachmentID}
			item.Verify = func(ctx context.Context) (mutation.Check, error) {
				_, after, err := kind.current(ctx, env, id)
				if err != nil {
					return mutation.Check{}, err
				}
				afterIDs := idsOf(after)
				details := map[string]any{"before": len(before), "after": len(after)}
				switch {
				case !contains(afterIDs, attachmentID) && len(after) == len(before)-1:
					return mutation.Check{Verdict: mutation.Applied, Details: details}, nil
				case contains(afterIDs, attachmentID) && len(after) == len(before):
					return mutation.Check{Verdict: mutation.NotApplied, Reason: kind.article + " " + kind.label + " sigue en el equipo", Details: details}, nil
				}
				return mutation.Check{Verdict: mutation.Unexpected, Reason: "había " + strconv.Itoa(len(before)) + " y ahora hay " + strconv.Itoa(len(after)), Details: details}, nil
			}
			return mutation.Plan{Items: []mutation.Item{item}}, nil
		},
	}, nil
}
